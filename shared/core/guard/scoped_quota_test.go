package guard_test

import (
	"sync"
	"sync/atomic"
	"testing"

	"pibot/shared/core/guard"
	"pibot/shared/testkit"
)

func TestScopedQuotaIsAtomic(t *testing.T) {
	pool := testkit.Postgres(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `UPDATE plans SET daily_quota=5 WHERE id='free';
 INSERT INTO tenants(id,name,email) VALUES ('a','a','a@example.test'),('b','b','b@example.test');
 INSERT INTO bots(id,tenant_id,label) VALUES ('one','a','one'),('two','a','two'),('three','b','three')`); err != nil {
		t.Fatal(err)
	}
	ledger := guard.NewPostgresQuotaLedger(pool, 50, 0)
	limit := 2
	if err := ledger.SetUserQuota(ctx, "a", "one", "62812345", &limit); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var allowed atomic.Int32
	for range 10 {
		wg.Go(func() {
			_, ok, err := ledger.ConsumeScoped(ctx, "a", "one", "62812345", "free")
			if err != nil {
				t.Error(err)
			}
			if ok {
				allowed.Add(1)
			}
		})
	}
	wg.Wait()
	if allowed.Load() != 2 {
		t.Fatalf("override allowed %d", allowed.Load())
	}
	for range 3 {
		if _, ok, err := ledger.ConsumeScoped(ctx, "a", "two", "62812345", "free"); err != nil || !ok {
			t.Fatalf("other bot: %v %v", ok, err)
		}
	}
	if _, ok, err := ledger.ConsumeScoped(ctx, "a", "two", "62898765", "free"); err != nil || ok {
		t.Fatalf("tenant limit: %v %v", ok, err)
	}
	if _, ok, err := ledger.ConsumeScoped(ctx, "b", "three", "62812345", "free"); err != nil || !ok {
		t.Fatalf("tenant isolation: %v %v", ok, err)
	}
	usage, err := ledger.ScopedUsage(ctx, "a", "one", "62812345", "free")
	if err != nil || usage.User.Used != 2 || usage.Bot.Used != 2 || usage.Tenant.Used != 5 {
		t.Fatalf("usage: %+v %v", usage, err)
	}
}
