package httpapi

import (
	"net/http"
	"net/http/httptest"
	"pibot/shared/core/settings"
	"strings"
	"testing"
)

func TestOwnerGlobalAccessAndPublicState(t *testing.T) {
	m := settings.NewManager(nil)
	m.SetSnapshot(settings.Snapshot{
		Maintenance: settings.MaintenanceConfig{Website: true, Message: "Upgrade"},
		Access:      settings.AccessConfig{DisableRegistration: true, DisablePairing: true},
		Templates:   settings.TemplatesConfig{BannerWebsite: "Pemberitahuan", BannedMessage: "Internal"},
	})
	handler := NewRouterWithOptions(RouterOptions{GlobalSettings: m})
	for _, tc := range []struct {
		method, path string
		status       int
		body         string
	}{
		{"GET", "/api/system/public", 200, `"maintenance":true`},
		{"POST", "/api/auth/register", 403, "Pendaftaran"},
		{"POST", "/api/bot/sessions/add", 403, "Pairing"},
		{"POST", "/api/bots/b1/pair", 403, "Pairing"},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.body) {
			t.Fatalf("%s %s: %d %s", tc.method, tc.path, w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "Internal") {
			t.Fatal("private template leaked")
		}
	}
	m.SetSnapshot(settings.Snapshot{Maintenance: settings.MaintenanceConfig{API: true, Message: "Upgrade"}})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/auth/me", nil))
	if w.Code != 503 {
		t.Fatalf("maintenance status %d", w.Code)
	}
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/system/public", nil))
	if w.Code != 200 {
		t.Fatalf("public status %d", w.Code)
	}
}
