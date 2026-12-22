package guard

import (
	"context"
	"testing"
	"time"
)

func TestDeduplicator(t *testing.T) {
	d := NewDeduplicator(50*time.Millisecond, 100)
	if d.SeenOrMark("msg-1") {
		t.Fatal("first SeenOrMark should be false")
	}
	if !d.SeenOrMark("msg-1") {
		t.Fatal("second SeenOrMark within TTL should be true")
	}
	time.Sleep(60 * time.Millisecond)
	if d.SeenOrMark("msg-1") {
		t.Fatal("SeenOrMark after TTL should be false")
	}
}

func TestRateLimiterAllowAndWait(t *testing.T) {
	rl := NewRateLimiter(2, 60*time.Millisecond)
	if ok, _ := rl.Allow("chat-1"); !ok {
		t.Fatal("first hit should be allowed")
	}
	if ok, _ := rl.Allow("chat-1"); !ok {
		t.Fatal("second hit should be allowed")
	}
	if ok, retry := rl.Allow("chat-1"); ok || retry <= 0 {
		t.Fatalf("third hit should be throttled, got ok=%v retry=%v", ok, retry)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := rl.Wait(ctx, "chat-1"); err != nil {
		t.Fatalf("Wait() failed: %v", err)
	}
}

func TestRateLimiterRemovesExpiredKeysAndHonorsCancellation(t *testing.T) {
	rl := NewRateLimiter(2, time.Second)
	rl.buckets["expired"] = []time.Time{time.Now().Add(-time.Minute)}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := rl.Wait(ctx, "new"); err != context.Canceled {
		t.Fatalf("canceled wait: %v", err)
	}
	if _, exists := rl.buckets["new"]; exists {
		t.Fatal("canceled wait consumed quota")
	}
	rl.Allow("active")
	if _, exists := rl.buckets["expired"]; exists {
		t.Fatal("expired key was not cleaned up")
	}
}

func TestBanRegistry(t *testing.T) {
	b := NewBanRegistry()
	b.Ban("628123456789@s.whatsapp.net", "spam", 50*time.Millisecond)

	banned, reason, _ := b.IsBanned("628123456789")
	if !banned || reason != "spam" {
		t.Fatalf("expected banned=true reason=spam, got banned=%v reason=%q", banned, reason)
	}
	if len(b.ListActive()) != 1 {
		t.Fatalf("expected 1 active ban, got %d", len(b.ListActive()))
	}

	time.Sleep(60 * time.Millisecond)
	if banned, _, _ := b.IsBanned("628123456789"); banned {
		t.Fatal("expected temporary ban to expire")
	}

	b.Ban("1203630001@g.us", "abuse", 0)
	if banned, _, _ := b.IsBanned("1203630001@g.us"); !banned {
		t.Fatal("expected group permanent ban to be active")
	}
	if !b.Unban("1203630001@g.us") {
		t.Fatal("expected Unban to return true")
	}

	// Owner-scoped bans must not leak to other bots.
	b.BanForBot("bot-a", "628555000@s.whatsapp.net", "spam", 0)
	if banned, _, _ := b.IsBannedForBot("bot-a", "628555000@s.whatsapp.net"); !banned {
		t.Fatal("expected bot-a ban to be active")
	}
	if banned, _, _ := b.IsBannedForBot("bot-b", "628555000@s.whatsapp.net"); banned {
		t.Fatal("expected bot-a ban NOT to affect bot-b")
	}
	if !b.UnbanForBot("bot-a", "628555000") {
		t.Fatal("expected UnbanForBot to return true")
	}

	// Global platform ban applies to every bot.
	b.Ban("628777000", "platform abuse", 0)
	if banned, _, _ := b.IsBannedForBot("bot-b", "628777000@s.whatsapp.net"); !banned {
		t.Fatal("expected global ban to apply to bot-b")
	}
}

func TestQuotaLedger(t *testing.T) {
	q := NewQuotaLedger(2, 0)
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	q.nowFn = func() time.Time { return now }

	if rem, lim, ok := q.Consume("user-1", "free"); !ok || rem != 1 || lim != 2 {
		t.Fatalf("1st free consume = (%d, %d, %v), want (1, 2, true)", rem, lim, ok)
	}
	if rem, lim, ok := q.Consume("user-1", "free"); !ok || rem != 0 || lim != 2 {
		t.Fatalf("2nd free consume = (%d, %d, %v), want (0, 2, true)", rem, lim, ok)
	}
	if _, _, ok := q.Consume("user-1", "free"); ok {
		t.Fatal("3rd free consume should be rejected")
	}

	// Paid plans (including website plan codes like pro30 and max30) are unlimited.
	for _, plan := range []string{"paid", "premium", "pro", "pro30", "max", "max30"} {
		if rem, _, ok := q.Consume("user-"+plan, plan); !ok || rem != -1 {
			t.Fatalf("%s consume = (%d, %v), want (-1, true)", plan, rem, ok)
		}
	}

	// Next day resets quota.
	now = now.Add(24 * time.Hour)
	if rem, _, ok := q.Consume("user-1", "free"); !ok || rem != 1 {
		t.Fatalf("next day consume = (%d, %v), want (1, true)", rem, ok)
	}
}

func TestQuotaTracksTenantOnlyOnSuccessfulConsume(t *testing.T) {
	q := NewQuotaLedger(2, 0)
	for range 2 {
		if _, _, ok := q.ConsumeTracked("user", "tenant", "free"); !ok {
			t.Fatal("user should have quota")
		}
	}
	if _, _, ok := q.ConsumeTracked("user", "tenant", "free"); ok {
		t.Fatal("user limit was bypassed")
	}
	if _, _, ok := q.ConsumeTracked("other", "tenant", "free"); !ok {
		t.Fatal("tracking cap must not affect another user's personal quota")
	}
	if used, _ := q.Usage("tenant", "free"); used != 2 {
		t.Fatalf("tenant usage=%d, want 2", used)
	}
	q.ConsumeTracked("same@s.whatsapp.net", "same", "paid")
	if used, _ := q.Usage("same", "paid"); used != 1 {
		t.Fatalf("normalized duplicate subject counted %d times", used)
	}
}
