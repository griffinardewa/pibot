package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"pibot/shared/core/business"
)

func (h *apiHandler) registerBusiness(mux *http.ServeMux, store *business.Store) {
	h.registerBusinessCommerce(mux, store)
	h.registerBusinessInbox(mux, store)
	mux.HandleFunc("GET /api/bots/{id}/business-profile", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		p, err := store.GetProfile(r.Context(), actor.TenantID, botID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "profile": p})
	})

	mux.HandleFunc("PUT /api/bots/{id}/business-profile", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		existing, err := store.GetProfile(r.Context(), actor.TenantID, botID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128*1024)).Decode(&existing); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
			return
		}
		existing.BotID = botID
		existing.TenantID = actor.TenantID
		saved, err := store.UpsertProfile(r.Context(), existing)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "profile": saved})
	})

	mux.HandleFunc("GET /api/bots/{id}/faqs", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		faqs, err := store.ListFAQs(r.Context(), actor.TenantID, botID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "faqs": faqs})
	})

	mux.HandleFunc("POST /api/bots/{id}/faqs", func(w http.ResponseWriter, r *http.Request) {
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
			Keywords    []string `json:"keywords"`
			KeywordsRaw string   `json:"keywords_raw"`
			MatchType   string   `json:"match_type"`
			ReplyText   string   `json:"reply_text"`
			Priority    int      `json:"priority"`
			Enabled     *bool    `json:"enabled"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
			return
		}
		kws := body.Keywords
		if len(kws) == 0 && strings.TrimSpace(body.KeywordsRaw) != "" {
			kws = business.ParseKeywords(body.KeywordsRaw)
		}
		if len(kws) == 0 || strings.TrimSpace(body.ReplyText) == "" {
			writeError(w, http.StatusBadRequest, "validation_error", "kata kunci dan balasan wajib diisi")
			return
		}
		enabled := true
		if body.Enabled != nil {
			enabled = *body.Enabled
		}
		faq, err := store.CreateFAQ(r.Context(), business.FAQRule{
			BotID:     botID,
			TenantID:  actor.TenantID,
			Keywords:  kws,
			MatchType: body.MatchType,
			ReplyText: body.ReplyText,
			Priority:  body.Priority,
			Enabled:   enabled,
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "faq": faq})
	})

	mux.HandleFunc("PATCH /api/bots/{id}/faqs/{faqId}", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		faqID, err := strconv.ParseInt(r.PathValue("faqId"), 10, 64)
		if err != nil || faqID <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_id", "ID FAQ tidak valid")
			return
		}
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		var body struct {
			Keywords    []string `json:"keywords"`
			KeywordsRaw string   `json:"keywords_raw"`
			MatchType   string   `json:"match_type"`
			ReplyText   string   `json:"reply_text"`
			Priority    int      `json:"priority"`
			Enabled     bool     `json:"enabled"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
			return
		}
		kws := body.Keywords
		if len(kws) == 0 && strings.TrimSpace(body.KeywordsRaw) != "" {
			kws = business.ParseKeywords(body.KeywordsRaw)
		}
		if len(kws) == 0 || strings.TrimSpace(body.ReplyText) == "" {
			writeError(w, http.StatusBadRequest, "validation_error", "kata kunci dan balasan wajib diisi")
			return
		}
		faq, err := store.UpdateFAQ(r.Context(), business.FAQRule{
			ID:        faqID,
			BotID:     botID,
			TenantID:  actor.TenantID,
			Keywords:  kws,
			MatchType: body.MatchType,
			ReplyText: body.ReplyText,
			Priority:  body.Priority,
			Enabled:   body.Enabled,
		})
		if errors.Is(err, business.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "FAQ tidak ditemukan")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "faq": faq})
	})

	mux.HandleFunc("DELETE /api/bots/{id}/faqs/{faqId}", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		faqID, err := strconv.ParseInt(r.PathValue("faqId"), 10, 64)
		if err != nil || faqID <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_id", "ID FAQ tidak valid")
			return
		}
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		if err := store.DeleteFAQ(r.Context(), actor.TenantID, botID, faqID); errors.Is(err, business.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "FAQ tidak ditemukan")
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	mux.HandleFunc("GET /api/bots/{id}/tags", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		tags, err := store.ListTags(r.Context(), actor.TenantID, botID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "tags": tags})
	})

	mux.HandleFunc("POST /api/bots/{id}/tags", func(w http.ResponseWriter, r *http.Request) {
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
			Name  string `json:"name"`
			Color string `json:"color"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
			return
		}
		if strings.TrimSpace(body.Name) == "" {
			writeError(w, http.StatusBadRequest, "validation_error", "nama label wajib diisi")
			return
		}
		tag, err := store.CreateTag(r.Context(), actor.TenantID, botID, body.Name, body.Color)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "tag": tag})
	})

	mux.HandleFunc("DELETE /api/bots/{id}/tags/{tagId}", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		tagID, err := strconv.ParseInt(r.PathValue("tagId"), 10, 64)
		if err != nil || tagID <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_id", "ID label tidak valid")
			return
		}
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		if err := store.DeleteTag(r.Context(), actor.TenantID, botID, tagID); errors.Is(err, business.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "Label tidak ditemukan")
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	mux.HandleFunc("GET /api/bots/{id}/customers", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		q := r.URL.Query().Get("q")
		tagID, _ := strconv.ParseInt(r.URL.Query().Get("tag_id"), 10, 64)
		customers, err := store.ListCustomers(r.Context(), actor.TenantID, botID, q, tagID, 100)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "customers": customers})
	})

	mux.HandleFunc("PATCH /api/bots/{id}/customers/{cid}", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		cid, err := strconv.ParseInt(r.PathValue("cid"), 10, 64)
		if err != nil || cid <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_id", "ID pelanggan tidak valid")
			return
		}
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		var body struct {
			Name          *string `json:"name"`
			Address       *string `json:"address"`
			Notes         *string `json:"notes"`
			HandoffActive *bool   `json:"handoff_active"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
			return
		}
		c, err := store.UpdateCustomer(r.Context(), actor.TenantID, botID, cid, body.Name, body.Address, body.Notes, body.HandoffActive)
		if errors.Is(err, business.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "Pelanggan tidak ditemukan")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "customer": c})
	})

	mux.HandleFunc("POST /api/bots/{id}/customers/{cid}/tags", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		cid, err := strconv.ParseInt(r.PathValue("cid"), 10, 64)
		if err != nil || cid <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_id", "ID pelanggan tidak valid")
			return
		}
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		var body struct {
			TagIDs []int64 `json:"tag_ids"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
			return
		}
		if err := store.SetCustomerTags(r.Context(), actor.TenantID, botID, cid, body.TagIDs); errors.Is(err, business.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "Pelanggan tidak ditemukan")
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})
}
