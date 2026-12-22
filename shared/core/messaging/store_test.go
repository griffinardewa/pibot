package messaging_test

import (
	"encoding/json"
	"errors"
	"pibot/shared/core/bus"
	"pibot/shared/core/messaging"
	"pibot/shared/core/tenant"
	"pibot/shared/testkit"
	"sync"
	"testing"
)

func TestPersistentMessageLifecycle(t *testing.T) {
	pool := testkit.Postgres(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `INSERT INTO tenants(id,name,email) VALUES ('a','a','a@example.test'),('b','b','b@example.test');INSERT INTO bots(id,tenant_id,label) VALUES ('one','a','one'),('two','b','two')`); err != nil {
		t.Fatal(err)
	}
	store := messaging.NewStore(pool, bus.NewMemoryBus())
	req := messaging.Request{TenantID: "a", BotID: "one", Target: "628111111111", Type: "text", Body: "hello", Source: "website", IdempotencyKey: "sample"}
	job, err := store.Enqueue(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	repeat, err := store.Enqueue(ctx, req)
	if err != nil || repeat.ID != job.ID {
		t.Fatalf("idempotency: %+v %v", repeat, err)
	}
	req.Body = "different"
	if _, err = store.Enqueue(ctx, req); !errors.Is(err, messaging.ErrConflict) {
		t.Fatalf("conflict: %v", err)
	}
	if _, err = store.GetJob(ctx, "b", "two", job.ID); !errors.Is(err, tenant.ErrNotFound) {
		t.Fatalf("tenant leak: %v", err)
	}
	paused := true
	if _, err = store.UpdateQueueSettings(ctx, "a", "one", messaging.QueuePatch{Paused: &paused}); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Claim(ctx, "a", "one", "lease"); !errors.Is(err, tenant.ErrNotFound) {
		t.Fatalf("paused claim: %v", err)
	}
	paused = false
	if _, err = store.UpdateQueueSettings(ctx, "a", "one", messaging.QueuePatch{Paused: &paused}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	claimed := make(chan messaging.Job, 2)
	failures := make(chan error, 2)
	for _, token := range []string{"lease-a", "lease-b"} {
		wg.Go(func() {
			item, err := store.Claim(ctx, "a", "one", token)
			if err != nil {
				failures <- err
				return
			}
			claimed <- item
		})
	}
	wg.Wait()
	close(claimed)
	close(failures)
	if len(claimed) != 1 {
		t.Fatalf("expected exactly one claim, got %d", len(claimed))
	}
	for err := range failures {
		if !errors.Is(err, tenant.ErrNotFound) {
			t.Fatal(err)
		}
	}
	item := <-claimed
	if _, err = store.Finish(ctx, item, messaging.Sent, ""); err != nil {
		t.Fatal(err)
	}
	if err = store.Receipt(ctx, "a", "one", item.Message.Target, item.Message.WAMessageID, item.Message.Target, messaging.Read); err != nil {
		t.Fatal(err)
	}
	if err = store.Receipt(ctx, "a", "one", item.Message.Target, item.Message.WAMessageID, item.Message.Target, messaging.Delivered); err != nil {
		t.Fatal(err)
	}
	msg, err := store.GetMessage(ctx, "a", "one", item.Message.ID)
	if err != nil || msg.Status != messaging.Read {
		t.Fatalf("receipt state: %+v %v", msg, err)
	}
	if _, err = store.Finish(ctx, item, messaging.Failed, "stale attempt"); !errors.Is(err, messaging.ErrJobState) {
		t.Fatalf("stale completion: %v", err)
	}
	req.IdempotencyKey = "second"
	second, err := store.Enqueue(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Claim(ctx, "a", "one", "lease-a"); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE bot_jobs SET claim_until=NOW()-INTERVAL '1 minute' WHERE id=$1`, second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Claim(ctx, "a", "one", "lease-b"); !errors.Is(err, tenant.ErrNotFound) {
		t.Fatalf("expired send should not be retried: %v", err)
	}
	state, err := store.GetJob(ctx, "a", "one", second.ID)
	if err != nil || state.State != messaging.Unknown {
		t.Fatalf("ambiguous state: %+v %v", state, err)
	}
	asset, err := store.SaveMedia(ctx, "a", "one", "test.txt", "text/plain", []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.GetMedia(ctx, "b", "two", asset.ID); !errors.Is(err, tenant.ErrNotFound) {
		t.Fatalf("media tenant leak: %v", err)
	}
	payload, _ := json.Marshal(messaging.Payload{AssetID: asset.ID, MediaType: "document"})
	mediaJob, err := store.Enqueue(ctx, messaging.Request{TenantID: "a", BotID: "one", Target: "628111111111", Type: "media", Source: "website", Payload: payload, IdempotencyKey: "media"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE bot_media_assets SET expires_at=NOW()-INTERVAL '1 hour' WHERE id=$1`, asset.ID); err != nil {
		t.Fatal(err)
	}
	if err = store.PruneExpiredMedia(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = store.GetMedia(ctx, "a", "one", asset.ID); err != nil {
		t.Fatalf("queued asset pruned: %v", err)
	}
	if _, err = store.ChangePendingJob(ctx, "a", "one", mediaJob.ID, "cancel"); err != nil {
		t.Fatal(err)
	}
	if err = store.PruneExpiredMedia(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = store.GetMedia(ctx, "a", "one", asset.ID); !errors.Is(err, tenant.ErrNotFound) {
		t.Fatalf("expired asset not cleaned: %v", err)
	}
	if err = store.Receipt(ctx, "a", "one", second.Message.Target, second.Message.WAMessageID, second.Message.Target, messaging.Delivered); err != nil {
		t.Fatal(err)
	}
	state, err = store.GetJob(ctx, "a", "one", second.ID)
	if err != nil || state.State != messaging.Sent || state.Message.Status != messaging.Delivered {
		t.Fatalf("late receipt: %+v %v", state, err)
	}
}
