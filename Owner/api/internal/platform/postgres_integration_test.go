package platform

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"pibot/owner/api/internal/auth"
	corebilling "pibot/shared/core/billing"
	"pibot/shared/core/communication"
	"pibot/shared/core/control"
	"pibot/shared/core/settings"
	"pibot/shared/core/tenant"
)

func TestOwnerEcosystemPostgres(t *testing.T) {
	dsn := os.Getenv("PIBOT_TEST_OWNER_POSTGRES")
	if dsn == "" {
		t.Skip("set PIBOT_TEST_OWNER_POSTGRES to an isolated PostgreSQL database")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := fmt.Sprintf("pibot_owner_test_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err = tenant.EnsureSchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	store := NewPostgresStore(pool)
	for _, ensure := range []func(context.Context) error{store.EnsureSchema, store.EnsureBillingExtSchema, store.EnsureContentExtSchema} {
		if err = ensure(ctx); err != nil {
			t.Fatal(err)
		}
	}
	repo := tenant.NewPostgresRepository(pool)
	for _, id := range []string{"alpha", "beta"} {
		if _, err = repo.EnsureTenant(ctx, tenant.Tenant{ID: id, Name: id, Email: id + "@example.test", Plan: tenant.PlanFree}); err != nil {
			t.Fatal(err)
		}
	}
	owner := auth.Identity{ID: "owner-fixture", Email: "owner@example.test", Role: "owner"}
	ctrl := control.NewService(repo, nil)
	actor := tenant.Actor{Channel: tenant.ChannelWebsite, TenantID: "alpha"}
	req := control.CreateBotRequest{TenantID: "alpha", Label: "Fixture"}
	b, _, err := ctrl.CreateBot(ctx, actor, req)
	if err != nil {
		t.Fatal(err)
	}
	secondBot, _, err := ctrl.CreateBot(ctx, actor, req)
	if err != nil {
		t.Fatalf("unlimited free bot profiles: %v", err)
	}
	if secondBot.Pool != string(tenant.PlanFree) {
		t.Fatalf("expected new bot pool=free, got %q", secondBot.Pool)
	}
	if err = store.GrantAddon(ctx, owner, "alpha", "extra_bot", 1); err != nil {
		t.Fatal(err)
	}
	if _, _, err = ctrl.CreateBot(ctx, actor, req); err != nil {
		t.Fatal(err)
	}
	if err = store.GrantAddon(ctx, owner, "alpha", "extra_quota", 20); err != nil {
		t.Fatal(err)
	}
	inv, err := store.CreateInvoice(ctx, owner, Invoice{TenantID: "alpha", PlanID: "paid", Status: "pending", AmountIDR: 25000})
	if err != nil {
		t.Fatal(err)
	}
	if err = store.UpdateInvoiceStatus(ctx, owner, inv.ID, "paid"); err != nil {
		t.Fatal(err)
	}
	first, err := repo.GetTenant(ctx, "alpha")
	if err != nil || first.Plan != tenant.PlanPaid || first.ExpiresAt == nil {
		t.Fatalf("paid state: %v %+v", err, first)
	}
	if err = store.UpdateInvoiceStatus(ctx, owner, inv.ID, "paid"); err != nil {
		t.Fatal(err)
	}
	second, _ := repo.GetTenant(ctx, "alpha")
	if !first.ExpiresAt.Equal(*second.ExpiresAt) {
		t.Fatal("paid invoice applied twice")
	}
	bot, err := repo.GetBot(ctx, "alpha", b.ID)
	if err != nil || bot.Pool != "paid" {
		t.Fatalf("bot pool not upgraded: %v %+v", err, bot)
	}
	inv2, err := store.CreateInvoice(ctx, owner, Invoice{TenantID: "beta", PlanID: "paid", Status: "pending", AmountIDR: 25000})
	if err != nil {
		t.Fatal(err)
	}
	notice, err := store.CreateBroadcast(ctx, owner, Broadcast{Channel: "all", TargetSegment: "paid", Title: "Pengumuman", Message: "Paket aktif", Status: "published"})
	if err != nil || notice.RecipientCount != 1 {
		t.Fatalf("broadcast: %+v %v", notice, err)
	}
	comms := communication.New(pool)
	for _, channel := range []string{"website", "telegram", "whatsapp"} {
		items, e := comms.Inbox(ctx, "alpha", channel)
		if e != nil || len(items) != 2 || items[0].Title != "Pengumuman" || items[1].Title != "Pembayaran diterima" {
			t.Fatalf("%s inbox: %v %v", channel, items, e)
		}
		items, e = comms.Inbox(ctx, "beta", channel)
		if e != nil || len(items) != 0 {
			t.Fatalf("recipient isolation: %v %v", items, e)
		}
	}
	ticket, err := comms.CreateTicket(ctx, "alpha", "Bantuan", "Pesan fixture")
	if err != nil {
		t.Fatal(err)
	}
	if err = store.ReplyTicket(ctx, owner, ticket, "Balasan Owner", "replied"); err != nil {
		t.Fatal(err)
	}
	tickets, err := comms.Tickets(ctx, "alpha")
	if err != nil || len(tickets) != 1 || tickets[0].LastMessage != "Balasan Owner" {
		t.Fatalf("ticket reply: %v %v", tickets, err)
	}
	applied, err := corebilling.SettleWebhook(ctx, pool, "fixture-event", inv2.ID, "beta", "paid")
	if err != nil || !applied {
		t.Fatalf("webhook: %v %v", applied, err)
	}
	applied, err = corebilling.SettleWebhook(ctx, pool, "fixture-event", inv2.ID, "beta", "paid")
	if err != nil || applied {
		t.Fatalf("webhook retry: %v %v", applied, err)
	}
	if err = store.SetSetting(ctx, owner, "maintenance", []byte(`{"whatsapp":true,"message":"Fixture maintenance"}`)); err != nil {
		t.Fatal(err)
	}
	if err = store.SetSetting(ctx, owner, "access", []byte(`{"disable_bot_creation":true}`)); err != nil {
		t.Fatal(err)
	}
	if err = store.UpsertGlobalAutoReply(ctx, owner, GlobalAutoReply{Keyword: "harga", ReplyText: "Fixture", MatchType: "exact", IsActive: true}); err != nil {
		t.Fatal(err)
	}
	mgr := settings.NewManager(pool)
	if err = mgr.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if enabled, msg := mgr.IsMaintenance("whatsapp"); !enabled || msg != "Fixture maintenance" {
		t.Fatalf("maintenance %v %q", enabled, msg)
	}
	if quota, ok := mgr.PlanQuota("paid", "alpha"); !ok || quota != 1020 {
		t.Fatalf("quota %d %v", quota, ok)
	}
	if mgr.MatchReply("harga") != "Fixture" {
		t.Fatal("auto reply missing")
	}
	ctrl.SetGlobalSettings(mgr)
	if _, _, err = ctrl.CreateBot(ctx, actor, req); !errors.Is(err, control.ErrBotCreationDisabled) {
		t.Fatalf("owner creation gate: %v", err)
	}
}
