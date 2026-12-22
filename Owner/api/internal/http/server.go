package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"pibot/owner/api/internal/actions"
	"pibot/owner/api/internal/auth"
	"pibot/owner/api/internal/logviewer"
	"pibot/owner/api/internal/monitor"
	"pibot/owner/api/internal/platform"
	"pibot/owner/api/internal/queries"
	"pibot/owner/api/internal/scheduler"
	"pibot/owner/api/internal/security"
	"pibot/owner/api/internal/stream"
	coreruntime "pibot/shared/core/runtime"
)

// SettingsInfo exposes sanitized runtime configuration for the Owner Settings tab.
type SettingsInfo struct {
	Addr              string `json:"addr"`
	ProbeInterval     string `json:"probe_interval"`
	ProbeTimeout      string `json:"probe_timeout"`
	SessionTTL        string `json:"session_ttl"`
	CookieSecure      bool   `json:"cookie_secure"`
	WebsiteURL        string `json:"website_url"`
	APIInternalURL    string `json:"api_internal_url"`
	WAInternalURL     string `json:"wa_internal_url"`
	WATokenConfigured bool   `json:"wa_token_configured"`
	TelegramHealthURL string `json:"telegram_health_url"`
	DBConfigured      bool   `json:"db_configured"`
	RedisConfigured   bool   `json:"redis_configured"`
}

// Options configures the standalone Owner HTTP router.
type Options struct {
	Auth           *auth.Manager
	Prober         *monitor.Prober
	Hub            *stream.Hub
	Queries        queries.Store
	Actions        actions.Store
	Platform       platform.Store
	Security       security.Store
	Scheduler      *scheduler.Engine
	OnSettingSaved func(ctx context.Context, key string)
	OnBotCommand   func(ctx context.Context, actor auth.Identity, botID, command string) error
	LogDirs        []string
	Settings       *SettingsInfo
	StaticDir      string
	CORSOrigin     string
	StartedAt      time.Time
}

// NewRouter builds the HTTP handler for the Owner Panel API (Tahap 1: auth, health monitor, SSE).
func NewRouter(opts Options) http.Handler {
	startedAt := opts.StartedAt
	if startedAt.IsZero() {
		startedAt = time.Now().UTC()
	}
	hub := opts.Hub
	if hub == nil {
		hub = stream.NewHub()
	}

	mux := http.NewServeMux()

	// Public lightweight liveness endpoint for Owner process itself.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		snap := coreruntime.CollectSnapshot("owner-panel", startedAt, map[string]any{
			"sse_clients": hub.ClientCount(),
		})
		writeJSON(w, http.StatusOK, snap)
	})

	// Serve built Svelte 5 SPA from StaticDir when available; fall back to JSON status.
	staticDir := strings.TrimSpace(opts.StaticDir)
	indexPath := ""
	if staticDir != "" {
		candidate := filepath.Join(staticDir, "index.html")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			indexPath = candidate
		}
	}
	if indexPath != "" {
		fileServer := http.FileServer(http.Dir(staticDir))
		mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
				return
			}
			clean := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
			if clean != "." && clean != "" && !strings.HasPrefix(clean, "..") {
				full := filepath.Join(staticDir, clean)
				if info, err := os.Stat(full); err == nil && !info.IsDir() {
					if strings.HasPrefix(r.URL.Path, "/assets/") {
						w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
					}
					fileServer.ServeHTTP(w, r)
					return
				}
			}
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFile(w, r, indexPath)
		})
	} else {
		mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/" {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"service": "pibot-owner-api",
				"phase":   5,
				"status":  "ok",
				"endpoints": []string{
					"GET /healthz",
					"POST /api/owner/auth/login",
					"POST /api/owner/auth/logout",
					"GET /api/owner/auth/me",
					"GET /api/owner/health",
					"GET /api/owner/stream",
					"GET /api/owner/overview",
					"GET /api/owner/users",
					"GET /api/owner/users/{id}",
					"POST /api/owner/users/{id}/plan",
					"GET /api/owner/bots",
					"POST /api/owner/bots/{id}/power",
					"GET /api/owner/analytics",
					"GET /api/owner/moderation",
					"POST /api/owner/moderation/bans",
					"DELETE /api/owner/moderation/bans",
					"GET /api/owner/logs",
				},
			})
		})
	}

	// Auth endpoints (isolated cookie: pibot_owner_session).
	mux.HandleFunc("POST /api/owner/auth/login", func(w http.ResponseWriter, r *http.Request) {
		if opts.Auth == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "auth belum dikonfigurasi"})
			return
		}
		var req struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		ip := auth.ClientIP(r)
		ident, token, err := opts.Auth.Login(r.Context(), ip, req.Email, req.Password)
		if err != nil {
			if opts.Security != nil {
				go opts.Security.RecordLogin(context.Background(), "owner", req.Email, ip, r.UserAgent(), false, err.Error())
			}
			if errors.Is(err, auth.ErrRateLimited) {
				writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error()})
			return
		}
		if opts.Security != nil {
			go opts.Security.RecordLogin(context.Background(), "owner", req.Email, ip, r.UserAgent(), true, "")
		}
		opts.Auth.SetSessionCookie(w, token)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "owner": ident})
	})

	mux.HandleFunc("POST /api/owner/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		if opts.Auth != nil {
			opts.Auth.Logout(r)
			opts.Auth.ClearSessionCookie(w)
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	mux.HandleFunc("GET /api/owner/auth/me", func(w http.ResponseWriter, r *http.Request) {
		if opts.Auth == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
			return
		}
		ident, ok := opts.Auth.Authenticate(r)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "owner": ident})
	})

	requireOwner := func(fn http.HandlerFunc) http.HandlerFunc {
		if opts.Auth == nil {
			return func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
			}
		}
		return opts.Auth.RequireOwner(fn)
	}

	// Protected: latest aggregated health snapshot of Website, API, WA, Telegram, DB, and Event Bus.
	mux.HandleFunc("GET /api/owner/settings", requireOwner(func(w http.ResponseWriter, _ *http.Request) {
		if opts.Settings == nil {
			writeJSON(w, http.StatusOK, SettingsInfo{})
			return
		}
		writeJSON(w, http.StatusOK, opts.Settings)
	}))

	mux.HandleFunc("GET /api/owner/health", requireOwner(func(w http.ResponseWriter, _ *http.Request) {
		if opts.Prober == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "monitor belum aktif"})
			return
		}
		writeJSON(w, http.StatusOK, opts.Prober.Latest())
	}))

	// Protected: real-time SSE stream pushing initial snapshot + live updates + keepalive pings.
	mux.HandleFunc("GET /api/owner/stream", requireOwner(func(w http.ResponseWriter, r *http.Request) {
		var initial []stream.Event
		if opts.Prober != nil {
			initial = append(initial, stream.Event{
				Type:      "health",
				Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
				Data:      opts.Prober.Latest(),
			})
		}
		hub.ServeSSE(w, r, initial, 15*time.Second)
	}))

	// Protected read-only data endpoints (Tahap 2).
	requireStore := func(fn func(http.ResponseWriter, *http.Request, queries.Store)) http.HandlerFunc {
		return requireOwner(func(w http.ResponseWriter, r *http.Request) {
			if opts.Queries == nil {
				writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "database monitoring belum dikonfigurasi"})
				return
			}
			fn(w, r, opts.Queries)
		})
	}

	mux.HandleFunc("GET /api/owner/overview", requireStore(func(w http.ResponseWriter, r *http.Request, store queries.Store) {
		ov, err := store.GetOverview(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, ov)
	}))

	mux.HandleFunc("GET /api/owner/users", requireStore(func(w http.ResponseWriter, r *http.Request, store queries.Store) {
		q := r.URL.Query()
		list, err := store.ListUsers(r.Context(), queries.UserFilter{
			Query:  q.Get("q"),
			Plan:   q.Get("plan"),
			Limit:  parseQueryInt(q.Get("limit"), 50),
			Offset: parseQueryInt(q.Get("offset"), 0),
		})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, list)
	}))

	mux.HandleFunc("GET /api/owner/users/{id}", requireStore(func(w http.ResponseWriter, r *http.Request, store queries.Store) {
		id := strings.TrimSpace(r.PathValue("id"))
		if id == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "id user wajib diisi"})
			return
		}
		detail, err := store.GetUserDetail(r.Context(), id)
		if err != nil {
			if errors.Is(err, queries.ErrNotFound) {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "user tidak ditemukan"})
				return
			}
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, detail)
	}))

	// Fase 7: GDPR / Privacy Export per user + Onboarding Funnel + Bot Reliability Score.
	mux.HandleFunc("GET /api/owner/users/{id}/export", requireStore(func(w http.ResponseWriter, r *http.Request, store queries.Store) {
		id := strings.TrimSpace(r.PathValue("id"))
		data, err := store.ExportUserGDPR(r.Context(), id)
		if err != nil {
			if errors.Is(err, queries.ErrNotFound) {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "user tidak ditemukan"})
				return
			}
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="pibot-user-`+id+`.json"`)
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(data)
	}))

	mux.HandleFunc("GET /api/owner/analytics/funnel", requireStore(func(w http.ResponseWriter, r *http.Request, store queries.Store) {
		steps, err := store.GetOnboardingFunnel(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"steps": steps})
	}))

	mux.HandleFunc("GET /api/owner/analytics/reliability", requireStore(func(w http.ResponseWriter, r *http.Request, store queries.Store) {
		items, err := store.GetBotReliability(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}))

	mux.HandleFunc("GET /api/owner/analytics/users", requireStore(func(w http.ResponseWriter, r *http.Request, store queries.Store) {
		days := parseQueryInt(r.URL.Query().Get("days"), 30)
		report, err := store.GetUserGrowth(r.Context(), days)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, report)
	}))

	mux.HandleFunc("GET /api/owner/bots", requireStore(func(w http.ResponseWriter, r *http.Request, store queries.Store) {
		q := r.URL.Query()
		list, err := store.ListBots(r.Context(), queries.BotFilter{
			Query:  q.Get("q"),
			Status: q.Get("status"),
			Pool:   q.Get("pool"),
			Limit:  parseQueryInt(q.Get("limit"), 50),
			Offset: parseQueryInt(q.Get("offset"), 0),
		})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, list)
	}))

	mux.HandleFunc("GET /api/owner/bots/{id}", requireStore(func(w http.ResponseWriter, r *http.Request, store queries.Store) {
		id := strings.TrimSpace(r.PathValue("id"))
		if id == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "id bot wajib diisi"})
			return
		}
		detail, err := store.GetBotDetail(r.Context(), id)
		if err != nil {
			if errors.Is(err, queries.ErrNotFound) {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "bot tidak ditemukan"})
				return
			}
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, detail)
	}))

	mux.HandleFunc("GET /api/owner/analytics", requireStore(func(w http.ResponseWriter, r *http.Request, store queries.Store) {
		days := parseQueryInt(r.URL.Query().Get("days"), 7)
		report, err := store.GetAnalytics(r.Context(), days)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, report)
	}))

	mux.HandleFunc("GET /api/owner/moderation", requireStore(func(w http.ResponseWriter, r *http.Request, store queries.Store) {
		q := r.URL.Query()
		report, err := store.GetModeration(r.Context(), parseQueryInt(q.Get("limit"), 50), parseQueryInt(q.Get("offset"), 0))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, report)
	}))

	mux.HandleFunc("GET /api/owner/groups", requireStore(func(w http.ResponseWriter, r *http.Request, store queries.Store) {
		q := r.URL.Query()
		list, err := store.ListGroups(r.Context(), queries.GroupFilter{
			Query:  q.Get("q"),
			BotID:  q.Get("bot_id"),
			Limit:  parseQueryInt(q.Get("limit"), 50),
			Offset: parseQueryInt(q.Get("offset"), 0),
		})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, list)
	}))

	mux.HandleFunc("GET /api/owner/groups/detail", requireStore(func(w http.ResponseWriter, r *http.Request, store queries.Store) {
		q := r.URL.Query()
		botID := strings.TrimSpace(q.Get("bot_id"))
		groupJID := strings.TrimSpace(q.Get("group_jid"))
		if botID == "" || groupJID == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bot_id dan group_jid wajib diisi"})
			return
		}
		detail, err := store.GetGroupDetail(r.Context(), botID, groupJID)
		if err != nil {
			if errors.Is(err, queries.ErrNotFound) {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "grup tidak ditemukan"})
				return
			}
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, detail)
	}))

	mux.HandleFunc("GET /api/owner/sessions", requireStore(func(w http.ResponseWriter, r *http.Request, store queries.Store) {
		items, err := store.ListActiveSessions(r.Context(), parseQueryInt(r.URL.Query().Get("limit"), 100))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
	}))

	mux.HandleFunc("GET /api/owner/logs", requireStore(func(w http.ResponseWriter, r *http.Request, store queries.Store) {
		q := r.URL.Query()
		list, err := store.ListAuditLogs(r.Context(), queries.LogFilter{
			TenantID: q.Get("tenant_id"),
			BotID:    q.Get("bot_id"),
			Action:   q.Get("action"),
			Limit:    parseQueryInt(q.Get("limit"), 50),
			Offset:   parseQueryInt(q.Get("offset"), 0),
		})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, list)
	}))

	// Protected control mutations (Tahap 4) — all write audit_logs entries.
	requireActions := func(fn func(http.ResponseWriter, *http.Request, auth.Identity, actions.Store)) http.HandlerFunc {
		return requireOwner(func(w http.ResponseWriter, r *http.Request) {
			if opts.Actions == nil {
				writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "kontrol owner belum dikonfigurasi"})
				return
			}
			actor, ok := auth.OwnerFromContext(r)
			if !ok {
				actor, ok = opts.Auth.Authenticate(r)
			}
			if !ok {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
				return
			}
			fn(w, r, actor, opts.Actions)
		})
	}

	mux.HandleFunc("POST /api/owner/moderation/bans", requireActions(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store actions.Store) {
		var req struct {
			Subject      string `json:"subject"`
			Reason       string `json:"reason"`
			ExpiresHours *int   `json:"expires_hours"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		var expiresAt *time.Time
		if req.ExpiresHours != nil && *req.ExpiresHours > 0 {
			t := time.Now().UTC().Add(time.Duration(*req.ExpiresHours) * time.Hour)
			expiresAt = &t
		}
		if err := store.UpsertBan(r.Context(), actor, req.Subject, req.Reason, expiresAt); err != nil {
			writeActionError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subject": strings.TrimSpace(req.Subject), "expires_at": expiresAt})
	}))

	mux.HandleFunc("DELETE /api/owner/moderation/bans", requireActions(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store actions.Store) {
		subject := strings.TrimSpace(r.URL.Query().Get("subject"))
		if subject == "" && r.Body != nil {
			var req struct {
				Subject string `json:"subject"`
			}
			_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)
			subject = strings.TrimSpace(req.Subject)
		}
		if err := store.RemoveBan(r.Context(), actor, subject); err != nil {
			writeActionError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subject": subject})
	}))

	mux.HandleFunc("POST /api/owner/users/{id}/plan", requireActions(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store actions.Store) {
		tenantID := strings.TrimSpace(r.PathValue("id"))
		var req struct {
			Plan      string  `json:"plan"`
			ExpiresAt *string `json:"expires_at"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		var exp *time.Time
		if req.ExpiresAt != nil && strings.TrimSpace(*req.ExpiresAt) != "" {
			parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(*req.ExpiresAt))
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "format expires_at harus RFC3339"})
				return
			}
			exp = &parsed
		}
		if err := store.UpdateUserPlan(r.Context(), actor, tenantID, req.Plan, exp); err != nil {
			writeActionError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "tenant_id": tenantID, "plan": strings.ToLower(strings.TrimSpace(req.Plan)), "expires_at": exp})
	}))

	mux.HandleFunc("POST /api/owner/bots/{id}/power", requireActions(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store actions.Store) {
		botID := strings.TrimSpace(r.PathValue("id"))
		var req struct {
			PowerLevel string `json:"power_level"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		tenantID, err := store.SetBotPowerLevel(r.Context(), actor, botID, req.PowerLevel)
		if err != nil {
			writeActionError(w, err)
			return
		}
		if opts.OnBotCommand != nil {
			_ = opts.OnBotCommand(r.Context(), actor, botID, "reload_policy")
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bot_id": botID, "tenant_id": tenantID, "power_level": strings.ToLower(strings.TrimSpace(req.PowerLevel))})
	}))

	mux.HandleFunc("POST /api/owner/users/{id}/sessions/revoke", requireActions(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store actions.Store) {
		tenantID := strings.TrimSpace(r.PathValue("id"))
		removed, err := store.RevokeUserSessions(r.Context(), actor, tenantID)
		if err != nil {
			writeActionError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "tenant_id": tenantID, "removed": removed})
	}))

	mux.HandleFunc("POST /api/owner/bots/{id}/lease/release", requireActions(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store actions.Store) {
		botID := strings.TrimSpace(r.PathValue("id"))
		if err := store.ReleaseBotLease(r.Context(), actor, botID); err != nil {
			writeActionError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bot_id": botID})
	}))

	mux.HandleFunc("POST /api/owner/moderation/quota/reset", requireActions(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store actions.Store) {
		var req struct {
			DayKey  string `json:"day_key"`
			Subject string `json:"subject"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := store.ResetQuota(r.Context(), actor, req.DayKey, req.Subject); err != nil {
			writeActionError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subject": strings.TrimSpace(req.Subject)})
	}))

	mux.HandleFunc("POST /api/owner/groups/warnings/reset", requireActions(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store actions.Store) {
		var req struct {
			BotID    string `json:"bot_id"`
			GroupJID string `json:"group_jid"`
			UserJID  string `json:"user_jid"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		removed, err := store.ResetGroupWarnings(r.Context(), actor, req.BotID, req.GroupJID, req.UserJID)
		if err != nil {
			writeActionError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": removed})
	}))

	// Super-Owner unrestricted controls (full CRUD + SQL Console + global sessions).
	mux.HandleFunc("POST /api/owner/users/{id}/update", requireActions(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store actions.Store) {
		tenantID := strings.TrimSpace(r.PathValue("id"))
		var req struct {
			Name            string `json:"name"`
			Email           string `json:"email"`
			Role            string `json:"role"`
			PersonalWAPhone string `json:"personal_wa_phone"`
			ActiveBotID     string `json:"active_bot_id"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := store.UpdateUserProfile(r.Context(), actor, tenantID, actions.UserProfileInput{
			Name:            req.Name,
			Email:           req.Email,
			Role:            req.Role,
			PersonalWAPhone: req.PersonalWAPhone,
			ActiveBotID:     req.ActiveBotID,
		}); err != nil {
			writeActionError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "tenant_id": tenantID})
	}))

	mux.HandleFunc("POST /api/owner/users/{id}/password", requireActions(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store actions.Store) {
		tenantID := strings.TrimSpace(r.PathValue("id"))
		var req struct {
			Password string `json:"password"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := store.SetUserPassword(r.Context(), actor, tenantID, req.Password); err != nil {
			writeActionError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "tenant_id": tenantID})
	}))

	mux.HandleFunc("DELETE /api/owner/users/{id}", requireActions(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store actions.Store) {
		tenantID := strings.TrimSpace(r.PathValue("id"))
		if err := store.DeleteUser(r.Context(), actor, tenantID); err != nil {
			writeActionError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "tenant_id": tenantID})
	}))

	mux.HandleFunc("POST /api/owner/sessions/revoke-all", requireActions(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store actions.Store) {
		removed, err := store.RevokeAllSessions(r.Context(), actor)
		if err != nil {
			writeActionError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": removed})
	}))

	mux.HandleFunc("POST /api/owner/bots/{id}/update", requireActions(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store actions.Store) {
		botID := strings.TrimSpace(r.PathValue("id"))
		var req struct {
			Label                string   `json:"label"`
			Pool                 string   `json:"pool"`
			PowerLevel           string   `json:"power_level"`
			PublicFeatures       bool     `json:"public_features"`
			GroupEnabled         bool     `json:"group_enabled"`
			CommandPrefix        string   `json:"command_prefix"`
			Scope                string   `json:"scope"`
			StickerPackName      string   `json:"sticker_pack_name"`
			StickerPackPublisher string   `json:"sticker_pack_publisher"`
			DisabledFeatures     []string `json:"disabled_features"`
			OwnerWAJIDs          []string `json:"owner_wa_jids"`
			AllowedWAJIDs        []string `json:"allowed_wa_jids"`
			OwnerTelegramIDs     []int64  `json:"owner_telegram_ids"`
			AllowedTelegramIDs   []int64  `json:"allowed_telegram_ids"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := store.UpdateBotConfig(r.Context(), actor, botID, actions.BotConfigInput{
			Label:                req.Label,
			Pool:                 req.Pool,
			PowerLevel:           req.PowerLevel,
			PublicFeatures:       req.PublicFeatures,
			GroupEnabled:         req.GroupEnabled,
			CommandPrefix:        req.CommandPrefix,
			Scope:                req.Scope,
			StickerPackName:      req.StickerPackName,
			StickerPackPublisher: req.StickerPackPublisher,
			DisabledFeatures:     req.DisabledFeatures,
			OwnerWAJIDs:          req.OwnerWAJIDs,
			AllowedWAJIDs:        req.AllowedWAJIDs,
			OwnerTelegramIDs:     req.OwnerTelegramIDs,
			AllowedTelegramIDs:   req.AllowedTelegramIDs,
		}); err != nil {
			writeActionError(w, err)
			return
		}
		if opts.OnBotCommand != nil {
			_ = opts.OnBotCommand(r.Context(), actor, botID, "reload_policy")
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bot_id": botID})
	}))

	mux.HandleFunc("DELETE /api/owner/bots/{id}", requireActions(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store actions.Store) {
		botID := strings.TrimSpace(r.PathValue("id"))
		if err := store.DeleteBot(r.Context(), actor, botID); err != nil {
			writeActionError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bot_id": botID})
	}))

	mux.HandleFunc("POST /api/owner/groups/config", requireActions(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store actions.Store) {
		var req struct {
			BotID           string `json:"bot_id"`
			GroupJID        string `json:"group_jid"`
			Active          bool   `json:"active"`
			Mode            string `json:"mode"`
			Welcome         bool   `json:"welcome"`
			Goodbye         bool   `json:"goodbye"`
			AntiLink        bool   `json:"anti_link"`
			AntiSpam        bool   `json:"anti_spam"`
			AntiToxic       bool   `json:"anti_toxic"`
			AntiVirtex      bool   `json:"anti_virtex"`
			AntiStickerSpam bool   `json:"anti_sticker_spam"`
			AutoKick        bool   `json:"auto_kick"`
			MaxWarnings     int    `json:"max_warnings"`
			RulesText       string `json:"rules_text"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := store.UpdateGroupConfig(r.Context(), actor, actions.GroupConfigInput{
			BotID:           req.BotID,
			GroupJID:        req.GroupJID,
			Active:          req.Active,
			Mode:            req.Mode,
			Welcome:         req.Welcome,
			Goodbye:         req.Goodbye,
			AntiLink:        req.AntiLink,
			AntiSpam:        req.AntiSpam,
			AntiToxic:       req.AntiToxic,
			AntiVirtex:      req.AntiVirtex,
			AntiStickerSpam: req.AntiStickerSpam,
			AutoKick:        req.AutoKick,
			MaxWarnings:     req.MaxWarnings,
			RulesText:       req.RulesText,
		}); err != nil {
			writeActionError(w, err)
			return
		}
		if opts.OnBotCommand != nil {
			_ = opts.OnBotCommand(r.Context(), actor, req.BotID, "reload_groups")
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("POST /api/owner/groups/auto-replies", requireActions(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store actions.Store) {
		var req struct {
			BotID     string `json:"bot_id"`
			GroupJID  string `json:"group_jid"`
			Keyword   string `json:"keyword"`
			ReplyText string `json:"reply_text"`
			MatchType string `json:"match_type"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := store.UpsertGroupAutoReply(r.Context(), actor, actions.AutoReplyInput{
			BotID:     req.BotID,
			GroupJID:  req.GroupJID,
			Keyword:   req.Keyword,
			ReplyText: req.ReplyText,
			MatchType: req.MatchType,
		}); err != nil {
			writeActionError(w, err)
			return
		}
		if opts.OnBotCommand != nil {
			_ = opts.OnBotCommand(r.Context(), actor, req.BotID, "reload_groups")
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("DELETE /api/owner/groups/auto-replies/{id}", requireActions(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store actions.Store) {
		id := parseQueryInt(r.PathValue("id"), 0)
		if err := store.DeleteGroupAutoReply(r.Context(), actor, int64(id)); err != nil {
			writeActionError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
	}))

	mux.HandleFunc("POST /api/owner/console/sql", requireActions(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store actions.Store) {
		var req struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		res, err := store.ExecuteSQL(r.Context(), actor, req.Query)
		if err != nil {
			writeActionError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	}))

	// Platform Systems (global maintenance, feature flags, templates, alerts, billing, promo, broadcast, tickets, backup).
	requirePlatform := func(fn func(http.ResponseWriter, *http.Request, auth.Identity, platform.Store)) http.HandlerFunc {
		return requireOwner(func(w http.ResponseWriter, r *http.Request) {
			if opts.Platform == nil {
				writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "platform store belum dikonfigurasi"})
				return
			}
			actor, ok := auth.OwnerFromContext(r)
			if !ok {
				actor, ok = opts.Auth.Authenticate(r)
			}
			if !ok {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
				return
			}
			fn(w, r, actor, opts.Platform)
		})
	}

	mux.HandleFunc("GET /api/owner/platform/settings", requirePlatform(func(w http.ResponseWriter, r *http.Request, _ auth.Identity, store platform.Store) {
		all, err := store.GetAllSettings(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, all)
	}))

	mux.HandleFunc("POST /api/owner/platform/settings/{key}", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		key := strings.TrimSpace(r.PathValue("key"))
		var raw json.RawMessage
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&raw); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := store.SetSetting(r.Context(), actor, key, raw); err != nil {
			writePlatformError(w, err)
			return
		}
		if opts.OnSettingSaved != nil {
			go opts.OnSettingSaved(context.Background(), key)
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "key": key})
	}))

	mux.HandleFunc("GET /api/owner/billing/plans", requirePlatform(func(w http.ResponseWriter, r *http.Request, _ auth.Identity, store platform.Store) {
		items, err := store.ListPlans(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}))

	mux.HandleFunc("POST /api/owner/billing/plans", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		var p platform.Plan
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&p); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := store.UpsertPlan(r.Context(), actor, p); err != nil {
			writePlatformError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("DELETE /api/owner/billing/plans/{id}", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		if err := store.DeletePlan(r.Context(), actor, r.PathValue("id")); err != nil {
			writePlatformError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("GET /api/owner/billing/promos", requirePlatform(func(w http.ResponseWriter, r *http.Request, _ auth.Identity, store platform.Store) {
		items, err := store.ListPromoCodes(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}))

	mux.HandleFunc("POST /api/owner/billing/promos", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		var pc platform.PromoCode
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&pc); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := store.UpsertPromoCode(r.Context(), actor, pc); err != nil {
			writePlatformError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("DELETE /api/owner/billing/promos/{code}", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		if err := store.DeletePromoCode(r.Context(), actor, r.PathValue("code")); err != nil {
			writePlatformError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("GET /api/owner/billing/invoices", requirePlatform(func(w http.ResponseWriter, r *http.Request, _ auth.Identity, store platform.Store) {
		res, err := store.ListInvoices(r.Context(), r.URL.Query().Get("status"), parseQueryInt(r.URL.Query().Get("limit"), 50))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, res)
	}))

	mux.HandleFunc("POST /api/owner/billing/invoices", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		var inv platform.Invoice
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&inv); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		created, err := store.CreateInvoice(r.Context(), actor, inv)
		if err != nil {
			writePlatformError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, created)
	}))

	mux.HandleFunc("POST /api/owner/billing/invoices/{id}/status", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		var req struct {
			Status string `json:"status"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := store.UpdateInvoiceStatus(r.Context(), actor, r.PathValue("id"), req.Status); err != nil {
			writePlatformError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	// Fase 5: Wallets, Referrals, Add-ons, Refunds.
	mux.HandleFunc("GET /api/owner/billing/wallets", requirePlatform(func(w http.ResponseWriter, r *http.Request, _ auth.Identity, store platform.Store) {
		items, err := store.ListWallets(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}))

	mux.HandleFunc("POST /api/owner/billing/wallets/adjust", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		var req struct {
			TenantID string `json:"tenant_id"`
			DeltaIDR int64  `json:"delta_idr"`
			Reason   string `json:"reason"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		res, err := store.AdjustWallet(r.Context(), actor, req.TenantID, req.DeltaIDR, req.Reason)
		if err != nil {
			writePlatformError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	}))

	mux.HandleFunc("GET /api/owner/billing/referrals", requirePlatform(func(w http.ResponseWriter, r *http.Request, _ auth.Identity, store platform.Store) {
		items, err := store.ListReferrals(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}))

	mux.HandleFunc("POST /api/owner/billing/referrals", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		var rf platform.ReferralCode
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&rf); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := store.UpsertReferral(r.Context(), actor, rf); err != nil {
			writePlatformError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("GET /api/owner/billing/addons", requirePlatform(func(w http.ResponseWriter, r *http.Request, _ auth.Identity, store platform.Store) {
		items, err := store.ListAddons(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}))

	mux.HandleFunc("POST /api/owner/billing/addons", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		var req struct {
			TenantID  string `json:"tenant_id"`
			AddonType string `json:"addon_type"`
			Qty       int    `json:"qty"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := store.GrantAddon(r.Context(), actor, req.TenantID, req.AddonType, req.Qty); err != nil {
			writePlatformError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("GET /api/owner/billing/refunds", requirePlatform(func(w http.ResponseWriter, r *http.Request, _ auth.Identity, store platform.Store) {
		items, err := store.ListRefunds(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}))

	mux.HandleFunc("POST /api/owner/billing/refunds", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		var req struct {
			InvoiceID string `json:"invoice_id"`
			AmountIDR int64  `json:"amount_idr"`
			Reason    string `json:"reason"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := store.CreateRefund(r.Context(), actor, req.InvoiceID, req.AmountIDR, req.Reason); err != nil {
			writePlatformError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	// Fase 6: CRM Notes, CMS (FAQ/Changelog), Global Auto-Replies.
	mux.HandleFunc("GET /api/owner/crm/notes", requirePlatform(func(w http.ResponseWriter, r *http.Request, _ auth.Identity, store platform.Store) {
		items, err := store.ListTenantNotes(r.Context(), r.URL.Query().Get("tenant_id"))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}))

	mux.HandleFunc("POST /api/owner/crm/notes", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		var req struct {
			TenantID string `json:"tenant_id"`
			Tags     string `json:"tags"`
			Note     string `json:"note"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := store.AddTenantNote(r.Context(), actor, req.TenantID, req.Tags, req.Note); err != nil {
			writePlatformError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("GET /api/owner/content/articles", requirePlatform(func(w http.ResponseWriter, r *http.Request, _ auth.Identity, store platform.Store) {
		items, err := store.ListCMSArticles(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}))

	mux.HandleFunc("POST /api/owner/content/articles", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		var a platform.CMSArticle
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768)).Decode(&a); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := store.CreateCMSArticle(r.Context(), actor, a); err != nil {
			writePlatformError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("DELETE /api/owner/content/articles/{id}", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		id := parseQueryInt(r.PathValue("id"), 0)
		if err := store.DeleteCMSArticle(r.Context(), actor, int64(id)); err != nil {
			writePlatformError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("GET /api/owner/content/global-replies", requirePlatform(func(w http.ResponseWriter, r *http.Request, _ auth.Identity, store platform.Store) {
		items, err := store.ListGlobalAutoReplies(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}))

	mux.HandleFunc("POST /api/owner/content/global-replies", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		var gr platform.GlobalAutoReply
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&gr); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := store.UpsertGlobalAutoReply(r.Context(), actor, gr); err != nil {
			writePlatformError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("DELETE /api/owner/content/global-replies/{id}", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		id := parseQueryInt(r.PathValue("id"), 0)
		if err := store.DeleteGlobalAutoReply(r.Context(), actor, int64(id)); err != nil {
			writePlatformError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("GET /api/owner/ops/broadcasts", requirePlatform(func(w http.ResponseWriter, r *http.Request, _ auth.Identity, store platform.Store) {
		items, err := store.ListBroadcasts(r.Context(), parseQueryInt(r.URL.Query().Get("limit"), 30))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}))

	mux.HandleFunc("POST /api/owner/ops/broadcasts", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		var b platform.Broadcast
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&b); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		created, err := store.CreateBroadcast(r.Context(), actor, b)
		if err != nil {
			writePlatformError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, created)
	}))

	mux.HandleFunc("GET /api/owner/ops/tickets", requirePlatform(func(w http.ResponseWriter, r *http.Request, _ auth.Identity, store platform.Store) {
		items, err := store.ListTickets(r.Context(), r.URL.Query().Get("status"), parseQueryInt(r.URL.Query().Get("limit"), 50))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}))

	mux.HandleFunc("POST /api/owner/ops/tickets", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		var req struct {
			TenantID string `json:"tenant_id"`
			Subject  string `json:"subject"`
			Category string `json:"category"`
			Priority string `json:"priority"`
			Message  string `json:"message"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		t, err := store.CreateTicket(r.Context(), actor, req.TenantID, req.Subject, req.Category, req.Priority, req.Message)
		if err != nil {
			writePlatformError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, t)
	}))

	mux.HandleFunc("GET /api/owner/ops/tickets/{id}", requirePlatform(func(w http.ResponseWriter, r *http.Request, _ auth.Identity, store platform.Store) {
		id := parseQueryInt(r.PathValue("id"), 0)
		d, err := store.GetTicketDetail(r.Context(), int64(id))
		if err != nil {
			writePlatformError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, d)
	}))

	mux.HandleFunc("POST /api/owner/ops/tickets/{id}/reply", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		id := parseQueryInt(r.PathValue("id"), 0)
		var req struct {
			Message string `json:"message"`
			Status  string `json:"status"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := store.ReplyTicket(r.Context(), actor, int64(id), req.Message, req.Status); err != nil {
			writePlatformError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("POST /api/owner/ops/tickets/{id}/status", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		id := parseQueryInt(r.PathValue("id"), 0)
		var req struct {
			Status string `json:"status"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := store.SetTicketStatus(r.Context(), actor, int64(id), req.Status); err != nil {
			writePlatformError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("GET /api/owner/backup/export", requirePlatform(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store platform.Store) {
		var tables []string
		if raw := strings.TrimSpace(r.URL.Query().Get("tables")); raw != "" {
			for _, t := range strings.Split(raw, ",") {
				if v := strings.TrimSpace(t); v != "" {
					tables = append(tables, v)
				}
			}
		}
		data, err := store.ExportBackup(r.Context(), actor, tables)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="pibot-backup.json"`)
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(data)
	}))

	// Cleanup stale WhatsApp media temp dirs (reuses shared/core/runtime helper).
	mux.HandleFunc("POST /api/owner/ops/cleanup-temp", requireOwner(func(w http.ResponseWriter, _ *http.Request) {
		removed, err := coreruntime.CleanupStaleMediaDirs()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error(), "removed": removed})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": removed})
	}))

	// Fase 4: Remote Bot Command Dispatch (restart / logout / pause / start via Event Bus).
	mux.HandleFunc("POST /api/owner/bots/{id}/command", requireOwner(func(w http.ResponseWriter, r *http.Request) {
		if opts.OnBotCommand == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "event bus belum dikonfigurasi"})
			return
		}
		actor, ok := auth.OwnerFromContext(r)
		if !ok {
			actor, _ = opts.Auth.Authenticate(r)
		}
		botID := strings.TrimSpace(r.PathValue("id"))
		var req struct {
			Command string `json:"command"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		cmd := strings.ToLower(strings.TrimSpace(req.Command))
		switch cmd {
		case "restart", "logout", "pause", "start":
		default:
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "command harus restart, logout, pause, atau start"})
			return
		}
		if err := opts.OnBotCommand(r.Context(), actor, botID, cmd); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bot_id": botID, "command": cmd})
	}))

	// Fase 4: Built-in Task Scheduler (jobs CRUD + Run Now).
	mux.HandleFunc("GET /api/owner/ops/jobs", requireOwner(func(w http.ResponseWriter, r *http.Request) {
		if opts.Scheduler == nil {
			writeJSON(w, http.StatusOK, map[string]any{"items": []scheduler.Job{}})
			return
		}
		items, err := opts.Scheduler.ListJobs(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}))

	mux.HandleFunc("POST /api/owner/ops/jobs/{id}/toggle", requireOwner(func(w http.ResponseWriter, r *http.Request) {
		if opts.Scheduler == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "scheduler belum aktif"})
			return
		}
		actor, ok := auth.OwnerFromContext(r)
		if !ok {
			actor, _ = opts.Auth.Authenticate(r)
		}
		var req struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := opts.Scheduler.SetEnabled(r.Context(), actor, r.PathValue("id"), req.Enabled); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("POST /api/owner/ops/jobs/{id}/run", requireOwner(func(w http.ResponseWriter, r *http.Request) {
		if opts.Scheduler == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "scheduler belum aktif"})
			return
		}
		actor, ok := auth.OwnerFromContext(r)
		if !ok {
			actor, _ = opts.Auth.Authenticate(r)
		}
		msg, err := opts.Scheduler.RunNow(r.Context(), actor, r.PathValue("id"))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
	}))

	// Live Runtime Log Viewer (reads Website/.runtime/*.log and Owner/.runtime/*.log).
	mux.HandleFunc("GET /api/owner/ops/logs", requireOwner(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"files": logviewer.ListFiles(opts.LogDirs...)})
	}))

	// Fase 2: Host OS metrics, PostgreSQL health, migrations, and centralized error tracker.
	mux.HandleFunc("GET /api/owner/infra/host", requireOwner(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, monitor.CollectHostStats("."))
	}))

	mux.HandleFunc("GET /api/owner/infra/migrations", requireOwner(func(w http.ResponseWriter, _ *http.Request) {
		files := queries.ListMigrationFiles("migrations", filepath.Join("..", "migrations"), filepath.Join("..", "..", "migrations"))
		writeJSON(w, http.StatusOK, map[string]any{"files": files})
	}))

	mux.HandleFunc("GET /api/owner/infra/db", requireStore(func(w http.ResponseWriter, r *http.Request, store queries.Store) {
		rep, err := store.GetDBHealth(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, rep)
	}))

	mux.HandleFunc("GET /api/owner/infra/errors", requireStore(func(w http.ResponseWriter, r *http.Request, store queries.Store) {
		items, err := store.ListErrorEvents(r.Context(), r.URL.Query().Get("status"), parseQueryInt(r.URL.Query().Get("limit"), 50))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}))

	mux.HandleFunc("POST /api/owner/infra/errors/{id}/status", requireStore(func(w http.ResponseWriter, r *http.Request, store queries.Store) {
		id := parseQueryInt(r.PathValue("id"), 0)
		var req struct {
			Status string `json:"status"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := store.SetErrorEventStatus(r.Context(), int64(id), req.Status); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("GET /api/owner/ops/logs/tail", requireOwner(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		res, err := logviewer.ReadTail(q.Get("file"), q.Get("q"), parseQueryInt(q.Get("lines"), 150), opts.LogDirs...)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "file log tidak ditemukan"})
			return
		}
		writeJSON(w, http.StatusOK, res)
	}))

	// Fase 3: Security (WAF IP rules, global domain rules, login history).
	requireSec := func(fn func(http.ResponseWriter, *http.Request, auth.Identity, security.Store)) http.HandlerFunc {
		return requireOwner(func(w http.ResponseWriter, r *http.Request) {
			if opts.Security == nil {
				writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "modul keamanan belum dikonfigurasi"})
				return
			}
			actor, ok := auth.OwnerFromContext(r)
			if !ok {
				actor, ok = opts.Auth.Authenticate(r)
			}
			if !ok {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
				return
			}
			fn(w, r, actor, opts.Security)
		})
	}

	mux.HandleFunc("GET /api/owner/security/ip-rules", requireSec(func(w http.ResponseWriter, r *http.Request, _ auth.Identity, store security.Store) {
		items, err := store.ListIPRules(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}))

	mux.HandleFunc("POST /api/owner/security/ip-rules", requireSec(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store security.Store) {
		var req struct {
			CIDR         string `json:"cidr"`
			Action       string `json:"action"`
			Reason       string `json:"reason"`
			ExpiresHours *int   `json:"expires_hours"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		var exp *time.Time
		if req.ExpiresHours != nil && *req.ExpiresHours > 0 {
			t := time.Now().UTC().Add(time.Duration(*req.ExpiresHours) * time.Hour)
			exp = &t
		}
		if err := store.AddIPRule(r.Context(), actor, req.CIDR, req.Action, req.Reason, exp); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("DELETE /api/owner/security/ip-rules/{id}", requireSec(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store security.Store) {
		id := parseQueryInt(r.PathValue("id"), 0)
		if err := store.DeleteIPRule(r.Context(), actor, int64(id)); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("GET /api/owner/security/domain-rules", requireSec(func(w http.ResponseWriter, r *http.Request, _ auth.Identity, store security.Store) {
		items, err := store.ListDomainRules(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}))

	mux.HandleFunc("POST /api/owner/security/domain-rules", requireSec(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store security.Store) {
		var req struct {
			Pattern string `json:"pattern"`
			Action  string `json:"action"`
			Reason  string `json:"reason"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "payload JSON tidak valid"})
			return
		}
		if err := store.UpsertDomainRule(r.Context(), actor, req.Pattern, req.Action, req.Reason); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("DELETE /api/owner/security/domain-rules", requireSec(func(w http.ResponseWriter, r *http.Request, actor auth.Identity, store security.Store) {
		pattern := strings.TrimSpace(r.URL.Query().Get("pattern"))
		if err := store.DeleteDomainRule(r.Context(), actor, pattern); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))

	mux.HandleFunc("GET /api/owner/security/login-history", requireSec(func(w http.ResponseWriter, r *http.Request, _ auth.Identity, store security.Store) {
		items, err := store.ListLoginHistory(r.Context(), parseQueryInt(r.URL.Query().Get("limit"), 100))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}))

	return withSecurityAndCORS(withIPBlocklist(opts.Security, mux), opts.CORSOrigin)
}

func withIPBlocklist(store security.Store, next http.Handler) http.Handler {
	if store == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if store.IsIPBlocked(auth.ClientIP(r)) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "IP diblokir oleh WAF"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func withSecurityAndCORS(next http.Handler, allowedOrigin string) http.Handler {
	allowedOrigin = strings.TrimSpace(allowedOrigin)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")

		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin != "" {
			if allowedOrigin != "" && origin == allowedOrigin {
				w.Header().Set("Access-Control-Allow-Origin", allowedOrigin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
				w.Header().Set("Vary", "Origin")
			} else if isMutatingMethod(r.Method) && !isSameHostOrigin(origin, r.Host) {
				writeJSON(w, http.StatusForbidden, map[string]any{"error": "origin tidak diizinkan"})
				return
			}
		}

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func isSameHostOrigin(origin, host string) bool {
	if host == "" {
		return false
	}
	trimmed := strings.TrimPrefix(strings.TrimPrefix(origin, "https://"), "http://")
	trimmed, _, _ = strings.Cut(trimmed, "/")
	return strings.EqualFold(trimmed, host)
}

func writePlatformError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, platform.ErrInvalidInput):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
	case errors.Is(err, platform.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
	default:
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
}

func writeActionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, actions.ErrInvalidInput):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
	case errors.Is(err, actions.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
	default:
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
}

func parseQueryInt(raw string, fallback int) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
