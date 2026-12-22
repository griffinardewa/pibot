package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pibot/shared/core/bot"
	"pibot/shared/core/bus"
	"pibot/shared/core/control"
	"pibot/shared/core/messaging"
	"pibot/shared/core/tenant"
	"pibot/shared/testkit"
)

func TestMessageAPIUsesPersistentQueue(t *testing.T) {
	pool := testkit.Postgres(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `INSERT INTO tenants(id,name,email) VALUES ('a','a','a@example.test'),('b','b','b@example.test')`); err != nil {
		t.Fatal(err)
	}
	repo := tenant.NewPostgresRepository(pool)
	for _, id := range []string{"a", "b"} {
		instance := tenant.Bot{ID: id, TenantID: id, Label: id, Status: bot.StatusConnected, WAJID: "62812345678" + map[string]string{"a": "1", "b": "2"}[id] + "@s.whatsapp.net"}
		if err := repo.CreateBot(ctx, instance, tenant.AccessPolicy{BotID: id, TenantID: id, GroupEnabled: true, PublicFeatures: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.CreateWebSession(ctx, hashToken("queue-test"), "a", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	mb := bus.NewMemoryBus()
	api := NewRouterWithOptions(RouterOptions{Pool: pool, Repo: repo, Control: control.NewService(repo, mb), Bus: mb})
	call := func(method, path, body string, status int) map[string]any {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "queue-test"})
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		var result map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	created := call(http.MethodPost, "/api/bots/a/messages", `{"type":"text","target":"628123456789","text":"from API","idempotencyKey":"api-test"}`, http.StatusAccepted)
	if created["status"] != "queued" {
		t.Fatalf("unexpected enqueue result: %v", created)
	}
	id := created["jobId"].(string)
	call(http.MethodGet, "/api/bots/b/jobs/"+id, "", http.StatusForbidden)
	store := messaging.NewStore(pool, mb)
	job, err := store.Claim(ctx, "a", "a", "test-lease")
	if err != nil {
		t.Fatal(err)
	}
	if job.ID != id || job.Message.Body != "from API" {
		t.Fatalf("incorrect worker job: %+v", job)
	}
	if _, err = store.Finish(context.Background(), job, messaging.Sent, ""); err != nil {
		t.Fatal(err)
	}
	resp := call(http.MethodGet, "/api/bots/a/jobs/"+id, "", http.StatusOK)
	if resp["job"].(map[string]any)["status"] != "sent" {
		t.Fatalf("website did not see send result: %v", resp)
	}
}
