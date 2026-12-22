package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"pibot/shared/core/bus"
	"pibot/whatsapp/internal/config"
)

type unavailableLeases struct{ bus.LeaseManager }

func (unavailableLeases) RenewBatch(context.Context, []bus.Lease, time.Duration) (map[string]bool, error) {
	return nil, errors.New("simulated outage")
}

func TestRenewalOutageAndExpiry(t *testing.T) {
	m, _ := simulation(t, config.Config{})
	m.lease = unavailableLeases{m.lease}
	ctx := t.Context()
	if _, err := m.PairDirect(ctx, "tenant", "pending", ""); err != nil {
		t.Fatal(err)
	}
	ms := m.current("pending")
	m.renewDue(ctx, ms.renewAt)
	if m.current("pending") != ms || m.Capacity().RenewalFailures != 1 {
		t.Fatal("temporary outage discarded lease")
	}
	ms.expiresAt = time.Now().Add(time.Second)
	m.renewDue(ctx, ms.renewAt)
	if m.ActiveCount() != 0 || ms.ctx.Err() == nil || m.Capacity().LeaseLosses != 1 {
		t.Fatal("session still running near expiry")
	}
}

func TestRenewalRejectsStaleGeneration(t *testing.T) {
	m, _ := simulation(t, config.Config{})
	ctx := t.Context()
	if _, err := m.PairDirect(ctx, "tenant", "a", ""); err != nil {
		t.Fatal(err)
	}
	old := m.current("a")
	if err := m.lease.Release(ctx, "a", old.leaseToken); err != nil {
		t.Fatal(err)
	}
	replacement, ok, err := m.lease.Acquire(ctx, "a", "b", time.Minute)
	if err != nil || !ok {
		t.Fatal("replacement could not acquire")
	}
	m.renewDue(ctx, old.renewAt)
	m.Stop(ctx)
	if old.ctx.Err() == nil || m.Capacity().LeaseLosses != 1 {
		t.Fatal("lost lease was not retired")
	}
	if ok, err := m.lease.Renew(ctx, "a", replacement, time.Minute); !ok || err != nil {
		t.Fatal("replacement lost its lease")
	}
}
