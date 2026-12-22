package bus

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"pibot/shared/core/bot"
)

// MemoryBus is an in-memory EventBus and LeaseManager for unit tests and single-process verification.
type MemoryBus struct {
	mu          sync.RWMutex
	eventSubs   map[int]chan bot.Event
	commandSubs map[int]chan bot.Event
	nextSubID   int

	leaseMu sync.Mutex
	leases  map[string]memoryLease
	seq     atomic.Uint64
}

type memoryLease struct {
	token     string
	expiresAt time.Time
}

// NewMemoryBus creates an in-memory EventBus and LeaseManager.
func NewMemoryBus() *MemoryBus {
	return &MemoryBus{
		eventSubs:   make(map[int]chan bot.Event),
		commandSubs: make(map[int]chan bot.Event),
		leases:      make(map[string]memoryLease),
	}
}

func (m *MemoryBus) PublishEvent(_ context.Context, evt bot.Event) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, ch := range m.eventSubs {
		select {
		case ch <- evt:
		default:
		}
	}
	return nil
}

func (m *MemoryBus) SubscribeEvents(_ context.Context) (<-chan bot.Event, func(), error) {
	return m.subscribe(&m.eventSubs)
}

func (m *MemoryBus) PublishCommand(_ context.Context, cmd bot.Event) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, ch := range m.commandSubs {
		select {
		case ch <- cmd:
		default:
		}
	}
	return nil
}

func (m *MemoryBus) SubscribeCommands(_ context.Context) (<-chan bot.Event, func(), error) {
	return m.subscribe(&m.commandSubs)
}

func (m *MemoryBus) subscribe(target *map[int]chan bot.Event) (<-chan bot.Event, func(), error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextSubID++
	id := m.nextSubID
	ch := make(chan bot.Event, 64)
	(*target)[id] = ch
	cancel := func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if existing, ok := (*target)[id]; ok {
			delete(*target, id)
			close(existing)
		}
	}
	return ch, cancel, nil
}

func (m *MemoryBus) Acquire(_ context.Context, botID, instanceID string, ttl time.Duration) (string, bool, error) {
	m.leaseMu.Lock()
	defer m.leaseMu.Unlock()

	now := time.Now()
	if cur, ok := m.leases[botID]; ok && cur.expiresAt.After(now) {
		return "", false, nil
	}
	token := fmt.Sprintf("%s-%d", instanceID, m.seq.Add(1))
	m.leases[botID] = memoryLease{
		token:     token,
		expiresAt: now.Add(ttl),
	}
	return token, true, nil
}

func (m *MemoryBus) Renew(_ context.Context, botID, token string, ttl time.Duration) (bool, error) {
	m.leaseMu.Lock()
	defer m.leaseMu.Unlock()

	cur, ok := m.leases[botID]
	if !ok || cur.token != token || cur.expiresAt.Before(time.Now()) {
		return false, nil
	}
	cur.expiresAt = time.Now().Add(ttl)
	m.leases[botID] = cur
	return true, nil
}

func (m *MemoryBus) Release(_ context.Context, botID, token string) error {
	m.leaseMu.Lock()
	defer m.leaseMu.Unlock()

	if cur, ok := m.leases[botID]; ok && cur.token == token {
		delete(m.leases, botID)
	}
	return nil
}
