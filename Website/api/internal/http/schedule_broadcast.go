package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"pibot/shared/core/control"
	"pibot/shared/core/messaging"
	"pibot/shared/core/tenant"
)

func (h *apiHandler) registerScheduleBroadcastRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/bots/{id}/schedules", h.handleScheduleList)
	mux.HandleFunc("POST /api/bots/{id}/schedules", h.handleScheduleCreate)
	mux.HandleFunc("PATCH /api/bots/{id}/schedules/{scheduleId}", h.handleScheduleEdit)
	mux.HandleFunc("DELETE /api/bots/{id}/schedules/{scheduleId}", h.handleScheduleChange)
	mux.HandleFunc("POST /api/bots/{id}/schedules/{scheduleId}/pause", h.handleScheduleChange)
	mux.HandleFunc("POST /api/bots/{id}/schedules/{scheduleId}/resume", h.handleScheduleChange)
	mux.HandleFunc("GET /api/bots/{id}/schedule-runs", h.handleScheduleRuns)
	mux.HandleFunc("POST /api/bots/{id}/broadcasts/preview", h.handleBroadcastPreview)
	mux.HandleFunc("POST /api/bots/{id}/broadcasts", h.handleBroadcastCreate)
	mux.HandleFunc("GET /api/bots/{id}/broadcasts", h.handleBroadcastList)
	mux.HandleFunc("GET /api/bots/{id}/broadcasts/{campaignId}", h.handleBroadcastDetail)
	mux.HandleFunc("POST /api/bots/{id}/broadcasts/{campaignId}/cancel", h.handleBroadcastChange)
	mux.HandleFunc("POST /api/bots/{id}/broadcasts/{campaignId}/retry", h.handleBroadcastChange)
}

func (h *apiHandler) checkScheduleTarget(w http.ResponseWriter, r *http.Request, actor tenant.Actor, b tenant.Bot, p tenant.AccessPolicy, raw string) bool {
	target, err := messaging.NormalizeTarget(raw)
	if err != nil {
		writeMessagingError(w, err)
		return false
	}
	group := strings.HasSuffix(target, "@g.us")
	if !control.RuntimeScopeAllowed(p, group) {
		writeError(w, http.StatusForbidden, "scope_disabled", "Jangkauan bot tidak mengizinkan chat ini.")
		return false
	}
	if group {
		g, err := h.ctrl.GetGroup(r.Context(), actor, b.ID, target)
		if err != nil {
			handleControlError(w, err)
			return false
		}
		if !g.Active || (g.ExpiresAt != nil && !g.ExpiresAt.After(time.Now())) {
			writeError(w, http.StatusForbidden, "group_inactive", "Grup belum aktif.")
			return false
		}
	}
	return true
}

func (h *apiHandler) createSchedule(w http.ResponseWriter, r *http.Request, actor tenant.Actor, botID string, input messaging.ScheduleInput) {
	b, p, ok := h.authorizeMessages(w, r, actor, botID)
	if !ok {
		return
	}
	if !control.RuntimeActivityAllowed(b) || b.WAJID == "" {
		writeError(w, http.StatusConflict, "bot_unavailable", "Bot belum tertaut atau dinonaktifkan.")
		return
	}
	if !h.checkScheduleTarget(w, r, actor, b, p, input.Target) {
		return
	}
	if h.settings.BlockedDomain(input.Text) {
		writeMessagingError(w, messaging.ErrInvalid)
		return
	}
	if key := r.Header.Get("Idempotency-Key"); key != "" {
		input.IdempotencyKey = key
	}
	item, err := h.messages.CreateSchedule(r.Context(), b.TenantID, b.ID, "website", "", input)
	if err != nil {
		writeMessagingError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "id": item.ID, "nextRunAtText": item.NextRunAtText, "schedule": item})
}

func (h *apiHandler) handleScheduleCreate(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	var input messaging.ScheduleInput
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 80*1024)).Decode(&input) != nil {
		writeMessagingError(w, messaging.ErrInvalid)
		return
	}
	h.createSchedule(w, r, actor, r.PathValue("id"), input)
}
func (h *apiHandler) handleScheduleList(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	h.handleScheduledAction(w, r, actor, r.PathValue("id"), "schedules", nil)
}
func (h *apiHandler) handleScheduleEdit(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	b, p, ok := h.authorizeMessages(w, r, actor, r.PathValue("id"))
	if !ok {
		return
	}
	var input messaging.ScheduleInput
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 80*1024)).Decode(&input) != nil {
		writeMessagingError(w, messaging.ErrInvalid)
		return
	}
	if input.Target != "" && !h.checkScheduleTarget(w, r, actor, b, p, input.Target) {
		return
	}
	if h.settings.BlockedDomain(input.Text) {
		writeMessagingError(w, messaging.ErrInvalid)
		return
	}
	item, err := h.messages.UpdateSchedule(r.Context(), b.TenantID, b.ID, r.PathValue("scheduleId"), input)
	if err != nil {
		writeMessagingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "schedule": item})
}
func (h *apiHandler) handleScheduleChange(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	b, _, ok := h.authorizeMessages(w, r, actor, r.PathValue("id"))
	if !ok {
		return
	}
	action := "cancel"
	if strings.HasSuffix(r.URL.Path, "/pause") {
		action = "pause"
	} else if strings.HasSuffix(r.URL.Path, "/resume") {
		action = "resume"
	}
	item, err := h.messages.ChangeSchedule(r.Context(), b.TenantID, b.ID, r.PathValue("scheduleId"), "", action)
	if err != nil {
		writeMessagingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "schedule": item})
}
func (h *apiHandler) handleScheduleRuns(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	b, _, ok := h.authorizeMessages(w, r, actor, r.PathValue("id"))
	if !ok {
		return
	}
	items, err := h.messages.ListScheduleRuns(r.Context(), b.TenantID, b.ID)
	if err != nil {
		writeMessagingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": items})
}

func (h *apiHandler) previewBroadcast(w http.ResponseWriter, r *http.Request, actor tenant.Actor, botID, targetType string) {
	b, p, ok := h.authorizeMessages(w, r, actor, botID)
	if !ok {
		return
	}
	items, err := h.messages.PreviewBroadcast(r.Context(), b.TenantID, b.ID, targetType, p.EffectiveScope())
	if err != nil {
		writeMessagingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "total": len(items), "recipients": items, "limit": messaging.MaxBroadcastRecipients})
}
func (h *apiHandler) createBroadcast(w http.ResponseWriter, r *http.Request, actor tenant.Actor, botID string, input messaging.BroadcastInput) {
	b, p, ok := h.authorizeMessages(w, r, actor, botID)
	if !ok {
		return
	}
	if !control.RuntimeActivityAllowed(b) || b.WAJID == "" {
		writeError(w, http.StatusConflict, "bot_unavailable", "Bot belum tertaut atau dinonaktifkan.")
		return
	}
	if h.settings.BlockedDomain(input.Text) {
		writeMessagingError(w, messaging.ErrInvalid)
		return
	}
	if input.Type == "media" {
		asset, err := h.messages.GetMedia(r.Context(), b.TenantID, b.ID, input.MediaID)
		if err != nil {
			writeMessagingError(w, err)
			return
		}
		input.MediaType = strings.ToLower(strings.TrimSpace(input.MediaType))
		if input.MediaType == "" || input.MediaType == "auto" {
			input.MediaType = detectMediaTypeFromMIME(asset.MIME)
		}
		switch input.MediaType {
		case "document":
		case "image", "video", "audio":
			if !strings.HasPrefix(asset.MIME, input.MediaType+"/") {
				writeMessagingError(w, messaging.ErrInvalid)
				return
			}
		default:
			writeMessagingError(w, messaging.ErrInvalid)
			return
		}
	}
	if key := r.Header.Get("Idempotency-Key"); key != "" {
		input.IdempotencyKey = key
	}
	item, err := h.messages.CreateBroadcast(r.Context(), b.TenantID, b.ID, p.EffectiveScope(), input)
	if err != nil {
		writeMessagingError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, struct {
		OK bool `json:"ok"`
		messaging.Broadcast
	}{true, item})
}
func (h *apiHandler) handleBroadcastPreview(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	var input messaging.BroadcastInput
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&input) != nil {
		writeMessagingError(w, messaging.ErrInvalid)
		return
	}
	h.previewBroadcast(w, r, actor, r.PathValue("id"), input.TargetType)
}
func (h *apiHandler) handleBroadcastCreate(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	var input messaging.BroadcastInput
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 80*1024)).Decode(&input) != nil {
		writeMessagingError(w, messaging.ErrInvalid)
		return
	}
	h.createBroadcast(w, r, actor, r.PathValue("id"), input)
}
func (h *apiHandler) handleBroadcastList(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	h.handleScheduledAction(w, r, actor, r.PathValue("id"), "broadcast_history", nil)
}
func (h *apiHandler) handleBroadcastDetail(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	b, _, ok := h.authorizeMessages(w, r, actor, r.PathValue("id"))
	if !ok {
		return
	}
	item, recipients, err := h.messages.GetBroadcast(r.Context(), b.TenantID, b.ID, r.PathValue("campaignId"))
	if err != nil {
		writeMessagingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "campaign": item, "recipients": recipients})
}
func (h *apiHandler) handleBroadcastChange(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	b, _, ok := h.authorizeMessages(w, r, actor, r.PathValue("id"))
	if !ok {
		return
	}
	action := "cancel"
	if strings.HasSuffix(r.URL.Path, "/retry") {
		action = "retry"
	}
	item, err := h.messages.ChangeBroadcast(r.Context(), b.TenantID, b.ID, r.PathValue("campaignId"), action)
	if err != nil {
		writeMessagingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "campaign": item})
}

func (h *apiHandler) handleScheduledAction(w http.ResponseWriter, r *http.Request, actor tenant.Actor, botID, action string, params map[string]any) {
	switch action {
	case "schedule":
		h.createSchedule(w, r, actor, botID, messaging.ScheduleInput{Target: strParam(params, "target"), Text: strParam(params, "text"), Time: strParam(params, "time"), Timezone: strParam(params, "timezone"), Frequency: strParam(params, "frequency"), IdempotencyKey: strParam(params, "idempotencyKey")})
		return
	case "broadcast_preview":
		h.previewBroadcast(w, r, actor, botID, strParam(params, "targetType"))
		return
	case "broadcast":
		var count *int
		if _, ok := params["expectedCount"].(float64); ok {
			n := intParam(params, "expectedCount", -1)
			count = &n
		}
		h.createBroadcast(w, r, actor, botID, messaging.BroadcastInput{TargetType: strParam(params, "targetType"), Text: strParam(params, "text"), Type: strParam(params, "type"), MediaID: strParam(params, "mediaId"), MediaType: strParam(params, "mediaType"), ScheduledAt: strParam(params, "scheduledAt"), Timezone: strParam(params, "timezone"), IdempotencyKey: strParam(params, "idempotencyKey"), ExpectedCount: count})
		return
	}
	b, _, ok := h.authorizeMessages(w, r, actor, botID)
	if !ok {
		return
	}
	switch action {
	case "schedules":
		items, err := h.messages.ListSchedules(r.Context(), b.TenantID, b.ID, "")
		if err != nil {
			writeMessagingError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": items})
	case "delschedule":
		item, err := h.messages.ChangeSchedule(r.Context(), b.TenantID, b.ID, strParam(params, "id"), "", "cancel")
		if err != nil {
			writeMessagingError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "schedule": item})
	case "broadcast_history":
		items, err := h.messages.ListBroadcasts(r.Context(), b.TenantID, b.ID)
		if err != nil {
			writeMessagingError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": items})
	}
}
