package monitor

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestProberStatusAndStateChanges(t *testing.T) {
	apiStatus := "ok"
	waCode := http.StatusOK

	webSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer webSrv.Close()

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"` + apiStatus + `","uptime_sec":42,"goroutines":12}`))
	}))
	defer apiSrv.Close()

	waSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/readyz" {
			t.Errorf("unexpected WA path: %s", r.URL.Path)
		}
		if r.Header.Get("X-Internal-Token") != "secret-tok" {
			t.Errorf("missing X-Internal-Token header")
		}
		w.WriteHeader(waCode)
	}))
	defer waSrv.Close()

	tgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/readyz" {
			t.Errorf("unexpected TG path: %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer tgSrv.Close()

	var broadcasted int
	prober := NewProber(Target{
		WebsiteURL:         webSrv.URL,
		APIInternalURL:     apiSrv.URL,
		WAInternalURL:      waSrv.URL,
		WAInternalToken:    "secret-tok",
		TelegramHealthURL:  tgSrv.URL,
		DatabaseConfigured: true,
		DatabaseCheck:      func(context.Context) error { return nil },
		EventBusConfigured: true,
		EventBusCheck:      func(context.Context) error { return nil },
		Timeout:            time.Second,
		OnSnapshot:         func(SystemSnapshot) { broadcasted++ },
	})

	snap1 := prober.ProbeOnce(context.Background())
	if snap1.OverallStatus != StatusOK {
		t.Fatalf("expected overall ok, got %s", snap1.OverallStatus)
	}
	if len(snap1.Changes) != 0 {
		t.Fatalf("expected no changes on initial probe, got %+v", snap1.Changes)
	}
	if broadcasted != 1 {
		t.Fatalf("expected 1 broadcast callback, got %d", broadcasted)
	}

	// Simulate WA going down and API degraded.
	apiStatus = "degraded"
	waCode = http.StatusServiceUnavailable
	snap2 := prober.ProbeOnce(context.Background())
	if snap2.OverallStatus != StatusDegraded {
		t.Fatalf("expected overall degraded, got %s", snap2.OverallStatus)
	}
	if len(snap2.Changes) != 2 {
		t.Fatalf("expected 2 state changes, got %+v", snap2.Changes)
	}
	if len(snap2.Incidents) != 2 {
		t.Fatalf("expected 2 recorded incidents, got %+v", snap2.Incidents)
	}
	if len(snap2.LatencyHistory["api"]) != 2 {
		t.Fatalf("expected 2 latency history samples for api, got %d", len(snap2.LatencyHistory["api"]))
	}

	// Verify DB failure marks database check down.
	proberFail := NewProber(Target{
		DatabaseConfigured: true,
		DatabaseCheck:      func(context.Context) error { return errors.New("conn refused") },
	})
	snapFail := proberFail.ProbeOnce(context.Background())
	if snapFail.OverallStatus != StatusDown {
		t.Fatalf("expected overall down when only DB configured and failing, got %s", snapFail.OverallStatus)
	}
}
