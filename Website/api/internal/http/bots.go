package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	coreanalytics "pibot/shared/core/analytics"
	corebilling "pibot/shared/core/billing"
	"pibot/shared/core/bot"
	"pibot/shared/core/bus"
	"pibot/shared/core/control"
	coreguard "pibot/shared/core/guard"
	"pibot/shared/core/messaging"
	"pibot/shared/core/settings"
	"pibot/shared/core/tenant"
	"pibot/website/api/internal/billing"
)

type cachedBotList struct {
	bots      []tenant.Bot
	expiresAt time.Time
}

type serviceHealthSnapshot struct {
	WhatsApp           bool `json:"whatsapp"`
	Telegram           bool `json:"telegram"`
	EventBusConfigured bool `json:"eventBusConfigured"`
	EventBusConnected  bool `json:"eventBusConnected"`
}

type cachedServiceHealth struct {
	status    serviceHealthSnapshot
	expiresAt time.Time
}

type apiHandler struct {
	settings            *settings.Manager
	repo                tenant.Repository
	ctrl                *control.Service
	bus                 bus.EventBus
	allowDevAuth        bool
	tgBotUsername       string
	waInternalURL       string
	waInternalToken     string
	waHTTPClient        *http.Client
	telegramHealthURL   string
	healthHTTPClient    *http.Client
	eventBusHealthCheck func(context.Context) error
	healthCache         atomic.Pointer[cachedServiceHealth]
	healthInitMu        sync.Mutex
	healthRefreshing    atomic.Bool

	botsCacheMu sync.RWMutex
	botsCache   map[string]cachedBotList
	bans        *coreguard.BanRegistry
	quota       *coreguard.QuotaLedger
	analytics   *coreanalytics.Tracker
	billing     *billing.WebhookProcessor
	checkout    *corebilling.CheckoutStore
	messages    *messaging.Store
}

const (
	serviceHealthProbeTimeout    = 6 * time.Second
	serviceHealthCacheTTL        = 10 * time.Second
	serviceHealthFailureCacheTTL = 5 * time.Second
)

func (h *apiHandler) probeServiceHealth(ctx context.Context) serviceHealthSnapshot {
	status := serviceHealthSnapshot{}
	client := h.healthHTTPClient
	if client == nil {
		client = &http.Client{Timeout: serviceHealthProbeTimeout}
	}
	probe := func(baseURL, path string) bool {
		if baseURL == "" {
			return false
		}
		reqCtx, cancel := context.WithTimeout(ctx, serviceHealthProbeTimeout)
		defer cancel()
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, baseURL+path, nil)
		if err != nil {
			return false
		}
		resp, err := client.Do(req)
		if err != nil {
			return false
		}
		defer func() {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
		}()
		if resp.StatusCode != http.StatusOK {
			return false
		}
		var result struct {
			OK bool `json:"ok"`
		}
		return json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&result) == nil && result.OK
	}
	status.EventBusConfigured = h.bus != nil
	var wg sync.WaitGroup
	wg.Add(3)
	// Liveness alone can report success before Telegram's first successful poll.
	go func() { defer wg.Done(); status.WhatsApp = probe(h.waInternalURL, "/internal/readyz") }()
	go func() { defer wg.Done(); status.Telegram = probe(h.telegramHealthURL, "/readyz") }()
	go func() {
		defer wg.Done()
		if h.bus == nil {
			return
		}
		if h.eventBusHealthCheck == nil {
			status.EventBusConnected = true
			return
		}
		busCtx, cancel := context.WithTimeout(ctx, serviceHealthProbeTimeout)
		defer cancel()
		status.EventBusConnected = h.eventBusHealthCheck(busCtx) == nil
	}()
	wg.Wait()
	cacheTTL := serviceHealthCacheTTL
	if (h.waInternalURL != "" && !status.WhatsApp) ||
		(h.telegramHealthURL != "" && !status.Telegram) ||
		(status.EventBusConfigured && !status.EventBusConnected) {
		cacheTTL = serviceHealthFailureCacheTTL
	}
	h.healthCache.Store(&cachedServiceHealth{status: status, expiresAt: time.Now().Add(cacheTTL)})
	return status
}

func (h *apiHandler) cachedServiceHealth() (serviceHealthSnapshot, bool) {
	entry := h.healthCache.Load()
	if entry == nil {
		return serviceHealthSnapshot{EventBusConfigured: h.bus != nil}, false
	}
	return entry.status, true
}

func (h *apiHandler) getServiceHealth(ctx context.Context) serviceHealthSnapshot {
	now := time.Now()
	if entry := h.healthCache.Load(); entry != nil {
		if now.Before(entry.expiresAt) {
			return entry.status
		}
		// Stale-while-revalidate: serve stale snapshot immediately and refresh once in background.
		if h.healthRefreshing.CompareAndSwap(false, true) {
			go func() {
				defer h.healthRefreshing.Store(false)
				bgCtx, cancel := context.WithTimeout(context.Background(), serviceHealthProbeTimeout+500*time.Millisecond)
				defer cancel()
				h.probeServiceHealth(bgCtx)
			}()
		}
		return entry.status
	}
	// Cold start: single-flight the very first probe without poisoning on caller cancellation.
	h.healthInitMu.Lock()
	defer h.healthInitMu.Unlock()
	if entry := h.healthCache.Load(); entry != nil {
		return entry.status
	}
	probeCtx, cancel := context.WithTimeout(context.Background(), serviceHealthProbeTimeout+500*time.Millisecond)
	defer cancel()
	_ = ctx
	return h.probeServiceHealth(probeCtx)
}

func (h *apiHandler) getCachedBots(tenantID string) ([]tenant.Bot, bool) {
	h.botsCacheMu.RLock()
	entry, ok := h.botsCache[tenantID]
	h.botsCacheMu.RUnlock()
	if !ok || time.Now().After(entry.expiresAt) {
		return nil, false
	}
	return append([]tenant.Bot(nil), entry.bots...), true
}

func (h *apiHandler) setCachedBots(tenantID string, bots []tenant.Bot) {
	h.botsCacheMu.Lock()
	if h.botsCache == nil {
		h.botsCache = make(map[string]cachedBotList)
	}
	h.botsCache[tenantID] = cachedBotList{
		bots:      append([]tenant.Bot(nil), bots...),
		expiresAt: time.Now().Add(30 * time.Second),
	}
	h.botsCacheMu.Unlock()
}

func (h *apiHandler) invalidateBotsCache(tenantID string) {
	h.botsCacheMu.Lock()
	delete(h.botsCache, tenantID)
	h.botsCacheMu.Unlock()
}

func (h *apiHandler) requestDirectPair(ctx context.Context, tenantID, botID, pairPhone string) (result string, errReason string, status int) {
	if h.waInternalURL == "" {
		return "", "", 0
	}
	client := h.waHTTPClient
	if client == nil {
		client = &http.Client{Timeout: 28 * time.Second}
	}
	bodyBytes, err := json.Marshal(map[string]string{
		"tenant_id": tenantID,
		"bot_id":    botID,
		"phone":     pairPhone,
	})
	if err != nil {
		return "", "", 0
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.waInternalURL+"/internal/pair", bytes.NewReader(bodyBytes))
	if err != nil {
		return "", "", 0
	}
	req.Header.Set("Content-Type", "application/json")
	if h.waInternalToken != "" {
		req.Header.Set("Authorization", "Bearer "+h.waInternalToken)
	}
	resp, err := client.Do(req)
	if err != nil && (ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded)) {
		return "", "Waktu penautan habis.", http.StatusGatewayTimeout
	}
	if err != nil {
		return "", "", 0
	}
	defer func() { _ = resp.Body.Close() }()

	var parsed struct {
		OK     bool   `json:"ok"`
		Result string `json:"result"`
		Error  string `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", "respons internal WA tidak valid", http.StatusBadGateway
	}
	if !parsed.OK || strings.TrimSpace(parsed.Result) == "" {
		switch resp.StatusCode {
		case http.StatusTooManyRequests, http.StatusConflict, http.StatusNotFound, http.StatusGatewayTimeout:
			return "", strings.TrimSpace(parsed.Error), resp.StatusCode
		default:
			return "", "Layanan WhatsApp belum siap.", http.StatusBadGateway
		}
	}
	return strings.TrimSpace(parsed.Result), "", http.StatusOK
}

func (h *apiHandler) actorFromRequestTenant(r *http.Request) (tenant.Actor, tenant.Tenant, bool) {
	if actor, t, ok := h.tenantFromCookieTenant(r); ok {
		return actor, t, true
	}
	if h.allowDevAuth {
		if tid := strings.TrimSpace(r.Header.Get("X-Tenant-ID")); tid != "" {
			return tenant.Actor{
				Channel:  tenant.ChannelWebsite,
				TenantID: tid,
			}, tenant.Tenant{}, true
		}
	}
	return tenant.Actor{}, tenant.Tenant{}, false
}

func (h *apiHandler) actorFromRequest(r *http.Request) (tenant.Actor, bool) {
	actor, _, ok := h.actorFromRequestTenant(r)
	return actor, ok
}

func (h *apiHandler) requireAuthTenant(w http.ResponseWriter, r *http.Request) (tenant.Actor, tenant.Tenant, bool) {
	actor, t, ok := h.actorFromRequestTenant(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "autentikasi diperlukan")
		return tenant.Actor{}, tenant.Tenant{}, false
	}
	return actor, t, true
}

func (h *apiHandler) requireAuth(w http.ResponseWriter, r *http.Request) (tenant.Actor, bool) {
	actor, _, ok := h.requireAuthTenant(w, r)
	return actor, ok
}

func (h *apiHandler) handleListBots(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	limit, offset := parsePagination(r)
	bots, err := h.ctrl.ListBots(r.Context(), actor, limit, offset)
	if err != nil {
		handleControlError(w, err)
		return
	}
	if offset == 0 {
		h.setCachedBots(actor.TenantID, bots)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"bots":   bots,
		"limit":  limit,
		"offset": offset,
	})
}

func (h *apiHandler) handleCreateBot(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	var body struct {
		Label          string   `json:"label"`
		BotMode        string   `json:"bot_mode"`
		OwnerWAJIDs    []string `json:"owner_wa_jids"`
		PublicFeatures *bool    `json:"public_features"`
		GroupEnabled   *bool    `json:"group_enabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
		return
	}
	pub := true
	if body.PublicFeatures != nil {
		pub = *body.PublicFeatures
	}
	grp := true
	if body.GroupEnabled != nil {
		grp = *body.GroupEnabled
	}

	b, pol, err := h.ctrl.CreateBot(r.Context(), actor, control.CreateBotRequest{
		TenantID:       actor.TenantID,
		Label:          strings.TrimSpace(body.Label),
		BotMode:        body.BotMode,
		OwnerWAJIDs:    body.OwnerWAJIDs,
		PublicFeatures: pub,
		GroupEnabled:   grp,
	})
	if err != nil {
		handleControlError(w, err)
		return
	}
	h.invalidateBotsCache(actor.TenantID)
	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":     true,
		"bot":    b,
		"policy": pol,
	})
}

func (h *apiHandler) handleStartPairing(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	botID := r.PathValue("id")
	if err := h.ctrl.StartPairing(r.Context(), actor, botID); err != nil {
		handleControlError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": bot.StatusPairing})
}

func (h *apiHandler) handleLogoutBot(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	botID := r.PathValue("id")
	if err := h.ctrl.LogoutBot(r.Context(), actor, botID); err != nil {
		handleControlError(w, err)
		return
	}
	h.invalidateBotsCache(actor.TenantID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *apiHandler) handleUpdateBot(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	botID := r.PathValue("id")
	var body struct {
		Label string `json:"label"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
		return
	}
	b, err := h.ctrl.UpdateBotLabel(r.Context(), actor, botID, body.Label)
	if err != nil {
		handleControlError(w, err)
		return
	}
	h.invalidateBotsCache(actor.TenantID)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":  true,
		"bot": b,
	})
}

func (h *apiHandler) handleDeleteBot(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	botID := r.PathValue("id")
	if err := h.ctrl.DeleteBot(r.Context(), actor, botID); err != nil {
		handleControlError(w, err)
		return
	}
	h.invalidateBotsCache(actor.TenantID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *apiHandler) handleGetAccess(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	botID := r.PathValue("id")
	b, pol, err := h.ctrl.GetBotWithPolicy(r.Context(), actor, botID)
	if err != nil {
		handleControlError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"bot":    b,
		"policy": pol,
	})
}

func (h *apiHandler) handleAddAccessWA(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	botID := r.PathValue("id")
	var body struct {
		Phone   string `json:"phone"`
		AsOwner bool   `json:"as_owner"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
		return
	}
	pol, err := h.ctrl.AddAllowedWA(r.Context(), actor, botID, body.Phone, body.AsOwner)
	if err != nil {
		handleControlError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "policy": pol})
}

func (h *apiHandler) handleRemoveAccessWA(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	botID := r.PathValue("id")
	var body struct {
		Phone string `json:"phone"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
		return
	}
	pol, err := h.ctrl.RemoveAllowedWA(r.Context(), actor, botID, body.Phone)
	if err != nil {
		handleControlError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "policy": pol})
}

func (h *apiHandler) handleBotEventsSSE(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	botID := r.PathValue("id")
	if _, _, err := h.ctrl.GetBotWithPolicy(r.Context(), actor, botID); err != nil {
		handleControlError(w, err)
		return
	}
	h.streamEvents(w, r, actor.TenantID, botID)
}

func botAvatarURL(botID, waJID string) string {
	if strings.TrimSpace(botID) == "" || strings.TrimSpace(waJID) == "" {
		return ""
	}
	return "/api/bots/" + url.PathEscape(botID) + "/avatar"
}

func (h *apiHandler) handleBotAvatar(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	botID := strings.TrimSpace(r.PathValue("id"))
	if botID == "" {
		writeError(w, http.StatusBadRequest, "missing_bot_id", "ID bot wajib diisi")
		return
	}
	b, _, err := h.ctrl.GetBotWithPolicy(r.Context(), actor, botID)
	if err != nil {
		handleControlError(w, err)
		return
	}
	if strings.TrimSpace(b.WAJID) == "" || strings.TrimSpace(h.waInternalURL) == "" {
		w.Header().Set("Cache-Control", "no-store")
		http.NotFound(w, r)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()

	target := strings.TrimRight(h.waInternalURL, "/") + "/internal/avatar?tenant_id=" + url.QueryEscape(b.TenantID) + "&bot_id=" + url.QueryEscape(b.ID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if h.waInternalToken != "" {
		req.Header.Set("Authorization", "Bearer "+h.waInternalToken)
	}
	if inm := strings.TrimSpace(r.Header.Get("If-None-Match")); inm != "" {
		req.Header.Set("If-None-Match", inm)
	}

	client := h.waHTTPClient
	if client == nil {
		client = &http.Client{Timeout: 12 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		http.NotFound(w, r)
		return
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotModified {
		if etag := resp.Header.Get("ETag"); etag != "" {
			w.Header().Set("ETag", etag)
		}
		w.Header().Set("Cache-Control", "private, max-age=60, must-revalidate")
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if resp.StatusCode != http.StatusOK {
		w.Header().Set("Cache-Control", "no-store")
		http.NotFound(w, r)
		return
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	if err != nil || len(data) == 0 {
		w.Header().Set("Cache-Control", "no-store")
		http.NotFound(w, r)
		return
	}
	mimeType := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(mimeType, "image/") {
		mimeType = "image/jpeg"
	}
	if etag := resp.Header.Get("ETag"); etag != "" {
		w.Header().Set("ETag", etag)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=60, must-revalidate")
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func extractBotPhone(phoneNumber, waJID string) string {
	if p := strings.TrimSpace(phoneNumber); p != "" {
		return p
	}
	jid := strings.TrimSpace(waJID)
	if jid == "" {
		return ""
	}
	user, _, _ := strings.Cut(jid, "@")
	user, _, _ = strings.Cut(user, ":")
	return strings.TrimSpace(user)
}

// Legacy dashboard.js compatibility: GET /api/bot/sessions
func (h *apiHandler) handleLegacyListSessions(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	limit, offset := parsePagination(r)
	bots, err := h.ctrl.ListBots(r.Context(), actor, limit, offset)
	if err != nil {
		handleControlError(w, err)
		return
	}
	if offset == 0 {
		h.setCachedBots(actor.TenantID, bots)
	}
	services := h.getServiceHealth(r.Context())
	writeJSON(w, http.StatusOK, h.sessionsWithSubscriptions(r.Context(), actor.TenantID, bots, services))
}

func serializeSessions(bots []tenant.Bot, services serviceHealthSnapshot, managers ...*settings.Manager) map[string]any {
	sessions := make([]map[string]any, 0, len(bots))
	for _, b := range bots {
		planCode := b.Pool
		if planCode == "" {
			planCode = "free"
		}
		maxGroups := tenant.MaxGroupsForPlan(planCode)
		if len(managers) > 0 {
			if value, ok := managers[0].PlanMaxGroups(planCode); ok {
				maxGroups = value
			}
		}
		linked := strings.TrimSpace(b.WAJID) != ""
		phone := ""
		status := b.Status
		if linked {
			phone = extractBotPhone(b.PhoneNumber, b.WAJID)
		}
		sessions = append(sessions, map[string]any{
			"sessionId": b.ID,
			"phone":     phone,
			"label":     b.Label,
			"status":    status,
			"waJid":     b.WAJID,
			"avatarUrl": botAvatarURL(b.ID, b.WAJID),
			"planCode":  planCode,
			"botMode":   tenant.NormalizeBotMode(b.BotMode),
			"maxGroups": maxGroups,
		})
	}
	return map[string]any{
		"ok":              true,
		"bridgeConnected": services.WhatsApp,
		"services":        services,
		"sessions":        sessions,
	}
}

// Legacy dashboard.js compatibility: POST /api/bot/sessions/add
func (h *apiHandler) handleLegacyAddSession(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	var body struct {
		SessionID  string `json:"sessionId"`
		Phone      string `json:"phone"`
		Label      string `json:"label"`
		OwnerPhone string `json:"ownerPhone"`
		Mode       string `json:"mode"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
		return
	}

	var targetPhone string
	if strings.TrimSpace(body.Phone) != "" {
		jid := tenant.NormalizeWAJID(body.Phone)
		if jid == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Format nomor WhatsApp bot tidak valid."})
			return
		}
		targetPhone, _, _ = strings.Cut(jid, "@")
	}

	var owners []string
	if strings.TrimSpace(body.OwnerPhone) != "" {
		owners = append(owners, body.OwnerPhone)
	}

	mode := strings.ToLower(strings.TrimSpace(body.Mode))
	if mode == "" {
		mode = "qr"
	}
	if mode == "pairing" {
		mode = "code"
	}
	if mode == "code" && targetPhone == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Masukkan nomor WhatsApp yang valid untuk Pairing Code."})
		return
	}

	pairPhone := ""
	if mode == "code" {
		pairPhone = targetPhone
	}

	var b tenant.Bot
	existingBots, listErr := h.ctrl.ListBots(r.Context(), actor, 50, 0)
	if listErr != nil {
		handleControlError(w, listErr)
		return
	}
	h.setCachedBots(actor.TenantID, existingBots)
	isActivelyLinked := func(item tenant.Bot) bool {
		return item.Status == bot.StatusConnected || item.Status == bot.StatusReconnecting || item.Status == bot.StatusSuspended
	}
	reqSID := strings.TrimSpace(body.SessionID)
	if targetPhone != "" {
		for _, item := range existingBots {
			if reqSID != "" && item.ID == reqSID && !isActivelyLinked(item) {
				continue
			}
			existingPhone := extractBotPhone(item.PhoneNumber, item.WAJID)
			if existingPhone != "" && existingPhone == targetPhone && isActivelyLinked(item) {
				writeJSON(w, http.StatusConflict, map[string]any{
					"ok":    false,
					"error": "Nomor WhatsApp ini sudah tertaut di perangkat lain. Gunakan nomor yang berbeda.",
				})
				return
			}
		}
	}
	if reqSID != "" {
		// A selected bot may be outside the first page. Never silently use a different profile.
		selected, err := h.repo.GetBot(r.Context(), actor.TenantID, reqSID)
		if err != nil {
			handleControlError(w, err)
			return
		}
		if isActivelyLinked(selected) {
			writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": "Profil bot ini sudah tertaut ke nomor WhatsApp. Hapus sesi terlebih dahulu untuk menautkan nomor baru."})
			return
		}
		b = selected
	}
	if b.ID == "" {
		for _, item := range existingBots {
			if item.WAJID == "" && (item.Status == bot.StatusPending || item.Status == bot.StatusPairing || item.Status == bot.StatusDisconnected) {
				b = item
				break
			}
		}
	}

	if b.ID == "" {
		created, _, err := h.ctrl.CreateBot(r.Context(), actor, control.CreateBotRequest{
			TenantID:       actor.TenantID,
			Label:          strings.TrimSpace(body.Label),
			OwnerWAJIDs:    owners,
			PublicFeatures: true,
			GroupEnabled:   true,
		})
		if err != nil {
			handleControlError(w, err)
			return
		}
		h.invalidateBotsCache(actor.TenantID)
		b = created
	} else if len(owners) > 0 {
		botID := b.ID
		ownersCopy := append([]string(nil), owners...)
		go func() {
			bgCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			for _, owner := range ownersCopy {
				_, _ = h.ctrl.AddAllowedWA(bgCtx, actor, botID, owner, true)
			}
		}()
	}

	// The bridge owns the status transition after it accepts the request.
	// Only use the bus when no bridge responded. A rejection must not start a second pairing.
	resultText, errReason, status := h.requestDirectPair(r.Context(), actor.TenantID, b.ID, pairPhone)
	if status == 0 {
		ch, cancel, err := h.bus.SubscribeEvents(r.Context())
		if err != nil {
			handleControlError(w, err)
			return
		}
		defer cancel()
		if err := h.ctrl.StartPairingWithPhone(r.Context(), actor, b.ID, pairPhone); err != nil {
			handleControlError(w, err)
			return
		}
		resultText, errReason = waitForPairing(r.Context(), ch, b.ID, mode, 30*time.Second)
		status = http.StatusGatewayTimeout
	} else if status == http.StatusOK && h.repo != nil {
		go func() {
			bgCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			detail := map[string]any{"method": "qr"}
			if pairPhone != "" {
				detail["method"] = "pairing"
				detail["phone"] = pairPhone
			}
			_ = h.repo.AppendAuditLog(bgCtx, tenant.AuditLog{
				TenantID: actor.TenantID, BotID: b.ID, ActorType: string(actor.Channel),
				ActorID: actor.TenantID, Action: "bot.pair", Detail: detail,
			})
		}()
	}
	h.invalidateBotsCache(actor.TenantID)
	if resultText == "" {
		errMsg := "QR Code belum diterima dari server WhatsApp. Pastikan proses Whatsapp sedang berjalan."
		if mode == "code" {
			errMsg = "Pairing Code belum diterima dari server WhatsApp. Pastikan proses Whatsapp sedang berjalan."
		}
		if errReason != "" {
			errMsg = "Gagal terhubung ke WhatsApp: " + errReason
		}
		if status == http.StatusTooManyRequests {
			w.Header().Set("Retry-After", "5")
		}
		writeJSON(w, status, map[string]any{
			"ok":        false,
			"sessionId": b.ID,
			"error":     errMsg,
		})
		return
	}

	if mode == "code" {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"sessionId": b.ID,
			"phone":     body.Phone,
			"code":      resultText,
		})
		return
	}

	var pngBase64 string
	if pngBytes, qrErr := qrcode.Encode(resultText, qrcode.Medium, 256); qrErr == nil {
		pngBase64 = base64.StdEncoding.EncodeToString(pngBytes)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"sessionId": b.ID,
		"phone":     body.Phone,
		"pngBase64": pngBase64,
		"qrText":    resultText,
	})
}

// Legacy dashboard.js compatibility: GET /api/events/stream
func (h *apiHandler) handleLegacyEventStream(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	h.streamEvents(w, r, actor.TenantID, "")
}

func (h *apiHandler) streamEvents(w http.ResponseWriter, r *http.Request, tenantID, filterBotID string) {
	stream := http.NewResponseController(w)
	if h.bus == nil {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
		_, _ = fmt.Fprintf(w, "event: connected\ndata: {\"bridgeConnected\":false,\"eventBusConnected\":false}\n\n")
		if err := stream.Flush(); err != nil {
			return
		}
		<-r.Context().Done()
		return
	}

	ch, cancel, err := h.bus.SubscribeEvents(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "bus_error", "gagal berlangganan event")
		return
	}
	defer cancel()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	services := h.getServiceHealth(r.Context())
	connectedPayload, _ := json.Marshal(map[string]any{
		"bridgeConnected":   services.WhatsApp,
		"eventBusConnected": services.EventBusConnected,
		"services":          services,
	})
	setWriteDeadline := func() {
		_ = stream.SetWriteDeadline(time.Now().Add(10 * time.Second))
	}
	setWriteDeadline()
	_, _ = fmt.Fprintf(w, "event: connected\ndata: %s\n\n", connectedPayload)
	if err := stream.Flush(); err != nil {
		return
	}

	keepAlive := time.NewTicker(20 * time.Second)
	defer keepAlive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepAlive.C:
			services := h.getServiceHealth(r.Context())
			servicePayload, _ := json.Marshal(map[string]any{
				"bridgeConnected":   services.WhatsApp,
				"eventBusConnected": services.EventBusConnected,
				"services":          services,
			})
			setWriteDeadline()
			_, _ = fmt.Fprintf(w, "event: services\ndata: %s\n\n: ping\n\n", servicePayload)
			if err := stream.Flush(); err != nil {
				return
			}
		case evt, open := <-ch:
			if !open {
				return
			}
			// Strict tenant isolation on SSE stream!
			if evt.TenantID != tenantID {
				continue
			}
			if filterBotID != "" && evt.BotID != filterBotID {
				continue
			}
			var pngBase64 string
			if evt.Type == bot.EventQRCode && evt.QRCode != "" {
				if pngBytes, qrErr := qrcode.Encode(evt.QRCode, qrcode.Medium, 256); qrErr == nil {
					pngBase64 = base64.StdEncoding.EncodeToString(pngBytes)
				}
			}
			eventName := "connection_update"
			switch evt.Type {
			case bot.EventGroupsUpdated:
				eventName = "groups_update"
			case bot.EventMessageUpdated:
				eventName = "message_update"
			case bot.EventQueueUpdated:
				eventName = "queue_update"
			case bot.EventPolicyUpdated:
				eventName = "policy_update"
			case bot.EventScheduleUpdated:
				eventName = "schedule_update"
			case bot.EventBroadcastUpdated:
				eventName = "broadcast_update"
			case bot.EventSubscriptionUpdated:
				h.invalidateBotsCache(tenantID)
				eventName = "subscription_update"
			case bot.EventGroupActionUpdated:
				eventName = "group_action_update"
			}
			payload, _ := json.Marshal(map[string]any{
				"type": evt.Type,
				"ts":   evt.Timestamp,
				"data": map[string]any{
					"sessionId":      evt.BotID,
					"phone":          evt.Phone,
					"status":         evt.Status,
					"qrCode":         evt.QRCode,
					"pngBase64":      pngBase64,
					"pairingCode":    evt.PairingCode,
					"eventId":        evt.EventID,
					"resourceId":     evt.ResourceID,
					"resourceStatus": evt.ResourceStatus,
					"revision":       evt.Revision,
				},
			})
			setWriteDeadline()
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventName, payload)
			if err := stream.Flush(); err != nil {
				return
			}
		}
	}
}

func waitForPairing(ctx context.Context, ch <-chan bot.Event, botID, mode string, timeout time.Duration) (string, string) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return "", ""
		case <-timer.C:
			return "", ""
		case evt, ok := <-ch:
			if !ok {
				return "", ""
			}
			if evt.BotID != botID {
				continue
			}
			if mode == "code" {
				if evt.Type == bot.EventPairingCode && evt.PairingCode != "" {
					return evt.PairingCode, ""
				}
			} else {
				if evt.Type == bot.EventQRCode && evt.QRCode != "" {
					return evt.QRCode, ""
				}
			}
			if evt.Type == bot.EventStatusChange && evt.Status == bot.StatusDisconnected && evt.Reason != "" {
				return "", evt.Reason
			}
		}
	}
}

func parsePagination(r *http.Request) (limit, offset int) {
	limit = 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 100 {
			limit = n
		}
	}
	if raw := r.URL.Query().Get("offset"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			offset = n
		}
	}
	return limit, offset
}

var waConnectionHistoryActions = []string{
	"bot.pair",
	"bot.connected",
	"bot.disconnected",
	"bot.logout",
	"bot.logout_permanent",
	"bot.start",
	"bot.pause",
	"bot.restart",
}

func (h *apiHandler) handleConnectionHistory(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	reader, ok := h.repo.(tenant.AuditLogReader)
	if !ok || reader == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": []any{}})
		return
	}
	limit, _ := parsePagination(r)
	if r.URL.Query().Get("limit") == "" {
		limit = 30
	}
	botID := strings.TrimSpace(r.URL.Query().Get("sessionId"))
	if botID == "" {
		botID = strings.TrimSpace(r.URL.Query().Get("botId"))
	}

	logs, err := reader.ListAuditLogs(r.Context(), actor.TenantID, botID, waConnectionHistoryActions, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "history_error", "gagal memuat riwayat koneksi")
		return
	}

	botMeta := map[string]struct {
		label string
		phone string
	}{}
	if bots, bErr := h.ctrl.ListBots(r.Context(), actor, 50, 0); bErr == nil {
		for _, item := range bots {
			botMeta[item.ID] = struct {
				label string
				phone string
			}{
				label: item.Label,
				phone: extractBotPhone(item.PhoneNumber, item.WAJID),
			}
		}
	}

	type historyItem struct {
		ID        int64          `json:"id"`
		BotID     string         `json:"botId"`
		BotLabel  string         `json:"botLabel"`
		BotPhone  string         `json:"botPhone"`
		ActorType string         `json:"actorType"`
		ActorID   string         `json:"actorId"`
		Action    string         `json:"action"`
		Detail    map[string]any `json:"detail,omitempty"`
		CreatedAt string         `json:"createdAt"`
	}
	items := make([]historyItem, 0, len(logs))
	for _, entry := range logs {
		meta := botMeta[entry.BotID]
		phone := meta.phone
		if phone == "" && entry.Detail != nil {
			if p, _ := entry.Detail["phone"].(string); p != "" {
				phone = p
			}
		}
		label := meta.label
		if label == "" {
			label = "Bot WhatsApp"
		}
		items = append(items, historyItem{
			ID:        entry.ID,
			BotID:     entry.BotID,
			BotLabel:  label,
			BotPhone:  phone,
			ActorType: entry.ActorType,
			ActorID:   entry.ActorID,
			Action:    entry.Action,
			Detail:    entry.Detail,
			CreatedAt: entry.CreatedAt.UTC().Format(time.RFC3339),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": items})
}

func handleControlError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, tenant.ErrTenantMismatch), errors.Is(err, tenant.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden", "akses ditolak")
	case errors.Is(err, tenant.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "data tidak ditemukan")
	case errors.Is(err, bot.ErrInvalidTransition):
		writeError(w, http.StatusConflict, "invalid_state", err.Error())
	case errors.Is(err, tenant.ErrBotSlotLimit):
		writeError(w, http.StatusConflict, "bot_slot_limit", err.Error())
	case errors.Is(err, control.ErrBotCreationDisabled), errors.Is(err, control.ErrPairingDisabled):
		writeError(w, http.StatusForbidden, "platform_restricted", err.Error())
	case errors.Is(err, control.ErrBotNotLinked):
		writeError(w, http.StatusConflict, "bot_not_linked", "Nomor WhatsApp untuk profil bot ini belum dikaitkan dengan sistem.")
	case errors.Is(err, control.ErrInvalidBotLabel):
		writeError(w, http.StatusBadRequest, "invalid_label", err.Error())
	case errors.Is(err, control.ErrInvalidRuntimeRule):
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "internal_error", "terjadi kesalahan internal")
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{
		"ok": false,
		"error": map[string]string{
			"code":    code,
			"message": msg,
		},
	})
}
