package bus

import (
	"context"
	"testing"
	"time"

	"pibot/shared/core/bot"
)

func TestMemoryBusLeaseAndPubSub(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	mb := NewMemoryBus()

	tok1, ok, err := mb.Acquire(ctx, "bot-1", "inst-1", 2*time.Second)
	if err != nil || !ok || tok1 == "" {
		t.Fatalf("expected first acquire to succeed, ok=%v err=%v", ok, err)
	}

	// Second instance cannot acquire while lease is active.
	_, ok2, err := mb.Acquire(ctx, "bot-1", "inst-2", 2*time.Second)
	if err != nil || ok2 {
		t.Fatalf("expected second acquire to be denied, ok=%v err=%v", ok2, err)
	}

	if renewed, err := mb.Renew(ctx, "bot-1", tok1, 2*time.Second); err != nil || !renewed {
		t.Fatalf("expected renew to succeed, renewed=%v err=%v", renewed, err)
	}

	if err := mb.Release(ctx, "bot-1", tok1); err != nil {
		t.Fatalf("release error: %v", err)
	}

	tok2, ok3, err := mb.Acquire(ctx, "bot-1", "inst-2", 2*time.Second)
	if err != nil || !ok3 || tok2 == "" {
		t.Fatalf("expected acquire after release to succeed, ok=%v err=%v", ok3, err)
	}

	ch, cancel, err := mb.SubscribeEvents(ctx)
	if err != nil {
		t.Fatalf("subscribe error: %v", err)
	}
	defer cancel()

	want := bot.Event{Version: 1, Type: bot.EventQRCode, TenantID: "t1", BotID: "bot-1", QRCode: "qr-abc"}
	if err := mb.PublishEvent(ctx, want); err != nil {
		t.Fatalf("publish error: %v", err)
	}

	select {
	case got := <-ch:
		if got.QRCode != want.QRCode || got.BotID != want.BotID {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for event")
	}
}
