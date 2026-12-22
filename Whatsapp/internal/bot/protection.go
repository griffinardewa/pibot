package bot

import (
	"context"
	"sync"
	"time"

	"go.mau.fi/whatsmeow/types/events"

	coreanalytics "pibot/shared/core/analytics"
	coreguard "pibot/shared/core/guard"
)

const (
	defaultDedupTTL        = 5 * time.Minute
	defaultDedupMaxEntries = 10000
	defaultOutMaxHits      = 20
	defaultOutWindow       = 10 * time.Second
	defaultFreeDailyQuota  = 50
)

type protectionState struct {
	mu             sync.Mutex
	dedup          *coreguard.Deduplicator
	bans           *coreguard.BanRegistry
	quota          *coreguard.QuotaLedger
	outLimiter     *coreguard.RateLimiter
	commandLimiter *coreguard.RateLimiter
	analytics      *coreanalytics.Tracker
}

func (s *Service) getDeduplicator() *coreguard.Deduplicator {
	s.prot.mu.Lock()
	defer s.prot.mu.Unlock()
	if s.prot.dedup == nil {
		s.prot.dedup = coreguard.NewDeduplicator(defaultDedupTTL, defaultDedupMaxEntries)
	}
	return s.prot.dedup
}

func (s *Service) getBanRegistry() *coreguard.BanRegistry {
	s.prot.mu.Lock()
	defer s.prot.mu.Unlock()
	if s.prot.bans == nil {
		s.prot.bans = coreguard.NewBanRegistry()
	}
	return s.prot.bans
}

func (s *Service) getQuotaLedger() *coreguard.QuotaLedger {
	s.prot.mu.Lock()
	defer s.prot.mu.Unlock()
	if s.prot.quota == nil {
		s.prot.quota = coreguard.NewQuotaLedger(defaultFreeDailyQuota, 0)
	}
	return s.prot.quota
}

func (s *Service) getOutLimiter() *coreguard.RateLimiter {
	s.prot.mu.Lock()
	defer s.prot.mu.Unlock()
	if s.prot.outLimiter == nil {
		s.prot.outLimiter = coreguard.NewRateLimiter(defaultOutMaxHits, defaultOutWindow)
	}
	return s.prot.outLimiter
}

func (s *Service) getCommandLimiter() *coreguard.RateLimiter {
	s.prot.mu.Lock()
	defer s.prot.mu.Unlock()
	if s.prot.commandLimiter == nil {
		s.prot.commandLimiter = coreguard.NewRateLimiter(30, time.Minute)
	}
	return s.prot.commandLimiter
}

func (s *Service) getAnalytics() *coreanalytics.Tracker {
	s.prot.mu.Lock()
	defer s.prot.mu.Unlock()
	if s.prot.analytics == nil {
		s.prot.analytics = coreanalytics.NewTracker()
	}
	return s.prot.analytics
}

// SetSharedProtection injects shared PostgreSQL-backed BanRegistry, QuotaLedger, and Tracker instances.
func (s *Service) SetSharedProtection(bans *coreguard.BanRegistry, quota *coreguard.QuotaLedger, analytics *coreanalytics.Tracker) {
	s.prot.mu.Lock()
	defer s.prot.mu.Unlock()
	if bans != nil {
		s.prot.bans = bans
	}
	if quota != nil {
		s.prot.quota = quota
	}
	if analytics != nil {
		s.prot.analytics = analytics
	}
}

func (s *Service) isEventBanned(ctx context.Context, evt *events.Message) bool {
	return s.isSenderBanned(evt, s.resolveSenderJID(ctx, evt))
}

func (s *Service) isSenderBanned(evt *events.Message, sender string) bool {
	if evt == nil {
		return false
	}
	bans := s.getBanRegistry()
	if banned, _, _ := bans.IsBanned(s.tenantID); banned {
		return true
	}
	if banned, _, _ := bans.IsBanned(sender); banned {
		return true
	}
	if s.allowSensitiveSender(evt, sender) == nil {
		return false
	}
	if banned, _, _ := bans.IsBannedForBot(s.botID, evt.Info.Sender.String()); banned {
		return true
	}
	if banned, _, _ := bans.IsBannedForBot(s.botID, evt.Info.Chat.String()); banned {
		return true
	}
	if sender != "" && sender != evt.Info.Sender.String() && sender != evt.Info.Chat.String() {
		if banned, _, _ := bans.IsBannedForBot(s.botID, sender); banned {
			return true
		}
	}
	return false
}

func (s *Service) currentPlanName() string {
	guard := s.currentGuard()
	if guard == nil || guard.Bot.Pool == "" {
		return "free"
	}
	return guard.Bot.Pool
}
