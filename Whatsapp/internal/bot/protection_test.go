package bot

import (
	"context"
	"testing"
)

func TestServiceProtectionHelpers(t *testing.T) {
	svc := &Service{}

	if svc.getDeduplicator().SeenOrMark("wamid-1") {
		t.Fatal("first message ID should not be marked duplicate")
	}
	if !svc.getDeduplicator().SeenOrMark("wamid-1") {
		t.Fatal("replayed message ID should be marked duplicate")
	}

	svc.getBanRegistry().Ban("628999000", "spam", 0)
	if banned, _, _ := svc.getBanRegistry().IsBanned("628999000@s.whatsapp.net"); !banned {
		t.Fatal("expected normalized JID to be banned")
	}
	if !svc.getBanRegistry().Unban("628999000") {
		t.Fatal("expected Unban to succeed")
	}

	if err := svc.getOutLimiter().Wait(context.Background(), "chat-1"); err != nil {
		t.Fatalf("outLimiter.Wait() unexpected error: %v", err)
	}

	if _, limit, ok := svc.getQuotaLedger().Consume("628111", svc.currentPlanName()); !ok || limit != defaultFreeDailyQuota {
		t.Fatalf("expected free quota limit %d and allowed=true, got limit=%d ok=%v", defaultFreeDailyQuota, limit, ok)
	}
}
