package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"pibot/whatsapp/internal/gateway/session"
	"strings"
	"testing"
)

func TestPairBridge(t *testing.T) {
	calls := 0
	h := pairHandler("test", func(context.Context, string, string, string) (string, error) { calls++; return "", session.ErrCapacity })
	for _, authorized := range []bool{false, true} {
		r := httptest.NewRequest(http.MethodPost, "/internal/pair", strings.NewReader(`{"tenant_id":"t","bot_id":"b"}`))
		if authorized {
			r.Header.Set("Authorization", "Bearer test")
		}
		w := httptest.NewRecorder()
		h(w, r)
		if !authorized && (w.Code != 401 || calls != 0) {
			t.Fatal("unauthorized request accepted")
		}
		if authorized && (w.Code != 429 || calls != 1 || w.Header().Get("Retry-After") == "") {
			t.Fatal("missing backpressure")
		}
	}
}
