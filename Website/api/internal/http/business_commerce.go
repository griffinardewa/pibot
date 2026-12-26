package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"pibot/shared/core/business"
	"pibot/shared/core/messaging"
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
		notified := false
		if h.messages != nil {
			targetJID := phoneToWAJID(o.CustomerPhone)
			if targetJID != "" {
				if msg := formatOrderStatusNotice(o); msg != "" {
					idemKey := fmt.Sprintf("order_status:%d:%s:%s", o.ID, o.Status, strings.TrimSpace(o.TrackingNo))
					if _, enqErr := h.messages.Enqueue(r.Context(), messaging.Request{
						TenantID:       actor.TenantID,
						BotID:          botID,
						Target:         targetJID,
						Type:           "text",
						Body:           msg,
						Source:         "order_status",
						IdempotencyKey: idemKey,
					}); enqErr == nil {
						notified = true
					}
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "order": o, "notified": notified})
	})
}

func phoneToWAJID(phone string) string {
	var b strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	digits := b.String()
	if len(digits) < 8 {
		return ""
	}
	if strings.HasPrefix(digits, "0") {
		digits = "62" + digits[1:]
	}
	return digits + "@s.whatsapp.net"
}

func formatOrderStatusNotice(o business.Order) string {
	switch o.Status {
	case "paid":
		return fmt.Sprintf("Pembayaran untuk pesanan *%s* (%s) sudah kami konfirmasi. Pesanan segera diproses. Terima kasih! 🙏", o.InvoiceNo, business.FormatRupiah(o.Total))
	case "shipped":
		resi := strings.TrimSpace(strings.TrimSpace(o.Courier) + " " + strings.TrimSpace(o.TrackingNo))
		if resi != "" {
			return fmt.Sprintf("Pesanan *%s* sudah dikirim!\nResi: `%s`\nTerima kasih sudah berbelanja.", o.InvoiceNo, resi)
		}
		return fmt.Sprintf("Pesanan *%s* sudah dikirim! Terima kasih sudah berbelanja.", o.InvoiceNo)
	case "completed":
		return fmt.Sprintf("Pesanan *%s* telah selesai. Terima kasih sudah berbelanja bersama kami! 🙏", o.InvoiceNo)
	case "cancelled":
		return fmt.Sprintf("Pesanan *%s* telah dibatalkan. Jika ada pertanyaan, silakan ketik `admin`.", o.InvoiceNo)
	default:
		return ""
	}
}
