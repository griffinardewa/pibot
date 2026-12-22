package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pibot/shared/core/bus"
	"pibot/shared/core/control"
	"pibot/shared/core/tenant"
	"pibot/shared/testkit"
)

func TestOrderAndVerifiedWebhookAPI(t *testing.T) {
	pool := testkit.Postgres(t)
	ctx := t.Context()
	_, err := pool.Exec(ctx, `INSERT INTO tenants(id,name,email) VALUES ('a','a','a@example.test'),('b','b','b@example.test');
 INSERT INTO bots(id,tenant_id,label) VALUES ('one','a','one'),('two','b','two')`)
	if err != nil {
		t.Fatal(err)
	}
	repo := tenant.NewPostgresRepository(pool)
	if err = repo.CreateWebSession(ctx, hashToken("checkout-test"), "a", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	mb := bus.NewMemoryBus()
	api := NewRouterWithOptions(RouterOptions{Pool: pool, Repo: repo, Control: control.NewService(repo, mb), Bus: mb, BillingSecret: "test-only-secret"})
	call := func(method, path, body, signature string, status int) map[string]any {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "checkout-test"})
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Pibot-Signature", signature)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s returned %d %s", method, path, w.Code, w.Body.String())
		}
		var result map[string]any
		if err = json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	call("GET", "/api/plans", "", "", 200)
	call("POST", "/api/orders/quote", `{"planCode":"pro30","sessionId":"two"}`, "", 404)
	order := call("POST", "/api/orders", `{"planCode":"pro30","sessionId":"one","idempotencyKey":"api"}`, "", 201)["order"].(map[string]any)
	id := order["id"].(string)
	call("GET", "/api/orders/"+id+"/payment", "", "", 200)
	body := `{"invoice_id":"` + id + `","event_id":"checkout-event","tenant_id":"a","plan":"pro30","status":"paid","amount":25000,"currency":"IDR"}`
	call("POST", "/api/billing/webhook", body, "invalid", 401)
	mac := hmac.New(sha256.New, []byte("test-only-secret"))
	mac.Write([]byte(body))
	sig := hex.EncodeToString(mac.Sum(nil))
	result := call("POST", "/api/billing/webhook", body, sig, 200)
	if result["applied"] != true {
		t.Fatalf("not applied: %v", result)
	}
	result = call("POST", "/api/billing/webhook", body, sig, 200)
	if result["duplicate"] != true {
		t.Fatalf("not deduplicated: %v", result)
	}
	result = call("GET", "/api/orders/"+id, "", "", 200)
	if result["order"].(map[string]any)["status"] != "paid" {
		t.Fatalf("not paid: %v", result)
	}
	b, err := repo.GetBot(ctx, "a", "one")
	if err != nil || b.Pool != "pro30" {
		t.Fatalf("not applied to bot: %+v %v", b, err)
	}
}
