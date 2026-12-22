package messaging_test

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pibot/shared/core/bus"
	"pibot/shared/core/messaging"
	"pibot/shared/core/tenant"
	"pibot/shared/testkit"
)

func TestGroupActionLifecycle(t *testing.T) {
	pool := testkit.Postgres(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `INSERT INTO tenants(id,name,email) VALUES('a','a','a@example.test'),('b','b','b@example.test');
 INSERT INTO bots(id,tenant_id,label) VALUES('one','a','one'),('two','b','two');
 INSERT INTO bot_groups(bot_id,tenant_id,group_jid,registered,active) VALUES('one','a','123456@g.us',TRUE,TRUE),('two','b','654321@g.us',TRUE,TRUE)`); err != nil {
		t.Fatal(err)
	}
	store := messaging.NewStore(pool, bus.NewMemoryBus())
	input := messaging.GroupActionInput{Action: "reset_invite", IdempotencyKey: "same"}
	action, err := store.CreateGroupAction(ctx, "a", "one", "123456@g.us", "website", "a", input)
	if err != nil || action.Status != "queued" {
		t.Fatalf("create: %+v %v", action, err)
	}
	again, err := store.CreateGroupAction(ctx, "a", "one", "123456@g.us", "website", "a", input)
	if err != nil || again.ID != action.ID {
		t.Fatalf("idempotency: %+v %v", again, err)
	}
	input.Action = "close"
	if _, err = store.CreateGroupAction(ctx, "a", "one", "123456@g.us", "website", "a", input); !errors.Is(err, messaging.ErrConflict) {
		t.Fatalf("conflict: %v", err)
	}
	if _, err = store.GetGroupAction(ctx, "b", "two", action.ID); !errors.Is(err, tenant.ErrNotFound) {
		t.Fatalf("isolation: %v", err)
	}
	var wg sync.WaitGroup
	var claims atomic.Int32
	for range 2 {
		wg.Go(func() {
			a, err := store.ClaimGroupAction(ctx, "a", "one", "lease-token")
			if err == nil {
				if a.ID != action.ID {
					t.Error("wrong claim")
				}
				claims.Add(1)
			} else if !errors.Is(err, tenant.ErrNotFound) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if claims.Load() != 1 {
		t.Fatalf("claims=%d", claims.Load())
	}
	action, err = store.GetGroupAction(ctx, "a", "one", action.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished, err := store.FinishGroupAction(ctx, action, messaging.Unknown, nil, "transport interrupted")
	if err != nil || finished.Status != "unknown" {
		t.Fatalf("finish: %+v %v", finished, err)
	}
	schedule, err := store.CreateGroupSchedule(ctx, "a", "one", "123456@g.us", "website", "a", messaging.GroupScheduleInput{Action: "open", Time: "1m", Frequency: "daily"})
	if err != nil {
		t.Fatal(err)
	}
	now := schedule.NextRunAt.Add(time.Second)
	if n, err := store.RunDueGroupSchedules(ctx, now, 10); err != nil || n != 1 {
		t.Fatalf("run %d %v", n, err)
	}
	if n, err := store.RunDueGroupSchedules(ctx, now, 10); err != nil || n != 0 {
		t.Fatalf("duplicate %d %v", n, err)
	}
	items, err := store.ListGroupActions(ctx, "a", "one", "123456@g.us")
	if err != nil || len(items) != 2 || items[0].ScheduleID != schedule.ID {
		t.Fatalf("history: %+v %v", items, err)
	}
	if err = store.CancelGroupSchedule(ctx, "a", "one", "123456@g.us", schedule.ID, ""); err != nil {
		t.Fatal(err)
	}
	item, err := store.GetGroupAction(ctx, "a", "one", items[0].ID)
	if err != nil || item.Status != "canceled" {
		t.Fatalf("cancellation: %+v %v", item, err)
	}
}
