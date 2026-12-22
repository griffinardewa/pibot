package httpapi

import (
	"encoding/json"
	"net/http"
	"pibot/shared/core/communication"
	"strings"
	"time"
)

func (h *apiHandler) registerCommunication(mux *http.ServeMux, store *communication.Store) {
	mux.HandleFunc("GET /api/account/inbox", func(w http.ResponseWriter, r *http.Request) {
		actor, account, ok := h.tenantFromCookieTenant(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "Masuk untuk melihat inbox.")
			return
		}
		items, err := store.Inbox(r.Context(), actor.TenantID, "website")
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "inbox_unavailable", "Inbox belum tersedia.")
			return
		}
		tickets, err := store.Tickets(r.Context(), actor.TenantID)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "tickets_unavailable", "Tiket belum tersedia.")
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		expiry := ""
		if account.ID == "" && h.repo != nil {
			if loaded, loadErr := h.repo.GetTenant(r.Context(), actor.TenantID); loadErr == nil {
				account = loaded
			}
		}
		if account.ExpiresAt != nil && account.ExpiresAt.Before(time.Now()) {
			expiry = h.settings.Snapshot().Templates.ExpiredMessage
		}
		writeJSON(w, http.StatusOK, map[string]any{"announcements": items, "tickets": tickets, "expiry_message": expiry})
	})
	mux.HandleFunc("POST /api/account/tickets", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.tenantFromCookie(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "Masuk untuk membuat tiket.")
			return
		}
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			writeError(w, http.StatusUnsupportedMediaType, "invalid_content_type", "Gunakan JSON.")
			return
		}
		var body struct {
			Subject string `json:"subject"`
			Message string `json:"message"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", "Pesan tidak valid.")
			return
		}
		id, err := store.CreateTicket(r.Context(), actor.TenantID, body.Subject, body.Message)
		if err != nil {
			writeError(w, http.StatusBadRequest, "ticket_failed", "Tiket tidak dapat dibuat. Periksa isi dan batas pengiriman.")
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "id": id})
	})
}
