package tenant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"pibot/shared/core/bot"
)

// PostgresRepository implements Repository backed by PostgreSQL.
type PostgresRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresRepository creates a PostgreSQL-backed tenant/bot repository.
func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

func (r *PostgresRepository) EnsureTenant(ctx context.Context, t Tenant) (Tenant, error) {
	if t.Plan == "" {
		t.Plan = PlanFree
	}
	if t.Role == "" {
		t.Role = "user"
	}
	now := time.Now().UTC()
	const q = `
		INSERT INTO tenants (id, name, email, password_hash, role, plan, personal_wa_phone, expires_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name,
			email = EXCLUDED.email,
			updated_at = EXCLUDED.updated_at
		RETURNING id, name, email, password_hash, role, plan, telegram_id, telegram_username, personal_wa_phone, active_bot_id, expires_at, created_at, updated_at`
	return scanTenant(r.pool.QueryRow(ctx, q, t.ID, t.Name, t.Email, t.PasswordHash, t.Role, string(t.Plan), t.PersonalWAPhone, t.ExpiresAt, now))
}

func (r *PostgresRepository) GetTenant(ctx context.Context, tenantID string) (Tenant, error) {
	const q = `
		SELECT id, name, email, password_hash, role, plan, telegram_id, telegram_username, personal_wa_phone, active_bot_id, expires_at, created_at, updated_at
		FROM tenants WHERE id = $1`
	return scanTenant(r.pool.QueryRow(ctx, q, tenantID))
}

func (r *PostgresRepository) UpdateTenantProfile(ctx context.Context, tenantID, name, personalWAPhone string) (Tenant, error) {
	const q = `
		UPDATE tenants
		SET name = CASE WHEN $1 <> '' THEN $1 ELSE name END,
		    personal_wa_phone = CASE WHEN $2 <> '' THEN $2 ELSE personal_wa_phone END,
		    updated_at = NOW()
		WHERE id = $3
		RETURNING id, name, email, password_hash, role, plan, telegram_id, telegram_username, personal_wa_phone, active_bot_id, expires_at, created_at, updated_at`
	return scanTenant(r.pool.QueryRow(ctx, q, name, personalWAPhone, tenantID))
}

func (r *PostgresRepository) GetTenantByIdentifier(ctx context.Context, identifier string) (Tenant, error) {
	const q = `
		SELECT id, name, email, password_hash, role, plan, telegram_id, telegram_username, personal_wa_phone, active_bot_id, expires_at, created_at, updated_at
		FROM tenants WHERE LOWER(email) = LOWER($1) OR LOWER(name) = LOWER($1) LIMIT 1`
	return scanTenant(r.pool.QueryRow(ctx, q, identifier))
}

func (r *PostgresRepository) GetTenantByTelegramID(ctx context.Context, telegramID int64) (Tenant, error) {
	const q = `
		SELECT id, name, email, password_hash, role, plan, telegram_id, telegram_username, personal_wa_phone, active_bot_id, expires_at, created_at, updated_at
		FROM tenants WHERE telegram_id = $1 LIMIT 1`
	return scanTenant(r.pool.QueryRow(ctx, q, telegramID))
}

func (r *PostgresRepository) CreateWebSession(ctx context.Context, tokenHash, tenantID string, expiresAt time.Time) error {
	const q = `INSERT INTO web_sessions (token_hash, tenant_id, expires_at) VALUES ($1, $2, $3)`
	if _, err := r.pool.Exec(ctx, q, tokenHash, tenantID, expiresAt); err != nil {
		return fmt.Errorf("create web session: %w", err)
	}
	return nil
}

func (r *PostgresRepository) GetTenantBySessionHash(ctx context.Context, tokenHash string) (Tenant, error) {
	const q = `
		SELECT t.id, t.name, t.email, t.password_hash, t.role, t.plan, t.telegram_id, t.telegram_username, t.personal_wa_phone, t.active_bot_id, t.expires_at, t.created_at, t.updated_at
		FROM web_sessions s
		JOIN tenants t ON t.id = s.tenant_id
		WHERE s.token_hash = $1 AND s.expires_at > NOW()
		LIMIT 1`
	return scanTenant(r.pool.QueryRow(ctx, q, tokenHash))
}

func (r *PostgresRepository) DeleteWebSession(ctx context.Context, tokenHash string) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM web_sessions WHERE token_hash = $1`, tokenHash)
	return err
}

func (r *PostgresRepository) CreateTelegramLinkToken(ctx context.Context, token, tenantID string, expiresAt time.Time) error {
	const q = `INSERT INTO telegram_link_tokens (token, tenant_id, expires_at) VALUES ($1, $2, $3)`
	if _, err := r.pool.Exec(ctx, q, token, tenantID, expiresAt); err != nil {
		return fmt.Errorf("create telegram link token: %w", err)
	}
	return nil
}

func (r *PostgresRepository) ConsumeTelegramLinkToken(ctx context.Context, token string, telegramID int64, username string) (Tenant, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Tenant{}, fmt.Errorf("begin consume telegram link: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var tenantID string
	err = tx.QueryRow(ctx, `
		UPDATE telegram_link_tokens
		SET used_at = NOW()
		WHERE token = $1 AND used_at IS NULL AND expires_at > NOW()
		RETURNING tenant_id`, token).Scan(&tenantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Tenant{}, ErrNotFound
	}
	if err != nil {
		return Tenant{}, fmt.Errorf("consume telegram link token: %w", err)
	}

	const updateTenant = `
		UPDATE tenants
		SET telegram_id = $1, telegram_username = $2, updated_at = NOW()
		WHERE id = $3
		RETURNING id, name, email, password_hash, role, plan, telegram_id, telegram_username, personal_wa_phone, active_bot_id, expires_at, created_at, updated_at`
	out, err := scanTenant(tx.QueryRow(ctx, updateTenant, telegramID, username, tenantID))
	if err != nil {
		return Tenant{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return Tenant{}, fmt.Errorf("commit consume telegram link: %w", err)
	}
	return out, nil
}

func (r *PostgresRepository) UnlinkTelegram(ctx context.Context, tenantID string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE tenants SET telegram_id = NULL, telegram_username = '', updated_at = NOW() WHERE id = $1`, tenantID)
	return err
}

func (r *PostgresRepository) SetActiveBot(ctx context.Context, tenantID, botID string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE tenants SET active_bot_id = $1, updated_at = NOW() WHERE id = $2`, botID, tenantID)
	return err
}

func scanTenant(row pgx.Row) (Tenant, error) {
	var out Tenant
	err := row.Scan(
		&out.ID, &out.Name, &out.Email, &out.PasswordHash, &out.Role, &out.Plan,
		&out.TelegramID, &out.TelegramUsername, &out.PersonalWAPhone, &out.ActiveBotID, &out.ExpiresAt, &out.CreatedAt, &out.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Tenant{}, ErrNotFound
	}
	if err != nil {
		return Tenant{}, fmt.Errorf("scan tenant: %w", err)
	}
	return out, nil
}

func (r *PostgresRepository) CreateBot(ctx context.Context, b Bot, policy AccessPolicy) error {
	return r.createBot(ctx, b, policy, false)
}
func (r *PostgresRepository) CreateBotWithQuota(ctx context.Context, b Bot, policy AccessPolicy) error {
	return r.createBot(ctx, b, policy, true)
}
func (r *PostgresRepository) createBot(ctx context.Context, b Bot, policy AccessPolicy, enforceQuota bool) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin create bot: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	now := time.Now().UTC()
	if b.Status == "" {
		b.Status = bot.StatusPending
	}
	if b.PowerLevel == "" {
		b.PowerLevel = bot.PowerActive
	}
	if b.Pool == "" {
		b.Pool = string(PlanFree)
	}
	b.BotMode = NormalizeBotMode(b.BotMode)

	if enforceQuota {
		var exists bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tenants WHERE id=$1 FOR UPDATE)`, b.TenantID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		// Paid plans are per-profile: users may create unlimited bot profiles,
		// and each new profile always starts on the default free plan.
		b.Pool = string(PlanFree)
	}
	const insertBot = `
		INSERT INTO bots (id, tenant_id, label, wa_jid, wa_device_jid, phone_number, status, power_level, pool, bot_mode, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $11)`
	if _, err := tx.Exec(ctx, insertBot,
		b.ID, b.TenantID, b.Label, b.WAJID, b.DeviceJID, b.PhoneNumber, string(b.Status), string(b.PowerLevel), b.Pool, b.BotMode, now,
	); err != nil {
		return fmt.Errorf("insert bot: %w", err)
	}
	if b.Pool != "free" {
		if _, err := tx.Exec(ctx, `INSERT INTO bot_subscriptions(bot_id,tenant_id,plan_id,active_until)
 SELECT $1,id,$2,expires_at FROM tenants WHERE id=$3 AND EXISTS(SELECT 1 FROM plans WHERE id=$2) ON CONFLICT(bot_id) DO NOTHING`, b.ID, b.Pool, b.TenantID); err != nil {
			return err
		}
	}

	if err := upsertPolicyTx(ctx, tx, policy, now); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit create bot: %w", err)
	}
	return nil
}

func (r *PostgresRepository) GetBot(ctx context.Context, tenantID, botID string) (Bot, error) {
	const q = `
		SELECT id, tenant_id, label, wa_jid, wa_device_jid, phone_number, status, power_level, pool, bot_mode, created_at, updated_at
		FROM bots
		WHERE id = $1 AND tenant_id = $2`
	return scanBot(r.pool.QueryRow(ctx, q, botID, tenantID))
}

func (r *PostgresRepository) GetBotByID(ctx context.Context, botID string) (Bot, error) {
	const q = `
		SELECT id, tenant_id, label, wa_jid, wa_device_jid, phone_number, status, power_level, pool, bot_mode, created_at, updated_at
		FROM bots
		WHERE id = $1`
	return scanBot(r.pool.QueryRow(ctx, q, botID))
}

func (r *PostgresRepository) ListBots(ctx context.Context, filter ListBotsFilter) ([]Bot, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	offset := max(filter.Offset, 0)
	const q = `
		SELECT id, tenant_id, label, wa_jid, wa_device_jid, phone_number, status, power_level, pool, bot_mode, created_at, updated_at
		FROM bots
		WHERE tenant_id = $1
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3`
	rows, err := r.pool.Query(ctx, q, filter.TenantID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list bots: %w", err)
	}
	defer rows.Close()
	return collectBots(rows)
}

// ListActiveBotsAfter uses an immutable cursor, even while workers update status and updated_at.
func (r *PostgresRepository) ListActiveBotsAfter(ctx context.Context, afterID string, limit int) ([]Bot, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	const q = `
		SELECT id, tenant_id, label, wa_jid, wa_device_jid, phone_number, status, power_level, pool, bot_mode, created_at, updated_at
		FROM bots
		WHERE id > $1 AND status IN ('pairing', 'connected', 'reconnecting')
		ORDER BY id
		LIMIT $2`
	rows, err := r.pool.Query(ctx, q, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("list active bots: %w", err)
	}
	defer rows.Close()
	return collectBots(rows)
}

func (r *PostgresRepository) UpdateBotStatus(ctx context.Context, tenantID, botID string, status bot.Status, waJID, phone string) error {
	const q = `
		UPDATE bots
		SET status = $1,
		    wa_jid = CASE WHEN $2 <> '' THEN $2 ELSE wa_jid END,
		    phone_number = CASE WHEN $3 <> '' THEN $3 ELSE phone_number END,
		    updated_at = $4
		WHERE id = $5 AND tenant_id = $6`
	tag, err := r.pool.Exec(ctx, q, string(status), waJID, phone, time.Now().UTC(), botID, tenantID)
	if err != nil {
		return fmt.Errorf("update bot status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// BindBotDevice commits the precise linked-device identity with connection status.
// The expected state prevents a delayed connection callback reviving a paused/logged-out bot.
func (r *PostgresRepository) BindBotDevice(ctx context.Context, tenantID, botID, bareJID, deviceJID, phone string, pairing bool) error {
	if bareJID == "" || deviceJID == "" || NormalizeWAJID(deviceJID) != bareJID {
		return ErrTenantMismatch
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, bareJID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE bots SET status='connected', wa_jid=$3, wa_device_jid=$4,
		phone_number=$5, updated_at=NOW() WHERE tenant_id=$1 AND id=$2
		AND (($6 AND status='pairing') OR (NOT $6 AND status IN ('connected','reconnecting')
		AND wa_jid=$3 AND (wa_device_jid='' OR wa_device_jid=$4)))
		AND EXISTS (SELECT 1 FROM whatsmeow_device WHERE jid=$4)`, tenantID, botID, bareJID, deviceJID, phone, pairing)
	if err != nil {
		return fmt.Errorf("bind bot device: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	return tx.Commit(ctx)
}

// ListBotSessionStates is used for periodic recovery of missed control commands.
func (r *PostgresRepository) ListBotSessionStates(ctx context.Context, ids []string) ([]Bot, error) {
	rows, err := r.pool.Query(ctx, `SELECT id, tenant_id, label, wa_jid, wa_device_jid, phone_number, status,
		power_level, pool, bot_mode, created_at, updated_at FROM bots WHERE id=ANY($1::text[])`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collectBots(rows)
}

func (r *PostgresRepository) UpdateBotLabel(ctx context.Context, tenantID, botID, label string) error {
	const q = `
		UPDATE bots
		SET label = $1,
		    updated_at = $2
		WHERE id = $3 AND tenant_id = $4`
	tag, err := r.pool.Exec(ctx, q, label, time.Now().UTC(), botID, tenantID)
	if err != nil {
		return fmt.Errorf("update bot label: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *PostgresRepository) ClearBotSession(ctx context.Context, tenantID, botID string) error {
	const q = `
		UPDATE bots
		SET status = $1,
		    wa_jid = '',
		    wa_device_jid = '',
		    phone_number = '',
		    updated_at = $2
		WHERE id = $3 AND tenant_id = $4`
	tag, err := r.pool.Exec(ctx, q, string(bot.StatusDisconnected), time.Now().UTC(), botID, tenantID)
	if err != nil {
		return fmt.Errorf("clear bot session: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	_, _ = r.pool.Exec(ctx, `DELETE FROM bot_groups WHERE bot_id = $1 AND tenant_id = $2`, botID, tenantID)
	_, _ = r.pool.Exec(ctx, `DELETE FROM bot_user_stats WHERE bot_id = $1 AND tenant_id = $2`, botID, tenantID)
	_, _ = r.pool.Exec(ctx, `DELETE FROM bot_metrics WHERE bot_id = $1 AND tenant_id = $2`, botID, tenantID)
	return nil
}

func (r *PostgresRepository) DeleteBot(ctx context.Context, tenantID, botID string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin delete bot: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `DELETE FROM bots WHERE id = $1 AND tenant_id = $2`, botID, tenantID)
	if err != nil {
		return fmt.Errorf("delete bot: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(ctx, `UPDATE tenants SET active_bot_id = '', updated_at = NOW() WHERE id = $1 AND active_bot_id = $2`, tenantID, botID); err != nil {
		return fmt.Errorf("clear deleted active bot: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit delete bot: %w", err)
	}
	return nil
}

func (r *PostgresRepository) GetAccessPolicy(ctx context.Context, tenantID, botID string) (AccessPolicy, error) {
	const q = `
		SELECT bot_id, tenant_id, public_features, group_enabled,
		       command_prefix, scope, sticker_pack_name, sticker_pack_publisher, disabled_features,
		       owner_wa_jids, allowed_wa_jids, owner_telegram_ids, allowed_telegram_ids, updated_at
		FROM bot_access_policies
		WHERE bot_id = $1 AND tenant_id = $2`

	var (
		out                       AccessPolicy
		disabledRaw               []byte
		ownerWA, allowedWA        []byte
		ownerTG, allowedTelegrams []byte
	)
	err := r.pool.QueryRow(ctx, q, botID, tenantID).Scan(
		&out.BotID, &out.TenantID, &out.PublicFeatures, &out.GroupEnabled,
		&out.CommandPrefix, &out.Scope, &out.StickerPackName, &out.StickerPackPublisher, &disabledRaw,
		&ownerWA, &allowedWA, &ownerTG, &allowedTelegrams, &out.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return AccessPolicy{}, ErrNotFound
	}
	if err != nil {
		return AccessPolicy{}, fmt.Errorf("get access policy: %w", err)
	}
	if len(disabledRaw) > 0 {
		if err := json.Unmarshal(disabledRaw, &out.DisabledFeatures); err != nil {
			return AccessPolicy{}, fmt.Errorf("decode disabled_features: %w", err)
		}
	}
	out.DisabledFeatures = nonNilStrings(out.DisabledFeatures)
	out.CommandPrefix = out.EffectivePrefix()
	out.Scope = out.EffectiveScope()
	if err := json.Unmarshal(ownerWA, &out.OwnerWAJIDs); err != nil {
		return AccessPolicy{}, fmt.Errorf("decode owner_wa_jids: %w", err)
	}
	if err := json.Unmarshal(allowedWA, &out.AllowedWAJIDs); err != nil {
		return AccessPolicy{}, fmt.Errorf("decode allowed_wa_jids: %w", err)
	}
	if err := json.Unmarshal(ownerTG, &out.OwnerTelegramIDs); err != nil {
		return AccessPolicy{}, fmt.Errorf("decode owner_telegram_ids: %w", err)
	}
	if err := json.Unmarshal(allowedTelegrams, &out.AllowedTelegramIDs); err != nil {
		return AccessPolicy{}, fmt.Errorf("decode allowed_telegram_ids: %w", err)
	}
	return out, nil
}

func (r *PostgresRepository) SaveAccessPolicy(ctx context.Context, policy AccessPolicy) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin save access policy: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := upsertPolicyTx(ctx, tx, policy, time.Now().UTC()); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit save access policy: %w", err)
	}
	return nil
}

func (r *PostgresRepository) AppendAuditLog(ctx context.Context, entry AuditLog) error {
	detailBytes, err := json.Marshal(entry.Detail)
	if err != nil {
		detailBytes = []byte("{}")
	}
	const q = `
		INSERT INTO audit_logs (tenant_id, bot_id, actor_type, actor_id, action, detail, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`
	_, err = r.pool.Exec(ctx, q,
		entry.TenantID, entry.BotID, entry.ActorType, entry.ActorID, entry.Action, detailBytes, time.Now().UTC(),
	)
	if err != nil {
		return fmt.Errorf("append audit log: %w", err)
	}
	return nil
}

func (r *PostgresRepository) ListAuditLogs(ctx context.Context, tenantID, botID string, actions []string, limit int) ([]AuditLog, error) {
	if limit <= 0 {
		limit = 30
	}
	if limit > 100 {
		limit = 100
	}
	var conds []string
	var args []any
	argIdx := 1

	conds = append(conds, fmt.Sprintf("tenant_id = $%d", argIdx))
	args = append(args, tenantID)
	argIdx++

	if strings.TrimSpace(botID) != "" {
		conds = append(conds, fmt.Sprintf("bot_id = $%d", argIdx))
		args = append(args, strings.TrimSpace(botID))
		argIdx++
	}
	if len(actions) > 0 {
		conds = append(conds, fmt.Sprintf("action = ANY($%d)", argIdx))
		args = append(args, actions)
		argIdx++
	}

	args = append(args, limit)
	q := fmt.Sprintf(`
		SELECT id, tenant_id, bot_id, actor_type, actor_id, action, detail, created_at
		FROM audit_logs
		WHERE %s
		ORDER BY created_at DESC
		LIMIT $%d`, strings.Join(conds, " AND "), argIdx)

	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("list audit logs: %w", err)
	}
	defer rows.Close()

	var out []AuditLog
	for rows.Next() {
		var item AuditLog
		var detailRaw []byte
		if err := rows.Scan(
			&item.ID, &item.TenantID, &item.BotID, &item.ActorType, &item.ActorID, &item.Action, &detailRaw, &item.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan audit log: %w", err)
		}
		if len(detailRaw) > 0 {
			_ = json.Unmarshal(detailRaw, &item.Detail)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate audit logs: %w", err)
	}
	return out, nil
}

func upsertPolicyTx(ctx context.Context, tx pgx.Tx, policy AccessPolicy, now time.Time) error {
	disabledJSON, err := json.Marshal(nonNilStrings(policy.DisabledFeatures))
	if err != nil {
		return fmt.Errorf("encode disabled_features: %w", err)
	}
	ownerWA, err := json.Marshal(nonNilStrings(policy.OwnerWAJIDs))
	if err != nil {
		return fmt.Errorf("encode owner_wa_jids: %w", err)
	}
	allowedWA, err := json.Marshal(nonNilStrings(policy.AllowedWAJIDs))
	if err != nil {
		return fmt.Errorf("encode allowed_wa_jids: %w", err)
	}
	ownerTG, err := json.Marshal(nonNilInts(policy.OwnerTelegramIDs))
	if err != nil {
		return fmt.Errorf("encode owner_telegram_ids: %w", err)
	}
	allowedTG, err := json.Marshal(nonNilInts(policy.AllowedTelegramIDs))
	if err != nil {
		return fmt.Errorf("encode allowed_telegram_ids: %w", err)
	}

	const q = `
		INSERT INTO bot_access_policies (
			bot_id, tenant_id, public_features, group_enabled,
			command_prefix, scope, sticker_pack_name, sticker_pack_publisher, disabled_features,
			owner_wa_jids, allowed_wa_jids, owner_telegram_ids, allowed_telegram_ids, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		ON CONFLICT (bot_id) DO UPDATE SET
			public_features = EXCLUDED.public_features,
			group_enabled = EXCLUDED.group_enabled,
			command_prefix = EXCLUDED.command_prefix,
			scope = EXCLUDED.scope,
			sticker_pack_name = EXCLUDED.sticker_pack_name,
			sticker_pack_publisher = EXCLUDED.sticker_pack_publisher,
			disabled_features = EXCLUDED.disabled_features,
			owner_wa_jids = EXCLUDED.owner_wa_jids,
			allowed_wa_jids = EXCLUDED.allowed_wa_jids,
			owner_telegram_ids = EXCLUDED.owner_telegram_ids,
			allowed_telegram_ids = EXCLUDED.allowed_telegram_ids,
			updated_at = EXCLUDED.updated_at
		WHERE bot_access_policies.tenant_id = EXCLUDED.tenant_id`
	packName, packPub := policy.EffectiveStickerPack()
	_, err = tx.Exec(ctx, q,
		policy.BotID, policy.TenantID, policy.PublicFeatures, policy.GroupEnabled,
		policy.EffectivePrefix(), policy.EffectiveScope(), packName, packPub, disabledJSON,
		ownerWA, allowedWA, ownerTG, allowedTG, now,
	)
	if err != nil {
		return fmt.Errorf("upsert access policy: %w", err)
	}
	return nil
}

func scanBot(row pgx.Row) (Bot, error) {
	var out Bot
	err := row.Scan(
		&out.ID, &out.TenantID, &out.Label, &out.WAJID, &out.DeviceJID, &out.PhoneNumber,
		&out.Status, &out.PowerLevel, &out.Pool, &out.BotMode, &out.CreatedAt, &out.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Bot{}, ErrNotFound
	}
	if err != nil {
		return Bot{}, fmt.Errorf("scan bot: %w", err)
	}
	out.BotMode = NormalizeBotMode(out.BotMode)
	return out, nil
}

func collectBots(rows pgx.Rows) ([]Bot, error) {
	var list []Bot
	for rows.Next() {
		b, err := scanBot(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate bots: %w", err)
	}
	return list, nil
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func nonNilInts(in []int64) []int64 {
	if in == nil {
		return []int64{}
	}
	return in
}

func (r *PostgresRepository) UpsertDiscoveredGroups(ctx context.Context, groups []BotGroup) error {
	if len(groups) == 0 {
		return nil
	}
	botIDs := make([]string, len(groups))
	groupJIDs := make([]string, len(groups))
	tenantIDs := make([]string, len(groups))
	subjects := make([]string, len(groups))
	counts := make([]int32, len(groups))
	modes := make([]string, len(groups))
	for i, g := range groups {
		botIDs[i] = g.BotID
		groupJIDs[i] = g.GroupJID
		tenantIDs[i] = g.TenantID
		subjects[i] = g.Subject
		counts[i] = int32(g.ParticipantCount)
		mode := g.Mode
		if mode == "" {
			mode = "aktif"
		}
		modes[i] = mode
	}
	const q = `
		INSERT INTO bot_groups (bot_id, group_jid, tenant_id, subject, participant_count, mode, updated_at)
		SELECT bot_id, group_jid, tenant_id, subject, participant_count, mode, NOW()
		FROM UNNEST($1::text[], $2::text[], $3::text[], $4::text[], $5::int4[], $6::text[])
			AS t(bot_id, group_jid, tenant_id, subject, participant_count, mode)
		ON CONFLICT (bot_id, group_jid) DO UPDATE SET
			subject = CASE WHEN EXCLUDED.subject <> '' THEN EXCLUDED.subject ELSE bot_groups.subject END,
			participant_count = CASE WHEN EXCLUDED.participant_count > 0 THEN EXCLUDED.participant_count ELSE bot_groups.participant_count END,
			updated_at = NOW()`
	if _, err := r.pool.Exec(ctx, q, botIDs, groupJIDs, tenantIDs, subjects, counts, modes); err != nil {
		return fmt.Errorf("upsert discovered groups batch: %w", err)
	}
	return nil
}

func (r *PostgresRepository) UpsertDiscoveredGroup(ctx context.Context, g BotGroup) error {
	mode := g.Mode
	if mode == "" {
		mode = "aktif"
	}
	const q = `
		INSERT INTO bot_groups (
			bot_id, group_jid, tenant_id, subject, participant_count,
			registered, active, mode, require_mention,
			welcome, goodbye, anti_link, anti_spam, anti_toxic, anti_virtex, anti_sticker_spam, auto_kick,
			welcome_text, goodbye_text, expires_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5,
			$6, $7, $8, $9,
			$10, $11, $12, $13, $14, $15, $16, $17,
			$18, $19, $20, NOW()
		)
		ON CONFLICT (bot_id, group_jid) DO UPDATE SET
			subject = CASE WHEN EXCLUDED.subject <> '' THEN EXCLUDED.subject ELSE bot_groups.subject END,
			participant_count = CASE WHEN EXCLUDED.participant_count > 0 THEN EXCLUDED.participant_count ELSE bot_groups.participant_count END,
			updated_at = NOW()`
	_, err := r.pool.Exec(ctx, q,
		g.BotID, g.GroupJID, g.TenantID, g.Subject, g.ParticipantCount,
		g.Registered, g.Active, mode, g.RequireMention,
		g.Welcome, g.Goodbye, g.AntiLink, g.AntiSpam, g.AntiToxic, g.AntiVirtex, g.AntiStickerSpam, g.AutoKick,
		g.WelcomeText, g.GoodbyeText, g.ExpiresAt,
	)
	if err != nil {
		return fmt.Errorf("upsert discovered group: %w", err)
	}
	return nil
}

func (r *PostgresRepository) ListBotGroups(ctx context.Context, tenantID, botID string) ([]BotGroup, error) {
	const q = `
		SELECT bot_id, group_jid, tenant_id, subject, participant_count,
		       registered, active, mode, require_mention,
		       welcome, goodbye, anti_link, anti_spam, anti_toxic, anti_virtex, anti_sticker_spam, auto_kick,
		       welcome_text, goodbye_text, COALESCE(mod_config, '{}'::jsonb), expires_at, updated_at
		FROM bot_groups
		WHERE tenant_id = $1 AND bot_id = $2
		ORDER BY active DESC, registered DESC, updated_at DESC`
	rows, err := r.pool.Query(ctx, q, tenantID, botID)
	if err != nil {
		return nil, fmt.Errorf("list bot groups: %w", err)
	}
	defer rows.Close()
	var list []BotGroup
	for rows.Next() {
		g, scanErr := scanBotGroup(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		list = append(list, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate bot groups: %w", err)
	}
	return list, nil
}

func (r *PostgresRepository) GetBotGroup(ctx context.Context, tenantID, botID, groupJID string) (BotGroup, error) {
	const q = `
		SELECT bot_id, group_jid, tenant_id, subject, participant_count,
		       registered, active, mode, require_mention,
		       welcome, goodbye, anti_link, anti_spam, anti_toxic, anti_virtex, anti_sticker_spam, auto_kick,
		       welcome_text, goodbye_text, COALESCE(mod_config, '{}'::jsonb), expires_at, updated_at
		FROM bot_groups
		WHERE tenant_id = $1 AND bot_id = $2 AND group_jid = $3`
	return scanBotGroup(r.pool.QueryRow(ctx, q, tenantID, botID, groupJID))
}

func (r *PostgresRepository) SaveBotGroup(ctx context.Context, g BotGroup) error {
	mode := g.Mode
	if mode == "" {
		mode = "aktif"
	}
	modJSON, err := json.Marshal(g.ModConfig)
	if err != nil || len(modJSON) == 0 {
		modJSON = []byte("{}")
	}
	const q = `
		INSERT INTO bot_groups (
			bot_id, group_jid, tenant_id, subject, participant_count,
			registered, active, mode, require_mention,
			welcome, goodbye, anti_link, anti_spam, anti_toxic, anti_virtex, anti_sticker_spam, auto_kick,
			welcome_text, goodbye_text, mod_config, expires_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5,
			$6, $7, $8, $9,
			$10, $11, $12, $13, $14, $15, $16, $17,
			$18, $19, $20, $21, NOW()
		)
		ON CONFLICT (bot_id, group_jid) DO UPDATE SET
			subject = CASE WHEN EXCLUDED.subject <> '' THEN EXCLUDED.subject ELSE bot_groups.subject END,
			participant_count = CASE WHEN EXCLUDED.participant_count > 0 THEN EXCLUDED.participant_count ELSE bot_groups.participant_count END,
			registered = EXCLUDED.registered,
			active = EXCLUDED.active,
			mode = EXCLUDED.mode,
			require_mention = EXCLUDED.require_mention,
			welcome = EXCLUDED.welcome,
			goodbye = EXCLUDED.goodbye,
			anti_link = EXCLUDED.anti_link,
			anti_spam = EXCLUDED.anti_spam,
			anti_toxic = EXCLUDED.anti_toxic,
			anti_virtex = EXCLUDED.anti_virtex,
			anti_sticker_spam = EXCLUDED.anti_sticker_spam,
			auto_kick = EXCLUDED.auto_kick,
			welcome_text = EXCLUDED.welcome_text,
			goodbye_text = EXCLUDED.goodbye_text,
			mod_config = EXCLUDED.mod_config,
			expires_at = EXCLUDED.expires_at,
			updated_at = NOW()`
	_, err = r.pool.Exec(ctx, q,
		g.BotID, g.GroupJID, g.TenantID, g.Subject, g.ParticipantCount,
		g.Registered, g.Active, mode, g.RequireMention,
		g.Welcome, g.Goodbye, g.AntiLink, g.AntiSpam, g.AntiToxic, g.AntiVirtex, g.AntiStickerSpam, g.AutoKick,
		g.WelcomeText, g.GoodbyeText, modJSON, g.ExpiresAt,
	)
	if err != nil {
		return fmt.Errorf("save bot group: %w", err)
	}
	return nil
}

func (r *PostgresRepository) DeleteBotGroup(ctx context.Context, tenantID, botID, groupJID string) error {
	const q = `DELETE FROM bot_groups WHERE tenant_id = $1 AND bot_id = $2 AND group_jid = $3`
	_, err := r.pool.Exec(ctx, q, tenantID, botID, groupJID)
	if err != nil {
		return fmt.Errorf("delete bot group: %w", err)
	}
	return nil
}

func scanBotGroup(row pgx.Row) (BotGroup, error) {
	var out BotGroup
	var modRaw []byte
	err := row.Scan(
		&out.BotID, &out.GroupJID, &out.TenantID, &out.Subject, &out.ParticipantCount,
		&out.Registered, &out.Active, &out.Mode, &out.RequireMention,
		&out.Welcome, &out.Goodbye, &out.AntiLink, &out.AntiSpam, &out.AntiToxic, &out.AntiVirtex, &out.AntiStickerSpam, &out.AutoKick,
		&out.WelcomeText, &out.GoodbyeText, &modRaw, &out.ExpiresAt, &out.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return BotGroup{}, ErrNotFound
	}
	if err != nil {
		return BotGroup{}, fmt.Errorf("scan bot group: %w", err)
	}
	if len(modRaw) > 0 {
		_ = json.Unmarshal(modRaw, &out.ModConfig)
	}
	return out, nil
}

// RecordBotMetrics atomically increments inbound/outbound/command/user counters for a bot.
func (r *PostgresRepository) RecordBotMetrics(ctx context.Context, tenantID, botID string, inboundDelta, outboundDelta int64, cmdDeltas map[string]int64, userDeltas []BotUserStatDelta) error {
	return r.RecordBotMetricsBatch(ctx, []BotMetricsDelta{{BotID: botID, TenantID: tenantID, Inbound: inboundDelta, Outbound: outboundDelta, Commands: cmdDeltas, Users: userDeltas}})
}

// GetBotMetrics returns aggregated metrics and active user count for a bot.
func (r *PostgresRepository) GetBotMetrics(ctx context.Context, tenantID, botID string) (BotMetrics, error) {
	out := BotMetrics{
		BotID:         botID,
		TenantID:      tenantID,
		CommandCounts: make(map[string]int64),
	}
	var cmdRaw []byte
	const q = `
		SELECT inbound_count, outbound_count, command_counts, updated_at
		FROM bot_metrics
		WHERE bot_id = $1 AND tenant_id = $2`
	err := r.pool.QueryRow(ctx, q, botID, tenantID).Scan(&out.InboundCount, &out.OutboundCount, &cmdRaw, &out.UpdatedAt)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return BotMetrics{}, fmt.Errorf("get bot metrics: %w", err)
	}
	if len(cmdRaw) > 0 {
		_ = json.Unmarshal(cmdRaw, &out.CommandCounts)
	}
	if out.CommandCounts == nil {
		out.CommandCounts = make(map[string]int64)
	}
	_ = r.pool.QueryRow(ctx, `SELECT COUNT(*)
		FROM bot_user_stats u JOIN bots b ON b.id = u.bot_id AND b.tenant_id = u.tenant_id
		WHERE u.bot_id = $1 AND u.tenant_id = $2
		  AND (b.wa_jid = '' OR u.user_jid <> b.wa_jid)`, botID, tenantID).Scan(&out.ActiveUsers)
	return out, nil
}

// ListTopBotUsers returns the most active users for a bot ordered by total messages + commands.
func (r *PostgresRepository) ListTopBotUsers(ctx context.Context, tenantID, botID string, limit int) ([]BotUserStat, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	const q = `
		SELECT u.bot_id, u.user_jid, u.display_name, u.message_count, u.command_count, u.last_seen
		FROM bot_user_stats u JOIN bots b ON b.id = u.bot_id AND b.tenant_id = u.tenant_id
		WHERE u.bot_id = $1 AND u.tenant_id = $2
		  AND (b.wa_jid = '' OR u.user_jid <> b.wa_jid)
		ORDER BY (u.message_count + u.command_count) DESC, u.last_seen DESC
		LIMIT $3`
	rows, err := r.pool.Query(ctx, q, botID, tenantID, limit)
	if err != nil {
		return nil, fmt.Errorf("list top bot users: %w", err)
	}
	defer rows.Close()
	var list []BotUserStat
	for rows.Next() {
		var u BotUserStat
		if err := rows.Scan(&u.BotID, &u.UserJID, &u.DisplayName, &u.MessageCount, &u.CommandCount, &u.LastSeen); err != nil {
			return nil, fmt.Errorf("scan top bot user: %w", err)
		}
		if u.DisplayName == "" {
			u.DisplayName = u.UserJID
		}
		list = append(list, u)
	}
	return list, rows.Err()
}
