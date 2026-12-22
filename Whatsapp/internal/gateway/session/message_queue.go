package session

import (
	"context"
	"log"
	"time"
)

// A fleet-wide poll avoids a permanent database polling goroutine for every active bot.
func (m *Manager) pollMessageJobs(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	workers := make(chan struct{}, 16)
	var nextCleanup time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if time.Now().After(nextCleanup) {
			nextCleanup = time.Now().Add(time.Hour)
			cleanupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			if err := m.messageStore.PruneExpiredMedia(cleanupCtx); err != nil {
				log.Printf("message media cleanup: %v", err)
			}
			cancel()
		}
		m.mu.RLock()
		ids := make([]string, 0, len(m.sessions))
		sessions := make(map[string]*managedSession, len(m.sessions))
		for id, ms := range m.sessions {
			if ms.svc.CanProcessMessages() && !ms.processingMessages.Load() {
				ids = append(ids, id)
				sessions[id] = ms
			}
		}
		m.mu.RUnlock()
		if len(ids) == 0 {
			continue
		}
		queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		due, err := m.messageStore.DueBots(queryCtx, ids)
		cancel()
		if err != nil {
			log.Printf("message queue poll: %v", err)
			continue
		}
		for _, id := range due {
			ms := sessions[id]
			if ms == nil || !ms.processingMessages.CompareAndSwap(false, true) {
				continue
			}
			select {
			case workers <- struct{}{}:
			default:
				ms.processingMessages.Store(false)
				continue
			}
			m.wg.Go(func() {
				defer func() { <-workers; ms.processingMessages.Store(false) }()
				if err := ms.svc.ProcessGroupActions(ms.ctx, 2); err != nil && ms.ctx.Err() == nil {
					log.Printf("group actions %s: %v", ms.botID, err)
				}
				if err := ms.svc.ProcessQueuedMessages(ms.ctx, 4); err != nil && ms.ctx.Err() == nil {
					log.Printf("message queue %s: %v", ms.botID, err)
				}
			})
		}
	}
}
