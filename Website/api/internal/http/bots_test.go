package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"pibot/shared/core/bot"
	"pibot/shared/core/bus"
	"pibot/shared/core/control"
	"pibot/shared/core/tenant"
)

type testRepo struct {
	mu           sync.RWMutex
	tenants      map[string]tenant.Tenant
	bots         map[string]tenant.Bot
	policies     map[string]tenant.AccessPolicy
	groups       map[string]tenant.BotGroup
	metrics      map[string]tenant.BotMetrics
	topUsers     map[string][]tenant.BotUserStat
	runtimeRules map[string]tenant.RuntimeRules
}

func newTestRepo() *testRepo {
	return &testRepo{
		tenants:      make(map[string]tenant.Tenant),
		bots:         make(map[string]tenant.Bot),
		policies:     make(map[string]tenant.AccessPolicy),
		groups:       make(map[string]tenant.BotGroup),
		metrics:      make(map[string]tenant.BotMetrics),
		topUsers:     make(map[string][]tenant.BotUserStat),
		runtimeRules: make(map[string]tenant.RuntimeRules),
	}
}

func (r *testRepo) EnsureTenant(_ context.Context, t tenant.Tenant) (tenant.Tenant, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tenants[t.ID] = t
	return t, nil
}
func (r *testRepo) GetTenant(_ context.Context, id string) (tenant.Tenant, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tenants[id]
	if !ok {
		return tenant.Tenant{}, tenant.ErrNotFound
	}
	return t, nil
}
func (r *testRepo) UpdateTenantProfile(_ context.Context, id, name, personalWAPhone string) (tenant.Tenant, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.tenants[id]
	if !ok {
		return tenant.Tenant{}, tenant.ErrNotFound
	}
	if name != "" {
		t.Name = name
	}
	if personalWAPhone != "" {
		t.PersonalWAPhone = personalWAPhone
	}
	r.tenants[id] = t
	return t, nil
}
func (r *testRepo) GetTenantByIdentifier(_ context.Context, _ string) (tenant.Tenant, error) {
	return tenant.Tenant{}, tenant.ErrNotFound
}
func (r *testRepo) GetTenantByTelegramID(_ context.Context, _ int64) (tenant.Tenant, error) {
	return tenant.Tenant{}, tenant.ErrNotFound
}
func (r *testRepo) CreateWebSession(_ context.Context, _, _ string, _ time.Time) error { return nil }
func (r *testRepo) GetTenantBySessionHash(_ context.Context, _ string) (tenant.Tenant, error) {
	return tenant.Tenant{}, tenant.ErrNotFound
}
func (r *testRepo) DeleteWebSession(_ context.Context, _ string) error { return nil }
func (r *testRepo) CreateTelegramLinkToken(_ context.Context, _, _ string, _ time.Time) error {
	return nil
}
func (r *testRepo) ConsumeTelegramLinkToken(_ context.Context, _ string, _ int64, _ string) (tenant.Tenant, error) {
	return tenant.Tenant{}, tenant.ErrNotFound
}
func (r *testRepo) UnlinkTelegram(_ context.Context, _ string) error { return nil }
func (r *testRepo) CreateBot(_ context.Context, b tenant.Bot, p tenant.AccessPolicy) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.bots[b.ID] = b
	r.policies[b.ID] = p
	return nil
}
func (r *testRepo) GetBot(_ context.Context, tid, bid string) (tenant.Bot, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	b, ok := r.bots[bid]
	if !ok || b.TenantID != tid {
		return tenant.Bot{}, tenant.ErrNotFound
	}
	return b, nil
}
func (r *testRepo) GetBotByID(_ context.Context, bid string) (tenant.Bot, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	b, ok := r.bots[bid]
	if !ok {
		return tenant.Bot{}, tenant.ErrNotFound
	}
	return b, nil
}
func (r *testRepo) ListBots(_ context.Context, f tenant.ListBotsFilter) ([]tenant.Bot, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []tenant.Bot
	for _, b := range r.bots {
		if b.TenantID == f.TenantID {
			out = append(out, b)
		}
	}
	return out, nil
}
func (r *testRepo) ListActiveBotsAfter(_ context.Context, _ string, _ int) ([]tenant.Bot, error) {
	return nil, nil
}
func (r *testRepo) UpdateBotStatus(_ context.Context, tid, bid string, s bot.Status, _, _ string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.bots[bid]
	if !ok || b.TenantID != tid {
		return tenant.ErrNotFound
	}
	b.Status = s
	r.bots[bid] = b
	return nil
}
func (r *testRepo) UpdateBotLabel(_ context.Context, tid, bid, label string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.bots[bid]
	if !ok || b.TenantID != tid {
		return tenant.ErrNotFound
	}
	b.Label = label
	r.bots[bid] = b
	return nil
}
func (r *testRepo) ClearBotSession(_ context.Context, tid, bid string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.bots[bid]
	if !ok || b.TenantID != tid {
		return tenant.ErrNotFound
	}
	b.Status = bot.StatusDisconnected
	b.WAJID = ""
	b.PhoneNumber = ""
	r.bots[bid] = b
	return nil
}
func (r *testRepo) DeleteBot(_ context.Context, tid, bid string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.bots[bid]
	if !ok || b.TenantID != tid {
		return tenant.ErrNotFound
	}
	delete(r.bots, bid)
	delete(r.policies, bid)
	return nil
}
func (r *testRepo) GetAccessPolicy(_ context.Context, tid, bid string) (tenant.AccessPolicy, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.policies[bid]
	if !ok || p.TenantID != tid {
		return tenant.AccessPolicy{}, tenant.ErrNotFound
	}
	return p, nil
}
func (r *testRepo) SaveAccessPolicy(_ context.Context, p tenant.AccessPolicy) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.policies[p.BotID] = p
	return nil
}
func (r *testRepo) AppendAuditLog(_ context.Context, _ tenant.AuditLog) error { return nil }
func (r *testRepo) UpsertDiscoveredGroup(_ context.Context, g tenant.BotGroup) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.groups[g.BotID+"|"+g.GroupJID] = g
	return nil
}
func (r *testRepo) ListBotGroups(_ context.Context, tid, bid string) ([]tenant.BotGroup, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []tenant.BotGroup
	for _, g := range r.groups {
		if g.TenantID == tid && g.BotID == bid {
			out = append(out, g)
		}
	}
	return out, nil
}
func (r *testRepo) GetBotGroup(_ context.Context, tid, bid, gjid string) (tenant.BotGroup, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	g, ok := r.groups[bid+"|"+gjid]
	if !ok || g.TenantID != tid {
		return tenant.BotGroup{}, tenant.ErrNotFound
	}
	return g, nil
}
func (r *testRepo) SaveBotGroup(_ context.Context, g tenant.BotGroup) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.groups[g.BotID+"|"+g.GroupJID] = g
	return nil
}
func (r *testRepo) DeleteBotGroup(_ context.Context, tid, bid, gjid string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.groups, bid+"|"+gjid)
	return nil
}
func (r *testRepo) RecordBotMetrics(_ context.Context, tid, bid string, inDelta, outDelta int64, cmdDeltas map[string]int64, userDeltas []tenant.BotUserStatDelta) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.metrics[bid]
	m.BotID = bid
	m.TenantID = tid
	m.InboundCount += inDelta
	m.OutboundCount += outDelta
	if m.CommandCounts == nil {
		m.CommandCounts = make(map[string]int64)
	}
	for k, v := range cmdDeltas {
		m.CommandCounts[k] += v
	}
	for _, u := range userDeltas {
		r.topUsers[bid] = append(r.topUsers[bid], tenant.BotUserStat{
			UserJID:      u.UserJID,
			DisplayName:  u.DisplayName,
			MessageCount: u.MessageDelta,
			CommandCount: u.CommandDelta,
		})
	}
	m.ActiveUsers = int64(len(r.topUsers[bid]))
	r.metrics[bid] = m
	return nil
}
func (r *testRepo) GetBotMetrics(_ context.Context, _ string, bid string) (tenant.BotMetrics, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m, ok := r.metrics[bid]
	if !ok {
		return tenant.BotMetrics{BotID: bid, CommandCounts: map[string]int64{}}, nil
	}
	return m, nil
}
func (r *testRepo) ListTopBotUsers(_ context.Context, _ string, bid string, limit int) ([]tenant.BotUserStat, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	users := r.topUsers[bid]
	if limit > 0 && len(users) > limit {
		users = users[:limit]
	}
	return append([]tenant.BotUserStat(nil), users...), nil
}

func TestBotEndpointsTenantIsolation(t *testing.T) {
	repo := newTestRepo()
	_, _ = repo.EnsureTenant(context.Background(), tenant.Tenant{ID: "t1", Name: "T1", Email: "t1@x.com", Plan: tenant.PlanPaid})
	_, _ = repo.EnsureTenant(context.Background(), tenant.Tenant{ID: "t2", Name: "T2", Email: "t2@x.com", Plan: tenant.PlanFree})

	mb := bus.NewMemoryBus()
	ctrl := control.NewService(repo, mb)
	router := NewRouterWithOptions(RouterOptions{
		Repo:         repo,
		Control:      ctrl,
		Bus:          mb,
		AllowDevAuth: true,
	})

	// Unauthenticated request fails.
	reqUnauth := httptest.NewRequest(http.MethodGet, "/api/bots", nil)
	recUnauth := httptest.NewRecorder()
	router.ServeHTTP(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", recUnauth.Code)
	}

	// Tenant 1 creates a bot.
	body := `{"label":"Bot 1","owner_wa_jids":["08123456789"]}`
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/bots", bytes.NewBufferString(body))
	reqCreate.Header.Set("X-Tenant-ID", "t1")
	recCreate := httptest.NewRecorder()
	router.ServeHTTP(recCreate, reqCreate)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d (%s)", recCreate.Code, recCreate.Body.String())
	}

	var created struct {
		Bot tenant.Bot `json:"bot"`
	}
	if err := json.Unmarshal(recCreate.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal create response: %v", err)
	}

	// Tenant 2 cannot access Tenant 1's bot policy.
	reqCross := httptest.NewRequest(http.MethodGet, "/api/bots/"+created.Bot.ID+"/access", nil)
	reqCross.Header.Set("X-Tenant-ID", "t2")
	recCross := httptest.NewRecorder()
	router.ServeHTTP(recCross, reqCross)
	if recCross.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-tenant access, got %d", recCross.Code)
	}

	// Tenant 1 can add an allowed WA number.
	reqAllow := httptest.NewRequest(http.MethodPost, "/api/bots/"+created.Bot.ID+"/access", bytes.NewBufferString(`{"phone":"0899887766"}`))
	reqAllow.Header.Set("X-Tenant-ID", "t1")
	recAllow := httptest.NewRecorder()
	router.ServeHTTP(recAllow, reqAllow)
	if recAllow.Code != http.StatusOK {
		t.Fatalf("expected 200 on add access, got %d (%s)", recAllow.Code, recAllow.Body.String())
	}

	// Tenant 1 cannot rename with empty label.
	reqEmptyRename := httptest.NewRequest(http.MethodPatch, "/api/bots/"+created.Bot.ID, bytes.NewBufferString(`{"label":"   "}`))
	reqEmptyRename.Header.Set("X-Tenant-ID", "t1")
	recEmptyRename := httptest.NewRecorder()
	router.ServeHTTP(recEmptyRename, reqEmptyRename)
	if recEmptyRename.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on empty rename, got %d (%s)", recEmptyRename.Code, recEmptyRename.Body.String())
	}

	// Tenant 2 cannot rename Tenant 1's bot.
	reqCrossRename := httptest.NewRequest(http.MethodPatch, "/api/bots/"+created.Bot.ID, bytes.NewBufferString(`{"label":"Hack"}`))
	reqCrossRename.Header.Set("X-Tenant-ID", "t2")
	recCrossRename := httptest.NewRecorder()
	router.ServeHTTP(recCrossRename, reqCrossRename)
	if recCrossRename.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-tenant rename, got %d (%s)", recCrossRename.Code, recCrossRename.Body.String())
	}

	// Tenant 1 can rename their bot.
	reqRename := httptest.NewRequest(http.MethodPatch, "/api/bots/"+created.Bot.ID, bytes.NewBufferString(`{"label":"Bot Kasir Utama"}`))
	reqRename.Header.Set("X-Tenant-ID", "t1")
	recRename := httptest.NewRecorder()
	router.ServeHTTP(recRename, reqRename)
	if recRename.Code != http.StatusOK {
		t.Fatalf("expected 200 on rename, got %d (%s)", recRename.Code, recRename.Body.String())
	}
	var renamed struct {
		OK  bool       `json:"ok"`
		Bot tenant.Bot `json:"bot"`
	}
	if err := json.Unmarshal(recRename.Body.Bytes(), &renamed); err != nil {
		t.Fatalf("unmarshal rename response: %v", err)
	}
	if !renamed.OK || renamed.Bot.Label != "Bot Kasir Utama" {
		t.Fatalf("expected renamed label 'Bot Kasir Utama', got %+v", renamed)
	}
}

func TestUnlinkedBotHidesMetricsAndGroups(t *testing.T) {
	repo := newTestRepo()
	_, _ = repo.EnsureTenant(context.Background(), tenant.Tenant{ID: "t1", Name: "T1", Email: "t1@x.com", Plan: tenant.PlanFree})

	mb := bus.NewMemoryBus()
	ctrl := control.NewService(repo, mb)
	router := NewRouterWithOptions(RouterOptions{
		Repo:         repo,
		Control:      ctrl,
		Bus:          mb,
		AllowDevAuth: true,
	})

	reqCreate := httptest.NewRequest(http.MethodPost, "/api/bots", bytes.NewBufferString(`{"label":"Bot Test"}`))
	reqCreate.Header.Set("X-Tenant-ID", "t1")
	recCreate := httptest.NewRecorder()
	router.ServeHTTP(recCreate, reqCreate)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d (%s)", recCreate.Code, recCreate.Body.String())
	}
	var created struct {
		Bot tenant.Bot `json:"bot"`
	}
	if err := json.Unmarshal(recCreate.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal create response: %v", err)
	}
	botID := created.Bot.ID

	// Seed stale metrics, users, and groups while WAJID is empty (logged out / unlinked).
	_ = repo.RecordBotMetrics(context.Background(), "t1", botID, 10, 4, map[string]int64{"menu": 3}, []tenant.BotUserStatDelta{
		{UserJID: "628111@s.whatsapp.net", DisplayName: "User 1", MessageDelta: 10, CommandDelta: 3},
	})
	_ = repo.SaveBotGroup(context.Background(), tenant.BotGroup{
		BotID:    botID,
		TenantID: "t1",
		GroupJID: "120363000000000@g.us",
		Subject:  "Grup Lama",
		Active:   true,
	})

	postAction := func(action string) map[string]any {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{"action": action, "sessionId": botID})
		req := httptest.NewRequest(http.MethodPost, "/api/bot/action", bytes.NewReader(payload))
		req.Header.Set("X-Tenant-ID", "t1")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("action %s failed: %d (%s)", action, rec.Code, rec.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal %s: %v", action, err)
		}
		return out
	}

	st := postAction("status")
	if st["activeUsers"] != float64(0) || st["activeGroups"] != float64(0) || st["uptimeSec"] != float64(0) || st["phone"] != "" {
		t.Fatalf("expected zeroed status for unlinked bot, got %+v", st)
	}

	stats := postAction("stats")
	access, _ := stats["access"].(map[string]any)
	metrics, _ := stats["metrics"].(map[string]any)
	if access["activeUsers"] != float64(0) || access["activeGroups"] != float64(0) || metrics["totalInbound"] != float64(0) || metrics["totalOutbound"] != float64(0) {
		t.Fatalf("expected zeroed stats for unlinked bot, got %+v", stats)
	}

	tc := postAction("topcommands")
	if items, _ := tc["items"].([]any); len(items) != 0 {
		t.Fatalf("expected empty topcommands for unlinked bot, got %+v", tc)
	}

	tu := postAction("topusers")
	if items, _ := tu["items"].([]any); len(items) != 0 {
		t.Fatalf("expected empty topusers for unlinked bot, got %+v", tu)
	}

	gr := postAction("groups")
	if items, _ := gr["items"].([]any); len(items) != 0 {
		t.Fatalf("expected empty groups for unlinked bot, got %+v", gr)
	}
}
