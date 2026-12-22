package httpapi

import (
	"encoding/json"
	"net/http"
	"time"

	"pibot/shared/core/control"
	"pibot/shared/core/messaging"
	"pibot/shared/core/tenant"
)

func (h *apiHandler) registerGroupActionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/bots/{id}/groups/{groupId}/actions", h.handleGroupActions)
	mux.HandleFunc("POST /api/bots/{id}/groups/{groupId}/actions", h.handleGroupActions)
	mux.HandleFunc("GET /api/bots/{id}/group-actions/{actionId}", h.handleGroupActionDetail)
	mux.HandleFunc("GET /api/bots/{id}/groups/{groupId}/schedules", h.handleGroupSchedules)
	mux.HandleFunc("POST /api/bots/{id}/groups/{groupId}/schedules", h.handleGroupSchedules)
	mux.HandleFunc("DELETE /api/bots/{id}/groups/{groupId}/schedules/{scheduleId}", h.handleGroupSchedules)
	mux.HandleFunc("GET /api/bots/{id}/groups/{groupId}/members", h.handleGroupMembers)
	mux.HandleFunc("GET /api/bots/{id}/groups/{groupId}/statistics", h.handleGroupMembers)
	mux.HandleFunc("PATCH /api/bots/{id}/groups/{groupId}/members/{memberId}/mute", h.handleGroupMute)
	mux.HandleFunc("GET /api/bots/{id}/groups/{groupId}/reports", h.handleGroupReports)
	mux.HandleFunc("PATCH /api/bots/{id}/groups/{groupId}/reports/{reportId}", h.handleGroupReports)
	mux.HandleFunc("GET /api/bots/{id}/moderation/logs", h.handleModLogs)
	mux.HandleFunc("GET /api/bots/{id}/members", h.handleContacts)
}
func (h *apiHandler) authorizeGroupAction(w http.ResponseWriter, r *http.Request, actor tenant.Actor, botID, groupID string, mutation bool) (tenant.Bot, bool) {
	b, p, ok := h.authorizeMessages(w, r, actor, botID)
	if !ok {
		return b, false
	}
	g, err := h.ctrl.GetGroup(r.Context(), actor, botID, groupID)
	if err != nil {
		handleControlError(w, err)
		return b, false
	}
	if mutation && (!g.Registered || !g.Active || g.ExpiresAt != nil && !g.ExpiresAt.After(time.Now()) || !control.RuntimeScopeAllowed(p, true) || !control.RuntimeActivityAllowed(b)) {
		writeError(w, http.StatusForbidden, "group_inactive", "Bot dan grup harus aktif.")
		return b, false
	}
	return b, true
}
func (h *apiHandler) createGroupAction(w http.ResponseWriter, r *http.Request, actor tenant.Actor, botID, groupID string, input messaging.GroupActionInput) {
	b, ok := h.authorizeGroupAction(w, r, actor, botID, groupID, true)
	if !ok {
		return
	}
	if key := r.Header.Get("Idempotency-Key"); key != "" {
		input.IdempotencyKey = key
	}
	item, err := h.messages.CreateGroupAction(r.Context(), b.TenantID, b.ID, groupID, "website", actor.TenantID, input)
	if err != nil {
		writeMessagingError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "action": item, "id": item.ID, "status": item.Status})
}
func (h *apiHandler) handleGroupActions(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	botID, groupID := r.PathValue("id"), r.PathValue("groupId")
	if r.Method == http.MethodPost {
		var input messaging.GroupActionInput
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&input) != nil {
			writeMessagingError(w, messaging.ErrInvalid)
			return
		}
		h.createGroupAction(w, r, actor, botID, groupID, input)
		return
	}
	b, ok := h.authorizeGroupAction(w, r, actor, botID, groupID, false)
	if !ok {
		return
	}
	items, err := h.messages.ListGroupActions(r.Context(), b.TenantID, b.ID, groupID)
	if err != nil {
		writeMessagingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "actions": items})
}
func (h *apiHandler) handleGroupActionDetail(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	b, _, ok := h.authorizeMessages(w, r, actor, r.PathValue("id"))
	if !ok {
		return
	}
	item, err := h.messages.GetGroupAction(r.Context(), b.TenantID, b.ID, r.PathValue("actionId"))
	if err != nil {
		writeMessagingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "action": item})
}
func (h *apiHandler) handleGroupSchedules(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	groupID := r.PathValue("groupId")
	b, ok := h.authorizeGroupAction(w, r, actor, r.PathValue("id"), groupID, r.Method == http.MethodPost)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		items, err := h.messages.ListGroupSchedules(r.Context(), b.TenantID, b.ID, groupID)
		if err != nil {
			writeMessagingError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "schedules": items})
	case http.MethodPost:
		var input messaging.GroupScheduleInput
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&input) != nil {
			writeMessagingError(w, messaging.ErrInvalid)
			return
		}
		item, err := h.messages.CreateGroupSchedule(r.Context(), b.TenantID, b.ID, groupID, "website", actor.TenantID, input)
		if err != nil {
			writeMessagingError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "schedule": item})
	case http.MethodDelete:
		if err := h.messages.CancelGroupSchedule(r.Context(), b.TenantID, b.ID, groupID, r.PathValue("scheduleId"), ""); err != nil {
			writeMessagingError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}
