package control

import (
	"pibot/shared/core/bot"
	"pibot/shared/core/settings"
	"pibot/shared/core/tenant"
)

// RuntimeActivityAllowed is used before processing inbound or outbound bot work.
func RuntimeActivityAllowed(b tenant.Bot) bool {
	return b.Status != bot.StatusSuspended && b.Status != bot.StatusExpired && string(b.PowerLevel) != "paused"
}

func RuntimeScopeAllowed(policy tenant.AccessPolicy, isGroup bool) bool {
	scope := policy.EffectiveScope()
	return (isGroup && scope != "pribadi") || (!isGroup && scope != "grup")
}

// RuntimeFeatureRestriction returns the policy layer denying a feature, or empty if allowed.
func RuntimeFeatureRestriction(b tenant.Bot, policy tenant.AccessPolicy, global *settings.Manager, feature, category string) string {
	if !RuntimeActivityAllowed(b) {
		return "inactive"
	}
	if string(b.PowerLevel) == "safe" && feature != "menu" && feature != "ping" {
		return "safe_mode"
	}
	if global.IsFeatureDisabled(feature) || global.IsFeatureDisabled(category) {
		return "global"
	}
	if !policy.IsFeatureEnabled(feature) {
		return "bot"
	}
	if b.ID != "" && !global.PlanFeatureAllowed(b.Pool, feature) {
		return "plan"
	}
	return ""
}
