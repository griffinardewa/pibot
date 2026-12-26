package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	corebilling "pibot/shared/core/billing"
	"pibot/shared/core/tenant"
)

func (h *apiHandler) registerBillingOrders(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/plans", h.handlePlans)
	mux.HandleFunc("GET /api/orders", h.handleOrders)
	mux.HandleFunc("POST /api/orders", h.handleOrders)
	mux.HandleFunc("POST /api/orders/quote", h.handleOrders)
	mux.HandleFunc("GET /api/orders/{orderId}", h.handleOrders)
	mux.HandleFunc("GET /api/orders/{orderId}/payment", h.handleOrders)
	mux.HandleFunc("GET /api/bots/{id}/quota", h.handleScopedQuota)
	mux.HandleFunc("GET /api/bots/{id}/quota/{subject}", h.handleScopedQuota)
	mux.HandleFunc("PATCH /api/bots/{id}/quota/{subject}", h.handleScopedQuota)
}

func (h *apiHandler) handleScopedQuota(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	if h.ctrl == nil {
		writeError(w, http.StatusServiceUnavailable, "quota_unavailable", "Kuota belum tersedia.")
		return
	}
	b, _, err := h.ctrl.GetBotWithPolicy(r.Context(), actor, r.PathValue("id"))
	if err != nil {
		handleControlError(w, err)
		return
	}
	subject := r.PathValue("subject")
	if r.Method == http.MethodPatch {
		var input struct {
			Limit *int `json:"limit"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil || (input.Limit != nil && *input.Limit < 0) {
			writeError(w, http.StatusBadRequest, "invalid_quota", "Kuota tidak valid.")
			return
		}
		if err = h.quota.SetUserQuota(r.Context(), b.TenantID, b.ID, subject, input.Limit); err != nil {
			writeError(w, http.StatusBadRequest, "quota_error", "Kuota tidak dapat diubah.")
			return
		}
	}
	usage, err := h.quota.ScopedUsage(r.Context(), b.TenantID, b.ID, subject, b.Pool)
	if err != nil {
		writeOrderError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "quota": usage})
}

func (h *apiHandler) plansCatalog(ctx context.Context) any {
	if h.checkout == nil {
		return defaultPlans()
	}
	plans, err := h.checkout.ListPlans(ctx)
	if err != nil {
		return []corebilling.PlanItem{}
	}
	return plans
}

func (h *apiHandler) handlePlans(w http.ResponseWriter, r *http.Request) {
	if h.checkout == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "plans": defaultPlans()})
		return
	}
	plans, err := h.checkout.ListPlans(r.Context())
	if err != nil {
		writeOrderError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "plans": plans})
}

func (h *apiHandler) sessionsWithSubscriptions(ctx context.Context, tenantID string, bots []tenant.Bot, services serviceHealthSnapshot) map[string]any {
	result := serializeSessions(bots, services, h.settings)
	sessions := result["sessions"].([]map[string]any)
	if h.repo != nil {
		for _, session := range sessions {
			sid, _ := session["sessionId"].(string)
			if sid == "" {
				continue
			}
			activeGroups := 0
			if gList, err := h.repo.ListBotGroups(ctx, tenantID, sid); err == nil {
				for _, g := range gList {
					if g.Active {
						activeGroups++
					}
				}
			}
			session["activeGroups"] = activeGroups
		}
	}
	if h.checkout != nil {
		subscriptions, err := h.checkout.ListSubscriptions(ctx, tenantID)
		if err == nil {
			for _, session := range sessions {
				if sub, ok := subscriptions[session["sessionId"].(string)]; ok {
					session["expiresAt"] = sub.ActiveUntil
					session["subscriptionStatus"] = sub.Status
				}
			}
		}
	}
	return result
}

func (h *apiHandler) handleOrders(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	if h.checkout == nil {
		writeError(w, http.StatusServiceUnavailable, "billing_unavailable", "Billing belum tersedia.")
		return
	}
	ctx := r.Context()
	if r.Method == http.MethodGet {
		id := r.PathValue("orderId")
		if id == "" {
			items, err := h.checkout.ListOrders(ctx, actor.TenantID)
			if err != nil {
				writeOrderError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "orders": items})
			return
		}
		item, err := h.checkout.GetOrder(ctx, actor.TenantID, id)
		if err != nil {
			writeOrderError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "order": item, "payment": map[string]any{"method": item.PaymentMethod, "amount": item.Amount, "currency": "IDR", "status": item.Status, "instructions": "Pembayaran manual. Hubungi pengelola dengan ID invoice untuk konfirmasi."}})
		return
	}
	var input corebilling.OrderInput
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&input) != nil {
		writeOrderError(w, corebilling.ErrCheckoutInvalid)
		return
	}
	if key := r.Header.Get("Idempotency-Key"); key != "" {
		input.IdempotencyKey = key
	}
	if r.URL.Path == "/api/orders/quote" {
		quote, err := h.checkout.Quote(ctx, actor.TenantID, input)
		if err != nil {
			writeOrderError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "quote": quote})
		return
	}
	item, err := h.checkout.CreateOrder(ctx, actor.TenantID, input)
	if err != nil {
		writeOrderError(w, err)
		return
	}
	h.invalidateBotsCache(actor.TenantID)
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "order": item, "message": "Pesanan berhasil dibuat."})
}

func writeOrderError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, tenant.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "Bot atau pesanan tidak ditemukan.")
	case errors.Is(err, corebilling.ErrCheckoutConflict):
		writeError(w, http.StatusConflict, "order_conflict", err.Error())
	case errors.Is(err, corebilling.ErrCheckoutInvalid), errors.Is(err, corebilling.ErrVoucherInvalid), errors.Is(err, corebilling.ErrWalletBalance):
		writeError(w, http.StatusBadRequest, "invalid_order", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "billing_error", "Data billing tidak dapat diproses.")
	}
}
