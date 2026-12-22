package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"pibot/owner/api/internal/auth"
	"pibot/owner/api/internal/monitor"
	"pibot/owner/api/internal/stream"
)

func TestOwnerRoutesAuthAndSSE(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("ownerpass"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt: %v", err)
	}

	authMgr := auth.NewManager(auth.Options{
		EnvEmail:   "owner@pibot.id",
		EnvHash:    string(hash),
		SessionTTL: time.Hour,
	})
	hub := stream.NewHub()
	prober := monitor.NewProber(monitor.Target{
		DatabaseConfigured: true,
		DatabaseCheck:      func(context.Context) error { return nil },
	})
	prober.ProbeOnce(context.Background())

	router := NewRouter(Options{
		Auth:   authMgr,
		Prober: prober,
		Hub:    hub,
	})

	// Public /healthz succeeds.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /healthz, got %d", rec.Code)
	}

	// Protected /api/owner/health requires login.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/owner/health", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated /api/owner/health, got %d", rec.Code)
	}

	// Login with valid owner credentials sets HttpOnly SameSite=Strict cookie.
	loginReq := httptest.NewRequest(http.MethodPost, "/api/owner/auth/login", strings.NewReader(`{"email":"owner@pibot.id","password":"ownerpass"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginRec := httptest.NewRecorder()
	router.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on login, got %d body=%s", loginRec.Code, loginRec.Body.String())
	}
	cookies := loginRec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != auth.SessionCookieName || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("unexpected session cookie: %+v", cookies)
	}

	// Authenticated /api/owner/health returns snapshot.
	healthReq := httptest.NewRequest(http.MethodGet, "/api/owner/health", nil)
	healthReq.AddCookie(cookies[0])
	healthRec := httptest.NewRecorder()
	router.ServeHTTP(healthRec, healthReq)
	if healthRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on authenticated /api/owner/health, got %d", healthRec.Code)
	}
	var snap monitor.SystemSnapshot
	if err := json.Unmarshal(healthRec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("invalid health json: %v", err)
	}
	if snap.OverallStatus != monitor.StatusOK {
		t.Fatalf("expected overall ok, got %s", snap.OverallStatus)
	}

	// Authenticated /api/owner/stream emits initial SSE health event.
	sseCtx, cancel := context.WithCancel(context.Background())
	sseReq := httptest.NewRequest(http.MethodGet, "/api/owner/stream", nil).WithContext(sseCtx)
	sseReq.AddCookie(cookies[0])
	sseRec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		router.ServeHTTP(sseRec, sseReq)
		close(done)
	}()
	time.Sleep(40 * time.Millisecond)
	cancel()
	<-done
	if !strings.Contains(sseRec.Body.String(), "event: health") {
		t.Fatalf("expected SSE health event, got: %s", sseRec.Body.String())
	}
}
