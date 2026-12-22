package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"pibot/shared/core/control"
	"pibot/shared/core/messaging"
	"pibot/shared/core/tenant"
)

func (h *apiHandler) registerMessageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/bots/{id}/messages", h.handleEnqueueMessage)
	mux.HandleFunc("GET /api/bots/{id}/messages", h.handleListMessages)
	mux.HandleFunc("GET /api/bots/{id}/messages/{messageId}", h.handleGetMessage)
	mux.HandleFunc("GET /api/bots/{id}/jobs/{jobId}", h.handleGetMessageJob)
	mux.HandleFunc("POST /api/bots/{id}/jobs/{jobId}/cancel", h.handleChangeMessageJob)
	mux.HandleFunc("POST /api/bots/{id}/jobs/{jobId}/retry", h.handleChangeMessageJob)
	mux.HandleFunc("GET /api/bots/{id}/queue", h.handleQueueSnapshot)
	mux.HandleFunc("POST /api/bots/{id}/queue/pause", h.handleQueueControl)
	mux.HandleFunc("POST /api/bots/{id}/queue/resume", h.handleQueueControl)
	mux.HandleFunc("POST /api/bots/{id}/queue/clear", h.handleQueueControl)
	mux.HandleFunc("PATCH /api/bots/{id}/queue/settings", h.handleQueueSettings)
	mux.HandleFunc("POST /api/bots/{id}/media", h.handleUploadMedia)
}

func (h *apiHandler) authorizeMessages(w http.ResponseWriter, r *http.Request, actor tenant.Actor, botID string) (tenant.Bot, tenant.AccessPolicy, bool) {
	b, p, err := h.ctrl.GetBotWithPolicy(r.Context(), actor, botID)
	if err != nil {
		handleControlError(w, err)
		return b, p, false
	}
	if h.messages == nil {
		writeMessagingError(w, messaging.ErrUnavailable)
		return b, p, false
	}
	return b, p, true
}

func writeMessagingError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, messaging.ErrUnavailable):
		writeError(w, http.StatusServiceUnavailable, "messaging_unavailable", "Penyimpanan pesan belum tersedia.")
	case errors.Is(err, messaging.ErrInvalid):
		writeError(w, http.StatusBadRequest, "validation_error", "Data pesan atau pengaturan tidak valid.")
	case errors.Is(err, messaging.ErrConflict):
		writeError(w, http.StatusConflict, "conflict", "Kunci permintaan telah digunakan untuk pesan yang berbeda.")
	case errors.Is(err, messaging.ErrJobState):
		writeError(w, http.StatusConflict, "job_state_conflict", "Pekerjaan tidak dapat diubah dari status saat ini.")
	default:
		handleControlError(w, err)
	}
}

func detectMediaTypeFromMIME(mimeType string) string {
	m := strings.ToLower(strings.TrimSpace(mimeType))
	switch {
	case strings.HasPrefix(m, "image/"):
		return "image"
	case strings.HasPrefix(m, "video/"):
		return "video"
	case strings.HasPrefix(m, "audio/"):
		return "audio"
	default:
		return "document"
	}
}

type messageInput struct {
	Target         string `json:"target"`
	Type           string `json:"type"`
	Text           string `json:"text"`
	MediaID        string `json:"mediaId"`
	MediaType      string `json:"mediaType"`
	Caption        string `json:"caption"`
	IdempotencyKey string `json:"idempotencyKey"`
}

func (h *apiHandler) enqueueMessage(w http.ResponseWriter, r *http.Request, actor tenant.Actor, botID string, input messageInput) {
	b, p, ok := h.authorizeMessages(w, r, actor, botID)
	if !ok {
		return
	}
	if !control.RuntimeActivityAllowed(b) || strings.TrimSpace(b.WAJID) == "" {
		writeError(w, http.StatusConflict, "bot_unavailable", "Bot belum tertaut atau sedang dinonaktifkan.")
		return
	}
	if active, msg := h.settings.IsMaintenance("whatsapp"); active {
		writeError(w, http.StatusServiceUnavailable, "maintenance", msg)
		return
	}
	target, err := messaging.NormalizeTarget(input.Target)
	if err != nil {
		writeMessagingError(w, err)
		return
	}
	isGroup := strings.HasSuffix(target, "@g.us")
	if !control.RuntimeScopeAllowed(p, isGroup) {
		writeError(w, http.StatusForbidden, "scope_disabled", "Jangkauan bot tidak mengizinkan chat tujuan.")
		return
	}
	if isGroup {
		grp, err := h.ctrl.GetGroup(r.Context(), actor, botID, target)
		if err != nil {
			handleControlError(w, err)
			return
		}
		if !grp.Active || (grp.ExpiresAt != nil && !grp.ExpiresAt.After(time.Now())) {
			writeError(w, http.StatusForbidden, "group_inactive", "Grup belum diaktifkan.")
			return
		}
	}
	if banned, _, _ := h.bans.IsBannedForBot(botID, target); banned {
		writeError(w, http.StatusForbidden, "target_banned", "Target diblokir.")
		return
	}
	input.Type = strings.ToLower(strings.TrimSpace(input.Type))
	if input.Type == "" {
		input.Type = "text"
	}
	if input.Type != "text" && input.Type != "media" {
		writeMessagingError(w, messaging.ErrInvalid)
		return
	}
	if len(input.Caption) > 2048 || h.settings.BlockedDomain(input.Text) || h.settings.BlockedDomain(input.Caption) {
		writeMessagingError(w, messaging.ErrInvalid)
		return
	}
	payload := []byte{}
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
		case "image", "video", "audio":
			if !strings.HasPrefix(asset.MIME, input.MediaType+"/") {
				writeMessagingError(w, messaging.ErrInvalid)
				return
			}
		case "document":
		default:
			writeMessagingError(w, messaging.ErrInvalid)
			return
		}
		payload, err = json.Marshal(messaging.Payload{AssetID: asset.ID, MediaType: input.MediaType, Caption: input.Caption})
		if err != nil {
			writeMessagingError(w, err)
			return
		}
		input.Text = input.Caption
	}
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		key = input.IdempotencyKey
	}
	job, err := h.messages.Enqueue(r.Context(), messaging.Request{TenantID: b.TenantID, BotID: b.ID, Target: target, Type: input.Type, Body: input.Text, Payload: payload, Source: "website", Priority: 10, IdempotencyKey: key})
	if err != nil {
		writeMessagingError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "jobId": job.ID, "messageId": job.Message.ID, "status": job.State})
}

func (h *apiHandler) handleEnqueueMessage(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	var input messageInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 80*1024)).Decode(&input); err != nil {
		writeMessagingError(w, messaging.ErrInvalid)
		return
	}
	h.enqueueMessage(w, r, actor, r.PathValue("id"), input)
}

func (h *apiHandler) handleListMessages(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	b, _, ok := h.authorizeMessages(w, r, actor, r.PathValue("id"))
	if !ok {
		return
	}
	limit, _ := parsePagination(r)
	items, err := h.messages.ListMessages(r.Context(), b.TenantID, b.ID, limit)
	if err != nil {
		writeMessagingError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": items})
}
func (h *apiHandler) handleGetMessage(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	b, _, ok := h.authorizeMessages(w, r, actor, r.PathValue("id"))
	if !ok {
		return
	}
	msg, err := h.messages.GetMessage(r.Context(), b.TenantID, b.ID, r.PathValue("messageId"))
	if err != nil {
		writeMessagingError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
}
func (h *apiHandler) handleGetMessageJob(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	b, _, ok := h.authorizeMessages(w, r, actor, r.PathValue("id"))
	if !ok {
		return
	}
	job, err := h.messages.GetJob(r.Context(), b.TenantID, b.ID, r.PathValue("jobId"))
	if err != nil {
		writeMessagingError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
}
func (h *apiHandler) handleChangeMessageJob(w http.ResponseWriter, r *http.Request) {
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
	job, err := h.messages.ChangePendingJob(r.Context(), b.TenantID, b.ID, r.PathValue("jobId"), action)
	if err != nil {
		writeMessagingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
}
func (h *apiHandler) handleQueueSnapshot(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	h.handleMessagingAction(w, r, actor, r.PathValue("id"), "queue", nil)
}
func (h *apiHandler) handleQueueControl(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	action := "clearqueue"
	if strings.HasSuffix(r.URL.Path, "/pause") {
		action = "pausequeue"
	} else if strings.HasSuffix(r.URL.Path, "/resume") {
		action = "resumequeue"
	}
	h.handleMessagingAction(w, r, actor, r.PathValue("id"), action, nil)
}
func (h *apiHandler) handleQueueSettings(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	b, _, ok := h.authorizeMessages(w, r, actor, r.PathValue("id"))
	if !ok {
		return
	}
	var patch messaging.QueuePatch
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&patch); err != nil {
		writeMessagingError(w, messaging.ErrInvalid)
		return
	}
	q, err := h.messages.UpdateQueueSettings(r.Context(), b.TenantID, b.ID, patch)
	if err != nil {
		writeMessagingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "settings": q})
}

func (h *apiHandler) handleMessagingAction(w http.ResponseWriter, r *http.Request, actor tenant.Actor, botID, action string, params map[string]any) {
	if action == "send" || action == "sendgroup" || action == "sendmedia" {
		input := messageInput{Type: "text", Text: strParam(params, "text"), Target: strParam(params, "target"), IdempotencyKey: strParam(params, "idempotencyKey")}
		if action == "sendgroup" {
			input.Target = strParam(params, "groupJid")
		}
		if action == "sendmedia" {
			input.Type = "media"
			input.MediaID = strParam(params, "mediaId")
			input.MediaType = strParam(params, "mediaType")
			input.Caption = strParam(params, "caption")
		}
		h.enqueueMessage(w, r, actor, botID, input)
		return
	}
	b, _, ok := h.authorizeMessages(w, r, actor, botID)
	if !ok {
		return
	}
	switch action {
	case "queue", "antiban":
		q, err := h.messages.Queue(r.Context(), b.TenantID, b.ID)
		if err != nil {
			writeMessagingError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, struct {
			OK bool `json:"ok"`
			messaging.QueueSnapshot
		}{true, q})
	case "clearqueue":
		count, err := h.messages.ClearQueue(r.Context(), b.TenantID, b.ID)
		if err != nil {
			writeMessagingError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "canceled": count})
	default:
		var patch messaging.QueuePatch
		switch action {
		case "pausequeue", "resumequeue":
			paused := action == "pausequeue"
			patch.Paused = &paused
		case "antiban_toggle", "safemode", "typing_toggle":
			enabled, ok := params["enabled"].(bool)
			if !ok {
				writeMessagingError(w, messaging.ErrInvalid)
				return
			}
			if action == "safemode" {
				patch.SafeMode = &enabled
			} else if action == "typing_toggle" {
				patch.TypingEnabled = &enabled
			} else {
				patch.Enabled = &enabled
			}
		case "setdelay":
			minimum, maximum := intParam(params, "minMs", 0), intParam(params, "maxMs", 0)
			patch.MinIntervalMS, patch.MaxIntervalMS = &minimum, &maximum
		case "ratelimit":
			rate := intParam(params, "rate", 0)
			patch.RatePerMinute = &rate
		default:
			writeMessagingError(w, messaging.ErrInvalid)
			return
		}
		q, err := h.messages.UpdateQueueSettings(r.Context(), b.TenantID, b.ID, patch)
		if err != nil {
			writeMessagingError(w, err)
			return
		}
		_ = h.repo.AppendAuditLog(r.Context(), tenant.AuditLog{TenantID: b.TenantID, BotID: b.ID, ActorType: string(actor.Channel), ActorID: actor.TenantID, Action: "bot.queue.settings", Detail: map[string]any{"action": action, "settings": q}})
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "settings": q})
	}
}

func (h *apiHandler) handleUploadMedia(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	b, _, ok := h.authorizeMessages(w, r, actor, r.PathValue("id"))
	if !ok {
		return
	}
	limit := int64(messaging.MaxMediaBytes)
	if mb := h.settings.Snapshot().FeatureFlags.MaxMediaMB; mb > 0 {
		limit = min(limit, int64(mb)*1024*1024)
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit+64*1024)
	if err := r.ParseMultipartForm(1024 * 1024); err != nil {
		writeMessagingError(w, messaging.ErrInvalid)
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, header, err := r.FormFile("file")
	if err != nil {
		writeMessagingError(w, messaging.ErrInvalid)
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(data)) > limit || len(data) == 0 {
		writeMessagingError(w, messaging.ErrInvalid)
		return
	}
	mimeType := http.DetectContentType(data)
	declared, _, _ := mime.ParseMediaType(header.Header.Get("Content-Type"))
	if mimeType == "application/octet-stream" && declared != "" {
		mimeType = declared
	}
	asset, err := h.messages.SaveMedia(r.Context(), b.TenantID, b.ID, header.Filename, mimeType, data)
	if err != nil {
		writeMessagingError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "mediaId": asset.ID, "filename": asset.Filename, "mimeType": asset.MIME})
}
