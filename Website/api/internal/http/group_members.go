package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"pibot/shared/core/tenant"
	"strconv"
	"time"
)

func (h *apiHandler) handleGroupMembers(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	groupID := r.PathValue("groupId")
	b, ok := h.authorizeGroupAction(w, r, actor, r.PathValue("id"), groupID, false)
	if !ok {
		return
	}
	store, ok := h.repo.(tenant.GroupMemberStore)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "members_unavailable", "Direktori anggota belum tersedia.")
		return
	}
	limit, offset := parsePagination(r)
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days == 0 {
		days = 30
	}
	items, err := store.ListGroupMembers(r.Context(), b.TenantID, b.ID, groupID, r.URL.Query().Get("q"), days, limit, offset)
	if err != nil {
		log.Printf("group members error bot=%s group=%s err=%v", b.ID, groupID, err)
		writeError(w, http.StatusInternalServerError, "members_error", "Gagal memuat direktori.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "members": items, "days": days, "limit": limit, "offset": offset})
}
func (h *apiHandler) handleGroupMute(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	groupID := r.PathValue("groupId")
	b, ok := h.authorizeGroupAction(w, r, actor, r.PathValue("id"), groupID, true)
	if !ok {
		return
	}
	store, ok := h.repo.(interface {
		SetGroupMute(context.Context, string, string, string, string, string, *time.Time) error
	})
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "mute_unavailable", "Mute belum tersedia.")
		return
	}
	policy, err := h.repo.GetAccessPolicy(r.Context(), b.TenantID, b.ID)
	if err != nil || tenant.IsAuthorizedWA(policy, r.PathValue("memberId")) {
		writeError(w, http.StatusForbidden, "protected_member", "Pengelola bot dilindungi.")
		return
	}
	var input struct {
		Minutes int    `json:"minutes"`
		Reason  string `json:"reason"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil || input.Minutes < 0 || input.Minutes > 30*24*60 || len(input.Reason) > 1000 {
		writeError(w, http.StatusBadRequest, "invalid_duration", "Durasi mute tidak valid.")
		return
	}
	var until *time.Time
	if input.Minutes > 0 {
		t := time.Now().Add(time.Duration(input.Minutes) * time.Minute)
		until = &t
	}
	if err = store.SetGroupMute(r.Context(), b.TenantID, b.ID, groupID, r.PathValue("memberId"), input.Reason, until); err != nil {
		handleControlError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "expiresAt": until})
}
func (h *apiHandler) handleGroupReports(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	groupID := r.PathValue("groupId")
	b, ok := h.authorizeGroupAction(w, r, actor, r.PathValue("id"), groupID, r.Method == http.MethodPatch)
	if !ok {
		return
	}
	store, ok := h.repo.(tenant.GroupReportStore)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "reports_unavailable", "Laporan grup belum tersedia.")
		return
	}
	if r.Method == http.MethodGet {
		items, err := store.ListGroupReports(r.Context(), b.TenantID, b.ID, groupID)
		if err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "reports": items})
		return
	}
	id, err := strconv.ParseInt(r.PathValue("reportId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_report", "ID laporan tidak valid.")
		return
	}
	var input struct {
		Decision string `json:"decision"`
		Note     string `json:"note"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil {
		writeError(w, http.StatusBadRequest, "invalid_report", "Keputusan tidak valid.")
		return
	}
	item, err := store.ResolveGroupReport(r.Context(), b.TenantID, b.ID, groupID, id, actor.TenantID, input.Decision, input.Note)
	if errors.Is(err, tenant.ErrReportInvalid) {
		writeError(w, http.StatusConflict, "report_state", "Laporan sudah diproses atau keputusan tidak valid.")
		return
	}
	if err != nil {
		handleControlError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "report": item})
}
func (h *apiHandler) handleModLogs(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	b, _, ok := h.authorizeMessages(w, r, actor, r.PathValue("id"))
	if !ok {
		return
	}
	store, ok := h.repo.(interface {
		SearchGroupModLogs(context.Context, string, string, string, string, string, time.Time, int, int) ([]tenant.GroupModLog, error)
	})
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "logs_unavailable", "Log moderasi belum tersedia.")
		return
	}
	q := r.URL.Query()
	since := time.Now().AddDate(0, 0, -30)
	if raw := q.Get("since"); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_date", "Tanggal tidak valid.")
			return
		}
		since = parsed
	}
	limit, offset := parsePagination(r)
	items, err := store.SearchGroupModLogs(r.Context(), b.TenantID, b.ID, q.Get("groupJid"), q.Get("action"), q.Get("q"), since, limit, offset)
	if err != nil {
		handleControlError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "logs": items})
}
