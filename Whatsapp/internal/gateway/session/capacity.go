package session

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	sharedbot "pibot/shared/core/bot"
	"pibot/shared/core/bus"
	"pibot/shared/core/tenant"
	wabot "pibot/whatsapp/internal/bot"
)

var (
	ErrCapacity    = errors.New("kapasitas sesi atau antrean penautan penuh")
	ErrSessionBusy = errors.New("sesi sudah aktif atau sedang diproses")
)

type Capacity struct {
	wabot.WorkStatus
	LeaseLosses     uint64 `json:"leaseLosses"`
	RenewalFailures uint64 `json:"failedRenewalBatches"`
	Messages        int    `json:"activeMessages"`
	Media           int    `json:"activeMedia"`
	Groups          int    `json:"activeGroupSyncs"`
	MaxSessions     int    `json:"maxSessions"`
	Pairing         int    `json:"pairing"`
	PairingLimit    int    `json:"pairingLimit"`
	Queued          int    `json:"queued"`
	QueueLimit      int    `json:"queueLimit"`
	Rejected        uint64 `json:"rejected"`
	Resuming        bool   `json:"resuming"`
}

func (m *Manager) Capacity() Capacity {
	messages, media, groups := m.work.Active()
	return Capacity{
		WorkStatus:  m.work.Status(),
		LeaseLosses: m.lostLeases.Load(), RenewalFailures: m.failedRenewals.Load(),
		Messages: messages, Media: media, Groups: groups,
		MaxSessions: m.cfg.MaxSessions,
		Pairing:     len(m.pairSlots), PairingLimit: cap(m.pairSlots),
		Queued: len(m.waiting), QueueLimit: cap(m.waiting),
		Rejected: m.rejected.Load(), Resuming: m.resuming.Load(),
	}
}

func (m *Manager) reject() error {
	m.rejected.Add(1)
	return ErrCapacity
}

// A setup slot covers the database work and the first code, never the time
// the user spends scanning it. The session cap also covers unscanned codes.
func (m *Manager) acquirePairSlot(ctx context.Context) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := m.baseCtx.Err(); err != nil {
		return nil, err
	}
	release := sync.OnceFunc(func() { <-m.pairSlots })
	select {
	case m.pairSlots <- struct{}{}:
		return release, nil
	default:
	}
	select {
	case m.waiting <- struct{}{}:
		defer func() { <-m.waiting }()
	default:
		return nil, m.reject()
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-m.baseCtx.Done():
		return nil, m.baseCtx.Err()
	case m.pairSlots <- struct{}{}:
		return release, nil
	}
}

type botLock struct {
	gate chan struct{}
	refs int
}

// Keep a lock only while it has a holder or waiters. Duplicate HTTP requests
// waiting for the same bot can time out without starting another session.
func (m *Manager) lockBot(ctx context.Context, botID string) (func(), error) {
	m.botMu.Lock()
	l := m.botLocks[botID]
	if l == nil {
		l = &botLock{gate: make(chan struct{}, 1)}
		m.botLocks[botID] = l
	}
	l.refs++
	m.botMu.Unlock()
	unref := func() {
		m.botMu.Lock()
		l.refs--
		if l.refs == 0 {
			delete(m.botLocks, botID)
		}
		m.botMu.Unlock()
	}
	select {
	case <-ctx.Done():
		unref()
		return nil, ctx.Err()
	case l.gate <- struct{}{}:
		return sync.OnceFunc(func() { <-l.gate; unref() }), nil
	}
}

const resumePageSize = 500

// Never use updated_at or OFFSET as a cursor. Both can move under a live restore.
func (m *Manager) walkActive(ctx context.Context, visit func(tenant.Bot)) error {
	return m.walkCandidates(ctx, nil, visit)
}

func (m *Manager) walkCandidates(ctx context.Context, lookup bus.LeaseLookup, visit func(tenant.Bot)) error {
	var after string
	var workers sync.WaitGroup
	jobs := make(chan tenant.Bot)
	for range m.cfg.ResumeWorkers {
		workers.Go(func() {
			for b := range jobs {
				if ctx.Err() != nil {
					return
				}
				visit(b)
			}
		})
	}
	defer func() { close(jobs); workers.Wait() }()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		page, err := m.repo.ListActiveBotsAfter(ctx, after, resumePageSize)
		if err != nil {
			return fmt.Errorf("list active bots: %w", err)
		}
		var held map[string]bool
		if lookup != nil {
			ids := make([]string, 0, len(page))
			for _, b := range page {
				if m.current(b.ID) == nil {
					ids = append(ids, b.ID)
				}
			}
			held, err = lookup.HeldLeases(ctx, ids)
			if err != nil {
				return fmt.Errorf("check active leases: %w", err)
			}
		}
		for _, b := range page {
			if held[b.ID] || (lookup != nil && m.current(b.ID) != nil) {
				continue
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case jobs <- b:
			}
		}
		if len(page) < resumePageSize {
			return nil
		}
		next := page[len(page)-1].ID
		if next == after {
			return errors.New("active bot cursor did not advance")
		}
		after = next
	}
}

// Reconcile periodically to recover abandoned leases after a crash. A pairing
// request has a short-lived code and is resumed only on initial startup.
func (m *Manager) resumeLoop(ctx context.Context) {
	initial := true
	for ctx.Err() == nil {
		if !initial && m.ActiveCount() >= m.cfg.MaxSessions {
			select {
			case <-ctx.Done():
				return
			case <-m.recheck:
				continue
			case <-time.After(jitterDelay(m.leaseTTL / 3)):
				continue
			}
		}
		var skipped atomic.Int64
		m.resuming.Store(true)
		lookup, _ := m.lease.(bus.LeaseLookup)
		err := m.walkCandidates(ctx, lookup, func(b tenant.Bot) {
			if m.current(b.ID) != nil {
				return
			}
			pairing := b.Status == sharedbot.StatusPairing
			if pairing && !initial {
				return
			}
			if m.ActiveCount() >= m.cfg.MaxSessions {
				skipped.Add(1)
				return
			}
			_, err := m.start(ctx, b.TenantID, b.ID, pairing, "", true, nil)
			if errors.Is(err, ErrCapacity) {
				skipped.Add(1)
			} else if err != nil && !errors.Is(err, ErrSessionBusy) && ctx.Err() == nil {
				log.Printf("session manager: resume bot %s failed: %v", b.ID, err)
			}
		})
		m.resuming.Store(false)
		if ctx.Err() != nil {
			return
		}
		delay := m.leaseTTL / 3
		if err != nil {
			log.Printf("session manager: %v", err)
			delay = 5 * time.Second
		} else {
			initial = false
		}
		if n := skipped.Load(); n > 0 {
			log.Printf("session manager: %d candidates skipped at local capacity", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-m.recheck:
		case <-time.After(jitterDelay(delay)):
		}
	}
}

// Reconcile desired state even at full capacity so a lost Pub/Sub command cannot leave
// a paused or deleted tenant running indefinitely.
func (m *Manager) reconcileLoop(ctx context.Context) {
	var nextTrim time.Time
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-time.After(jitterDelay(30 * time.Second)):
		}
		m.reconcileLocal(ctx)
		if now := time.Now(); now.After(nextTrim) {
			nextTrim = now.Add(2 * time.Minute)
			m.trimIdleSessionCaches(now)
		}
	}
}

func (m *Manager) trimIdleSessionCaches(now time.Time) {
	m.mu.RLock()
	sessions := make([]*managedSession, 0, len(m.sessions))
	for _, ms := range m.sessions {
		sessions = append(sessions, ms)
	}
	m.mu.RUnlock()
	for _, ms := range sessions {
		if cache := ms.cachedStore.Load(); cache != nil {
			cache.TrimIdleCaches()
		}
		if ms.svc != nil {
			ms.svc.TrimIdleCaches(now)
		}
	}
}

func (m *Manager) reconcileLocal(ctx context.Context) {
	repo, ok := m.repo.(interface {
		ListBotSessionStates(context.Context, []string) ([]tenant.Bot, error)
	})
	if !ok {
		return
	}
	m.mu.RLock()
	sessions := make([]*managedSession, 0, len(m.sessions))
	for _, ms := range m.sessions {
		sessions = append(sessions, ms)
	}
	m.mu.RUnlock()
	for start := 0; start < len(sessions); start += resumePageSize {
		if ctx.Err() != nil {
			return
		}
		page := sessions[start:min(start+resumePageSize, len(sessions))]
		ids := make([]string, 0, len(page))
		for _, ms := range page {
			ids = append(ids, ms.botID)
		}
		checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		states, err := repo.ListBotSessionStates(checkCtx, ids)
		var revisions map[string]time.Time
		if err == nil {
			if reader, ok := m.repo.(interface {
				ListAccessPolicyRevisions(context.Context, []string) (map[string]time.Time, error)
			}); ok {
				revisions, _ = reader.ListAccessPolicyRevisions(checkCtx, ids)
			}
		}
		cancel()
		if err != nil {
			log.Printf("session manager: reconciliation failed: %v", err)
			return
		}
		byID := make(map[string]tenant.Bot, len(states))
		for _, b := range states {
			byID[b.ID] = b
		}
		for _, ms := range page {
			b := byID[ms.botID]
			if desiredSession(b, ms) {
				revision, hasRevision := revisions[b.ID]
				if guardChanged := ms.svc.PolicyNeedsRefresh(b); guardChanged || (hasRevision && !ms.svc.PolicyRevision().Equal(revision)) {
					m.reloadPolicy(ctx, b.ID)
				}
				continue
			}
			m.reconcileSession(ctx, ms)
		}
	}
}

func (m *Manager) reconcileSession(ctx context.Context, ms *managedSession) {
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	unlock, err := m.lockBot(checkCtx, ms.botID)
	if err != nil {
		return
	}
	defer unlock()
	if m.current(ms.botID) != ms {
		return
	}
	b, err := m.repo.GetBot(checkCtx, ms.tenantID, ms.botID)
	if err != nil && !errors.Is(err, tenant.ErrNotFound) {
		return
	}
	if err == nil && desiredSession(b, ms) {
		return
	}
	log.Printf("session %s: desired state changed; stopping stale session", ms.botID)
	if errors.Is(err, tenant.ErrNotFound) || (b.Status == sharedbot.StatusDisconnected && b.WAJID == "") {
		_ = m.logoutBot(checkCtx, sharedbot.Event{BotID: ms.botID, TenantID: ms.tenantID, DeviceJID: ms.deviceID()})
		return
	}
	m.stopBot(checkCtx, ms.botID)
}

func desiredSession(b tenant.Bot, ms *managedSession) bool {
	if b.TenantID != ms.tenantID {
		return false
	}
	if b.Status == sharedbot.StatusPairing {
		return ms.pairing.Load()
	}
	return (b.Status == sharedbot.StatusConnected || b.Status == sharedbot.StatusReconnecting) &&
		(b.DeviceJID == "" || ms.deviceID() == "" || b.DeviceJID == ms.deviceID())
}
