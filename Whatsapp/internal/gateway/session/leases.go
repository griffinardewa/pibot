package session

import (
	"context"
	"log"
	"slices"
	"sync"
	"time"

	"pibot/shared/core/bus"
)

const leaseBatchSize = 256

// One scheduler for the process. Every round has a common deadline so a
// database outage cannot cost one full timeout per batch.
func (m *Manager) renewLoop(ctx context.Context) {
	ticker := time.NewTicker(min(time.Second, m.leaseTTL/12))
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.renewDue(ctx, time.Now())
		}
	}
}

func (m *Manager) renewDue(ctx context.Context, now time.Time) {
	var due []*managedSession
	m.mu.RLock()
	for _, ms := range m.sessions {
		if !now.Before(ms.renewAt) {
			due = append(due, ms)
		}
	}
	m.mu.RUnlock()
	if len(due) == 0 {
		return
	}
	timeout := min(5*time.Second, m.leaseTTL/6)
	deadline, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	margin := min(3*time.Second, m.leaseTTL/10)
	var lost []*managedSession
	defer func() {
		if len(lost) > 0 {
			m.retireLost(lost)
		}
	}()
	for group := range slices.Chunk(due, leaseBatchSize) {
		if ctx.Err() != nil {
			return
		}
		leases := make([]bus.Lease, len(group))
		for i, ms := range group {
			leases[i] = bus.Lease{BotID: ms.botID, Token: ms.leaseToken}
		}
		renewed, err := m.renewBatch(deadline, leases)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			m.failedRenewals.Add(1)
			log.Printf("session manager: failed to renew %d leases: %v", len(group), err)
		}
		for _, ms := range group {
			if err == nil && renewed[ms.botID] {
				ms.renewAt = now.Add(m.leaseTTL / 3)
				ms.expiresAt = now.Add(m.leaseTTL)
			} else if err != nil && time.Until(ms.expiresAt) > timeout+margin {
				ms.renewAt = now.Add(min(2*time.Second, m.leaseTTL/12))
			} else {
				m.mu.Lock()
				if m.sessions[ms.botID] == ms {
					delete(m.sessions, ms.botID)
					if cache:=ms.cachedStore.Load();cache!=nil {
						cache.Abandon()
					}
					ms.cancel()
					lost = append(lost, ms)
				}
				m.mu.Unlock()
			}
		}
	}
}

func (m *Manager) renewBatch(ctx context.Context, leases []bus.Lease) (map[string]bool, error) {
	if batch, ok := m.lease.(bus.BatchLeaseManager); ok {
		return batch.RenewBatch(ctx, leases, m.leaseTTL)
	}
	renewed := make(map[string]bool, len(leases))
	for _, l := range leases {
		ok, err := m.lease.Renew(ctx, l.BotID, l.Token, m.leaseTTL)
		if err != nil {
			return nil, err
		}
		renewed[l.BotID] = ok
	}
	return renewed, nil
}

// During a Redis outage many sessions can lose ownership at once. Cancel
// them immediately above, then bound cleanup and coalesce recovery scans.
func (m *Manager) retireLost(lost []*managedSession) {
	m.lostLeases.Add(uint64(len(lost)))
	log.Printf("session manager: stopping %d sessions after lease loss", len(lost))
	m.wg.Go(func() {
		jobs := make(chan *managedSession, len(lost))
		for _, ms := range lost {
			jobs <- ms
		}
		close(jobs)
		var workers sync.WaitGroup
		for range min(m.cfg.ResumeWorkers, len(lost)) {
			workers.Go(func() {
				for ms := range jobs {
					// Do not write stale cache contents or release another
					// instance's lease after ownership is lost.
					ms.svc.Client().Disconnect()
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					ms.svc.Stop(ctx)
					if cache:=ms.cachedStore.Load();cache!=nil {
						cache.Stop(ctx, true)
					}
					cancel()
				}
			})
		}
		workers.Wait()
		select {
		case <-m.baseCtx.Done():
			return
		case <-time.After(jitterDelay(2 * time.Second)):
			select {
			case m.recheck <- struct{}{}:
			default:
			}
		}
	})
}
