package tenant

import (
	"strings"
	"time"

	"pibot/shared/core/bot"
)

// Plan represents a tenant subscription tier.
type Plan string

const (
	PlanFree Plan = "free"
	PlanPaid Plan = "paid"
)

// Tenant represents an account owner who rents/manages bots.
type Tenant struct {
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	Email            string     `json:"email"`
	PasswordHash     string     `json:"-"`
	Role             string     `json:"role"`
	Plan             Plan       `json:"plan"`
	TelegramID       *int64     `json:"telegram_id,omitempty"`
	TelegramUsername string     `json:"telegram_username,omitempty"`
	PersonalWAPhone  string     `json:"personal_wa_phone,omitempty"`
	ActiveBotID      string     `json:"active_bot_id,omitempty"`
	ExpiresAt        *time.Time `json:"expires_at,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// BotMode identifies the UX and default feature preset of a bot profile.
const (
	BotModeCommunity = "community"
	BotModeBusiness  = "business"
)

// NormalizeBotMode returns "business" when requested, otherwise "community".
func NormalizeBotMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case BotModeBusiness, "bisnis", "umkm":
		return BotModeBusiness
	default:
		return BotModeCommunity
	}
}

// Bot represents a single WhatsApp bot instance owned by one Tenant.
type Bot struct {
	ID          string         `json:"id"`
	TenantID    string         `json:"tenant_id"`
	Label       string         `json:"label"`
	WAJID       string         `json:"wa_jid"`
	DeviceJID   string         `json:"-"`
	PhoneNumber string         `json:"phone_number"`
	Status      bot.Status     `json:"status"`
	PowerLevel  bot.PowerLevel `json:"power_level"`
	Pool        string         `json:"pool"`
	BotMode     string         `json:"bot_mode"`
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
}

// AccessPolicy defines who can use public features and who can run sensitive controls on a bot.
type AccessPolicy struct {
	BotID                string    `json:"bot_id"`
	TenantID             string    `json:"tenant_id"`
	PublicFeatures       bool      `json:"public_features"`
	GroupEnabled         bool      `json:"group_enabled"`
	CommandPrefix        string    `json:"command_prefix"`
	Scope                string    `json:"scope"`
	StickerPackName      string    `json:"sticker_pack_name"`
	StickerPackPublisher string    `json:"sticker_pack_publisher"`
	DisabledFeatures     []string  `json:"disabled_features"`
	OwnerWAJIDs          []string  `json:"owner_wa_jids"`
	AllowedWAJIDs        []string  `json:"allowed_wa_jids"`
	OwnerTelegramIDs     []int64   `json:"owner_telegram_ids"`
	AllowedTelegramIDs   []int64   `json:"allowed_telegram_ids"`
	UpdatedAt            time.Time `json:"updated_at"`
}

// EffectivePrefix returns the normalized bot command prefix, defaulting to ".".
func (p AccessPolicy) EffectivePrefix() string {
	pfx := strings.TrimSpace(p.CommandPrefix)
	if pfx == "" {
		return "."
	}
	return pfx
}

// EffectiveStickerPack returns the normalized sticker pack name and publisher,
// defaulting to ("sticker by", "Pibot.id").
func (p AccessPolicy) EffectiveStickerPack() (string, string) {
	name := strings.TrimSpace(p.StickerPackName)
	if name == "" {
		name = "sticker by"
	}
	pub := strings.TrimSpace(p.StickerPackPublisher)
	if pub == "" {
		pub = "Pibot.id"
	}
	return name, pub
}

// EffectiveScope returns "semua", "grup", or "pribadi".
func (p AccessPolicy) EffectiveScope() string {
	switch strings.ToLower(strings.TrimSpace(p.Scope)) {
	case "pribadi", "private":
		return "pribadi"
	case "grup", "group":
		return "grup"
	case "semua", "all", "":
		if !p.GroupEnabled {
			return "pribadi"
		}
		return "semua"
	default:
		return "semua"
	}
}

// IsFeatureEnabled reports whether featureKey is enabled on this bot profile.
func (p AccessPolicy) IsFeatureEnabled(featureKey string) bool {
	key := strings.ToLower(strings.TrimSpace(featureKey))
	if key == "" || key == "menu" {
		return true
	}
	for _, disabled := range p.DisabledFeatures {
		if strings.EqualFold(strings.TrimSpace(disabled), key) {
			return false
		}
	}
	return true
}

// BotGroup stores per-bot WhatsApp group registration, quota, and moderation settings.
// GroupModConfig stores per-group customizable moderation rules as JSONB.
type GroupModConfig struct {
	LinkMode          string            `json:"linkMode,omitempty"`        // "all" (default) | "group_only"
	LinkWhitelist     []string          `json:"linkWhitelist,omitempty"`   // allowed domains (e.g. youtube.com)
	BadWords          []string          `json:"badWords,omitempty"`        // extra banned words per group
	SpamMax           int               `json:"spamMax,omitempty"`         // default 5
	SpamWindowSec     int               `json:"spamWindowSec,omitempty"`   // default 10
	StickerMax        int               `json:"stickerMax,omitempty"`      // default 4
	VirtexMaxLen      int               `json:"virtexMaxLen,omitempty"`    // default 3500
	Actions           map[string]string `json:"actions,omitempty"`         // filter -> "delete"|"warn"|"kick"
	AntiForward       bool              `json:"antiForward,omitempty"`     // block forwarded messages
	AntiChannelLink   bool              `json:"antiChannelLink,omitempty"` // block whatsapp.com/channel links
	AntiCaps          bool              `json:"antiCaps,omitempty"`        // block shouting messages
	AntiForeignJoin   bool              `json:"antiForeignJoin,omitempty"` // remove new joins outside +62
	AntiMedia         []string          `json:"antiMedia,omitempty"`
	WarningExpiryDays int               `json:"warningExpiryDays,omitempty"`
	ExemptUsers       []string          `json:"exemptUsers,omitempty"` // phones/JIDs exempt from moderation (VIP/Mod)
}

type BotGroup struct {
	BotID            string         `json:"bot_id"`
	GroupJID         string         `json:"jid"`
	TenantID         string         `json:"tenant_id"`
	Subject          string         `json:"subject"`
	ParticipantCount int            `json:"participantCount"`
	Registered       bool           `json:"registered"`
	Active           bool           `json:"active"`
	Mode             string         `json:"mode"`
	RequireMention   bool           `json:"requireMention"`
	Welcome          bool           `json:"welcome"`
	Goodbye          bool           `json:"goodbye"`
	AntiLink         bool           `json:"antiLink"`
	AntiSpam         bool           `json:"antiSpam"`
	AntiToxic        bool           `json:"antiToxic"`
	AntiVirtex       bool           `json:"antiVirtex"`
	AntiStickerSpam  bool           `json:"antiStickerSpam"`
	AutoKick         bool           `json:"autoKick"`
	WelcomeText      string         `json:"welcomeText,omitempty"`
	GoodbyeText      string         `json:"goodbyeText,omitempty"`
	ModConfig        GroupModConfig `json:"modConfig,omitempty"`
	ExpiresAt        *time.Time     `json:"expiresAt,omitempty"`
	UpdatedAt        time.Time      `json:"updatedAt"`
}

// MaxGroupsForPlan returns the maximum active groups allowed for a bot's subscription pool.
func MaxGroupsForPlan(planCode string) int {
	p := strings.ToLower(strings.TrimSpace(planCode))
	switch {
	case strings.HasPrefix(p, "max"):
		return 100
	case strings.HasPrefix(p, "pro"), p == "paid":
		return 20
	default:
		return 2
	}
}

// Channel identifies where an actor is issuing a request from.
type Channel string

const (
	ChannelWhatsApp Channel = "whatsapp"
	ChannelTelegram Channel = "telegram"
	ChannelWebsite  Channel = "website"
	ChannelOwner    Channel = "owner"
)

// Actor identifies the caller attempting to use or control a bot.
type Actor struct {
	OwnerID    string // Set only by the authenticated Owner API.
	Channel    Channel
	TenantID   string
	WAJID      string
	TelegramID int64
	IsFromMe   bool
}

// AuditLog records sensitive actions performed on a tenant's bot.
type AuditLog struct {
	ID        int64          `json:"id"`
	TenantID  string         `json:"tenant_id"`
	BotID     string         `json:"bot_id"`
	ActorType string         `json:"actor_type"`
	ActorID   string         `json:"actor_id"`
	Action    string         `json:"action"`
	Detail    map[string]any `json:"detail,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

// BotMetrics holds aggregated message and command counters for a single bot.
type BotMetrics struct {
	BotID         string           `json:"bot_id"`
	TenantID      string           `json:"tenant_id"`
	InboundCount  int64            `json:"inbound_count"`
	OutboundCount int64            `json:"outbound_count"`
	CommandCounts map[string]int64 `json:"command_counts"`
	ActiveUsers   int64            `json:"active_users"`
	UpdatedAt     time.Time        `json:"updated_at"`
}

// BotUserStat tracks per-user activity counts for a bot.
type BotUserStat struct {
	BotID        string    `json:"bot_id"`
	UserJID      string    `json:"jid"`
	DisplayName  string    `json:"display"`
	MessageCount int64     `json:"messages"`
	CommandCount int64     `json:"commands"`
	LastSeen     time.Time `json:"last_seen"`
}

// BotUserStatDelta represents a buffered increment for a single user on a bot.
type BotUserStatDelta struct {
	UserJID      string `json:"user_jid"`
	DisplayName  string `json:"display_name"`
	MessageDelta int64  `json:"message_delta"`
	CommandDelta int64  `json:"command_delta"`
}

// NormalizeWAJID normalizes phone numbers or device-suffixed JIDs (e.g. "62812:3@s.whatsapp.net" or "+62812")
// into a canonical bare user JID ("62812@s.whatsapp.net").
func NormalizeWAJID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "@") {
		userPart, domainPart, _ := strings.Cut(s, "@")
		if user, _, hasDevice := strings.Cut(userPart, ":"); hasDevice {
			userPart = user
		}
		if user, _, hasAgent := strings.Cut(userPart, "."); hasAgent {
			userPart = user
		}
		return strings.ToLower(userPart + "@" + domainPart)
	}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	if digits == "" {
		return ""
	}
	if strings.HasPrefix(digits, "0") {
		digits = "62" + digits[1:]
	}
	return digits + "@s.whatsapp.net"
}
