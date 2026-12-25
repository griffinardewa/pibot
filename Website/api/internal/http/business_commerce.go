package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"pibot/shared/core/business"
)

func (h *apiHandler) registerBusinessCommerce(mux *http.ServeMux, store *business.Store) {
	mux.HandleFunc("GET /api/bots/{id}/products", func(w http.ResponseWriter, r *http.Request) {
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
		activeOnly := r.URL.Query().Get("active") == "1"
		items, err := store.ListProducts(r.Context(), actor.TenantID, botID, q, activeOnly)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "products": items})
	})

	mux.HandleFunc("POST /api/bots/{id}/products", func(w http.ResponseWriter, r *http.Request) {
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
			SKU         string `json:"sku"`
			Name        string `json:"name"`
			Category    string `json:"category"`
			Description string `json:"description"`
			Price       int64  `json:"price"`
			Stock       int    `json:"stock"`
			IsPreorder  bool   `json:"is_preorder"`
			Active      *bool  `json:"active"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
			return
		}
		if strings.TrimSpace(body.Name) == "" {
			writeError(w, http.StatusBadRequest, "validation_error", "nama produk wajib diisi")
			return
		}
		active := true
		if body.Active != nil {
			active = *body.Active
		}
		p, err := store.CreateProduct(r.Context(), business.Product{
			BotID:       botID,
			TenantID:    actor.TenantID,
			SKU:         body.SKU,
			Name:        body.Name,
			Category:    body.Category,
			Description: body.Description,
			Price:       body.Price,
			Stock:       body.Stock,
			IsPreorder:  body.IsPreorder,
			Active:      active,
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "product": p})
	})

	mux.HandleFunc("PATCH /api/bots/{id}/products/{pid}", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		pid, err := strconv.ParseInt(r.PathValue("pid"), 10, 64)
		if err != nil || pid <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_id", "ID produk tidak valid")
			return
		}
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		var body struct {
			SKU         string `json:"sku"`
			Name        string `json:"name"`
			Category    string `json:"category"`
			Description string `json:"description"`
			Price       int64  `json:"price"`
			Stock       int    `json:"stock"`
			IsPreorder  bool   `json:"is_preorder"`
			Active      bool   `json:"active"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
			return
		}
		if strings.TrimSpace(body.Name) == "" {
			writeError(w, http.StatusBadRequest, "validation_error", "nama produk wajib diisi")
			return
		}
		p, err := store.UpdateProduct(r.Context(), business.Product{
			ID:          pid,
			BotID:       botID,
			TenantID:    actor.TenantID,
			SKU:         body.SKU,
			Name:        body.Name,
			Category:    body.Category,
			Description: body.Description,
			Price:       body.Price,
			Stock:       body.Stock,
			IsPreorder:  body.IsPreorder,
			Active:      body.Active,
		})
		if errors.Is(err, business.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "Produk tidak ditemukan")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "product": p})
	})

	mux.HandleFunc("DELETE /api/bots/{id}/products/{pid}", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		pid, err := strconv.ParseInt(r.PathValue("pid"), 10, 64)
		if err != nil || pid <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_id", "ID produk tidak valid")
			return
		}
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		if err := store.DeleteProduct(r.Context(), actor.TenantID, botID, pid); errors.Is(err, business.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "Produk tidak ditemukan")
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	mux.HandleFunc("GET /api/bots/{id}/orders", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		status := r.URL.Query().Get("status")
		orders, err := store.ListOrders(r.Context(), actor.TenantID, botID, status, 100)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "orders": orders})
	})

	mux.HandleFunc("POST /api/bots/{id}/orders", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		var body business.Order
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128*1024)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
			return
		}
		if len(body.Items) == 0 {
			writeError(w, http.StatusBadRequest, "validation_error", "minimal 1 item pesanan wajib diisi")
			return
		}
		body.BotID = botID
		body.TenantID = actor.TenantID
		saved, err := store.CreateOrder(r.Context(), body)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "order": saved})
	})

	mux.HandleFunc("PATCH /api/bots/{id}/orders/{oid}", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.requireAuth(w, r)
		if !ok {
			return
		}
		botID := r.PathValue("id")
		oid, err := strconv.ParseInt(r.PathValue("oid"), 10, 64)
		if err != nil || oid <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_id", "ID pesanan tidak valid")
			return
		}
		if _, err := h.repo.GetBot(r.Context(), actor.TenantID, botID); err != nil {
			handleControlError(w, err)
			return
		}
		var body struct {
			Status     string `json:"status"`
			Courier    string `json:"courier"`
			TrackingNo string `json:"tracking_no"`
			Notes      string `json:"notes"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
			return
		}
		o, err := store.UpdateOrder(r.Context(), actor.TenantID, botID, oid, body.Status, body.Courier, body.TrackingNo, body.Notes)
		if errors.Is(err, business.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "Pesanan tidak ditemukan")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "order": o})
	})
}
