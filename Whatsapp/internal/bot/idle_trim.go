package bot

import "time"

// TrimIdleCaches releases expired per-session cache entries so quiet bots shrink
// back toward baseline RAM when an instance hosts thousands of sessions.
func (s *Service) TrimIdleCaches(now time.Time) {
	if s == nil {
		return
	}

	s.prot.mu.Lock()
	dedup := s.prot.dedup
	s.prot.mu.Unlock()
	if dedup != nil {
		dedup.PruneExpired(now)
	}

	s.cooldownMu.Lock()
	if s.cooldown != nil {
		c := s.cooldown
		c.mu.Lock()
		cutoff := now.Add(-10 * time.Minute)
		for k, ts := range c.lastUsed {
			if ts.Before(cutoff) {
				delete(c.lastUsed, k)
			}
		}
		if len(c.lastUsed) == 0 {
			s.cooldown = nil
		}
		c.mu.Unlock()
	}
	s.cooldownMu.Unlock()

	s.groupInfoMu.Lock()
	if len(s.groupInfoCache) > 0 {
		for k, entry := range s.groupInfoCache {
			if now.Sub(entry.fetchedAt) >= groupInfoCacheTTL {
				delete(s.groupInfoCache, k)
			}
		}
		if len(s.groupInfoCache) == 0 {
			s.groupInfoCache = nil
		}
	}
	s.groupInfoMu.Unlock()

	s.autoReplyMu.Lock()
	if len(s.autoReplyCache) > 0 {
		for k, entry := range s.autoReplyCache {
			if now.Sub(entry.fetchedAt) >= groupAutoReplyCacheTTL {
				delete(s.autoReplyCache, k)
			}
		}
		if len(s.autoReplyCache) == 0 {
			s.autoReplyCache = nil
		}
	}
	s.autoReplyMu.Unlock()

	s.modMu.Lock()
	if len(s.spamHits) > 0 {
		cutoff := now.Add(-2 * time.Minute)
		for k, hits := range s.spamHits {
			kept := pruneTimestamps(hits, cutoff)
			if len(kept) == 0 {
				delete(s.spamHits, k)
			} else {
				s.spamHits[k] = kept
			}
		}
		if len(s.spamHits) == 0 {
			s.spamHits = nil
		}
	}
	s.modMu.Unlock()
}
