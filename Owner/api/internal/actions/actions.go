package actions

import (
	"context"
	"errors"
	"strings"
	"time"

	"pibot/owner/api/internal/auth"
)

var (
	ErrNotFound     = errors.New("data tidak ditemukan")
	ErrInvalidInput = errors.New("input tidak valid")
)

// Store executes privileged Owner mutations while recording every change in audit_logs.
type Store interface {
	UpsertBan(ctx context.Context, actor auth.Identity, subject, reason string, expiresAt *time.Time) error
	RemoveBan(ctx context.Context, actor auth.Identity, subject string) error
	UpdateUserPlan(ctx context.Context, actor auth.Identity, tenantID, plan string, expiresAt *time.Time) error
	UpdateUserProfile(ctx context.Context, actor auth.Identity, tenantID string, input UserProfileInput) error
	SetUserPassword(ctx context.Context, actor auth.Identity, tenantID, newPassword string) error
	DeleteUser(ctx context.Context, actor auth.Identity, tenantID string) error
	RevokeUserSessions(ctx context.Context, actor auth.Identity, tenantID string) (int64, error)
	RevokeAllSessions(ctx context.Context, actor auth.Identity) (int64, error)
	SetBotPowerLevel(ctx context.Context, actor auth.Identity, botID, powerLevel string) (tenantID string, err error)
	UpdateBotConfig(ctx context.Context, actor auth.Identity, botID string, input BotConfigInput) error
	DeleteBot(ctx context.Context, actor auth.Identity, botID string) error
	ReleaseBotLease(ctx context.Context, actor auth.Identity, botID string) error
	ResetQuota(ctx context.Context, actor auth.Identity, dayKey, subject string) error
	UpdateGroupConfig(ctx context.Context, actor auth.Identity, input GroupConfigInput) error
	UpsertGroupAutoReply(ctx context.Context, actor auth.Identity, input AutoReplyInput) error
	DeleteGroupAutoReply(ctx context.Context, actor auth.Identity, id int64) error
	ResetGroupWarnings(ctx context.Context, actor auth.Identity, botID, groupJID, userJID string) (int64, error)
	ExecuteSQL(ctx context.Context, actor auth.Identity, query string) (SQLResult, error)
}

// UserProfileInput defines editable fields on a tenant account.
type UserProfileInput struct {
	Name            string
	Email           string
	Role            string
	PersonalWAPhone string
	ActiveBotID     string
}

// BotConfigInput defines editable fields on bots and bot_access_policies.
type BotConfigInput struct {
	Label                string
	Pool                 string
	PowerLevel           string
	PublicFeatures       bool
	GroupEnabled         bool
	CommandPrefix        string
	Scope                string
	StickerPackName      string
	StickerPackPublisher string
	DisabledFeatures     []string
	OwnerWAJIDs          []string
	AllowedWAJIDs        []string
	OwnerTelegramIDs     []int64
	AllowedTelegramIDs   []int64
}

// GroupConfigInput defines editable moderation fields on bot_groups.
type GroupConfigInput struct {
	BotID           string
	GroupJID        string
	Active          bool
	Mode            string
	Welcome         bool
	Goodbye         bool
	AntiLink        bool
	AntiSpam        bool
	AntiToxic       bool
	AntiVirtex      bool
	AntiStickerSpam bool
	AutoKick        bool
	MaxWarnings     int
	RulesText       string
}

// AutoReplyInput creates or updates a keyword auto-reply for a group.
type AutoReplyInput struct {
	BotID     string
	GroupJID  string
	Keyword   string
	ReplyText string
	MatchType string
}

// SQLResult returns tabular output or affected row count from the Owner SQL Console.
type SQLResult struct {
	Query        string     `json:"query"`
	Columns      []string   `json:"columns"`
	Rows         [][]string `json:"rows"`
	RowsAffected int64      `json:"rows_affected"`
	DurationMS   float64    `json:"duration_ms"`
}

// ValidatePlan normalizes and validates a tenant subscription plan.
func ValidatePlan(plan string) (string, error) {
	p := strings.ToLower(strings.TrimSpace(plan))
	switch p {
	case "free", "paid":
		return p, nil
	default:
		return "", ErrInvalidInput
	}
}

// ValidatePowerLevel normalizes and validates a bot power level.
func ValidatePowerLevel(level string) (string, error) {
	l := strings.ToLower(strings.TrimSpace(level))
	switch l {
	case "active", "paused", "safe":
		return l, nil
	default:
		return "", ErrInvalidInput
	}
}
