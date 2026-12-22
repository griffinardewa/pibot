package httpapi

import (
	"net/http"
	"net/http/httptest"
	"pibot/shared/core/bot"
	"pibot/shared/core/bus"
	"pibot/shared/core/control"
	"pibot/shared/core/tenant"
	"strings"
	"testing"
)

func TestDashboardPairBusy(t *testing.T) {
	repo := newTestRepo()
	repo.bots["b"] = tenant.Bot{ID: "b", TenantID: "t", Status: bot.StatusPending}
	mb := bus.NewMemoryBus()
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Error("missing internal token")
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"ok":false,"error":"penuh"}`))
	}))
	defer bridge.Close()
	router := NewRouterWithOptions(RouterOptions{Repo: repo, Control: control.NewService(repo, mb), Bus: mb, WAInternalURL: bridge.URL, WAInternalToken: "test", AllowDevAuth: true})
	r := httptest.NewRequest(http.MethodPost, "/api/bot/sessions/add", strings.NewReader(`{"sessionId":"b","mode":"qr"}`))
	r.Header.Set("X-Tenant-ID", "t")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	b, _ := repo.GetBot(t.Context(), "t", "b")
	if w.Code != 429 || w.Header().Get("Retry-After") == "" || b.Status != bot.StatusPending {
		t.Fatalf("response %d %s, status %s", w.Code, w.Body, b.Status)
	}
}
