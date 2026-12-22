package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"pibot/owner/api/internal/auth"
	corebilling "pibot/shared/core/billing"
)

// PostgresStore performs Owner control mutations against the shared PostgreSQL database.
type PostgresStore struct {
	pool *pgxpool.Pool
}

// NewPostgresStore creates a PostgresStore backed by pool.
func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

// UpsertBan inserts or updates a global ban and appends an audit log entry.
func (s *PostgresStore) UpsertBan(ctx context.Context, actor auth.Identity, subject, reason string, expiresAt *time.Time) error {
	subject = strings.TrimSpace(subject)
	reason = strings.TrimSpace(reason)
	if subject == "" {
		return ErrInvalidInput
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		INSERT INTO shared_bans (subject, reason, banned_at, expires_at)
		VALUES ($1, $2, NOW(), $3)
		ON CONFLICT (subject) DO UPDATE
		SET reason = EXCLUDED.reason,
		    banned_at = NOW(),
		    expires_at = EXCLUDED.expires_at
	`, subject, reason, expiresAt); err != nil {
		return fmt.Errorf("upsert ban: %w", err)
	}

	if err := writeAudit(ctx, tx, actor, "system", "", "owner.ban.upsert", map[string]any{
		"subject":    subject,
		"reason":     reason,
		"expires_at": expiresAt,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RemoveBan lifts a global ban and appends an audit log entry.
func (s *PostgresStore) RemoveBan(ctx context.Context, actor auth.Identity, subject string) error {
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return ErrInvalidInput
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `DELETE FROM shared_bans WHERE subject = $1`, subject)
	if err != nil {
		return fmt.Errorf("delete ban: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	if err := writeAudit(ctx, tx, actor, "system", "", "owner.ban.remove", map[string]any{
		"subject": subject,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// UpdateUserPlan updates a tenant's plan and optional expiry timestamp with audit logging.
func (s *PostgresStore) UpdateUserPlan(ctx context.Context, actor auth.Identity, tenantID, plan string, expiresAt *time.Time) error {
	tenantID = strings.TrimSpace(tenantID)
	normPlan := strings.ToLower(strings.TrimSpace(plan))
	if tenantID == "" || normPlan == "" {
		return ErrInvalidInput
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err = corebilling.AssignAccountPlan(ctx, tx, tenantID, normPlan, expiresAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if err := writeAudit(ctx, tx, actor, tenantID, "", "owner.user.plan_update", map[string]any{
		"plan":       normPlan,
		"expires_at": expiresAt,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SetBotPowerLevel updates a bot's power level ("active", "paused", or "safe") and records an audit log.
func (s *PostgresStore) SetBotPowerLevel(ctx context.Context, actor auth.Identity, botID, powerLevel string) (string, error) {
	botID = strings.TrimSpace(botID)
	normLevel, err := ValidatePowerLevel(powerLevel)
	if botID == "" || err != nil {
		return "", ErrInvalidInput
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var tenantID string
	err = tx.QueryRow(ctx, `
		UPDATE bots
		SET power_level = $2,
		    updated_at = NOW()
		WHERE id = $1
		RETURNING tenant_id
	`, botID, normLevel).Scan(&tenantID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("update bot power: %w", err)
	}

	if err := writeAudit(ctx, tx, actor, tenantID, botID, "owner.bot.power_update", map[string]any{
		"power_level": normLevel,
	}); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return tenantID, nil
}

// RevokeUserSessions deletes all active web_sessions for a tenant and records an audit log.
func (s *PostgresStore) RevokeUserSessions(ctx context.Context, actor auth.Identity, tenantID string) (int64, error) {
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == "" {
		return 0, ErrInvalidInput
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `DELETE FROM web_sessions WHERE tenant_id = $1`, tenantID)
	if err != nil {
		return 0, fmt.Errorf("revoke sessions: %w", err)
	}
	removed := tag.RowsAffected()

	if err := writeAudit(ctx, tx, actor, tenantID, "", "owner.user.sessions_revoke", map[string]any{
		"removed": removed,
	}); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return removed, nil
}

// ReleaseBotLease deletes a bot's instance lease row and records an audit log.
func (s *PostgresStore) ReleaseBotLease(ctx context.Context, actor auth.Identity, botID string) error {
	botID = strings.TrimSpace(botID)
	if botID == "" {
		return ErrInvalidInput
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `DELETE FROM bot_instance_leases WHERE bot_id = $1`, botID)
	if err != nil {
		return fmt.Errorf("release lease: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	if err := writeAudit(ctx, tx, actor, "system", botID, "owner.bot.lease_release", map[string]any{
		"bot_id": botID,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ResetQuota clears a subject's daily quota usage counter and records an audit log.
func (s *PostgresStore) ResetQuota(ctx context.Context, actor auth.Identity, dayKey, subject string) error {
	dayKey = strings.TrimSpace(dayKey)
	subject = strings.TrimSpace(subject)
	if dayKey == "" {
		dayKey = time.Now().UTC().Format("2006-01-02")
	}
	if subject == "" {
		return ErrInvalidInput
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `DELETE FROM shared_quota_usage WHERE day_key = $1 AND subject = $2`, dayKey, subject)
	if err != nil {
		return fmt.Errorf("reset quota: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	if err := writeAudit(ctx, tx, actor, "system", "", "owner.quota.reset", map[string]any{
		"day_key": dayKey,
		"subject": subject,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ResetGroupWarnings deletes warnings for one user (or the whole group when userJID is empty) with audit logging.
func (s *PostgresStore) ResetGroupWarnings(ctx context.Context, actor auth.Identity, botID, groupJID, userJID string) (int64, error) {
	botID = strings.TrimSpace(botID)
	groupJID = strings.TrimSpace(groupJID)
	userJID = strings.TrimSpace(userJID)
	if botID == "" || groupJID == "" {
		return 0, ErrInvalidInput
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		tag interface{ RowsAffected() int64 }
	)
	if userJID != "" {
		t, execErr := tx.Exec(ctx, `DELETE FROM group_warnings WHERE bot_id = $1 AND group_jid = $2 AND user_jid = $3`, botID, groupJID, userJID)
		err = execErr
		tag = t
	} else {
		t, execErr := tx.Exec(ctx, `DELETE FROM group_warnings WHERE bot_id = $1 AND group_jid = $2`, botID, groupJID)
		err = execErr
		tag = t
	}
	if err != nil {
		return 0, fmt.Errorf("reset group warnings: %w", err)
	}
	removed := tag.RowsAffected()

	if err := writeAudit(ctx, tx, actor, "system", botID, "owner.group.warnings_reset", map[string]any{
		"group_jid": groupJID,
		"user_jid":  userJID,
		"removed":   removed,
	}); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return removed, nil
}

// UpdateUserProfile updates editable fields on a tenant account with audit logging.
func (s *PostgresStore) UpdateUserProfile(ctx context.Context, actor auth.Identity, tenantID string, in UserProfileInput) error {
	tenantID = strings.TrimSpace(tenantID)
	name := strings.TrimSpace(in.Name)
	email := strings.ToLower(strings.TrimSpace(in.Email))
	role := strings.ToLower(strings.TrimSpace(in.Role))
	if tenantID == "" || name == "" || email == "" || (role != "user" && role != "owner") {
		return ErrInvalidInput
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		UPDATE tenants
		SET name = $2,
		    email = $3,
		    role = $4,
		    personal_wa_phone = $5,
		    active_bot_id = $6,
		    updated_at = NOW()
		WHERE id = $1
	`, tenantID, name, email, role, strings.TrimSpace(in.PersonalWAPhone), strings.TrimSpace(in.ActiveBotID))
	if err != nil {
		return fmt.Errorf("update user profile: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := writeAudit(ctx, tx, actor, tenantID, "", "owner.user.profile_update", map[string]any{
		"name":  name,
		"email": email,
		"role":  role,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SetUserPassword resets a tenant's bcrypt password hash directly from the Owner panel.
func (s *PostgresStore) SetUserPassword(ctx context.Context, actor auth.Identity, tenantID, newPassword string) error {
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == "" || len(newPassword) < 6 {
		return ErrInvalidInput
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `UPDATE tenants SET password_hash = $2, updated_at = NOW() WHERE id = $1`, tenantID, string(hash))
	if err != nil {
		return fmt.Errorf("update password: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(ctx, `DELETE FROM web_sessions WHERE tenant_id=$1`, tenantID); err != nil {
		return err
	}
	if err := writeAudit(ctx, tx, actor, tenantID, "", "owner.user.password_reset", map[string]any{
		"tenant_id": tenantID,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// DeleteUser permanently deletes a tenant (cascading owned bots/sessions via FK) and records an audit log.
func (s *PostgresStore) DeleteUser(ctx context.Context, actor auth.Identity, tenantID string) error {
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == "" {
		return ErrInvalidInput
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenantID)
	if err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := writeAudit(ctx, tx, actor, tenantID, "", "owner.user.delete", map[string]any{
		"tenant_id": tenantID,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RevokeAllSessions terminates every active session in web_sessions across all users.
func (s *PostgresStore) RevokeAllSessions(ctx context.Context, actor auth.Identity) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `DELETE FROM web_sessions`)
	if err != nil {
		return 0, fmt.Errorf("revoke all sessions: %w", err)
	}
	removed := tag.RowsAffected()
	if err := writeAudit(ctx, tx, actor, "system", "", "owner.sessions.revoke_all", map[string]any{
		"removed": removed,
	}); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return removed, nil
}

// UpdateBotConfig updates both bots metadata and bot_access_policies atomically.
func (s *PostgresStore) UpdateBotConfig(ctx context.Context, actor auth.Identity, botID string, in BotConfigInput) error {
	botID = strings.TrimSpace(botID)
	label := strings.TrimSpace(in.Label)
	poolVal := strings.ToLower(strings.TrimSpace(in.Pool))
	power, err := ValidatePowerLevel(in.PowerLevel)
	if botID == "" || label == "" || poolVal == "" || err != nil {
		return ErrInvalidInput
	}
	prefix := strings.TrimSpace(in.CommandPrefix)
	if prefix == "" {
		prefix = "."
	}
	scope := strings.ToLower(strings.TrimSpace(in.Scope))
	if scope != "semua" && scope != "grup" && scope != "pribadi" {
		scope = "semua"
	}

	disabled := in.DisabledFeatures
	if disabled == nil {
		disabled = []string{}
	}
	ownerWA := in.OwnerWAJIDs
	if ownerWA == nil {
		ownerWA = []string{}
	}
	allowedWA := in.AllowedWAJIDs
	if allowedWA == nil {
		allowedWA = []string{}
	}
	ownerTG := in.OwnerTelegramIDs
	if ownerTG == nil {
		ownerTG = []int64{}
	}
	allowedTG := in.AllowedTelegramIDs
	if allowedTG == nil {
		allowedTG = []int64{}
	}

	disabledJSON, _ := json.Marshal(disabled)
	ownerWAJSON, _ := json.Marshal(ownerWA)
	allowedWAJSON, _ := json.Marshal(allowedWA)
	ownerTGJSON, _ := json.Marshal(ownerTG)
	allowedTGJSON, _ := json.Marshal(allowedTG)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var tenantID, previousPlan string
	if err = tx.QueryRow(ctx, `SELECT tenant_id,pool FROM bots WHERE id=$1`, botID).Scan(&tenantID, &previousPlan); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if poolVal != previousPlan {
		if err = corebilling.AssignBotPlan(ctx, tx, tenantID, botID, poolVal); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrInvalidInput
			}
			return err
		}
	}
	err = tx.QueryRow(ctx, `
		UPDATE bots
		SET label = $2, power_level = $3, updated_at = NOW()
		WHERE id = $1
		RETURNING tenant_id
	`, botID, label, power).Scan(&tenantID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("update bot: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO bot_access_policies (
			bot_id, tenant_id, public_features, group_enabled, command_prefix, scope,
			sticker_pack_name, sticker_pack_publisher, disabled_features,
			owner_wa_jids, allowed_wa_jids, owner_telegram_ids, allowed_telegram_ids, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10::jsonb, $11::jsonb, $12::jsonb, $13::jsonb, NOW())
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
			updated_at = NOW()
	`, botID, tenantID, in.PublicFeatures, in.GroupEnabled, prefix, scope,
		strings.TrimSpace(in.StickerPackName), strings.TrimSpace(in.StickerPackPublisher),
		string(disabledJSON), string(ownerWAJSON), string(allowedWAJSON),
		string(ownerTGJSON), string(allowedTGJSON)); err != nil {
		return fmt.Errorf("upsert bot policy: %w", err)
	}

	if err := writeAudit(ctx, tx, actor, tenantID, botID, "owner.bot.config_update", map[string]any{
		"label":       label,
		"pool":        poolVal,
		"power_level": power,
		"prefix":      prefix,
		"scope":       scope,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// DeleteBot permanently removes a bot instance and records an audit log.
func (s *PostgresStore) DeleteBot(ctx context.Context, actor auth.Identity, botID string) error {
	botID = strings.TrimSpace(botID)
	if botID == "" {
		return ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var tenantID string
	err = tx.QueryRow(ctx, `DELETE FROM bots WHERE id = $1 RETURNING tenant_id`, botID).Scan(&tenantID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("delete bot: %w", err)
	}
	if err := writeAudit(ctx, tx, actor, tenantID, botID, "owner.bot.delete", map[string]any{"bot_id": botID}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// UpdateGroupConfig updates moderation flags, mode, max warnings, and rules on a group.
func (s *PostgresStore) UpdateGroupConfig(ctx context.Context, actor auth.Identity, in GroupConfigInput) error {
	botID := strings.TrimSpace(in.BotID)
	groupJID := strings.TrimSpace(in.GroupJID)
	if botID == "" || groupJID == "" {
		return ErrInvalidInput
	}
	mode := strings.TrimSpace(in.Mode)
	if mode == "" {
		mode = "aktif"
	}
	maxWarn := in.MaxWarnings
	if maxWarn <= 0 {
		maxWarn = 3
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		UPDATE bot_groups
		SET active = $3, mode = $4, welcome = $5, goodbye = $6,
		    anti_link = $7, anti_spam = $8, anti_toxic = $9,
		    anti_virtex = $10, anti_sticker_spam = $11, auto_kick = $12,
		    max_warnings = $13, rules_text = $14
		WHERE bot_id = $1 AND group_jid = $2
	`, botID, groupJID, in.Active, mode, in.Welcome, in.Goodbye,
		in.AntiLink, in.AntiSpam, in.AntiToxic, in.AntiVirtex, in.AntiStickerSpam, in.AutoKick,
		maxWarn, in.RulesText)
	if err != nil {
		return fmt.Errorf("update group config: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := writeAudit(ctx, tx, actor, "system", botID, "owner.group.config_update", map[string]any{
		"group_jid": groupJID,
		"active":    in.Active,
		"mode":      mode,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// UpsertGroupAutoReply adds or updates a keyword auto-reply rule for a group.
func (s *PostgresStore) UpsertGroupAutoReply(ctx context.Context, actor auth.Identity, in AutoReplyInput) error {
	botID := strings.TrimSpace(in.BotID)
	groupJID := strings.TrimSpace(in.GroupJID)
	keyword := strings.TrimSpace(in.Keyword)
	reply := strings.TrimSpace(in.ReplyText)
	matchType := strings.ToLower(strings.TrimSpace(in.MatchType))
	if botID == "" || groupJID == "" || keyword == "" || reply == "" {
		return ErrInvalidInput
	}
	if matchType != "contains" {
		matchType = "exact"
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		INSERT INTO group_auto_replies (bot_id, group_jid, keyword, reply_text, match_type, updated_at)
		VALUES ($1, $2, $3, $4, $5, NOW())
		ON CONFLICT (bot_id, group_jid, keyword) DO UPDATE
		SET reply_text = EXCLUDED.reply_text,
		    match_type = EXCLUDED.match_type,
		    updated_at = NOW()
	`, botID, groupJID, keyword, reply, matchType); err != nil {
		return fmt.Errorf("upsert auto-reply: %w", err)
	}
	if err := writeAudit(ctx, tx, actor, "system", botID, "owner.group.autoreply_upsert", map[string]any{
		"group_jid": groupJID,
		"keyword":   keyword,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// DeleteGroupAutoReply removes an auto-reply rule by ID.
func (s *PostgresStore) DeleteGroupAutoReply(ctx context.Context, actor auth.Identity, id int64) error {
	if id <= 0 {
		return ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `DELETE FROM group_auto_replies WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete auto-reply: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := writeAudit(ctx, tx, actor, "system", "", "owner.group.autoreply_delete", map[string]any{
		"id": id,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ExecuteSQL runs an arbitrary SQL query from the Owner SQL Console and caps displayed rows at 500.
func (s *PostgresStore) ExecuteSQL(ctx context.Context, actor auth.Identity, query string) (SQLResult, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return SQLResult{}, ErrInvalidInput
	}

	res := SQLResult{
		Query:   q,
		Columns: make([]string, 0),
		Rows:    make([][]string, 0),
	}

	start := time.Now()
	rows, err := s.pool.Query(ctx, q)
	if err != nil {
		return res, fmt.Errorf("sql error: %w", err)
	}
	defer rows.Close()

	descs := rows.FieldDescriptions()
	for _, fd := range descs {
		res.Columns = append(res.Columns, fd.Name)
	}

	const maxRows = 500
	for rows.Next() {
		if len(res.Rows) >= maxRows {
			break
		}
		vals, err := rows.Values()
		if err != nil {
			return res, fmt.Errorf("read row: %w", err)
		}
		strRow := make([]string, len(vals))
		for i, v := range vals {
			if v == nil {
				strRow[i] = "NULL"
			} else if b, ok := v.([]byte); ok {
				strRow[i] = string(b)
			} else {
				strRow[i] = fmt.Sprint(v)
			}
		}
		res.Rows = append(res.Rows, strRow)
	}
	if err := rows.Err(); err != nil {
		return res, fmt.Errorf("rows error: %w", err)
	}
	res.RowsAffected = rows.CommandTag().RowsAffected()
	res.DurationMS = float64(time.Since(start).Microseconds()) / 1000.0

	// Best-effort audit log entry for every console query.
	preview := q
	if len(preview) > 240 {
		preview = preview[:240] + "..."
	}
	actorID := actor.ID
	if actorID == "" {
		actorID = actor.Email
	}
	raw, _ := json.Marshal(map[string]any{
		"query":         preview,
		"rows_affected": res.RowsAffected,
		"duration_ms":   res.DurationMS,
	})
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO audit_logs (tenant_id, bot_id, actor_type, actor_id, action, detail, created_at)
		VALUES ('system', '', 'owner', $1, 'owner.console.sql', $2::jsonb, NOW())
	`, actorID, string(raw))

	return res, nil
}

func writeAudit(ctx context.Context, tx pgx.Tx, actor auth.Identity, tenantID, botID, action string, detail map[string]any) error {
	raw, err := json.Marshal(detail)
	if err != nil {
		raw = []byte(`{}`)
	}
	actorID := actor.ID
	if actorID == "" {
		actorID = actor.Email
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO audit_logs (tenant_id, bot_id, actor_type, actor_id, action, detail, created_at)
		VALUES ($1, $2, 'owner', $3, $4, $5::jsonb, NOW())
	`, tenantID, botID, actorID, action, string(raw))
	if err != nil {
		return fmt.Errorf("write audit log: %w", err)
	}
	return nil
}
