package control

import (
	"pibot/shared/core/bot"
	"pibot/shared/core/settings"
	"pibot/shared/core/tenant"
	"testing"
)

func TestRuntimePolicyRestrictions(t *testing.T) {
	b := tenant.Bot{ID: "bot", Status: bot.StatusConnected, Pool: "free"}
	p := tenant.AccessPolicy{GroupEnabled: true, Scope: "pribadi", DisabledFeatures: []string{"sticker"}}
	if RuntimeScopeAllowed(p, true) || !RuntimeScopeAllowed(p, false) {
		t.Fatal("private scope not enforced")
	}
	if got := RuntimeFeatureRestriction(b, p, nil, "sticker", "Media"); got != "bot" {
		t.Fatal(got)
	}
	global := settings.NewManager(nil)
	global.SetSnapshot(settings.Snapshot{FeatureFlags: settings.FeatureFlagsConfig{DisabledFeatures: []string{"automation"}}})
	if got := RuntimeFeatureRestriction(b, p, global, "autoreply", "automation"); got != "global" {
		t.Fatal(got)
	}
	b.Status = bot.StatusExpired
	if RuntimeActivityAllowed(b) || RuntimeFeatureRestriction(b, p, global, "ping", "Umum") != "inactive" {
		t.Fatal("expired bot can execute")
	}
}
