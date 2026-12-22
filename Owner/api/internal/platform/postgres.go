package platform

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"pibot/owner/api/internal/auth"
	corebilling "pibot/shared/core/billing"
	"pibot/shared/core/settings"
)

var allowedBackupTables = []string{
	"tenants",
	"bots",
	"bot_access_policies",
	"bot_groups",
	"group_auto_replies",
	"group_warnings",
	"shared_bans",
	"system_settings",
	"plans",
	"promo_codes",
	"invoices",
	"broadcasts",
	"support_tickets",
	"support_messages",
}

// PostgresStore implements Store on the shared Pibot PostgreSQL database.
type PostgresStore struct {
	pool *pgxpool.Pool
}

// NewPostgresStore creates a PostgresStore backed by pool.
func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

// EnsureSchema applies idempotent expand-only tables for platform systems.
func (s *PostgresStore) EnsureSchema(ctx context.Context) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS system_settings (
    key        TEXT PRIMARY KEY,
    value      JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_by TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
INSERT INTO system_settings (key, value) VALUES
    ('maintenance', '{"website":false,"api":false,"whatsapp":false,"telegram":false,"message":"Sistem sedang dalam pemeliharaan. Silakan coba beberapa saat lagi."}'::jsonb),
    ('feature_flags', '{"disabled_features":[],"max_media_mb":25,"command_cooldown_sec":2,"rate_limit_per_min":30}'::jsonb),
    ('templates', '{"welcome_telegram":"Selamat datang di Pibot.id!","banner_website":"","expired_message":"Masa aktif paket kamu telah habis. Perpanjang untuk melanjutkan.","banned_message":"Akun kamu sedang dibatasi oleh sistem."}'::jsonb),
    ('alerts', '{"enabled":false,"telegram_chat_id":"","notify_on_down":true,"notify_on_recover":true,"notify_on_register":false,"notify_on_invoice":true}'::jsonb)
ON CONFLICT (key) DO NOTHING;

CREATE TABLE IF NOT EXISTS plans (
    id               TEXT PRIMARY KEY,
    name             TEXT NOT NULL,
    price_idr        BIGINT NOT NULL DEFAULT 0,
    duration_days    INT NOT NULL DEFAULT 30,
    max_bots         INT NOT NULL DEFAULT 1,
    daily_quota      INT NOT NULL DEFAULT 50,
    allowed_features JSONB NOT NULL DEFAULT '[]'::jsonb,
    is_active        BOOLEAN NOT NULL DEFAULT TRUE,
    sort_order       INT NOT NULL DEFAULT 0,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
INSERT INTO plans (id, name, price_idr, duration_days, max_bots, daily_quota, is_active, sort_order) VALUES
    ('free', 'Free Plan', 0, 0, 1, 50, TRUE, 1),
    ('paid', 'Paid Plan', 25000, 30, 5, 1000, TRUE, 2)
ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS promo_codes (
    code           TEXT PRIMARY KEY,
    discount_type  TEXT NOT NULL DEFAULT 'percent',
    discount_value BIGINT NOT NULL DEFAULT 0,
    max_uses       INT NOT NULL DEFAULT 0,
    used_count     INT NOT NULL DEFAULT 0,
    expires_at     TIMESTAMPTZ,
    is_active      BOOLEAN NOT NULL DEFAULT TRUE,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS invoices (
    id             TEXT PRIMARY KEY,
    tenant_id      TEXT NOT NULL,
    plan_id        TEXT NOT NULL,
    amount_idr     BIGINT NOT NULL DEFAULT 0,
    discount_idr   BIGINT NOT NULL DEFAULT 0,
    promo_code     TEXT NOT NULL DEFAULT '',
    status         TEXT NOT NULL DEFAULT 'pending',
    payment_method TEXT NOT NULL DEFAULT 'manual',
    note           TEXT NOT NULL DEFAULT '',
    paid_at        TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE invoices ADD COLUMN IF NOT EXISTS entitlement_applied_at TIMESTAMPTZ;
CREATE TABLE IF NOT EXISTS billing_webhook_events (
 event_id TEXT PRIMARY KEY,
 invoice_id TEXT NOT NULL REFERENCES invoices(id),
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS broadcasts (
    id              BIGSERIAL PRIMARY KEY,
    channel         TEXT NOT NULL DEFAULT 'all',
    target_segment  TEXT NOT NULL DEFAULT 'all',
    title           TEXT NOT NULL,
    message         TEXT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'queued',
    recipient_count INT NOT NULL DEFAULT 0,
    created_by      TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS support_tickets (
    id          BIGSERIAL PRIMARY KEY,
    tenant_id   TEXT NOT NULL DEFAULT '',
    subject     TEXT NOT NULL,
    category    TEXT NOT NULL DEFAULT 'general',
    status      TEXT NOT NULL DEFAULT 'open',
    priority    TEXT NOT NULL DEFAULT 'normal',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS broadcast_recipients (
    broadcast_id BIGINT NOT NULL REFERENCES broadcasts(id) ON DELETE CASCADE,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    PRIMARY KEY (broadcast_id, tenant_id)
);
CREATE INDEX IF NOT EXISTS idx_broadcast_recipients_tenant ON broadcast_recipients (tenant_id, broadcast_id DESC);

CREATE TABLE IF NOT EXISTS support_messages (
    id          BIGSERIAL PRIMARY KEY,
    ticket_id   BIGINT NOT NULL REFERENCES support_tickets(id) ON DELETE CASCADE,
    sender_type TEXT NOT NULL DEFAULT 'user',
    sender_id   TEXT NOT NULL DEFAULT '',
    message     TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);`
	_, err := s.pool.Exec(ctx, ddl)
	return err
}

func (s *PostgresStore) GetAllSettings(ctx context.Context) (map[string]json.RawMessage, error) {
	rows, err := s.pool.Query(ctx, `SELECT key, value FROM system_settings ORDER BY key ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]json.RawMessage)
	for rows.Next() {
		var k string
		var v []byte
		if err := rows.Scan(&k, &v); err == nil {
			out[k] = json.RawMessage(v)
		}
	}
	return out, rows.Err()
}

func (s *PostgresStore) SetSetting(ctx context.Context, actor auth.Identity, key string, value json.RawMessage) error {
	key = strings.ToLower(strings.TrimSpace(key))
	if key == "" || !json.Valid(value) || !validSetting(key, value) {
		return ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		INSERT INTO system_settings (key, value, updated_by, updated_at)
		VALUES ($1, $2::jsonb, $3, NOW())
		ON CONFLICT (key) DO UPDATE
		SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = NOW()
	`, key, string(value), actorID(actor)); err != nil {
		return err
	}
	if err := audit(ctx, tx, actor, "owner.setting.update", map[string]any{"key": key}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func validSetting(key string, raw json.RawMessage) bool {
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) != nil || object == nil {
		return false
	}
	switch key {
	case "maintenance":
		var cfg settings.MaintenanceConfig
		return json.Unmarshal(raw, &cfg) == nil && len(cfg.Message) <= 2000
	case "access":
		var cfg settings.AccessConfig
		return json.Unmarshal(raw, &cfg) == nil
	case "feature_flags":
		cfg := settings.FeatureFlagsConfig{MaxMediaMB: 25, CommandCooldownSec: 2, RateLimitPerMin: 30}
		return json.Unmarshal(raw, &cfg) == nil && cfg.MaxMediaMB >= 1 && cfg.MaxMediaMB <= 50 && cfg.CommandCooldownSec >= 0 && cfg.CommandCooldownSec <= 600 && cfg.RateLimitPerMin >= 1 && cfg.RateLimitPerMin <= 10000 && len(cfg.DisabledFeatures) <= 200
	case "templates":
		var cfg settings.TemplatesConfig
		return json.Unmarshal(raw, &cfg) == nil
	default:
		return true
	}
}
func (s *PostgresStore) ListPlans(ctx context.Context) ([]Plan, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, price_idr, duration_days, max_bots, max_groups, daily_quota, allowed_features, is_active, sort_order, updated_at
		FROM plans ORDER BY sort_order ASC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Plan, 0)
	for rows.Next() {
		var p Plan
		var feat []byte
		if err := rows.Scan(&p.ID, &p.Name, &p.PriceIDR, &p.DurationDays, &p.MaxBots, &p.MaxGroups, &p.DailyQuota, &feat, &p.IsActive, &p.SortOrder, &p.UpdatedAt); err != nil {
			return nil, err
		}
		p.AllowedFeatures = []string{}
		if len(feat) > 0 {
			_ = json.Unmarshal(feat, &p.AllowedFeatures)
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

func (s *PostgresStore) UpsertPlan(ctx context.Context, actor auth.Identity, p Plan) error {
	p.ID = strings.ToLower(strings.TrimSpace(p.ID))
	p.Name = strings.TrimSpace(p.Name)
	if p.ID == "" || p.Name == "" || p.PriceIDR < 0 || p.DurationDays < 0 || p.MaxBots < 0 || p.DailyQuota < 0 || (p.MaxGroups != nil && *p.MaxGroups < 0) {
		return ErrInvalidInput
	}
	if p.AllowedFeatures == nil {
		p.AllowedFeatures = []string{}
	}
	featJSON, _ := json.Marshal(p.AllowedFeatures)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		INSERT INTO plans (id, name, price_idr, duration_days, max_bots, daily_quota, allowed_features, is_active, sort_order, max_groups, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $9, COALESCE($10::int,2), NOW())
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name, price_idr = EXCLUDED.price_idr, duration_days = EXCLUDED.duration_days,
			max_bots = EXCLUDED.max_bots, max_groups=COALESCE($10::int,plans.max_groups), daily_quota = EXCLUDED.daily_quota,
			allowed_features = EXCLUDED.allowed_features, is_active = EXCLUDED.is_active,
			sort_order = EXCLUDED.sort_order, updated_at = NOW()
	`, p.ID, p.Name, p.PriceIDR, p.DurationDays, p.MaxBots, p.DailyQuota, string(featJSON), p.IsActive, p.SortOrder, p.MaxGroups); err != nil {
		return err
	}
	if err := audit(ctx, tx, actor, "owner.plan.upsert", map[string]any{"plan_id": p.ID, "price_idr": p.PriceIDR}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) DeletePlan(ctx context.Context, actor auth.Identity, id string) error {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" {
		return ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var inUse bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM bots WHERE pool=$1 UNION ALL SELECT 1 FROM tenants WHERE plan=$1 UNION ALL SELECT 1 FROM invoices WHERE plan_id=$1) OR $1='free'`, id).Scan(&inUse); err != nil {
		return err
	}
	if inUse {
		return ErrInvalidInput
	}
	tag, err := tx.Exec(ctx, `DELETE FROM plans WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := audit(ctx, tx, actor, "owner.plan.delete", map[string]any{"plan_id": id}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) ListPromoCodes(ctx context.Context) ([]PromoCode, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT code, discount_type, discount_value, max_uses, used_count, expires_at, is_active, created_at
		FROM promo_codes ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]PromoCode, 0)
	for rows.Next() {
		var pc PromoCode
		if err := rows.Scan(&pc.Code, &pc.DiscountType, &pc.DiscountValue, &pc.MaxUses, &pc.UsedCount, &pc.ExpiresAt, &pc.IsActive, &pc.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, pc)
	}
	return items, rows.Err()
}

func (s *PostgresStore) UpsertPromoCode(ctx context.Context, actor auth.Identity, pc PromoCode) error {
	pc.Code = strings.ToUpper(strings.TrimSpace(pc.Code))
	pc.DiscountType = strings.ToLower(strings.TrimSpace(pc.DiscountType))
	if pc.Code == "" || (pc.DiscountType != "percent" && pc.DiscountType != "fixed" && pc.DiscountType != "days") {
		return ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
		INSERT INTO promo_codes (code, discount_type, discount_value, max_uses, expires_at, is_active, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, NOW())
		ON CONFLICT (code) DO UPDATE SET
			discount_type = EXCLUDED.discount_type, discount_value = EXCLUDED.discount_value,
			max_uses = EXCLUDED.max_uses, expires_at = EXCLUDED.expires_at, is_active = EXCLUDED.is_active
	`, pc.Code, pc.DiscountType, pc.DiscountValue, pc.MaxUses, pc.ExpiresAt, pc.IsActive); err != nil {
		return err
	}
	if err := audit(ctx, tx, actor, "owner.promo.upsert", map[string]any{"code": pc.Code}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) DeletePromoCode(ctx context.Context, actor auth.Identity, code string) error {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `DELETE FROM promo_codes WHERE code = $1`, code)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := audit(ctx, tx, actor, "owner.promo.delete", map[string]any{"code": code}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) ListInvoices(ctx context.Context, status string, limit int) (InvoiceList, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	out := InvoiceList{Items: make([]Invoice, 0)}
	_ = s.pool.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(amount_idr - discount_idr) FILTER (WHERE status = 'paid'), 0)::bigint,
			COUNT(*) FILTER (WHERE status = 'pending')::bigint,
			COUNT(*) FILTER (WHERE status = 'paid')::bigint
		FROM invoices
	`).Scan(&out.TotalRevenueIDR, &out.PendingCount, &out.PaidCount)

	var rows pgx.Rows
	var err error
	if st := strings.ToLower(strings.TrimSpace(status)); st != "" {
		rows, err = s.pool.Query(ctx, `
			SELECT id, tenant_id, plan_id, amount_idr, discount_idr, promo_code, status, payment_method, note, paid_at, created_at
			FROM invoices WHERE status = $1 ORDER BY created_at DESC LIMIT $2
		`, st, limit)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT id, tenant_id, plan_id, amount_idr, discount_idr, promo_code, status, payment_method, note, paid_at, created_at
			FROM invoices ORDER BY created_at DESC LIMIT $1
		`, limit)
	}
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var inv Invoice
		if err := rows.Scan(&inv.ID, &inv.TenantID, &inv.PlanID, &inv.AmountIDR, &inv.DiscountIDR, &inv.PromoCode, &inv.Status, &inv.PaymentMethod, &inv.Note, &inv.PaidAt, &inv.CreatedAt); err != nil {
			return out, err
		}
		out.Items = append(out.Items, inv)
	}
	return out, rows.Err()
}

func (s *PostgresStore) CreateInvoice(ctx context.Context, actor auth.Identity, inv Invoice) (Invoice, error) {
	inv.TenantID = strings.TrimSpace(inv.TenantID)
	inv.PlanID = strings.ToLower(strings.TrimSpace(inv.PlanID))
	if inv.TenantID == "" || inv.PlanID == "" || inv.AmountIDR < 0 || inv.DiscountIDR < 0 {
		return inv, ErrInvalidInput
	}
	if inv.ID == "" {
		inv.ID = "INV-" + strings.ToUpper(randomHex(4))
	}
	if inv.Status == "" {
		inv.Status = "pending"
	}
	if !slices.Contains([]string{"pending", "paid", "expired", "canceled"}, inv.Status) {
		return inv, ErrInvalidInput
	}
	if inv.PaymentMethod == "" {
		inv.PaymentMethod = "manual"
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return inv, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var target string
	if err = tx.QueryRow(ctx, `SELECT id FROM tenants WHERE id=$1`, inv.TenantID).Scan(&target); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return inv, ErrNotFound
		}
		return inv, err
	}
	if err = tx.QueryRow(ctx, `SELECT id FROM plans WHERE id=$1 AND is_active`, inv.PlanID).Scan(&target); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return inv, ErrNotFound
		}
		return inv, err
	}
	var paidAt *time.Time
	if inv.Status == "paid" {
		now := time.Now().UTC()
		paidAt = &now
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO invoices (id, tenant_id, plan_id, amount_idr, discount_idr, promo_code, status, payment_method, note, paid_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NOW())
		RETURNING paid_at, created_at
	`, inv.ID, inv.TenantID, inv.PlanID, inv.AmountIDR, inv.DiscountIDR, strings.ToUpper(strings.TrimSpace(inv.PromoCode)), inv.Status, inv.PaymentMethod, inv.Note, paidAt).Scan(&inv.PaidAt, &inv.CreatedAt)
	if err != nil {
		return inv, err
	}
	if inv.Status == "paid" {
		if err := corebilling.ApplyInvoiceEntitlement(ctx, tx, inv.ID); err != nil {
			return inv, err
		}
	}
	if err := audit(ctx, tx, actor, "owner.invoice.create", map[string]any{"invoice_id": inv.ID, "tenant_id": inv.TenantID, "amount_idr": inv.AmountIDR}); err != nil {
		return inv, err
	}
	if err := tx.Commit(ctx); err != nil {
		return inv, err
	}
	return inv, nil
}

func (s *PostgresStore) UpdateInvoiceStatus(ctx context.Context, actor auth.Identity, id, status string) error {
	id = strings.TrimSpace(id)
	status = strings.ToLower(strings.TrimSpace(status))
	if id == "" || (status != "pending" && status != "paid" && status != "expired" && status != "canceled") {
		return ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var previous string
	var targeted bool
	if err = tx.QueryRow(ctx, `SELECT status,bot_id IS NOT NULL FROM invoices WHERE id=$1 FOR UPDATE`, id).Scan(&previous, &targeted); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if targeted && previous != "pending" && previous != status {
		return ErrInvalidInput
	}
	tag, err := tx.Exec(ctx, `
		UPDATE invoices
		SET status = $2, paid_at = CASE WHEN $2 = 'paid' THEN COALESCE(paid_at, NOW()) ELSE paid_at END
		WHERE id = $1
	`, id, status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if status == "paid" {
		if err := corebilling.ApplyInvoiceEntitlement(ctx, tx, id); err != nil {
			return err
		}
	}
	if status == "expired" || status == "canceled" {
		if err := corebilling.ReleaseInvoicePromo(ctx, tx, id); err != nil {
			return err
		}
	}
	if err := audit(ctx, tx, actor, "owner.invoice.status", map[string]any{"invoice_id": id, "status": status}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) ListBroadcasts(ctx context.Context, limit int) ([]Broadcast, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, channel, target_segment, title, message, status, recipient_count, created_by, created_at
		FROM broadcasts ORDER BY created_at DESC LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Broadcast, 0)
	for rows.Next() {
		var b Broadcast
		if err := rows.Scan(&b.ID, &b.Channel, &b.TargetSegment, &b.Title, &b.Message, &b.Status, &b.RecipientCount, &b.CreatedBy, &b.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, b)
	}
	return items, rows.Err()
}

func (s *PostgresStore) CreateBroadcast(ctx context.Context, actor auth.Identity, b Broadcast) (Broadcast, error) {
	b.Title = strings.TrimSpace(b.Title)
	b.Message = strings.TrimSpace(b.Message)
	if b.Title == "" || b.Message == "" {
		return b, ErrInvalidInput
	}
	if b.Channel == "" {
		b.Channel = "all"
	}
	if b.TargetSegment == "" {
		b.TargetSegment = "all"
	}
	if b.Status == "" {
		b.Status = "published"
	}
	if b.Status != "published" && b.Status != "queued" && b.Status != "draft" {
		return b, ErrInvalidInput
	}
	if !slices.Contains([]string{"all", "website", "telegram", "whatsapp"}, b.Channel) || !slices.Contains([]string{"all", "paid", "free", "expiring_soon", "offline_bots"}, b.TargetSegment) || len([]rune(b.Title)) > 160 || len([]rune(b.Message)) > 1500 {
		return b, ErrInvalidInput
	}
	b.CreatedBy = actorID(actor)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return b, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	err = tx.QueryRow(ctx, `
		INSERT INTO broadcasts (channel, target_segment, title, message, status, recipient_count, created_by, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
		RETURNING id, created_at
	`, b.Channel, b.TargetSegment, b.Title, b.Message, b.Status, b.RecipientCount, b.CreatedBy).Scan(&b.ID, &b.CreatedAt)
	if err != nil {
		return b, err
	}
	if b.Status == "published" {
		tag, err := tx.Exec(ctx, `INSERT INTO broadcast_recipients (broadcast_id, tenant_id)
    SELECT $1,t.id FROM tenants t WHERE
    ($2='all' OR ($2='paid' AND lower(t.plan)<>'free') OR ($2='free' AND lower(t.plan)='free')
     OR ($2='expiring_soon' AND t.expires_at BETWEEN NOW() AND NOW()+INTERVAL '3 days')
     OR ($2='offline_bots' AND EXISTS(SELECT 1 FROM bots WHERE tenant_id=t.id AND status<>'connected')))
    AND ($3 IN ('all','website') OR ($3='telegram' AND t.telegram_id IS NOT NULL) OR
      ($3='whatsapp' AND EXISTS(SELECT 1 FROM bots WHERE tenant_id=t.id)))`, b.ID, b.TargetSegment, b.Channel)
		if err != nil {
			return b, err
		}
		b.RecipientCount = int(tag.RowsAffected())
		if _, err = tx.Exec(ctx, `UPDATE broadcasts SET recipient_count=$2 WHERE id=$1`, b.ID, b.RecipientCount); err != nil {
			return b, err
		}
	}
	if err := audit(ctx, tx, actor, "owner.broadcast.create", map[string]any{"broadcast_id": b.ID, "segment": b.TargetSegment, "recipients": b.RecipientCount}); err != nil {
		return b, err
	}
	if err := tx.Commit(ctx); err != nil {
		return b, err
	}
	return b, nil
}

func (s *PostgresStore) ListTickets(ctx context.Context, status string, limit int) ([]SupportTicket, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows pgx.Rows
	var err error
	if st := strings.ToLower(strings.TrimSpace(status)); st != "" {
		rows, err = s.pool.Query(ctx, `
			SELECT id, tenant_id, subject, category, status, priority, created_at, updated_at
			FROM support_tickets WHERE status = $1 ORDER BY updated_at DESC LIMIT $2
		`, st, limit)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT id, tenant_id, subject, category, status, priority, created_at, updated_at
			FROM support_tickets ORDER BY updated_at DESC LIMIT $1
		`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]SupportTicket, 0)
	for rows.Next() {
		var t SupportTicket
		if err := rows.Scan(&t.ID, &t.TenantID, &t.Subject, &t.Category, &t.Status, &t.Priority, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		items = append(items, t)
	}
	return items, rows.Err()
}

func (s *PostgresStore) GetTicketDetail(ctx context.Context, id int64) (TicketDetail, error) {
	var d TicketDetail
	err := s.pool.QueryRow(ctx, `
		SELECT id, tenant_id, subject, category, status, priority, created_at, updated_at
		FROM support_tickets WHERE id = $1
	`, id).Scan(&d.Ticket.ID, &d.Ticket.TenantID, &d.Ticket.Subject, &d.Ticket.Category, &d.Ticket.Status, &d.Ticket.Priority, &d.Ticket.CreatedAt, &d.Ticket.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return d, ErrNotFound
		}
		return d, err
	}
	d.Messages = make([]SupportMessage, 0)
	rows, err := s.pool.Query(ctx, `
		SELECT id, ticket_id, sender_type, sender_id, message, created_at
		FROM support_messages WHERE ticket_id = $1 ORDER BY created_at ASC
	`, id)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var m SupportMessage
			if err := rows.Scan(&m.ID, &m.TicketID, &m.SenderType, &m.SenderID, &m.Message, &m.CreatedAt); err == nil {
				d.Messages = append(d.Messages, m)
			}
		}
	}
	return d, nil
}

func (s *PostgresStore) CreateTicket(ctx context.Context, actor auth.Identity, tenantID, subject, category, priority, message string) (SupportTicket, error) {
	subject = strings.TrimSpace(subject)
	message = strings.TrimSpace(message)
	if subject == "" || message == "" {
		return SupportTicket{}, ErrInvalidInput
	}
	if category == "" {
		category = "general"
	}
	if priority == "" {
		priority = "normal"
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return SupportTicket{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var t SupportTicket
	err = tx.QueryRow(ctx, `
		INSERT INTO support_tickets (tenant_id, subject, category, status, priority, created_at, updated_at)
		VALUES ($1, $2, $3, 'open', $4, NOW(), NOW())
		RETURNING id, tenant_id, subject, category, status, priority, created_at, updated_at
	`, strings.TrimSpace(tenantID), subject, category, priority).Scan(&t.ID, &t.TenantID, &t.Subject, &t.Category, &t.Status, &t.Priority, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		return t, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO support_messages (ticket_id, sender_type, sender_id, message, created_at)
		VALUES ($1, 'owner', $2, $3, NOW())
	`, t.ID, actorID(actor), message); err != nil {
		return t, err
	}
	if err := audit(ctx, tx, actor, "owner.ticket.create", map[string]any{"ticket_id": t.ID}); err != nil {
		return t, err
	}
	if err := tx.Commit(ctx); err != nil {
		return t, err
	}
	return t, nil
}

func (s *PostgresStore) ReplyTicket(ctx context.Context, actor auth.Identity, ticketID int64, message, nextStatus string) error {
	message = strings.TrimSpace(message)
	if ticketID <= 0 || message == "" {
		return ErrInvalidInput
	}
	if nextStatus == "" {
		nextStatus = "replied"
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
		INSERT INTO support_messages (ticket_id, sender_type, sender_id, message, created_at)
		VALUES ($1, 'owner', $2, $3, NOW())
	`, ticketID, actorID(actor), message); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE support_tickets SET status = $2, updated_at = NOW() WHERE id = $1`, ticketID, nextStatus)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := audit(ctx, tx, actor, "owner.ticket.reply", map[string]any{"ticket_id": ticketID, "status": nextStatus}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) SetTicketStatus(ctx context.Context, actor auth.Identity, ticketID int64, status string) error {
	status = strings.ToLower(strings.TrimSpace(status))
	if ticketID <= 0 || (status != "open" && status != "replied" && status != "closed") {
		return ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `UPDATE support_tickets SET status = $2, updated_at = NOW() WHERE id = $1`, ticketID, status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := audit(ctx, tx, actor, "owner.ticket.status", map[string]any{"ticket_id": ticketID, "status": status}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ExportBackup exports selected (or all allowlisted) tables as a JSON-friendly snapshot map.
func (s *PostgresStore) ExportBackup(ctx context.Context, actor auth.Identity, requested []string) (map[string]any, error) {
	tables := make([]string, 0, len(allowedBackupTables))
	if len(requested) == 0 {
		tables = append(tables, allowedBackupTables...)
	} else {
		for _, t := range requested {
			t = strings.ToLower(strings.TrimSpace(t))
			if slices.Contains(allowedBackupTables, t) {
				tables = append(tables, t)
			}
		}
	}

	backup := map[string]any{
		"exported_at": time.Now().UTC().Format(time.RFC3339),
		"exported_by": actorID(actor),
		"tables":      map[string]any{},
	}
	tableData := backup["tables"].(map[string]any)

	for _, tbl := range tables {
		rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT * FROM %s LIMIT 5000`, tbl))
		if err != nil {
			continue
		}
		descs := rows.FieldDescriptions()
		cols := make([]string, len(descs))
		for i, fd := range descs {
			cols[i] = fd.Name
		}
		records := make([]map[string]any, 0)
		for rows.Next() {
			vals, err := rows.Values()
			if err != nil {
				break
			}
			rec := make(map[string]any, len(cols))
			for i, c := range cols {
				rec[c] = vals[i]
			}
			records = append(records, rec)
		}
		rows.Close()
		tableData[tbl] = records
	}

	raw, _ := json.Marshal(map[string]any{"tables": tables})
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO audit_logs (tenant_id, bot_id, actor_type, actor_id, action, detail, created_at)
		VALUES ('system', '', 'owner', $1, 'owner.backup.export', $2::jsonb, NOW())
	`, actorID(actor), string(raw))

	return backup, nil
}

func actorID(actor auth.Identity) string {
	if actor.ID != "" {
		return actor.ID
	}
	return actor.Email
}

func audit(ctx context.Context, tx pgx.Tx, actor auth.Identity, action string, detail map[string]any) error {
	raw, _ := json.Marshal(detail)
	_, err := tx.Exec(ctx, `
		INSERT INTO audit_logs (tenant_id, bot_id, actor_type, actor_id, action, detail, created_at)
		VALUES ('system', '', 'owner', $1, $2, $3::jsonb, NOW())
	`, actorID(actor), action, string(raw))
	return err
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
