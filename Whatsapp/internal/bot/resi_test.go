package bot

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNormalizeCourier(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{raw: "JNE", want: "jne"},
		{raw: "j&t", want: "jnt"},
		{raw: "Shopee-Express", want: "spx"},
		{raw: "IDExpress", want: "ide"},
		{raw: "SiCepat", want: "sicepat"},
		{raw: "customkurir", want: "customkurir"},
	}

	for _, tc := range tests {
		if got := normalizeCourier(tc.raw); got != tc.want {
			t.Fatalf("normalizeCourier(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestTrackResiWithMockServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("api_key") != "test-key" {
			t.Fatalf("unexpected api_key: %q", q.Get("api_key"))
		}
		if q.Get("courier") != "jne" || q.Get("awb") != "JP123456" {
			t.Fatalf("unexpected query: %v", q)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"status": 200,
			"message": "Successfully tracked package",
			"data": {
				"summary": {
					"awb": "JP123456",
					"courier": "JNE",
					"service": "REG",
					"status": "DELIVERED",
					"date": "2026-12-13 08:00:00"
				},
				"detail": {
					"origin": "JAKARTA",
					"destination": "BANDUNG",
					"receiver": "BUDI"
				},
				"history": [
					{"date": "2026-12-13 08:00", "desc": "Diterima oleh BUDI", "location": "BANDUNG"},
					{"date": "2026-12-12 20:00", "desc": "Dikirim dari hub", "location": "JAKARTA"}
				]
			}
		}`))
	}))
	defer srv.Close()

	got, err := trackResi(context.Background(), srv.Client(), srv.URL, "test-key", "jne", "JP123456")
	if err != nil {
		t.Fatalf("trackResi() unexpected error: %v", err)
	}

	for _, wantSub := range []string{"JNE (REG)", "JP123456", "DELIVERED", "JAKARTA -> BANDUNG", "BUDI", "Diterima oleh BUDI [BANDUNG]"} {
		if !strings.Contains(got, wantSub) {
			t.Fatalf("formatted resi output missing %q:\n%s", wantSub, got)
		}
	}
}

func TestTrackResiErrorResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"status":400,"message":"Data not found"}`))
	}))
	defer srv.Close()

	if _, err := trackResi(context.Background(), srv.Client(), srv.URL, "test-key", "jne", "INVALID"); err == nil {
		t.Fatal("expected error for 400 response")
	}
}

func TestResiTrackCache(t *testing.T) {
	var cache resiTrackCache
	cache.set("jne|123", "cached value")
	if v, ok := cache.get("jne|123"); !ok || v != "cached value" {
		t.Fatalf("cache.get() = (%q, %v), want cached value", v, ok)
	}
}
