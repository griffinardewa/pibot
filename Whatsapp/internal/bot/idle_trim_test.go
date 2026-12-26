package bot

import (
	"testing"
	"time"
)

func TestTrimIdleCachesReleasesExpiredEntries(t *testing.T) {
	svc := &Service{}
	dedup := svc.getDeduplicator()
	if dedup.SeenOrMark("chat1|user1|msg1") {
		t.Fatal("first mark should be false")
	}

	svc.getCooldownLimiter().Allow("user1", "sticker", time.Minute, time.Now().Add(-15*time.Minute))

	svc.groupInfoMu.Lock()
	svc.groupInfoCache = map[string]cachedGroupParticipants{
		"123@g.us": {fetchedAt: time.Now().Add(-2 * groupInfoCacheTTL)},
	}
	svc.groupInfoMu.Unlock()

	svc.autoReplyMu.Lock()
	svc.autoReplyCache = map[string]cachedGroupAutoReplies{
		"123@g.us": {fetchedAt: time.Now().Add(-2 * groupAutoReplyCacheTTL)},
	}
	svc.autoReplyMu.Unlock()

	svc.modMu.Lock()
	svc.spamHits = map[string][]time.Time{
		"123@g.us|user1": {time.Now().Add(-5 * time.Minute)},
	}
	svc.modMu.Unlock()

	svc.TrimIdleCaches(time.Now().Add(defaultDedupTTL + time.Second))

	if dedup.SeenOrMark("chat1|user1|msg1") {
		t.Fatal("expired dedup entry should have been pruned")
	}
	if svc.cooldown != nil {
		t.Fatal("expired cooldown limiter should be cleared")
	}
	if svc.groupInfoCache != nil {
		t.Fatal("expired groupInfoCache should be cleared")
	}
	if svc.autoReplyCache != nil {
		t.Fatal("expired autoReplyCache should be cleared")
	}
	if svc.spamHits != nil {
		t.Fatal("expired spamHits should be cleared")
	}
}
