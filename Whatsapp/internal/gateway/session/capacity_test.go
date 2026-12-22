package session

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store/sqlstore"
	sharedbot "pibot/shared/core/bot"
	"pibot/shared/core/bus"
	"pibot/shared/core/tenant"
	wabot "pibot/whatsapp/internal/bot"
	"pibot/whatsapp/internal/config"
)

type simulationRepo struct {
	tenant.Repository
	bots   []tenant.Bot
	writes atomic.Int64
}

func (r *simulationRepo) ListActiveBotsAfter(_ context.Context, after string, limit int) ([]tenant.Bot, error) {
	i := sort.Search(len(r.bots), func(i int) bool { return r.bots[i].ID > after })
	return r.bots[i:min(i+limit, len(r.bots))], nil
}
func (r *simulationRepo) GetBot(_ context.Context, tid, id string) (tenant.Bot, error) {
	if tid != "tenant" {
		return tenant.Bot{}, tenant.ErrNotFound
	}
	return tenant.Bot{ID: id, TenantID: tid, Status: sharedbot.StatusPending}, nil
}
func (r *simulationRepo) GetAccessPolicy(_ context.Context, tid, id string) (tenant.AccessPolicy, error) {
	return tenant.AccessPolicy{BotID: id, TenantID: tid}, nil
}
func (r *simulationRepo) UpdateBotStatus(context.Context, string, string, sharedbot.Status, string, string) error {
	r.writes.Add(1)
	return nil
}
func (r *simulationRepo) AppendAuditLog(context.Context, tenant.AuditLog) error { return nil }

type simulatedClient struct{ qr chan whatsmeow.QRChannelItem }

func (c simulatedClient) GetQRChannel(context.Context) (<-chan whatsmeow.QRChannelItem, error) {
	return c.qr, nil
}
func (c simulatedClient) ConnectContext(context.Context) error { return nil }
func (c simulatedClient) PairPhone(context.Context, string, bool, whatsmeow.PairClientType, string) (string, error) {
	return "simulated-code", nil
}

func simulation(t *testing.T, cfg config.Config) (*Manager, *simulationRepo) {
	t.Helper()
	r := &simulationRepo{}
	mb := bus.NewMemoryBus()
	m := NewManager(cfg, r, mb, mb, nil, &sqlstore.Container{})
	m.pairingClient = func(*wabot.Service) pairingClient {
		ch := make(chan whatsmeow.QRChannelItem, 1)
		ch <- whatsmeow.QRChannelItem{Event: "code", Code: "simulated-qr"}
		return simulatedClient{ch}
	}
	t.Cleanup(func() { m.Stop(context.Background()) })
	return m, r
}

type testBatch struct {
	bus.LeaseManager
	calls int
}

func (b *testBatch) RenewBatch(ctx context.Context, leases []bus.Lease, ttl time.Duration) (map[string]bool, error) {
	b.calls++
	ok := make(map[string]bool, len(leases))
	for _, l := range leases {
		ok[l.BotID], _ = b.Renew(ctx, l.BotID, l.Token, ttl)
	}
	return ok, nil
}

func TestSimulatedPairing2000(t *testing.T) {
	if testing.Short() {
		t.Skip("load simulation")
	}
	const n = 2000
	m, r := simulation(t, config.Config{MaxSessions: n, PairWorkers: 16, PairQueue: 256})
	batch := &testBatch{LeaseManager: m.lease}
	m.lease = batch
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	var wg sync.WaitGroup
	for worker := range 128 {
		wg.Go(func() {
			for i := worker; i < n; i += 128 {
				phone, want := "", "simulated-qr"
				if i%2 == 1 {
					phone, want = "synthetic", "simulated-code"
				}
				got, err := m.PairDirect(t.Context(), "tenant", fmt.Sprint(i), phone)
				if err != nil || got != want {
					t.Errorf("request %d: got %q, %v", i, got, err)
					return
				}
			}
		})
	}
	wg.Wait()
	elapsed := time.Since(start)
	if m.ActiveCount() != n || r.writes.Load() != n || m.Capacity().Pairing != 0 || m.Capacity().Queued != 0 {
		t.Fatalf("active=%d writes=%d capacity=%+v", m.ActiveCount(), r.writes.Load(), m.Capacity())
	}
	if _, err := m.PairDirect(t.Context(), "tenant", "overflow", ""); !errors.Is(err, ErrCapacity) {
		t.Fatalf("overflow: %v", err)
	}
	m.renewDue(t.Context(), time.Now().Add(31*time.Second))
	if batch.calls != 8 || m.ActiveCount() != n {
		t.Fatalf("batches=%d active=%d", batch.calls, m.ActiveCount())
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	t.Logf("%d pending sessions, %v, heap delta %.1f MiB, %d renewal batches", n, elapsed, float64(int64(after.HeapAlloc)-int64(before.HeapAlloc))/(1<<20), batch.calls)
	m.Stop(t.Context())
	if m.ActiveCount() != 0 || len(m.botLocks) != 0 {
		t.Fatal("leaked sessions or locks")
	}
	if _, ok, _ := m.lease.Acquire(t.Context(), "0", "other", time.Minute); !ok {
		t.Fatal("lease not released")
	}
}

func TestWalkActive5003(t *testing.T) {
	m, r := simulation(t, config.Config{})
	for i := range 5003 {
		r.bots = append(r.bots, tenant.Bot{ID: fmt.Sprintf("%06d", i)})
	}
	var seen sync.Map
	var count atomic.Int64
	err := m.walkActive(t.Context(), func(b tenant.Bot) {
		if _, dup := seen.LoadOrStore(b.ID, true); dup {
			t.Errorf("duplicate %s", b.ID)
		}
		count.Add(1)
	})
	if err != nil || count.Load() != 5003 {
		t.Fatalf("visited %d: %v", count.Load(), err)
	}
}

func TestPairOwnershipAndStaleCallback(t *testing.T) {
	m, r := simulation(t, config.Config{})
	ctx := t.Context()
	if _, err := m.PairDirect(ctx, "tenant", "bot", ""); err != nil {
		t.Fatal(err)
	}
	first := m.current("bot")
	if _, err := m.PairDirect(ctx, "other", "bot", ""); !errors.Is(err, tenant.ErrNotFound) || m.current("bot") != first {
		t.Fatal("cross tenant replacement")
	}
	if _, err := m.PairDirect(ctx, "tenant", "bot", ""); err != nil {
		t.Fatal(err)
	}
	m.disconnected(first, "timeout")
	if m.current("bot") == nil || m.current("bot") == first || r.writes.Load() != 2 {
		t.Fatal("old callback changed replacement")
	}
}

func TestPairQueueCancellation(t *testing.T) {
	m, _ := simulation(t, config.Config{PairWorkers: 1, PairQueue: 1})
	release, _ := m.acquirePairSlot(t.Context())
	defer release()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := m.acquirePairSlot(ctx); done <- err }()
	until := time.Now().Add(time.Second)
	for m.Capacity().Queued == 0 {
		if time.Now().After(until) {
			t.Fatal("queue empty")
		}
		runtime.Gosched()
	}
	if _, err := m.acquirePairSlot(t.Context()); !errors.Is(err, ErrCapacity) {
		t.Fatal(err)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) || m.Capacity().Queued != 0 {
		t.Fatal("cancelled request leaked")
	}
}
