package pipeline

import (
	"pibot/shared/core/tenant"
)

// Guard evaluates whether an incoming WhatsApp sender may invoke public features
// or sensitive control commands for a specific bot.
type Guard struct {
	Bot    tenant.Bot
	Policy tenant.AccessPolicy
}

// AllowPublic reports whether senderJID may use public bot features.
func (g Guard) AllowPublic(senderJID string, isGroup, isFromMe bool) bool {
	if isFromMe {
		return false
	}
	actor := tenant.Actor{
		Channel:  tenant.ChannelWhatsApp,
		WAJID:    senderJID,
		IsFromMe: isFromMe,
	}
	return tenant.CanRunPublicFeature(g.Policy, actor, isGroup)
}

// AllowSensitive reports whether senderJID may execute sensitive bot controls.
func (g Guard) AllowSensitive(senderJID string, isFromMe bool) error {
	actor := tenant.Actor{
		Channel:  tenant.ChannelWhatsApp,
		WAJID:    senderJID,
		IsFromMe: isFromMe,
	}
	return tenant.CanRunSensitiveCommand(g.Bot, g.Policy, actor)
}
