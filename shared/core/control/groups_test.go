package control

import (
	"context"
	"testing"

	"pibot/shared/core/bus"
	"pibot/shared/core/tenant"
)

func TestGroupQuotaAndModerationControl(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := newMemRepo()
	mb := bus.NewMemoryBus()
	svc := NewService(repo, mb)

	_, err := repo.EnsureTenant(ctx, tenant.Tenant{ID: "t1", Name: "Owner", Email: "o@x.com", Plan: tenant.PlanFree})
	if err != nil {
		t.Fatalf("EnsureTenant: %v", err)
	}
	actor := tenant.Actor{Channel: tenant.ChannelWebsite, TenantID: "t1"}

	b, _, err := svc.CreateBot(ctx, actor, CreateBotRequest{TenantID: "t1", Label: "Bot 1"})
	if err != nil {
		t.Fatalf("CreateBot: %v", err)
	}

	// Free plan allows max 2 active groups and stays active forever (ExpiresAt == nil).
	g1, err := svc.ActivateGroup(ctx, actor, b.ID, "111@g.us", "Grup 1", 30)
	if err != nil {
		t.Fatalf("ActivateGroup 1 failed: %v", err)
	}
	if g1.ExpiresAt != nil {
		t.Fatalf("expected free plan group ExpiresAt to be nil (selamanya), got %v", g1.ExpiresAt)
	}
	if _, err := svc.ActivateGroup(ctx, actor, b.ID, "222@g.us", "Grup 2", 30); err != nil {
		t.Fatalf("ActivateGroup 2 failed: %v", err)
	}
	if _, err := svc.ActivateGroup(ctx, actor, b.ID, "333@g.us", "Grup 3", 30); err == nil {
		t.Fatal("expected ActivateGroup 3 to fail on free plan (2/2 quota)")
	}

	// Toggle antilink and group mode.
	g, err := svc.SetGroupGuard(ctx, actor, b.ID, "111@g.us", "antilink", true)
	if err != nil || !g.AntiLink {
		t.Fatalf("SetGroupGuard antilink failed: g=%+v err=%v", g, err)
	}
	// Preset moderasi enables protection guards and stays in moderasi mode.
	g, err = svc.SetGroupMode(ctx, actor, b.ID, "111@g.us", "moderasi")
	if err != nil || g.Mode != "moderasi" || !g.AntiLink || !g.AntiSpam || !g.AntiToxic || !g.AntiVirtex || !g.AntiStickerSpam || !g.Welcome || !g.Goodbye {
		t.Fatalf("SetGroupMode moderasi failed: g=%+v err=%v", g, err)
	}
	// Manually turning off one guard moves mode out of moderasi into kustom.
	g, err = svc.SetGroupGuard(ctx, actor, b.ID, "111@g.us", "antitoxic", false)
	if err != nil || g.Mode != "kustom" || g.AntiToxic {
		t.Fatalf("SetGroupGuard antitoxic=false expected mode=kustom, got g=%+v err=%v", g, err)
	}
	// Mode aliases match WhatsApp runtime values (hening -> senyap, adminonly -> admin).
	g, err = svc.SetGroupMode(ctx, actor, b.ID, "111@g.us", "hening")
	if err != nil || g.Mode != "senyap" || g.Welcome || g.AntiLink {
		t.Fatalf("SetGroupMode hening failed: g=%+v err=%v", g, err)
	}
	g, err = svc.SetGroupMode(ctx, actor, b.ID, "111@g.us", "adminonly")
	if err != nil || g.Mode != "admin" {
		t.Fatalf("SetGroupMode adminonly failed: g=%+v err=%v", g, err)
	}
	g, err = svc.SetGroupMode(ctx, actor, b.ID, "111@g.us", "off")
	if err != nil || g.Mode != "off" || g.Welcome || g.AntiLink || g.AntiSpam || g.AntiToxic || g.AntiVirtex || g.AntiStickerSpam || g.AutoKick {
		t.Fatalf("SetGroupMode off failed: g=%+v err=%v", g, err)
	}
	g, err = svc.SetGroupMode(ctx, actor, b.ID, "111@g.us", "tag")
	if err != nil || g.Mode != "tag" || !g.RequireMention {
		t.Fatalf("SetGroupMode tag failed: g=%+v err=%v", g, err)
	}

	// Deactivating group 1 frees a slot so group 3 can be activated.
	if err := svc.DeactivateGroup(ctx, actor, b.ID, "111@g.us"); err != nil {
		t.Fatalf("DeactivateGroup failed: %v", err)
	}
	if _, err := svc.ActivateGroup(ctx, actor, b.ID, "333@g.us", "Grup 3", 30); err != nil {
		t.Fatalf("ActivateGroup 3 after freeing slot failed: %v", err)
	}
}
