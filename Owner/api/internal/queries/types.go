package queries

import (
	"context"
	"encoding/json"
	"time"
)

// Store defines the read-only queries exposed by the Owner Panel API.
type Store interface {
	GetOverview(ctx context.Context) (Overview, error)
	ListUsers(ctx context.Context, filter UserFilter) (UserList, error)
	GetUserDetail(ctx context.Context, tenantID string) (UserDetail, error)
	ListBots(ctx context.Context, filter BotFilter) (BotList, error)
	GetBotDetail(ctx context.Context, botID string) (BotDetail, error)
	GetAnalytics(ctx context.Context, days int) (AnalyticsReport, error)
	GetModeration(ctx context.Context, limit, offset int) (ModerationReport, error)
	ListGroups(ctx context.Context, filter GroupFilter) (GroupList, error)
	GetGroupDetail(ctx context.Context, botID, groupJID string) (GroupDetail, error)
	ListActiveSessions(ctx context.Context, limit int) ([]WebSessionInfo, error)
	ListAuditLogs(ctx context.Context, filter LogFilter) (AuditLogList, error)
	GetDBHealth(ctx context.Context) (DBHealthReport, error)
	ListErrorEvents(ctx context.Context, status string, limit int) ([]ErrorEvent, error)
	SetErrorEventStatus(ctx context.Context, id int64, status string) error
	GetOnboardingFunnel(ctx context.Context) ([]FunnelStep, error)
	GetBotReliability(ctx context.Context) ([]BotReliability, error)
	GetUserGrowth(ctx context.Context, days int) (UserGrowthReport, error)
	ExportUserGDPR(ctx context.Context, tenantID string) (map[string]any, error)
}

// Overview summarizes key counts across users, bots, sessions, bans, and platform analytics.
type Overview struct {
	GeneratedAt       time.Time `json:"generated_at"`
	TotalUsers        int64     `json:"total_users"`
	FreeUsers         int64     `json:"free_users"`
	PaidUsers         int64     `json:"paid_users"`
	ExpiredUsers      int64     `json:"expired_users"`
	LinkedTelegram    int64     `json:"linked_telegram"`
	LinkedPersonalWA  int64     `json:"linked_personal_wa"`
	ActiveWebSessions int64     `json:"active_web_sessions"`
	TotalBots         int64     `json:"total_bots"`
	ConnectedBots     int64     `json:"connected_bots"`
	PairingBots       int64     `json:"pairing_bots"`
	ReconnectingBots  int64     `json:"reconnecting_bots"`
	ActiveBotLeases   int64     `json:"active_bot_leases"`
	ActiveBans        int64     `json:"active_bans"`
	TodayInbound      int64     `json:"today_inbound"`
	TodayOutbound     int64     `json:"today_outbound"`
	TodayUniqueUsers  int64     `json:"today_unique_users"`
	TotalFeatureHits  int64     `json:"total_feature_hits"`
	TotalFeatureErrs  int64     `json:"total_feature_errors"`
	AvgLatencyMS      float64   `json:"avg_latency_ms"`
}

// UserFilter filters the tenant user listing.
type UserFilter struct {
	Query  string
	Plan   string
	Limit  int
	Offset int
}

// UserSummary represents a single tenant account with aggregate bot/session counts.
type UserSummary struct {
	ID                string     `json:"id"`
	Name              string     `json:"name"`
	Email             string     `json:"email"`
	Role              string     `json:"role"`
	Plan              string     `json:"plan"`
	TelegramID        *int64     `json:"telegram_id,omitempty"`
	TelegramUsername  string     `json:"telegram_username,omitempty"`
	PersonalWAPhone   string     `json:"personal_wa_phone,omitempty"`
	ActiveBotID       string     `json:"active_bot_id,omitempty"`
	BotCount          int64      `json:"bot_count"`
	ActiveSessions    int64      `json:"active_sessions"`
	ExpiresAt         *time.Time `json:"expires_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

// UserList wraps a paginated list of users.
type UserList struct {
	Total  int64         `json:"total"`
	Limit  int           `json:"limit"`
	Offset int           `json:"offset"`
	Items  []UserSummary `json:"items"`
}

// UserDetail returns one user together with all bots owned by them.
type UserDetail struct {
	User UserSummary `json:"user"`
	Bots []BotInfo   `json:"bots"`
}

// BotFilter filters the bot fleet listing.
type BotFilter struct {
	Query  string
	Status string
	Pool   string
	Limit  int
	Offset int
}

// BotInfo represents a bot profile joined with its owner, access policy, and runtime lease.
type BotInfo struct {
	ID                   string     `json:"id"`
	TenantID             string     `json:"tenant_id"`
	OwnerName            string     `json:"owner_name,omitempty"`
	OwnerEmail           string     `json:"owner_email,omitempty"`
	OwnerPlan            string     `json:"owner_plan,omitempty"`
	Label                string     `json:"label"`
	WAJID                string     `json:"wa_jid"`
	WADeviceJID          string     `json:"wa_device_jid,omitempty"`
	PhoneNumber          string     `json:"phone_number"`
	Status               string     `json:"status"`
	PowerLevel           string     `json:"power_level"`
	Pool                 string     `json:"pool"`
	PublicFeatures       bool       `json:"public_features"`
	GroupEnabled         bool       `json:"group_enabled"`
	CommandPrefix        string     `json:"command_prefix"`
	Scope                string     `json:"scope"`
	StickerPackName      string     `json:"sticker_pack_name,omitempty"`
	StickerPackPublisher string     `json:"sticker_pack_publisher,omitempty"`
	DisabledFeatures     []string   `json:"disabled_features"`
	LeaseInstanceID      string     `json:"lease_instance_id,omitempty"`
	LeaseExpiresAt       *time.Time `json:"lease_expires_at,omitempty"`
	LeaseActive          bool       `json:"lease_active"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

// BotList wraps a paginated list of bots.
type BotList struct {
	Total  int64     `json:"total"`
	Limit  int       `json:"limit"`
	Offset int       `json:"offset"`
	Items  []BotInfo `json:"items"`
}

// BotTopGroup summarizes a group's message count for a single bot.
type BotTopGroup struct {
	GroupJID string `json:"group_jid"`
	Messages int64  `json:"messages"`
}

// BotTopUser summarizes a user's activity for a single bot.
type BotTopUser struct {
	UserJID  string `json:"user_jid"`
	Messages int64  `json:"messages"`
	Commands int64  `json:"commands"`
}

// BotDetail returns complete bot profile, policy allow/owner lists, lease state, and 7-day activity.
type BotDetail struct {
	Bot                BotInfo       `json:"bot"`
	OwnerWAJIDs        []string      `json:"owner_wa_jids"`
	AllowedWAJIDs      []string      `json:"allowed_wa_jids"`
	OwnerTelegramIDs   []int64       `json:"owner_telegram_ids"`
	AllowedTelegramIDs []int64       `json:"allowed_telegram_ids"`
	WeekInbound        int64         `json:"week_inbound"`
	WeekOutbound       int64         `json:"week_outbound"`
	TopFeatures        []TopFeature  `json:"top_features"`
	TopGroups          []BotTopGroup `json:"top_groups"`
	TopUsers           []BotTopUser  `json:"top_users"`
}

// PlatformFeatureStat summarizes shared_analytics rows per platform and feature.
type PlatformFeatureStat struct {
	Platform     string  `json:"platform"`
	Feature      string  `json:"feature"`
	TotalHits    int64   `json:"total_hits"`
	SuccessHits  int64   `json:"success_hits"`
	ErrorHits    int64   `json:"error_hits"`
	AvgLatencyMS float64 `json:"avg_latency_ms"`
}

// DailyMetric summarizes bot traffic and active users/groups per day.
type DailyMetric struct {
	Day          string `json:"day"`
	Inbound      int64  `json:"inbound"`
	Outbound     int64  `json:"outbound"`
	UniqueUsers  int64  `json:"unique_users"`
	UniqueGroups int64  `json:"unique_groups"`
}

// TopFeature summarizes daily feature hits over the requested window.
type TopFeature struct {
	Feature      string  `json:"feature"`
	Hits         int64   `json:"hits"`
	Successes    int64   `json:"successes"`
	AvgLatencyMS float64 `json:"avg_latency_ms"`
}

// PlatformSummary aggregates total traffic, errors, and average latency per platform.
type PlatformSummary struct {
	Platform     string  `json:"platform"`
	TotalHits    int64   `json:"total_hits"`
	SuccessHits  int64   `json:"success_hits"`
	ErrorHits    int64   `json:"error_hits"`
	ErrorRatePct float64 `json:"error_rate_pct"`
	AvgLatencyMS float64 `json:"avg_latency_ms"`
}

// AnalyticsReport aggregates platform and daily activity metrics.
type AnalyticsReport struct {
	Days            int                   `json:"days"`
	ByPlatform      []PlatformFeatureStat `json:"by_platform"`
	PlatformSummary []PlatformSummary     `json:"platform_summary"`
	Daily           []DailyMetric         `json:"daily"`
	TopFeatures     []TopFeature          `json:"top_features"`
	TopUsers        []BotTopUser          `json:"top_users"`
	TopGroups       []BotTopGroup         `json:"top_groups"`
	ErrorFeatures   []PlatformFeatureStat `json:"error_features"`
	SlowestFeatures []PlatformFeatureStat `json:"slowest_features"`
	GeneratedAt     time.Time             `json:"generated_at"`
}

// BanRecord represents one row in shared_bans.
type BanRecord struct {
	Subject   string     `json:"subject"`
	Reason    string     `json:"reason"`
	BannedAt  time.Time  `json:"banned_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// QuotaRecord represents one row in shared_quota_usage.
type QuotaRecord struct {
	DayKey    string    `json:"day_key"`
	Subject   string    `json:"subject"`
	UsedCount int       `json:"used_count"`
	UpdatedAt time.Time `json:"updated_at"`
}

// GroupModLog represents one row in group_mod_logs.
type GroupModLog struct {
	ID        int64     `json:"id"`
	BotID     string    `json:"bot_id"`
	GroupJID  string    `json:"group_jid"`
	UserJID   string    `json:"user_jid"`
	Action    string    `json:"action"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

// ModerationReport bundles bans, today's top quota consumers, and recent group moderation logs.
type ModerationReport struct {
	Limit       int           `json:"limit"`
	Offset      int           `json:"offset"`
	Bans        []BanRecord   `json:"bans"`
	TodayQuota  []QuotaRecord `json:"today_quota"`
	GroupLogs   []GroupModLog `json:"group_logs"`
	GeneratedAt time.Time     `json:"generated_at"`
}

// LogFilter filters audit_logs queries.
type LogFilter struct {
	TenantID string
	BotID    string
	Action   string
	Limit    int
	Offset   int
}

// AuditLogEntry represents one row in audit_logs.
type AuditLogEntry struct {
	ID        int64           `json:"id"`
	TenantID  string          `json:"tenant_id"`
	BotID     string          `json:"bot_id"`
	ActorType string          `json:"actor_type"`
	ActorID   string          `json:"actor_id"`
	Action    string          `json:"action"`
	Detail    json.RawMessage `json:"detail"`
	CreatedAt time.Time       `json:"created_at"`
}

// AuditLogList wraps a paginated list of audit logs.
type AuditLogList struct {
	Total  int64           `json:"total"`
	Limit  int             `json:"limit"`
	Offset int             `json:"offset"`
	Items  []AuditLogEntry `json:"items"`
}

// GroupFilter filters the cross-bot WhatsApp group listing.
type GroupFilter struct {
	Query  string
	BotID  string
	Limit  int
	Offset int
}

// GroupSummary represents a WhatsApp group managed by a bot with aggregate warning/auto-reply counts.
type GroupSummary struct {
	BotID            string `json:"bot_id"`
	BotLabel         string `json:"bot_label,omitempty"`
	TenantID         string `json:"tenant_id"`
	OwnerEmail       string `json:"owner_email,omitempty"`
	GroupJID         string `json:"group_jid"`
	Subject          string `json:"subject"`
	ParticipantCount int    `json:"participant_count"`
	Registered       bool   `json:"registered"`
	Active           bool   `json:"active"`
	Mode             string `json:"mode"`
	Welcome          bool   `json:"welcome"`
	Goodbye          bool   `json:"goodbye"`
	AntiLink         bool   `json:"anti_link"`
	AntiSpam         bool   `json:"anti_spam"`
	AntiToxic        bool   `json:"anti_toxic"`
	AntiVirtex       bool   `json:"anti_virtex"`
	AntiStickerSpam  bool   `json:"anti_sticker_spam"`
	AutoKick         bool   `json:"auto_kick"`
	MaxWarnings      int    `json:"max_warnings"`
	RulesText        string `json:"rules_text,omitempty"`
	WarningCount     int64  `json:"warning_count"`
	AutoReplyCount   int64  `json:"auto_reply_count"`
}

// GroupList wraps a paginated list of WhatsApp groups.
type GroupList struct {
	Total  int64          `json:"total"`
	Limit  int            `json:"limit"`
	Offset int            `json:"offset"`
	Items  []GroupSummary `json:"items"`
}

// GroupWarning represents one row in group_warnings.
type GroupWarning struct {
	ID        int64     `json:"id"`
	BotID     string    `json:"bot_id"`
	GroupJID  string    `json:"group_jid"`
	UserJID   string    `json:"user_jid"`
	Reason    string    `json:"reason"`
	IssuedBy  string    `json:"issued_by"`
	CreatedAt time.Time `json:"created_at"`
}

// GroupAutoReply represents one row in group_auto_replies.
type GroupAutoReply struct {
	ID        int64     `json:"id"`
	BotID     string    `json:"bot_id"`
	GroupJID  string    `json:"group_jid"`
	Keyword   string    `json:"keyword"`
	ReplyText string    `json:"reply_text"`
	MatchType string    `json:"match_type"`
	UpdatedAt time.Time `json:"updated_at"`
}

// GroupDetail bundles a group's configuration, warnings, auto-replies, and recent mod logs.
type GroupDetail struct {
	Group       GroupSummary     `json:"group"`
	Warnings    []GroupWarning   `json:"warnings"`
	AutoReplies []GroupAutoReply `json:"auto_replies"`
	ModLogs     []GroupModLog    `json:"mod_logs"`
}

// WebSessionInfo represents an active browser login session joined with tenant info.
type WebSessionInfo struct {
	TenantID   string    `json:"tenant_id"`
	TenantName string    `json:"tenant_name"`
	Email      string    `json:"email"`
	Role       string    `json:"role"`
	CreatedAt  time.Time `json:"created_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}

func clampLimit(limit, fallback, maxVal int) int {
	if limit <= 0 {
		return fallback
	}
	if limit > maxVal {
		return maxVal
	}
	return limit
}

func clampOffset(offset int) int {
	if offset < 0 {
		return 0
	}
	return offset
}
