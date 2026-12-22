package control

import (
	"context"
	"testing"

	"pibot/shared/core/bot"
	"pibot/shared/core/bus"
	"pibot/shared/core/tenant"
)

func TestFeaturePrefixScopeAndMaintenance(t *testing.T) {
	repo := newMemRepo()
	mb := bus.NewMemoryBus()
	svc := NewService(repo, mb)
	ctx := context.Background()

	if _, err := repo.EnsureTenant(ctx, tenant.Tenant{ID: "t1", Name: "Owner", Email: "o@x.com", Plan: tenant.PlanFree}); err != nil {
		t.Fatalf("EnsureTenant: %v", err)
	}
	owner := tenant.Actor{Channel: tenant.ChannelWebsite, TenantID: "t1"}
	b := tenant.Bot{ID: "b1", TenantID: "t1", Label: "Bot 1", WAJID: "628111@s.whatsapp.net", Status: bot.StatusConnected, Pool: "free"}
	pol := tenant.AccessPolicy{BotID: "b1", TenantID: "t1", PublicFeatures: true, GroupEnabled: true, CommandPrefix: ".", Scope: "semua"}
	if err := repo.CreateBot(ctx, b, pol); err != nil {
		t.Fatalf("CreateBot: %v", err)
	}

	updated, err := svc.SetFeatureEnabled(ctx, owner, "b1", "brat", false)
	if err != nil {
		t.Fatalf("SetFeatureEnabled off: %v", err)
	}
	if updated.IsFeatureEnabled("brat") {
		t.Fatal("expected brat to be disabled")
	}
	if !updated.IsFeatureEnabled("sticker") {
		t.Fatal("expected sticker to stay enabled")
	}

	updated, err = svc.SetFeatureEnabled(ctx, owner, "b1", "brat", true)
	if err != nil || !updated.IsFeatureEnabled("brat") {
		t.Fatalf("SetFeatureEnabled on failed: err=%v enabled=%v", err, updated.IsFeatureEnabled("brat"))
	}

	updated, err = svc.SetCommandPrefix(ctx, owner, "b1", "!")
	if err != nil || updated.EffectivePrefix() != "!" {
		t.Fatalf("SetCommandPrefix: err=%v prefix=%q", err, updated.EffectivePrefix())
	}

	updated, err = svc.SetBotScope(ctx, owner, "b1", "pribadi")
	if err != nil || updated.EffectiveScope() != "pribadi" || updated.GroupEnabled {
		t.Fatalf("SetBotScope pribadi: err=%v scope=%q groupEnabled=%v", err, updated.EffectiveScope(), updated.GroupEnabled)
	}

	updated, err = svc.SetBotScope(ctx, owner, "b1", "grup")
	if err != nil || updated.EffectiveScope() != "grup" || !updated.GroupEnabled {
		t.Fatalf("SetBotScope grup: err=%v scope=%q groupEnabled=%v", err, updated.EffectiveScope(), updated.GroupEnabled)
	}

	botAfter, err := svc.SetMaintenance(ctx, owner, "b1", true)
	if err != nil || botAfter.Status != bot.StatusSuspended {
		t.Fatalf("SetMaintenance on: err=%v status=%s", err, botAfter.Status)
	}
	botAfter, err = svc.SetMaintenance(ctx, owner, "b1", false)
	if err != nil || botAfter.Status != bot.StatusReconnecting {
		t.Fatalf("SetMaintenance off: err=%v status=%s", err, botAfter.Status)
	}
}
