package tenant

import (
	"context"
	"time"

	"pibot/shared/core/bot"
)

// ListBotsFilter constrains paginated bot listing for a single tenant.
type ListBotsFilter struct {
	TenantID string
	Limit    int
	Offset   int
}

// Repository defines persistence operations for tenants, bots, access policies, and audit logs.
// Every tenant-scoped method requires tenantID to enforce strict isolation.
type Repository interface {
	EnsureTenant(ctx context.Context, t Tenant) (Tenant, error)
	GetTenant(ctx context.Context, tenantID string) (Tenant, error)
	UpdateTenantProfile(ctx context.Context, tenantID, name, personalWAPhone string) (Tenant, error)
	GetTenantByIdentifier(ctx context.Context, identifier string) (Tenant, error)
	GetTenantByTelegramID(ctx context.Context, telegramID int64) (Tenant, error)

	CreateWebSession(ctx context.Context, tokenHash, tenantID string, expiresAt time.Time) error
	GetTenantBySessionHash(ctx context.Context, tokenHash string) (Tenant, error)
	DeleteWebSession(ctx context.Context, tokenHash string) error

	CreateTelegramLinkToken(ctx context.Context, token, tenantID string, expiresAt time.Time) error
	ConsumeTelegramLinkToken(ctx context.Context, token string, telegramID int64, username string) (Tenant, error)
	UnlinkTelegram(ctx context.Context, tenantID string) error

	CreateBot(ctx context.Context, b Bot, policy AccessPolicy) error
	GetBot(ctx context.Context, tenantID, botID string) (Bot, error)
	GetBotByID(ctx context.Context, botID string) (Bot, error)
	ListBots(ctx context.Context, filter ListBotsFilter) ([]Bot, error)
	ListActiveBotsAfter(ctx context.Context, afterID string, limit int) ([]Bot, error)
	UpdateBotStatus(ctx context.Context, tenantID, botID string, status bot.Status, waJID, phone string) error
	UpdateBotLabel(ctx context.Context, tenantID, botID, label string) error
	ClearBotSession(ctx context.Context, tenantID, botID string) error
	DeleteBot(ctx context.Context, tenantID, botID string) error

	GetAccessPolicy(ctx context.Context, tenantID, botID string) (AccessPolicy, error)
	SaveAccessPolicy(ctx context.Context, policy AccessPolicy) error

	UpsertDiscoveredGroup(ctx context.Context, g BotGroup) error
	ListBotGroups(ctx context.Context, tenantID, botID string) ([]BotGroup, error)
	GetBotGroup(ctx context.Context, tenantID, botID, groupJID string) (BotGroup, error)
	SaveBotGroup(ctx context.Context, g BotGroup) error
	DeleteBotGroup(ctx context.Context, tenantID, botID, groupJID string) error

	AppendAuditLog(ctx context.Context, entry AuditLog) error
}

// AuditLogReader is an optional extension of Repository for querying audit logs.
type AuditLogReader interface {
	ListAuditLogs(ctx context.Context, tenantID, botID string, actions []string, limit int) ([]AuditLog, error)
}

// MetricsRepository is an optional extension of Repository for bot analytics persistence.
type MetricsRepository interface {
	RecordBotMetrics(ctx context.Context, tenantID, botID string, inboundDelta, outboundDelta int64, cmdDeltas map[string]int64, userDeltas []BotUserStatDelta) error
	GetBotMetrics(ctx context.Context, tenantID, botID string) (BotMetrics, error)
	ListTopBotUsers(ctx context.Context, tenantID, botID string, limit int) ([]BotUserStat, error)
}

// ActiveBotRepository is an optional extension of Repository for persisting a tenant's active bot profile.
type ActiveBotRepository interface {
	SetActiveBot(ctx context.Context, tenantID, botID string) error
}
