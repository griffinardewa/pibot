package httpapi

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pibot/shared/core/tenant"
)

func TestHealthEndpoints(t *testing.T) {
	router := NewRouter()
	for _, path := range []string{"/healthz", "/readyz", "/api/system/health"} {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want %d", path, rec.Code, http.StatusOK)
			}
			if !strings.Contains(rec.Body.String(), `"status":"ok"`) {
				t.Fatalf("GET %s body = %q, want status ok", path, rec.Body.String())
			}
		})
	}
}

func TestServiceHealthWaitsForBotReadiness(t *testing.T) {
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz", "/internal/health":
			io.WriteString(w, `{"ok":true}`)
		case "/readyz", "/internal/readyz":
			w.WriteHeader(http.StatusServiceUnavailable)
			io.WriteString(w, `{"ok":false}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer bridge.Close()
	h := apiHandler{waInternalURL: bridge.URL, telegramHealthURL: bridge.URL}
	if status := h.getServiceHealth(context.Background()); status.WhatsApp || status.Telegram {
		t.Fatalf("unready bot reported as ready: %+v", status)
	}
}

func TestReadinessFailureReturns503(t *testing.T) {
	router := NewRouterWithOptions(RouterOptions{
		ReadinessCheck: func(context.Context) error {
			return errors.New("db down")
		},
	})
	for _, path := range []string{"/readyz", "/api/system/health"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("GET %s status = %d, want %d", path, rec.Code, http.StatusServiceUnavailable)
		}
	}
}

func TestSystemBansAndQuotaEndpoints(t *testing.T) {
	repo := newTestRepo()
	_, _ = repo.EnsureTenant(t.Context(), tenant.Tenant{ID: "tenant-1", Role: "admin"})
	_, _ = repo.EnsureTenant(t.Context(), tenant.Tenant{ID: "tenant-2", Role: "user"})
	router := NewRouterWithOptions(RouterOptions{AllowDevAuth: true, Repo: repo})

	// Unauthorized without X-Tenant-ID.
	req := httptest.NewRequest(http.MethodGet, "/api/system/quota", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/system/quota without auth = %d, want 401", rec.Code)
	}

	// Quota with dev auth.
	req = httptest.NewRequest(http.MethodGet, "/api/system/quota", nil)
	req.Header.Set("X-Tenant-ID", "tenant-1")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"limit":50`) {
		t.Fatalf("GET /api/system/quota = %d %s", rec.Code, rec.Body.String())
	}

	// Ban and unban.
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		req = httptest.NewRequest(method, "/api/system/bans?subject=628111", bytes.NewBufferString(`{"subject":"628111"}`))
		req.Header.Set("X-Tenant-ID", "tenant-2")
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s /api/system/bans for regular tenant = %d, want 403", method, rec.Code)
		}
	}
	req = httptest.NewRequest(http.MethodPost, "/api/system/bans", bytes.NewBufferString(`{"subject":"628111","reason":"spam"}`))
	req.Header.Set("X-Tenant-ID", "tenant-1")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"628111"`) {
		t.Fatalf("POST /api/system/bans = %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/system/bans?subject=628111", nil)
	req.Header.Set("X-Tenant-ID", "tenant-1")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"removed":true`) {
		t.Fatalf("DELETE /api/system/bans = %d %s", rec.Code, rec.Body.String())
	}

	// Analytics endpoint.
	req = httptest.NewRequest(http.MethodGet, "/api/system/analytics", nil)
	req.Header.Set("X-Tenant-ID", "tenant-1")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total_hits":`) {
		t.Fatalf("GET /api/system/analytics = %d %s", rec.Code, rec.Body.String())
	}

	// Billing webhook idempotency.
	whBody := `{"event_id":"evt-http-1","tenant_id":"tenant-1","plan":"paid","status":"paid"}`
	req = httptest.NewRequest(http.MethodPost, "/api/billing/webhook", bytes.NewBufferString(whBody))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"applied":true`) {
		t.Fatalf("POST /api/billing/webhook (1st) = %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodPost, "/api/billing/webhook", bytes.NewBufferString(whBody))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"duplicate":true`) {
		t.Fatalf("POST /api/billing/webhook (2nd) = %d %s", rec.Code, rec.Body.String())
	}
}

func TestGzipCompression(t *testing.T) {
	router := NewRouter()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /healthz gzip status = %d, want 200", rec.Code)
	}
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected Content-Encoding: gzip, got %q", rec.Header().Get("Content-Encoding"))
	}
	gr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("gzip.NewReader error: %v", err)
	}
	defer func() { _ = gr.Close() }()
	plain, err := io.ReadAll(gr)
	if err != nil || !strings.Contains(string(plain), `"status":"ok"`) {
		t.Fatalf("decompressed body = %q err=%v", string(plain), err)
	}
}
