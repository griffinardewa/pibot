package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"pibot/shared/core/business"
	"pibot/shared/core/messaging"
)

func (h *apiHandler) registerBusinessInbox(mux *http.ServeMux, store *business.Store) {
	mux.HandleFunc("GET /api/bots/{id}/inbox", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		filter := r.URL.Query().Get("filter")
		threads, err := store.ListInboxThreads(r.Context(), actor.TenantID, botID, filter, 60)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "threads": threads})
	})

	mux.HandleFunc("GET /api/bots/{id}/inbox/messages", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		jid := strings.TrimSpace(r.URL.Query().Get("jid"))
		if jid == "" {
			writeError(w, http.StatusBadRequest, "validation_error", "parameter jid wajib diisi")
			return
		}
		msgs, err := store.ListThreadMessages(r.Context(), actor.TenantID, botID, jid, 100)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "messages": msgs})
	})

	mux.HandleFunc("POST /api/bots/{id}/inbox/reply", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		var body struct {
			JID        string `json:"jid"`
			CustomerID *int64 `json:"customer_id"`
			Text       string `json:"text"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
			return
		}
		targetJID := strings.TrimSpace(body.JID)
		text := strings.TrimSpace(body.Text)
		if targetJID == "" || text == "" {
			writeError(w, http.StatusBadRequest, "validation_error", "tujuan dan isi pesan wajib diisi")
			return
		}
		if h.messages == nil {
			writeError(w, http.StatusServiceUnavailable, "queue_unavailable", "antrean pengiriman WhatsApp belum tersedia")
			return
		}
		msg, err := store.RecordMessage(r.Context(), business.Message{
			BotID:      botID,
			TenantID:   actor.TenantID,
			CustomerID: body.CustomerID,
			JID:        targetJID,
			Direction:  "out",
			SenderType: "admin",
			Body:       text,
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		// Automatically pause bot for this customer when admin replies manually.
		if err := store.SetCustomerHandoff(r.Context(), actor.TenantID, botID, targetJID, true, nil); err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", "gagal menjeda bot untuk pelanggan ini")
			return
		}
		// Enqueue to WhatsApp outbound queue so the reply is actually delivered.
		if _, err := h.messages.Enqueue(r.Context(), messaging.Request{
			TenantID: actor.TenantID,
			BotID:    botID,
			Target:   targetJID,
			Type:     "text",
			Body:     text,
			Source:   "inbox",
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "enqueue_error", "pesan tercatat, namun gagal masuk antrean WhatsApp: "+err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "message": msg})
	})

	mux.HandleFunc("GET /api/bots/{id}/followups", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		list, err := store.ListFollowups(r.Context(), actor.TenantID, botID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "followups": list})
	})

	mux.HandleFunc("POST /api/bots/{id}/followups", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		var body struct {
			Name            string `json:"name"`
			TriggerType     string `json:"trigger_type"`
			DelayHours      int    `json:"delay_hours"`
			MessageTemplate string `json:"message_template"`
			Enabled         *bool  `json:"enabled"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
			return
		}
		if strings.TrimSpace(body.Name) == "" || strings.TrimSpace(body.MessageTemplate) == "" {
			writeError(w, http.StatusBadRequest, "validation_error", "nama dan isi pesan wajib diisi")
			return
		}
		enabled := true
		if body.Enabled != nil {
			enabled = *body.Enabled
		}
		f, err := store.CreateFollowup(r.Context(), business.FollowupRule{
			BotID:           botID,
			TenantID:        actor.TenantID,
			Name:            body.Name,
			TriggerType:     body.TriggerType,
			DelayHours:      body.DelayHours,
			MessageTemplate: body.MessageTemplate,
			Enabled:         enabled,
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "followup": f})
	})

	mux.HandleFunc("PATCH /api/bots/{id}/followups/{fid}", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		fid, err := strconv.ParseInt(r.PathValue("fid"), 10, 64)
		if err != nil || fid <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_id", "ID follow-up tidak valid")
			return
		}
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		var body struct {
			Name            string `json:"name"`
			TriggerType     string `json:"trigger_type"`
			DelayHours      int    `json:"delay_hours"`
			MessageTemplate string `json:"message_template"`
			Enabled         bool   `json:"enabled"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
			return
		}
		f, err := store.UpdateFollowup(r.Context(), business.FollowupRule{
			ID:              fid,
			BotID:           botID,
			TenantID:        actor.TenantID,
			Name:            body.Name,
			TriggerType:     body.TriggerType,
			DelayHours:      body.DelayHours,
			MessageTemplate: body.MessageTemplate,
			Enabled:         body.Enabled,
		})
		if errors.Is(err, business.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "Aturan follow-up tidak ditemukan")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "followup": f})
	})

	mux.HandleFunc("DELETE /api/bots/{id}/followups/{fid}", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		fid, err := strconv.ParseInt(r.PathValue("fid"), 10, 64)
		if err != nil || fid <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_id", "ID follow-up tidak valid")
			return
		}
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		if err := store.DeleteFollowup(r.Context(), actor.TenantID, botID, fid); errors.Is(err, business.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "Aturan follow-up tidak ditemukan")
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	mux.HandleFunc("GET /api/bots/{id}/business-analytics", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		a, err := store.GetAnalytics(r.Context(), actor.TenantID, botID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "analytics": a})
	})
}
