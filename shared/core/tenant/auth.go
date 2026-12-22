package tenant

import (
	"errors"
	"slices"
)

var (
	ErrForbidden      = errors.New("forbidden: actor is not authorized for this bot")
	ErrTenantMismatch = errors.New("tenant isolation violation: bot does not belong to tenant")
	ErrNotFound       = errors.New("not found")
	ErrBotSlotLimit   = errors.New("batas slot bot paket tercapai")
)

// CheckOwnership verifies that the bot belongs to the given tenantID.
func CheckOwnership(b Bot, tenantID string) error {
	if tenantID == "" || b.TenantID != tenantID {
		return ErrTenantMismatch
	}
	return nil
}

// CanRunPublicFeature reports whether an actor on WhatsApp may use non-sensitive bot features
// (e.g., sticker, brat, qc, meme, resi).
func CanRunPublicFeature(policy AccessPolicy, actor Actor, isGroup bool) bool {
	if actor.Channel != ChannelWhatsApp {
		return false
	}
	if isGroup && !policy.GroupEnabled {
		return IsAuthorizedWA(policy, actor.WAJID)
	}
	if policy.PublicFeatures {
		return true
	}
	return IsAuthorizedWA(policy, actor.WAJID)
}

// CanRunSensitiveCommand verifies whether an actor is allowed to execute sensitive controls
// (e.g., settings, allowlist edits, logout, delete session) across WA, Telegram, or Website.
func CanRunSensitiveCommand(b Bot, policy AccessPolicy, actor Actor) error {
	if b.ID == "" || policy.BotID != b.ID || policy.TenantID != b.TenantID {
		return ErrTenantMismatch
	}

	switch actor.Channel {
	case ChannelOwner:
		if actor.OwnerID == "" || actor.TenantID != b.TenantID {
			return ErrForbidden
		}
		return nil
	case ChannelWebsite:
		if actor.TenantID == "" || actor.TenantID != b.TenantID {
			return ErrTenantMismatch
		}
		return nil

	case ChannelWhatsApp:
		// Sensitive commands on WhatsApp must come from a registered other owner number
		// or an explicitly allowed WA number, never from an unverified stranger.
		if actor.IsFromMe {
			return ErrForbidden
		}
		if IsAuthorizedWA(policy, actor.WAJID) {
			return nil
		}
		return ErrForbidden

	case ChannelTelegram:
		if actor.TenantID != "" && actor.TenantID == b.TenantID {
			return nil
		}
		if actor.TelegramID != 0 && (slices.Contains(policy.OwnerTelegramIDs, actor.TelegramID) || slices.Contains(policy.AllowedTelegramIDs, actor.TelegramID)) {
			return nil
		}
		return ErrForbidden

	default:
		return ErrForbidden
	}
}

// IsOwnerWA reports whether jid is in the bot's OwnerWAJIDs list.
func IsOwnerWA(policy AccessPolicy, jid string) bool {
	norm := NormalizeWAJID(jid)
	if norm == "" {
		return false
	}
	for _, owner := range policy.OwnerWAJIDs {
		if NormalizeWAJID(owner) == norm {
			return true
		}
	}
	return false
}

// IsAuthorizedWA reports whether jid is either an owner or an explicitly allowed WA user.
func IsAuthorizedWA(policy AccessPolicy, jid string) bool {
	if IsOwnerWA(policy, jid) {
		return true
	}
	norm := NormalizeWAJID(jid)
	if norm == "" {
		return false
	}
	for _, allowed := range policy.AllowedWAJIDs {
		if NormalizeWAJID(allowed) == norm {
			return true
		}
	}
	return false
}
