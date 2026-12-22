package bus

import (
	"context"
	"fmt"
	"os"
	"pibot/shared/core/bot"
	"testing"
	"time"
)

func TestRedisLeaseAndCommands(t *testing.T) {
	addr := os.Getenv("PIBOT_TEST_REDIS")
	if addr == "" {
		t.Skip("set PIBOT_TEST_REDIS to a dedicated test Redis address")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	newBus := func() *RedisBus {
		cli, err := NewRedisClient("", addr, "")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cli.Close() })
		return NewRedisBus(cli)
	}
	a, b := newBus(), newBus()
	prefix := fmt.Sprintf("test-%d-", time.Now().UnixNano())
	var leases []Lease
	var ids []string
	for i := range 256 {
		id := fmt.Sprintf("%s%d", prefix, i)
		token, ok, err := a.Acquire(ctx, id, "a", time.Minute)
		if err != nil || !ok {
			t.Fatalf("acquire %d: %v", i, err)
		}
		ids = append(ids, id)
		leases = append(leases, Lease{id, token})
		defer a.Release(ctx, id, token)
	}
	if _, ok, err := b.Acquire(ctx, ids[0], "b", time.Minute); err != nil || ok {
		t.Fatalf("duplicate acquisition %v", err)
	}
	if err := a.Release(ctx, ids[0], leases[0].Token); err != nil {
		t.Fatal(err)
	}
	replacement, ok, err := b.Acquire(ctx, ids[0], "b", time.Minute)
	if err != nil || !ok {
		t.Fatal(err)
	}
	defer b.Release(ctx, ids[0], replacement)
	renewed, err := a.RenewBatch(ctx, leases, 2*time.Minute)
	if err != nil || len(renewed) != 255 || renewed[ids[0]] {
		t.Fatalf("renewed=%d, err=%v", len(renewed), err)
	}
	if err = a.Release(ctx, ids[0], leases[0].Token); err != nil {
		t.Fatal(err)
	}
	if ok, err = b.Renew(ctx, ids[0], replacement, time.Minute); err != nil || !ok {
		t.Fatal("old token released replacement")
	}
	held, err := a.HeldLeases(ctx, append(ids, prefix+"missing"))
	if err != nil || len(held) != 256 || held[prefix+"missing"] {
		t.Fatalf("held=%d, err=%v", len(held), err)
	}
	ch, stop, err := b.SubscribeCommands(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	for i := range 1000 {
		if err := a.PublishCommand(ctx, bot.Event{BotID: fmt.Sprint(prefix, i), Command: "simulation"}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 1000 {
		select {
		case cmd := <-ch:
			if cmd.BotID != fmt.Sprint(prefix, i) {
				t.Fatalf("out of order at %d", i)
			}
		case <-ctx.Done():
			t.Fatalf("only %d commands", i)
		}
	}
}
