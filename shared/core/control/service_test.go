package control

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"pibot/shared/core/bot"
	"pibot/shared/core/bus"
	"pibot/shared/core/tenant"
)

type memRepo struct {
	mu       sync.RWMutex
	tenants  map[string]tenant.Tenant
	bots     map[string]tenant.Bot
	policies map[string]tenant.AccessPolicy
	groups   map[string]tenant.BotGroup
	audits   []tenant.AuditLog
}

func newMemRepo() *memRepo {
	return &memRepo{
		tenants:  make(map[string]tenant.Tenant),
		bots:     make(map[string]tenant.Bot),
		policies: make(map[string]tenant.AccessPolicy),
		groups:   make(map[string]tenant.BotGroup),
	}
}

func (m *memRepo) EnsureTenant(_ context.Context, t tenant.Tenant) (tenant.Tenant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tenants[t.ID] = t
	return t, nil
}

func (m *memRepo) GetTenant(_ context.Context, tenantID string) (tenant.Tenant, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	t, ok := m.tenants[tenantID]
	if !ok {
		return tenant.Tenant{}, tenant.ErrNotFound
	}
	return t, nil
}
func (m *memRepo) UpdateTenantProfile(_ context.Context, tenantID, name, personalWAPhone string) (tenant.Tenant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tenants[tenantID]
	if !ok {
		return tenant.Tenant{}, tenant.ErrNotFound
	}
	if name != "" {
		t.Name = name
	}
	if personalWAPhone != "" {
		t.PersonalWAPhone = personalWAPhone
	}
	m.tenants[tenantID] = t
	return t, nil
}
func (m *memRepo) GetTenantByIdentifier(_ context.Context, _ string) (tenant.Tenant, error) {
	return tenant.Tenant{}, tenant.ErrNotFound
}
func (m *memRepo) GetTenantByTelegramID(_ context.Context, _ int64) (tenant.Tenant, error) {
	return tenant.Tenant{}, tenant.ErrNotFound
}
func (m *memRepo) CreateWebSession(_ context.Context, _, _ string, _ time.Time) error { return nil }
func (m *memRepo) GetTenantBySessionHash(_ context.Context, _ string) (tenant.Tenant, error) {
	return tenant.Tenant{}, tenant.ErrNotFound
}
func (m *memRepo) DeleteWebSession(_ context.Context, _ string) error { return nil }
func (m *memRepo) CreateTelegramLinkToken(_ context.Context, _, _ string, _ time.Time) error {
	return nil
}
func (m *memRepo) ConsumeTelegramLinkToken(_ context.Context, _ string, _ int64, _ string) (tenant.Tenant, error) {
	return tenant.Tenant{}, tenant.ErrNotFound
}
func (m *memRepo) UnlinkTelegram(_ context.Context, _ string) error { return nil }

func (m *memRepo) CreateBot(_ context.Context, b tenant.Bot, policy tenant.AccessPolicy) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.bots[b.ID] = b
	m.policies[b.ID] = policy
	return nil
}

func (m *memRepo) GetBot(_ context.Context, tenantID, botID string) (tenant.Bot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	b, ok := m.bots[botID]
	if !ok || b.TenantID != tenantID {
		return tenant.Bot{}, tenant.ErrNotFound
	}
	return b, nil
}

func (m *memRepo) GetBotByID(_ context.Context, botID string) (tenant.Bot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	b, ok := m.bots[botID]
	if !ok {
		return tenant.Bot{}, tenant.ErrNotFound
	}
	return b, nil
}

func (m *memRepo) ListBots(_ context.Context, filter tenant.ListBotsFilter) ([]tenant.Bot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []tenant.Bot
	for _, b := range m.bots {
		if b.TenantID == filter.TenantID {
			out = append(out, b)
		}
	}
	return out, nil
}

func (m *memRepo) ListActiveBotsAfter(_ context.Context, _ string, _ int) ([]tenant.Bot, error) {
	return nil, nil
}

func (m *memRepo) UpdateBotStatus(_ context.Context, tenantID, botID string, status bot.Status, waJID, phone string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.bots[botID]
	if !ok || b.TenantID != tenantID {
		return tenant.ErrNotFound
	}
	b.Status = status
	if waJID != "" {
		b.WAJID = waJID
	}
	if phone != "" {
		b.PhoneNumber = phone
	}
	m.bots[botID] = b
	return nil
}

func (m *memRepo) UpdateBotLabel(_ context.Context, tenantID, botID, label string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.bots[botID]
	if !ok || b.TenantID != tenantID {
		return tenant.ErrNotFound
	}
	b.Label = label
	m.bots[botID] = b
	return nil
}

func (m *memRepo) ClearBotSession(_ context.Context, tenantID, botID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.bots[botID]
	if !ok || b.TenantID != tenantID {
		return tenant.ErrNotFound
	}
	b.Status = bot.StatusDisconnected
	b.WAJID = ""
	b.PhoneNumber = ""
	m.bots[botID] = b
	return nil
}

func (m *memRepo) DeleteBot(_ context.Context, tenantID, botID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.bots[botID]
	if !ok || b.TenantID != tenantID {
		return tenant.ErrNotFound
	}
	delete(m.bots, botID)
	delete(m.policies, botID)
	return nil
}

func (m *memRepo) GetAccessPolicy(_ context.Context, tenantID, botID string) (tenant.AccessPolicy, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.policies[botID]
	if !ok || p.TenantID != tenantID {
		return tenant.AccessPolicy{}, tenant.ErrNotFound
	}
	return p, nil
}

func (m *memRepo) SaveAccessPolicy(_ context.Context, policy tenant.AccessPolicy) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.policies[policy.BotID] = policy
	return nil
}

func (m *memRepo) AppendAuditLog(_ context.Context, entry tenant.AuditLog) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.audits = append(m.audits, entry)
	return nil
}

func (m *memRepo) UpsertDiscoveredGroup(_ context.Context, g tenant.BotGroup) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := g.BotID + "|" + g.GroupJID
	if cur, ok := m.groups[key]; ok {
		if g.Subject != "" {
			cur.Subject = g.Subject
		}
		if g.ParticipantCount > 0 {
			cur.ParticipantCount = g.ParticipantCount
		}
		m.groups[key] = cur
		return nil
	}
	m.groups[key] = g
	return nil
}

func (m *memRepo) ListBotGroups(_ context.Context, tenantID, botID string) ([]tenant.BotGroup, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []tenant.BotGroup
	for _, g := range m.groups {
		if g.TenantID == tenantID && g.BotID == botID {
			out = append(out, g)
		}
	}
	return out, nil
}

func (m *memRepo) GetBotGroup(_ context.Context, tenantID, botID, groupJID string) (tenant.BotGroup, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	g, ok := m.groups[botID+"|"+groupJID]
	if !ok || g.TenantID != tenantID {
		return tenant.BotGroup{}, tenant.ErrNotFound
	}
	return g, nil
}

func (m *memRepo) SaveBotGroup(_ context.Context, g tenant.BotGroup) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.groups[g.BotID+"|"+g.GroupJID] = g
	return nil
}

func (m *memRepo) DeleteBotGroup(_ context.Context, tenantID, botID, groupJID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := botID + "|" + groupJID
	if g, ok := m.groups[key]; ok && g.TenantID == tenantID {
		delete(m.groups, key)
	}
	return nil
}

func TestControlIsolationAndAuthorization(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := newMemRepo()
	mb := bus.NewMemoryBus()
	svc := NewService(repo, mb)

	_, _ = repo.EnsureTenant(ctx, tenant.Tenant{ID: "t-a", Name: "Owner A", Email: "a@example.com", Plan: tenant.PlanPaid})
	_, _ = repo.EnsureTenant(ctx, tenant.Tenant{ID: "t-b", Name: "Owner B", Email: "b@example.com", Plan: tenant.PlanFree})

	ownerAWeb := tenant.Actor{Channel: tenant.ChannelWebsite, TenantID: "t-a"}
	ownerBWeb := tenant.Actor{Channel: tenant.ChannelWebsite, TenantID: "t-b"}

	botA, _, err := svc.CreateBot(ctx, ownerAWeb, CreateBotRequest{
		TenantID:       "t-a",
		Label:          "Bot Toko A",
		OwnerWAJIDs:    []string{"08111111111"},
		PublicFeatures: true,
		GroupEnabled:   true,
	})
	if err != nil {
		t.Fatalf("create bot A: %v", err)
	}

	// Owner B cannot pair or modify Owner A's bot.
	if err := svc.StartPairing(ctx, ownerBWeb, botA.ID); !errors.Is(err, tenant.ErrTenantMismatch) {
		t.Fatalf("expected ErrTenantMismatch for cross-tenant StartPairing, got %v", err)
	}

	// Subscribe to commands to verify pairing command is emitted.
	cmdCh, cancel, _ := mb.SubscribeCommands(ctx)
	defer cancel()

	if err := svc.StartPairing(ctx, ownerAWeb, botA.ID); err != nil {
		t.Fatalf("owner A StartPairing failed: %v", err)
	}

	select {
	case cmd := <-cmdCh:
		if cmd.BotID != botA.ID || cmd.Command != "pair" {
			t.Fatalf("unexpected command event: %+v", cmd)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for pair command")
	}

	// Registered WA owner can add another allowed WA user, stranger cannot.
	ownerAWA := tenant.Actor{Channel: tenant.ChannelWhatsApp, WAJID: "628111111111:1@s.whatsapp.net"}
	strangerWA := tenant.Actor{Channel: tenant.ChannelWhatsApp, WAJID: "628999999999@s.whatsapp.net"}

	if _, err := svc.AddAllowedWA(ctx, strangerWA, botA.ID, "08222222222", false); !errors.Is(err, tenant.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for stranger, got %v", err)
	}
	pol, err := svc.AddAllowedWA(ctx, ownerAWA, botA.ID, "08222222222", false)
	if err != nil {
		t.Fatalf("ownerAWA AddAllowedWA failed: %v", err)
	}
	if !tenant.IsAuthorizedWA(pol, "628222222222@s.whatsapp.net") {
		t.Fatal("expected newly added WA number to be authorized")
	}
}

func TestLifecycleRequiresLinkedWAAndIsPerBotProfile(t *testing.T) {
	ctx := context.Background()
	repo := newMemRepo()
	mb := bus.NewMemoryBus()
	svc := NewService(repo, mb)

	_, _ = repo.EnsureTenant(ctx, tenant.Tenant{ID: "t-1", Name: "Owner 1", Email: "1@example.com", Plan: tenant.PlanPaid})
	actor := tenant.Actor{Channel: tenant.ChannelWebsite, TenantID: "t-1"}
	botUnlinked, _, err := svc.CreateBot(ctx, actor, CreateBotRequest{
		TenantID:       "t-1",
		Label:          "Bot Belum Tertaut",
		PublicFeatures: true,
		GroupEnabled:   true,
	})
	if err != nil {
		t.Fatalf("create unlinked bot: %v", err)
	}
	botLinked, _, err := svc.CreateBot(ctx, actor, CreateBotRequest{
		TenantID:       "t-1",
		Label:          "Bot Tertaut",
		PublicFeatures: true,
		GroupEnabled:   true,
	})
	if err != nil {
		t.Fatalf("create linked bot: %v", err)
	}
	if err := repo.UpdateBotStatus(ctx, "t-1", botLinked.ID, bot.StatusConnected, "628123456789@s.whatsapp.net", "628123456789"); err != nil {
		t.Fatalf("link bot: %v", err)
	}

	// Unlinked bot profile must reject Start, Pause, Restart with ErrBotNotLinked.
	if err := svc.StartBot(ctx, actor, botUnlinked.ID); !errors.Is(err, ErrBotNotLinked) {
		t.Fatalf("expected ErrBotNotLinked on StartBot, got %v", err)
	}
	if err := svc.PauseBot(ctx, actor, botUnlinked.ID); !errors.Is(err, ErrBotNotLinked) {
		t.Fatalf("expected ErrBotNotLinked on PauseBot, got %v", err)
	}
	if err := svc.RestartBot(ctx, actor, botUnlinked.ID); !errors.Is(err, ErrBotNotLinked) {
		t.Fatalf("expected ErrBotNotLinked on RestartBot, got %v", err)
	}

	// Linked bot profile must succeed and only update its own status.
	if err := svc.PauseBot(ctx, actor, botLinked.ID); err != nil {
		t.Fatalf("PauseBot on linked bot failed: %v", err)
	}
	gotLinked, _, _ := svc.GetBotWithPolicy(ctx, actor, botLinked.ID)
	gotUnlinked, _, _ := svc.GetBotWithPolicy(ctx, actor, botUnlinked.ID)
	if gotLinked.Status != bot.StatusSuspended {
		t.Fatalf("expected linked bot status suspended, got %s", gotLinked.Status)
	}
	if gotUnlinked.Status != bot.StatusPending {
		t.Fatalf("expected unlinked bot status to stay pending, got %s", gotUnlinked.Status)
	}

	if err := svc.StartBot(ctx, actor, botLinked.ID); err != nil {
		t.Fatalf("StartBot on linked bot failed: %v", err)
	}
	if err := svc.RestartBot(ctx, actor, botLinked.ID); err != nil {
		t.Fatalf("RestartBot on linked bot failed: %v", err)
	}
}

func TestUpdateBotLabel(t *testing.T) {
	ctx := context.Background()
	repo := newMemRepo()
	repo.tenants["t-1"] = tenant.Tenant{ID: "t-1", Plan: tenant.PlanFree}
	repo.tenants["t-2"] = tenant.Tenant{ID: "t-2", Plan: tenant.PlanFree}
	svc := NewService(repo, bus.NewMemoryBus())

	actor1 := tenant.Actor{Channel: tenant.ChannelWebsite, TenantID: "t-1"}
	actor2 := tenant.Actor{Channel: tenant.ChannelWebsite, TenantID: "t-2"}

	created, _, err := svc.CreateBot(ctx, actor1, CreateBotRequest{
		TenantID:       "t-1",
		Label:          "Bot Lama",
		PublicFeatures: true,
		GroupEnabled:   true,
	})
	if err != nil {
		t.Fatalf("create bot: %v", err)
	}

	// Empty label rejected
	if _, err := svc.UpdateBotLabel(ctx, actor1, created.ID, "   "); !errors.Is(err, ErrInvalidBotLabel) {
		t.Fatalf("expected ErrInvalidBotLabel for empty label, got %v", err)
	}

	// Over 50 chars rejected
	longLabel := "123456789012345678901234567890123456789012345678901"
	if _, err := svc.UpdateBotLabel(ctx, actor1, created.ID, longLabel); !errors.Is(err, ErrInvalidBotLabel) {
		t.Fatalf("expected ErrInvalidBotLabel for >50 chars, got %v", err)
	}

	// Cross-tenant rejected
	if _, err := svc.UpdateBotLabel(ctx, actor2, created.ID, "Bot Baru"); !errors.Is(err, tenant.ErrTenantMismatch) {
		t.Fatalf("expected ErrTenantMismatch for cross-tenant rename, got %v", err)
	}

	// Valid rename succeeds and trims whitespace
	updated, err := svc.UpdateBotLabel(ctx, actor1, created.ID, "  Bot Toko Baru  ")
	if err != nil {
		t.Fatalf("UpdateBotLabel failed: %v", err)
	}
	if updated.Label != "Bot Toko Baru" {
		t.Fatalf("expected trimmed label 'Bot Toko Baru', got %q", updated.Label)
	}
	got, _, err := svc.GetBotWithPolicy(ctx, actor1, created.ID)
	if err != nil {
		t.Fatalf("GetBotWithPolicy: %v", err)
	}
	if got.Label != "Bot Toko Baru" {
		t.Fatalf("expected persisted label 'Bot Toko Baru', got %q", got.Label)
	}
}
