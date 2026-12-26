package httpapi

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"html"
	"io"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	coreanalytics "pibot/shared/core/analytics"
	corebilling "pibot/shared/core/billing"
	"pibot/shared/core/bus"
	"pibot/shared/core/business"
	"pibot/shared/core/communication"
	"pibot/shared/core/control"
	coreguard "pibot/shared/core/guard"
	"pibot/shared/core/messaging"
	coreruntime "pibot/shared/core/runtime"
	coresettings "pibot/shared/core/settings"
	"pibot/shared/core/tenant"
	"pibot/website/api/internal/billing"
)

// RouterOptions configures optional dependencies for the HTTP router.
type RouterOptions struct {
	Pool                *pgxpool.Pool
	Analytics           *coreanalytics.Tracker
	Repo                tenant.Repository
	Control             *control.Service
	Bus                 bus.EventBus
	GlobalSettings      *coresettings.Manager
	CORSOrigin          string
	AllowDevAuth        bool
	TelegramBotUsername string
	WAInternalURL       string
	WAInternalToken     string
	TelegramHealthURL   string
	EventBusHealthCheck func(context.Context) error
	BillingSecret       string
	WebStaticDir        string
	ReadinessCheck      func(context.Context) error
	StartedAt           time.Time
}

// NewRouter builds the HTTP handler with health and readiness endpoints.
func NewRouter() http.Handler {
	return NewRouterWithOptions(RouterOptions{})
}

// NewRouterWithOptions builds the HTTP handler with multi-tenant bot endpoints when configured.
func NewRouterWithOptions(opts RouterOptions) http.Handler {
	startedAt := opts.StartedAt
	if startedAt.IsZero() {
		startedAt = time.Now().UTC()
	}

	mux := http.NewServeMux()
	var h *apiHandler
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		snap := coreruntime.CollectSnapshot("website-api", startedAt, nil)
		writeJSONStatus(w, http.StatusOK, snap)
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if opts.ReadinessCheck != nil {
			checkCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()
			if err := opts.ReadinessCheck(checkCtx); err != nil {
				writeJSONStatus(w, http.StatusServiceUnavailable, map[string]any{
					"status": "degraded",
					"error":  err.Error(),
				})
				return
			}
		}
		snap := coreruntime.CollectSnapshot("website-api", startedAt, nil)
		writeJSONStatus(w, http.StatusOK, snap)
	})
	mux.HandleFunc("GET /api/system/health", func(w http.ResponseWriter, r *http.Request) {
		shallow := r.URL.Query().Get("shallow") == "1"
		var services serviceHealthSnapshot
		if shallow {
			services, _ = h.cachedServiceHealth()
		} else {
			services = h.getServiceHealth(r.Context())
		}
		extra := map[string]any{
			"db_configured":      opts.Repo != nil,
			"bus_configured":     opts.Bus != nil,
			"services":           services,
			"settings_loaded_at": opts.GlobalSettings.Snapshot().LoadedAt,
		}
		if opts.ReadinessCheck != nil && !shallow {
			checkCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()
			if err := opts.ReadinessCheck(checkCtx); err != nil {
				extra["db_ready"] = false
				snap := coreruntime.CollectSnapshot("website-api", startedAt, extra)
				snap.Status = "degraded"
				writeJSONStatus(w, http.StatusServiceUnavailable, snap)
				return
			}
			extra["db_ready"] = true
		} else if shallow {
			extra["shallow"] = true
		}
		snap := coreruntime.CollectSnapshot("website-api", startedAt, extra)
		if !shallow && ((h.waInternalURL != "" && !services.WhatsApp) ||
			(h.telegramHealthURL != "" && !services.Telegram) ||
			(opts.Bus != nil && !services.EventBusConnected)) {
			snap.Status = "degraded"
		}
		writeJSONStatus(w, http.StatusOK, snap)
	})

	tracker := coreanalytics.NewTracker()
	bans := coreguard.NewBanRegistry()
	quota := coreguard.NewQuotaLedger(50, 0)
	if opts.Pool != nil {
		tracker = coreanalytics.NewPostgresTracker(opts.Pool)
		bans = coreguard.NewPostgresBanRegistry(opts.Pool)
		quota = coreguard.NewPostgresQuotaLedger(opts.Pool, 50, 0)
	}
	if opts.GlobalSettings != nil {
		quota.SetPlanQuotaProvider(opts.GlobalSettings.PlanQuota)
	}
	if opts.Analytics != nil {
		tracker = opts.Analytics
	}
	h = &apiHandler{
		settings:            opts.GlobalSettings,
		repo:                opts.Repo,
		ctrl:                opts.Control,
		bus:                 opts.Bus,
		allowDevAuth:        opts.AllowDevAuth,
		tgBotUsername:       opts.TelegramBotUsername,
		waInternalURL:       strings.TrimRight(strings.TrimSpace(opts.WAInternalURL), "/"),
		waInternalToken:     opts.WAInternalToken,
		waHTTPClient:        &http.Client{Timeout: 28 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		telegramHealthURL:   strings.TrimRight(strings.TrimSpace(opts.TelegramHealthURL), "/"),
		healthHTTPClient:    &http.Client{Timeout: serviceHealthProbeTimeout},
		eventBusHealthCheck: opts.EventBusHealthCheck,
		bans:                bans,
		quota:               quota,
		analytics:           tracker,
		billing:             billing.NewWebhookProcessor(opts.BillingSecret, nil),
		checkout:            corebilling.NewCheckoutStore(opts.Pool),
		messages:            messaging.NewStore(opts.Pool, opts.Bus),
	}
	mux.HandleFunc("GET /api/system/public", publicPlatformHandler(opts.GlobalSettings, opts.Pool))
	h.registerCommunication(mux, communication.New(opts.Pool))
	h.registerBillingOrders(mux)
	h.registerBusiness(mux, business.NewStore(opts.Pool))
	mux.HandleFunc("GET /api/system/bans", h.handleListBans)
	mux.HandleFunc("POST /api/system/bans", h.handleBanSubject)
	mux.HandleFunc("DELETE /api/system/bans", h.handleUnbanSubject)
	mux.HandleFunc("GET /api/system/quota", h.handleGetQuota)
	mux.HandleFunc("GET /api/system/analytics", h.handleGetAnalytics)
	if opts.Pool != nil {
		mux.HandleFunc("POST /api/billing/webhook", func(w http.ResponseWriter, r *http.Request) {
			if strings.TrimSpace(opts.BillingSecret) == "" {
				writeError(w, http.StatusServiceUnavailable, "billing_not_configured", "Integrasi payment gateway belum aktif.")
				return
			}
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
			if err != nil {
				writeError(w, http.StatusBadRequest, "invalid_payload", "Payload tidak valid.")
				return
			}
			if !h.billing.VerifySignature(body, r.Header.Get("X-Pibot-Signature")) {
				writeError(w, http.StatusUnauthorized, "invalid_signature", "Signature webhook tidak valid.")
				return
			}
			var evt struct {
				billing.WebhookEvent
				InvoiceID string `json:"invoice_id"`
				Amount    *int64 `json:"amount"`
				Currency  string `json:"currency"`
			}
			if err = json.Unmarshal(body, &evt); err != nil {
				writeError(w, http.StatusBadRequest, "invalid_payload", "Payload tidak valid.")
				return
			}
			status := strings.ToLower(strings.TrimSpace(evt.Status))
			if status != "paid" && status != "settled" && status != "success" {
				writeJSONStatus(w, http.StatusOK, map[string]any{"applied": false})
				return
			}
			if evt.Amount == nil {
				writeError(w, http.StatusBadRequest, "invalid_payload", "Nominal wajib diisi.")
				return
			}
			applied, err := corebilling.SettleWebhookVerified(r.Context(), opts.Pool, strings.TrimSpace(evt.EventID), strings.TrimSpace(evt.InvoiceID), strings.TrimSpace(evt.TenantID), strings.ToLower(strings.TrimSpace(evt.Plan)), *evt.Amount, strings.ToUpper(strings.TrimSpace(evt.Currency)))
			if err != nil {
				writeError(w, http.StatusConflict, "invoice_error", "Invoice tidak dapat diperbarui.")
				return
			}
			writeJSONStatus(w, http.StatusOK, map[string]any{"applied": applied, "duplicate": !applied, "event_id": evt.EventID})
		})
	} else {
		mux.HandleFunc("POST /api/billing/webhook", h.handleBillingWebhook)
	}

	mux.HandleFunc("GET /api/auth/csrf", h.handleCSRF)
	mux.HandleFunc("POST /api/auth/register", h.handleRegister)
	mux.HandleFunc("POST /api/auth/login", h.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", h.handleLogout)
	mux.HandleFunc("GET /api/auth/me", h.handleMe)
	mux.HandleFunc("PATCH /api/auth/profile", h.handleUpdateProfile)

	if opts.Control != nil && opts.Bus != nil {
		mux.HandleFunc("POST /api/telegram/link-token", h.handleTelegramLinkToken)
		mux.HandleFunc("DELETE /api/telegram/link", h.handleTelegramUnlink)

		mux.HandleFunc("GET /api/bots", h.handleListBots)
		mux.HandleFunc("POST /api/bots", h.handleCreateBot)
		mux.HandleFunc("PATCH /api/bots/{id}", h.handleUpdateBot)
		mux.HandleFunc("POST /api/bots/{id}/pair", h.handleStartPairing)
		mux.HandleFunc("POST /api/bots/{id}/logout", h.handleLogoutBot)
		mux.HandleFunc("DELETE /api/bots/{id}", h.handleDeleteBot)
		mux.HandleFunc("DELETE /api/v1/bots/{id}", h.handleDeleteBot)
		mux.HandleFunc("GET /api/bots/{id}/access", h.handleGetAccess)
		mux.HandleFunc("POST /api/bots/{id}/access", h.handleAddAccessWA)
		mux.HandleFunc("DELETE /api/bots/{id}/access", h.handleRemoveAccessWA)
		mux.HandleFunc("PATCH /api/bots/{id}/sticker-pack", h.handleUpdateStickerPack)
		mux.HandleFunc("GET /api/bots/{id}/events", h.handleBotEventsSSE)
		mux.HandleFunc("GET /api/bots/{id}/avatar", h.handleBotAvatar)
		h.registerMessageRoutes(mux)
		h.registerScheduleBroadcastRoutes(mux)
		h.registerGroupActionRoutes(mux)

		// Dashboard compatibility routes
		mux.HandleFunc("GET /api/dashboard/bootstrap", h.handleDashboardBootstrap)
		mux.HandleFunc("GET /api/bot/sessions", h.handleLegacyListSessions)
		mux.HandleFunc("POST /api/bot/sessions/add", h.handleLegacyAddSession)
		mux.HandleFunc("POST /api/bot/action", h.handleLegacyBotAction)
		mux.HandleFunc("GET /api/bot/connection-history", h.handleConnectionHistory)
		mux.HandleFunc("GET /api/events/stream", h.handleLegacyEventStream)
	}

	apiLimiter := coreguard.NewRateLimiter(240, time.Minute)
	entryLimiter := coreguard.NewRateLimiter(120, time.Minute)
	apiHandler := withCORS(opts.CORSOrigin, withGzip(withAPITelemetry(tracker, withPlatformRateLimit(apiLimiter, entryLimiter, opts.GlobalSettings, withGlobalMaintenance(opts.GlobalSettings, mux)))))
	if opts.WebStaticDir == "" {
		return apiHandler
	}
	staticHandler := withGzip(newStaticWebsiteHandler(opts.WebStaticDir, opts.GlobalSettings))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/healthz" || p == "/readyz" || p == "/api" || strings.HasPrefix(p, "/api/") {
			apiHandler.ServeHTTP(w, r)
			return
		}
		staticHandler.ServeHTTP(w, r)
	})
}

func newStaticWebsiteHandler(dir string, mgr *coresettings.Manager) http.Handler {
	fs := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if (r.Method == http.MethodGet || r.Method == http.MethodHead) && mgr != nil && (p == "/" || strings.HasSuffix(p, ".html")) {
			if active, msg := mgr.IsMaintenance("website"); active {
				if strings.TrimSpace(msg) == "" {
					msg = "Website sedang dalam pemeliharaan."
				}
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("Retry-After", "30")
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = io.WriteString(w, `<!doctype html><html lang="id"><meta name="viewport" content="width=device-width, initial-scale=1"><meta charset="utf-8"><title>Pibot.id - Maintenance</title><style>body{margin:0;background:#eef6f0;color:#133c2b;font:16px system-ui;display:grid;min-height:100vh;place-items:center}main{background:white;border:1px solid #cee2d2;padding:clamp(24px,6vw,64px);border-radius:18px;max-width:480px;margin:20px}p{line-height:1.6}a{color:#087a40}</style><main><strong>Pibot.id</strong><h1>Sedang dalam pemeliharaan</h1><p>`+html.EscapeString(msg)+`</p><a href="">Coba lagi</a></main></html>`)
				return
			}
		}
		if strings.HasPrefix(p, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		w.Header().Set("Vary", "Accept-Encoding")
		fs.ServeHTTP(w, r)
	})
}

func withGlobalMaintenance(mgr *coresettings.Manager, next http.Handler) http.Handler {
	if mgr == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz", "/readyz", "/api/system/health", "/api/system/public":
			next.ServeHTTP(w, r)
			return
		}
		remote, _, _ := net.SplitHostPort(r.RemoteAddr)
		if remote == "" {
			remote = r.RemoteAddr
		}
		if parsed := net.ParseIP(remote); parsed != nil && parsed.IsLoopback() {
			if forwarded := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); forwarded != "" {
				parts := strings.Split(forwarded, ",")
				remote = strings.TrimSpace(parts[len(parts)-1])
			}
		}
		if mgr.IsIPBlocked(remote) {
			writeError(w, http.StatusForbidden, "ip_blocked", "IP diblokir oleh Owner.")
			return
		}
		if r.URL.Path == "/api/auth/register" && r.Method == http.MethodPost && mgr.Snapshot().Access.DisableRegistration {
			writeJSONStatus(w, http.StatusForbidden, map[string]any{"ok": false, "error": "Pendaftaran sementara ditutup oleh Owner."})
			return
		}
		if r.Method == http.MethodPost && mgr.Snapshot().Access.DisablePairing && (r.URL.Path == "/api/bot/sessions/add" || (strings.HasPrefix(r.URL.Path, "/api/bots/") && strings.HasSuffix(r.URL.Path, "/pair"))) {
			writeJSONStatus(w, http.StatusForbidden, map[string]any{"ok": false, "error": "Pairing baru sementara ditutup oleh Owner."})
			return
		}
		if active, msg := mgr.IsMaintenance("api"); active {
			writeJSONStatus(w, http.StatusServiceUnavailable, map[string]any{
				"error":       "maintenance",
				"message":     msg,
				"maintenance": true,
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

var gzipWriterPool = sync.Pool{
	New: func() any {
		gw, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return gw
	},
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gw          *gzip.Writer
	wroteHeader bool
	compressed  bool
	status      int
}

func (g *gzipResponseWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }

func (g *gzipResponseWriter) WriteHeader(code int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	g.status = code
	ct := g.Header().Get("Content-Type")
	skip := code == http.StatusNoContent ||
		code == http.StatusNotModified ||
		code < 200 ||
		g.Header().Get("Content-Encoding") != "" ||
		strings.Contains(ct, "text/event-stream") ||
		strings.HasPrefix(ct, "image/") ||
		strings.HasPrefix(ct, "video/") ||
		strings.HasPrefix(ct, "audio/") ||
		strings.Contains(ct, "application/zip") ||
		strings.Contains(ct, "application/octet-stream")
	if !skip {
		g.compressed = true
		g.Header().Set("Content-Encoding", "gzip")
		g.Header().Add("Vary", "Accept-Encoding")
		g.Header().Del("Content-Length")
		gw := gzipWriterPool.Get().(*gzip.Writer)
		gw.Reset(g.ResponseWriter)
		g.gw = gw
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipResponseWriter) Write(b []byte) (int, error) {
	if !g.wroteHeader {
		g.WriteHeader(http.StatusOK)
	}
	if g.compressed && g.gw != nil {
		return g.gw.Write(b)
	}
	return g.ResponseWriter.Write(b)
}

func (g *gzipResponseWriter) Flush() {
	if g.compressed && g.gw != nil {
		_ = g.gw.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (g *gzipResponseWriter) close() {
	if g.gw != nil {
		_ = g.gw.Close()
		g.gw.Reset(io.Discard)
		gzipWriterPool.Put(g.gw)
		g.gw = nil
	}
}

func withGzip(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead ||
			!strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") ||
			strings.HasSuffix(r.URL.Path, "/events") ||
			strings.HasSuffix(r.URL.Path, "/stream") {
			next.ServeHTTP(w, r)
			return
		}
		grw := &gzipResponseWriter{ResponseWriter: w, status: http.StatusOK}
		defer grw.close()
		next.ServeHTTP(grw, r)
	})
}

type statusCaptureWriter struct {
	http.ResponseWriter
	status int
}

// Let ResponseController reach the underlying flusher for live bot events.
func (w *statusCaptureWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusCaptureWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func withAPITelemetry(tracker *coreanalytics.Tracker, next http.Handler) http.Handler {
	if tracker == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		cw := &statusCaptureWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(cw, r)
		feature := r.Pattern
		if feature == "" {
			feature = r.Method + " /api/(unmatched)"
		}
		tracker.Record("website", feature, cw.status < 400, time.Since(start))
	})
}

func withAPIRateLimit(limiter *coreguard.RateLimiter, next http.Handler) http.Handler {
	return withPlatformRateLimit(limiter, nil, nil, next)
}

func withPlatformRateLimit(limiter, entryLimiter *coreguard.RateLimiter, mgr *coresettings.Manager, next http.Handler) http.Handler {
	if limiter == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		isSSE := strings.HasSuffix(r.URL.Path, "/events") || strings.HasSuffix(r.URL.Path, "/stream")
		isHealth := r.URL.Path == "/api/system/health" || (r.URL.Path == "/api/system/public" && r.URL.Query().Get("content") != "1")
		if r.Method != http.MethodOptions && strings.HasPrefix(r.URL.Path, "/api/") && !isHealth && !isSSE {
			ip := clientIP(r)
			activeLimiter := limiter
			// FeatureFlags.RateLimitPerMin is tuned for per-user chat commands; give the SPA dashboard
			// proportional headroom so normal navigation and polling never trigger false 429s.
			botLimit := mgr.Snapshot().FeatureFlags.RateLimitPerMin
			limit := max(240, botLimit*4)
			if botLimit > limit {
				limit = botLimit
			}
			// Keep dashboard bootstrap/session checks in a dedicated bucket so background polling never blocks page load.
			if entryLimiter != nil && (r.URL.Path == "/api/dashboard/bootstrap" || r.URL.Path == "/api/auth/me") {
				activeLimiter = entryLimiter
				limit = max(120, botLimit*2)
			}
			if ok, retryAfter := activeLimiter.AllowLimit(ip, limit); !ok {
				if secs := int(math.Ceil(retryAfter.Seconds())); secs > 0 {
					w.Header().Set("Retry-After", strconv.Itoa(secs))
				}
				writeJSONStatus(w, http.StatusTooManyRequests, map[string]string{
					"error":   "rate_limited",
					"message": "terlalu banyak permintaan, coba lagi sebentar",
				})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func clientIP(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if first, _, _ := strings.Cut(xff, ","); strings.TrimSpace(first) != "" {
			return strings.TrimSpace(first)
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

func (h *apiHandler) handleListBans(w http.ResponseWriter, r *http.Request) {
	if !h.requirePlatformAdmin(w, r) {
		return
	}
	writeJSONStatus(w, http.StatusOK, map[string]any{
		"bans": h.bans.ListActive(),
	})
}

func (h *apiHandler) handleBanSubject(w http.ResponseWriter, r *http.Request) {
	if !h.requirePlatformAdmin(w, r) {
		return
	}
	var req struct {
		Subject     string `json:"subject"`
		Reason      string `json:"reason"`
		DurationSec int64  `json:"duration_sec"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil || strings.TrimSpace(req.Subject) == "" || req.DurationSec < 0 || req.DurationSec > int64((1<<63-1)/time.Second) {
		writeError(w, http.StatusBadRequest, "invalid_request", "subject wajib diisi")
		return
	}
	var dur time.Duration
	if req.DurationSec > 0 {
		dur = time.Duration(req.DurationSec) * time.Second
	}
	h.bans.Ban(req.Subject, req.Reason, dur)
	writeJSONStatus(w, http.StatusOK, map[string]any{
		"status": "banned",
		"bans":   h.bans.ListActive(),
	})
}

func (h *apiHandler) handleUnbanSubject(w http.ResponseWriter, r *http.Request) {
	if !h.requirePlatformAdmin(w, r) {
		return
	}
	subject := strings.TrimSpace(r.URL.Query().Get("subject"))
	if subject == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "parameter subject wajib diisi")
		return
	}
	removed := h.bans.Unban(subject)
	writeJSONStatus(w, http.StatusOK, map[string]any{
		"removed": removed,
		"bans":    h.bans.ListActive(),
	})
}

func (h *apiHandler) requirePlatformAdmin(w http.ResponseWriter, r *http.Request) bool {
	actor, account, ok := h.requireAuthTenant(w, r)
	if !ok {
		return false
	}
	if account.ID != "" {
		if account.Role == "admin" {
			return true
		}
	} else if h.repo != nil {
		if loaded, err := h.repo.GetTenant(r.Context(), actor.TenantID); err == nil && loaded.Role == "admin" {
			return true
		}
	}
	writeError(w, http.StatusForbidden, "forbidden", "hanya administrator platform yang dapat mengelola blokir global")
	return false
}

func (h *apiHandler) handleGetQuota(w http.ResponseWriter, r *http.Request) {
	actor, t, ok := h.requireAuthTenant(w, r)
	if !ok {
		return
	}
	plan := "free"
	if t.ID != "" && t.Plan != "" {
		plan = string(t.Plan)
	} else if h.repo != nil && actor.TenantID != "" {
		if loaded, err := h.repo.GetTenant(r.Context(), actor.TenantID); err == nil && loaded.Plan != "" {
			plan = string(loaded.Plan)
		}
	}
	used, limit := h.quota.Usage(actor.TenantID, plan)
	writeJSONStatus(w, http.StatusOK, map[string]any{
		"tenant_id": actor.TenantID,
		"plan":      plan,
		"used":      used,
		"limit":     limit,
		"unlimited": limit <= 0,
	})
}

func (h *apiHandler) handleGetAnalytics(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAuth(w, r); !ok {
		return
	}
	writeJSONStatus(w, http.StatusOK, h.analytics.Summary())
}

func (h *apiHandler) handleUpdateStickerPack(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	botID := r.PathValue("id")
	var req struct {
		PackName  string `json:"pack_name"`
		Publisher string `json:"publisher"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "payload JSON tidak valid")
		return
	}
	pol, err := h.ctrl.SetStickerPack(r.Context(), actor, botID, req.PackName, req.Publisher)
	if err != nil {
		writeError(w, http.StatusBadRequest, "update_failed", err.Error())
		return
	}
	name, pub := pol.EffectiveStickerPack()
	writeJSONStatus(w, http.StatusOK, map[string]any{
		"bot_id":                 pol.BotID,
		"sticker_pack_name":      name,
		"sticker_pack_publisher": pub,
	})
}

func (h *apiHandler) handleBillingWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "gagal membaca payload")
		return
	}
	sig := r.Header.Get("X-Pibot-Signature")
	if !h.billing.VerifySignature(body, sig) {
		writeError(w, http.StatusUnauthorized, "invalid_signature", "signature webhook tidak valid")
		return
	}
	var evt billing.WebhookEvent
	if err := json.Unmarshal(body, &evt); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "payload JSON tidak valid")
		return
	}
	res, err := h.billing.Process(r.Context(), evt)
	if err != nil {
		writeError(w, http.StatusBadRequest, "webhook_error", err.Error())
		return
	}
	writeJSONStatus(w, http.StatusOK, res)
}

func withCORS(origin string, next http.Handler) http.Handler {
	if origin == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Tenant-ID")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSONStatus(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}
