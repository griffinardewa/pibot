package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"pibot/shared/core/tenant"
	"pibot/whatsapp/internal/gateway/session"
)

type pairFunc func(context.Context, string, string, string) (string, error)

func pairHandler(token string, pair pairFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		fail := func(status int, message string) {
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": message})
		}
		if token != "" {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
				fail(http.StatusUnauthorized, "akses internal ditolak")
				return
			}
		} else {
			host, _, _ := net.SplitHostPort(r.RemoteAddr)
			if !net.ParseIP(host).IsLoopback() || r.Header.Get("Origin") != "" {
				fail(http.StatusForbidden, "akses internal ditolak")
				return
			}
		}
		var req struct {
			TenantID string `json:"tenant_id"`
			BotID    string `json:"bot_id"`
			Phone    string `json:"phone"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&req); err != nil {
			fail(http.StatusBadRequest, "invalid json")
			return
		}
		tid, bid := strings.TrimSpace(req.TenantID), strings.TrimSpace(req.BotID)
		if tid == "" || bid == "" {
			fail(http.StatusBadRequest, "tenant_id and bot_id are required")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		text, err := pair(ctx, tid, bid, strings.TrimSpace(req.Phone))
		switch {
		case errors.Is(err, session.ErrCapacity):
			w.Header().Set("Retry-After", "5")
			fail(http.StatusTooManyRequests, "Antrean penautan penuh. Coba lagi sebentar.")
		case errors.Is(err, session.ErrSessionBusy):
			fail(http.StatusConflict, "Sesi sudah aktif atau sedang diproses.")
		case errors.Is(err, tenant.ErrNotFound), errors.Is(err, tenant.ErrTenantMismatch):
			fail(http.StatusNotFound, "Sesi tidak ditemukan.")
		case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
			fail(http.StatusGatewayTimeout, "Waktu penautan habis.")
		case err != nil:
			fail(http.StatusBadGateway, "Gagal memulai penautan WhatsApp.")
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": text})
		}
	}
}
