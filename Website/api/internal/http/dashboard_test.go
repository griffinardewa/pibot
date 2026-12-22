package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pibot/shared/core/bot"
	"pibot/shared/core/bus"
	"pibot/shared/core/control"
	"pibot/shared/core/messaging"
	coresettings "pibot/shared/core/settings"
	"pibot/shared/core/tenant"
	"pibot/shared/testkit"
)

type dashboardRepo struct {
	*testRepo
	sessions map[string]string
}

var _ tenant.ActivityRepository = dashboardRepo{}

func (dashboardRepo) RecordBotActivityDetails(context.Context, string, string, map[string]int64, map[string]tenant.BotFeatureDelta) error {
	return nil
}

func (r dashboardRepo) GetTenantBySessionHash(ctx context.Context, hash string) (tenant.Tenant, error) {
	r.mu.RLock()
	id := r.sessions[hash]
	r.mu.RUnlock()
	return r.GetTenant(ctx, id)
}

func (r dashboardRepo) GetTenantByIdentifier(_ context.Context, email string) (tenant.Tenant, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, user := range r.tenants {
		if user.Email == email {
			return user, nil
		}
	}
	return tenant.Tenant{}, tenant.ErrNotFound
}

func (r dashboardRepo) CreateWebSession(_ context.Context, hash, id string, _ time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sessions[hash] = id
	return nil
}

func (r dashboardRepo) DeleteWebSession(_ context.Context, hash string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.sessions, hash)
	return nil
}

func (r dashboardRepo) ListBots(ctx context.Context, filter tenant.ListBotsFilter) ([]tenant.Bot, error) {
	bots, err := r.testRepo.ListBots(ctx, filter)
	slices.SortFunc(bots, func(a, b tenant.Bot) int { return strings.Compare(a.ID, b.ID) })
	return bots, err
}

func (r dashboardRepo) GetBotActivityChart(ctx context.Context, tid, bid string, days int) (tenant.BotActivityChart, error) {
	m, err := r.GetBotMetrics(ctx, tid, bid)
	day := time.Now().UTC().Format(time.DateOnly)
	return tenant.BotActivityChart{FirstDay: day, Days: []tenant.DailyActivity{{Day: day, Inbound: m.InboundCount, Outbound: m.OutboundCount}}, Lifetime: tenant.LifetimeActivity{Inbound: m.InboundCount, Outbound: m.OutboundCount}}, err
}

func (r dashboardRepo) GetBotActivityReport(ctx context.Context, tid, bid string, days int) (tenant.BotActivityReport, error) {
	chart, err := r.GetBotActivityChart(ctx, tid, bid, days)
	return tenant.BotActivityReport{FirstDay: chart.FirstDay, Days: chart.Days, Lifetime: chart.Lifetime}, err
}

type dashboardBridgeFixture struct {
	offline  atomic.Bool
	pairs    atomic.Int32
	messages *messaging.Store
}

func (b *dashboardBridgeFixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if b.offline.Load() {
		http.Error(w, "bridge offline", http.StatusServiceUnavailable)
		return
	}
	switch r.URL.Path {
	case "/internal/readyz", "/readyz":
		io.WriteString(w, `{"ok":true}`)
	case "/internal/pair":
		var pair struct {
			Tenant string `json:"tenant_id"`
			Bot    string `json:"bot_id"`
		}
		if json.NewDecoder(r.Body).Decode(&pair) != nil || pair.Tenant != "sample" || pair.Bot != "offline" {
			http.Error(w, "unexpected pairing", http.StatusBadRequest)
			return
		}
		b.pairs.Add(1)
		io.WriteString(w, `{"ok":true,"result":"TEST-QR"}`)
	default:
		http.NotFound(w, r)
	}
}

func dashboardFixture(t *testing.T) (http.Handler, *bus.MemoryBus) {
	api, mb, _ := dashboardFixtureWithBridge(t)
	return api, mb
}

func dashboardFixtureWithBridge(t *testing.T) (http.Handler, *bus.MemoryBus, *dashboardBridgeFixture) {
	t.Helper()
	repo := dashboardRepo{newTestRepo(), map[string]string{hashToken("browser-test"): "sample"}}
	repo.tenants["sample"] = tenant.Tenant{ID: "sample", Name: "Demo", Email: "demo@example.test", Plan: tenant.PlanFree}
	for i, id := range []string{"alpha", "beta", "offline", "private"} {
		tid := "sample"
		if id == "private" {
			tid = "other"
		}
		b := tenant.Bot{ID: id, Label: "Bot " + id, TenantID: tid, Status: bot.StatusConnected, WAJID: fmt.Sprintf("620000000%d@s.whatsapp.net", i)}
		if id == "offline" {
			b.WAJID = ""
			b.Status = bot.StatusDisconnected
		}
		repo.bots[id] = b
		repo.policies[id] = tenant.AccessPolicy{TenantID: tid, BotID: id}
		repo.groups[id+"|"+id+"@g.us"] = tenant.BotGroup{TenantID: tid, BotID: id, GroupJID: id + "@g.us", Subject: "Grup " + id, Active: true, Registered: true}
		repo.metrics[id] = tenant.BotMetrics{BotID: id, TenantID: tid, InboundCount: 12 + 22*int64(i), OutboundCount: 2, ActiveUsers: 3}
	}
	bridgeFixture := &dashboardBridgeFixture{}
	bridge := httptest.NewServer(bridgeFixture)
	t.Cleanup(bridge.Close)
	mb := bus.NewMemoryBus()
	opts := RouterOptions{
		Repo: repo, Control: control.NewService(repo, mb), Bus: mb,
		WAInternalURL: bridge.URL, TelegramHealthURL: bridge.URL, TelegramBotUsername: "fixture_bot",
		ReadinessCheck: func(ctx context.Context) error {
			_, err := repo.GetTenant(ctx, "sample")
			return err
		},
	}
	if os.Getenv("PIBOT_BROWSER_QUEUE_FIXTURE") == "1" {
		// The integration suite shares one loopback IP and deliberately bursts through
		// many dashboard scenarios. Production request limits are unchanged.
		settings := coresettings.NewManager(nil)
		snapshot := settings.Snapshot()
		snapshot.FeatureFlags.RateLimitPerMin = 1000
		settings.SetSnapshot(snapshot)
		opts.GlobalSettings = settings
		for _, id := range []string{"alpha", "beta"} {
			policy := repo.policies[id]
			policy.GroupEnabled = true
			repo.policies[id] = policy
		}
		repo.groups["alpha|120363123@g.us"]=tenant.BotGroup{TenantID:"sample",BotID:"alpha",GroupJID:"120363123@g.us",Subject:"Group fixture",Registered:true,Active:true}
		pool := testkit.Postgres(t)
		if _, err := pool.Exec(t.Context(), `INSERT INTO tenants(id,name,email) VALUES ('sample','sample','sample@example.test'),('other','other','other@example.test'); INSERT INTO bots(id,tenant_id,label) VALUES ('alpha','sample','Alpha'),('beta','sample','Beta'),('offline','sample','Offline'),('private','other','Private'); INSERT INTO bot_groups(bot_id,tenant_id,group_jid,subject,registered,active) VALUES ('alpha','sample','120363123@g.us','Group fixture',true,true)`); err != nil {
			t.Fatal(err)
		}
		opts.Pool = pool
		bridgeFixture.messages = messaging.NewStore(pool, mb)
	}
	return NewRouterWithOptions(opts), mb, bridgeFixture
}

func TestDashboardBridgeOffline(t *testing.T) {
	api, _, bridge := dashboardFixtureWithBridge(t)
	bridge.offline.Store(true)
	r := httptest.NewRequest("GET", "/api/system/health", nil)
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), `"whatsapp":false`) {
		t.Fatalf("offline bridge reported ready: %s", w.Body.String())
	}
}

func TestDashboardBootstrap(t *testing.T) {
	api, _ := dashboardFixture(t)
	for _, tc := range []struct{ query, want, exclude string }{
		{"?home=1&sessionId=beta", "Grup beta", "Grup alpha"},
		{"?home=1&sessionId=private", "Grup alpha", "private"},
		{"?home=1&sessionId=offline", `"totalInbound":0`, "Grup offline"},
		{"", `"overview":null`, "Grup alpha"},
	} {
		r := httptest.NewRequest("GET", "/api/dashboard/bootstrap"+tc.query, nil)
		r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "browser-test"})
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		body := w.Body.String()
		if w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" || !strings.Contains(body, tc.want) || strings.Contains(body, tc.exclude) || !strings.Contains(body, `"telegram":true`) || !strings.Contains(body, `"whatsapp":true`) {
			t.Fatalf("bootstrap %s: %d %s", tc.query, w.Code, body)
		}
	}
	w := httptest.NewRecorder()
	api.ServeHTTP(w, httptest.NewRequest("GET", "/api/dashboard/bootstrap?home=1", nil))
	if w.Code != 401 {
		t.Fatalf("guest: %d", w.Code)
	}
}

func TestDashboardStreamThroughMiddleware(t *testing.T) {
	api, mb := dashboardFixture(t)
	srv := httptest.NewServer(api)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/events/stream", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "browser-test"})
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	event := func() string {
		var buf strings.Builder
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			if line == "\n" {
				return buf.String()
			}
			buf.WriteString(line)
		}
	}
	if got := event(); !strings.Contains(got, "event: connected") || !strings.Contains(got, `"bridgeConnected":true`) {
		t.Fatal(got)
	}
	for _, id := range []string{"other", "sample"} {
		_ = mb.PublishEvent(ctx, bot.Event{TenantID: id, BotID: id, Type: bot.EventGroupsUpdated})
	}
	if got := event(); !strings.Contains(got, "event: groups_update") || !strings.Contains(got, `"sessionId":"sample"`) {
		t.Fatal(got)
	}
	for _, tenantID := range []string{"other", "sample"} {
		_ = mb.PublishEvent(ctx, bot.Event{
			Version: 1, TenantID: tenantID, BotID: "alpha", Type: bot.EventMessageUpdated,
			EventID: "event-1", ResourceID: tenantID + "-message", ResourceStatus: "delivered", Revision: 2,
		})
	}
	if got := event(); !strings.Contains(got, "event: message_update") || !strings.Contains(got, `"resourceId":"sample-message"`) || !strings.Contains(got, `"resourceStatus":"delivered"`) || strings.Contains(got, "other-message") {
		t.Fatal(got)
	}
}

// Started explicitly by the browser tests. Only loopback, no database, no bot credentials.
func TestDashboardBrowserFixture(t *testing.T) {
	if os.Getenv("PIBOT_BROWSER_FIXTURE") != "1" {
		t.Skip("browser harness only")
	}
	api, mb, bridge := dashboardFixtureWithBridge(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/test/group-event" {
			_ = mb.PublishEvent(r.Context(), bot.Event{TenantID: "sample", BotID: "alpha", Type: bot.EventGroupsUpdated, Timestamp: time.Now()})
			w.WriteHeader(204)
			return
		}
		if r.URL.Path == "/api/test/deliver-message" && bridge.messages != nil {
			job, err := bridge.messages.Claim(r.Context(), "sample", "alpha", "browser-fixture")
			if err == nil {
				_, err = bridge.messages.Finish(r.Context(), job, messaging.Sent, "")
			}
			if err == nil {
				err = bridge.messages.Receipt(r.Context(), "sample", "alpha", job.Message.Target, job.Message.WAMessageID, job.Message.Target, messaging.Delivered)
			}
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.WriteHeader(204)
			return
		}
		if r.URL.Path=="/api/test/complete-group-action"&&bridge.messages!=nil{
			item,err:=bridge.messages.ClaimGroupAction(r.Context(),"sample","alpha","browser-fixture")
			if err==nil{_,err=bridge.messages.FinishGroupAction(r.Context(),item,messaging.Sent,map[string]string{"link":"https://chat.whatsapp.com/fixture"},"")}
			if err!=nil{http.Error(w,err.Error(),500);return}
			w.WriteHeader(204);return
		}
		api.ServeHTTP(w, r)
	}))
	defer srv.Close()
	fmt.Println(srv.URL)
	_, _ = io.Copy(io.Discard, os.Stdin)
}
