package tenant

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// EnsureSchema applies idempotent table and index definitions so a fresh PostgreSQL
// database is ready on startup. A session advisory lock prevents concurrent services from
// colliding on AccessExclusiveLock during simultaneous rollouts.
func EnsureSchema(ctx context.Context, pool *pgxpool.Pool) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire schema lock conn: %w", err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended('pibot.ensure_schema', 1))`); err != nil {
		return fmt.Errorf("acquire schema advisory lock: %w", err)
	}
	defer func() {
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock(hashtextextended('pibot.ensure_schema', 1))`)
	}()

	const ddl = `
CREATE TABLE IF NOT EXISTS tenants (
    id                TEXT PRIMARY KEY,
    name              TEXT NOT NULL,
    email             TEXT NOT NULL UNIQUE,
    password_hash     TEXT NOT NULL DEFAULT '',
    role              TEXT NOT NULL DEFAULT 'user',
    plan              TEXT NOT NULL DEFAULT 'free',
    telegram_id       BIGINT,
    telegram_username TEXT NOT NULL DEFAULT '',
    personal_wa_phone TEXT NOT NULL DEFAULT '',
    active_bot_id     TEXT NOT NULL DEFAULT '',
    expires_at        TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE tenants
    ADD COLUMN IF NOT EXISTS password_hash TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS role TEXT NOT NULL DEFAULT 'user',
    ADD COLUMN IF NOT EXISTS telegram_id BIGINT,
    ADD COLUMN IF NOT EXISTS telegram_username TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS personal_wa_phone TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS active_bot_id TEXT NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_tenants_telegram_id_unique
    ON tenants (telegram_id)
    WHERE telegram_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS web_sessions (
    token_hash  TEXT PRIMARY KEY,
    tenant_id   TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    expires_at  TIMESTAMPTZ NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_web_sessions_tenant ON web_sessions (tenant_id);

CREATE TABLE IF NOT EXISTS telegram_link_tokens (
    token       TEXT PRIMARY KEY,
    tenant_id   TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    expires_at  TIMESTAMPTZ NOT NULL,
    used_at     TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS bots (
    id              TEXT PRIMARY KEY,
    tenant_id       TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    label           TEXT NOT NULL,
    wa_jid          TEXT NOT NULL DEFAULT '',
    phone_number    TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'pending',
    power_level     TEXT NOT NULL DEFAULT 'active',
    pool            TEXT NOT NULL DEFAULT 'free',
    bot_mode        TEXT NOT NULL DEFAULT 'community' CHECK (bot_mode IN ('community', 'business')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_bots_wa_jid_unique
    ON bots (wa_jid)
    WHERE wa_jid <> '';

ALTER TABLE bots ADD COLUMN IF NOT EXISTS wa_device_jid TEXT NOT NULL DEFAULT '';
ALTER TABLE bots ADD COLUMN IF NOT EXISTS bot_mode TEXT NOT NULL DEFAULT 'community';
CREATE UNIQUE INDEX IF NOT EXISTS idx_bots_wa_device_jid_unique
    ON bots (wa_device_jid) WHERE wa_device_jid <> '';
CREATE INDEX IF NOT EXISTS idx_bots_active_restore ON bots (id)
    WHERE status IN ('pairing', 'connected', 'reconnecting');

CREATE INDEX IF NOT EXISTS idx_bots_tenant_id ON bots (tenant_id);
CREATE INDEX IF NOT EXISTS idx_bots_tenant_mode ON bots (tenant_id, bot_mode);

CREATE TABLE IF NOT EXISTS business_profiles (
    bot_id                  TEXT PRIMARY KEY REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id               TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    business_name           TEXT NOT NULL DEFAULT '',
    category                TEXT NOT NULL DEFAULT '',
    description             TEXT NOT NULL DEFAULT '',
    address                 TEXT NOT NULL DEFAULT '',
    timezone                TEXT NOT NULL DEFAULT 'Asia/Jakarta',
    operating_hours         JSONB NOT NULL DEFAULT '{}'::jsonb,
    away_message            TEXT NOT NULL DEFAULT '',
    greeting_message        TEXT NOT NULL DEFAULT '',
    payment_info            JSONB NOT NULL DEFAULT '{}'::jsonb,
    order_notify_group_jid  TEXT NOT NULL DEFAULT '',
    auto_pause_minutes      INT NOT NULL DEFAULT 30,
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_business_profiles_tenant ON business_profiles (tenant_id);

CREATE TABLE IF NOT EXISTS business_faqs (
    id          BIGSERIAL PRIMARY KEY,
    bot_id      TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id   TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    keywords    TEXT[] NOT NULL DEFAULT '{}',
    match_type  TEXT NOT NULL DEFAULT 'contains' CHECK (match_type IN ('contains', 'exact', 'starts_with')),
    reply_text  TEXT NOT NULL,
    priority    INT NOT NULL DEFAULT 0,
    enabled     BOOLEAN NOT NULL DEFAULT TRUE,
    hit_count   BIGINT NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_business_faqs_bot_enabled
    ON business_faqs (bot_id, enabled, priority DESC);
CREATE INDEX IF NOT EXISTS idx_business_faqs_tenant
    ON business_faqs (tenant_id);

CREATE TABLE IF NOT EXISTS business_customers (
    id              BIGSERIAL PRIMARY KEY,
    bot_id          TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id       TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    jid             TEXT NOT NULL,
    phone           TEXT NOT NULL DEFAULT '',
    name            TEXT NOT NULL DEFAULT '',
    address         TEXT NOT NULL DEFAULT '',
    notes           TEXT NOT NULL DEFAULT '',
    source          TEXT NOT NULL DEFAULT 'wa_dm',
    total_orders    INT NOT NULL DEFAULT 0,
    total_spent     BIGINT NOT NULL DEFAULT 0,
    last_message_at TIMESTAMPTZ,
    handoff_active  BOOLEAN NOT NULL DEFAULT FALSE,
    handoff_until   TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (bot_id, jid)
);

CREATE INDEX IF NOT EXISTS idx_business_customers_bot_recent
    ON business_customers (bot_id, last_message_at DESC NULLS LAST);
CREATE INDEX IF NOT EXISTS idx_business_customers_tenant
    ON business_customers (tenant_id);

CREATE TABLE IF NOT EXISTS business_tags (
    id          BIGSERIAL PRIMARY KEY,
    bot_id      TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id   TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    color       TEXT NOT NULL DEFAULT '#16a34a',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (bot_id, name)
);

CREATE TABLE IF NOT EXISTS business_customer_tags (
    customer_id BIGINT NOT NULL REFERENCES business_customers(id) ON DELETE CASCADE,
    tag_id      BIGINT NOT NULL REFERENCES business_tags(id) ON DELETE CASCADE,
    PRIMARY KEY (customer_id, tag_id)
);

CREATE TABLE IF NOT EXISTS business_products (
    id          BIGSERIAL PRIMARY KEY,
    bot_id      TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id   TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    sku         TEXT NOT NULL DEFAULT '',
    name        TEXT NOT NULL,
    category    TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    price       BIGINT NOT NULL DEFAULT 0 CHECK (price >= 0),
    stock       INT NOT NULL DEFAULT 0 CHECK (stock >= 0),
    is_preorder BOOLEAN NOT NULL DEFAULT FALSE,
    active      BOOLEAN NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_business_products_bot_active
    ON business_products (bot_id, active, name ASC);
CREATE INDEX IF NOT EXISTS idx_business_products_tenant
    ON business_products (tenant_id);

CREATE TABLE IF NOT EXISTS business_orders (
    id               BIGSERIAL PRIMARY KEY,
    invoice_no       TEXT NOT NULL,
    bot_id           TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id        TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    customer_id      BIGINT REFERENCES business_customers(id) ON DELETE SET NULL,
    customer_name    TEXT NOT NULL DEFAULT '',
    customer_phone   TEXT NOT NULL DEFAULT '',
    status           TEXT NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'awaiting_payment', 'paid', 'shipped', 'completed', 'cancelled')),
    items            JSONB NOT NULL DEFAULT '[]'::jsonb,
    subtotal         BIGINT NOT NULL DEFAULT 0,
    shipping_cost    BIGINT NOT NULL DEFAULT 0,
    discount         BIGINT NOT NULL DEFAULT 0,
    total            BIGINT NOT NULL DEFAULT 0,
    shipping_address TEXT NOT NULL DEFAULT '',
    courier          TEXT NOT NULL DEFAULT '',
    tracking_no      TEXT NOT NULL DEFAULT '',
    notes            TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (bot_id, invoice_no)
);

CREATE INDEX IF NOT EXISTS idx_business_orders_bot_status
    ON business_orders (bot_id, status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_business_orders_tenant
    ON business_orders (tenant_id);

CREATE TABLE IF NOT EXISTS business_messages (
    id          BIGSERIAL PRIMARY KEY,
    bot_id      TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id   TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    customer_id BIGINT REFERENCES business_customers(id) ON DELETE SET NULL,
    jid         TEXT NOT NULL,
    direction   TEXT NOT NULL CHECK (direction IN ('in', 'out')),
    sender_type TEXT NOT NULL CHECK (sender_type IN ('customer', 'bot', 'admin')),
    body        TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_business_messages_thread
    ON business_messages (bot_id, jid, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_business_messages_tenant_date
    ON business_messages (tenant_id, bot_id, created_at DESC);

CREATE TABLE IF NOT EXISTS business_followups (
    id               BIGSERIAL PRIMARY KEY,
    bot_id           TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id        TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    name             TEXT NOT NULL,
    trigger_type     TEXT NOT NULL DEFAULT 'unpaid_order' CHECK (trigger_type IN ('unpaid_order', 'completed_order')),
    delay_hours      INT NOT NULL DEFAULT 3 CHECK (delay_hours >= 1 AND delay_hours <= 720),
    message_template TEXT NOT NULL,
    enabled          BOOLEAN NOT NULL DEFAULT TRUE,
    sent_count       BIGINT NOT NULL DEFAULT 0,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_business_followups_bot
    ON business_followups (bot_id, enabled);

CREATE TABLE IF NOT EXISTS bot_access_policies (
    bot_id               TEXT PRIMARY KEY REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id            TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    public_features      BOOLEAN NOT NULL DEFAULT TRUE,
    group_enabled        BOOLEAN NOT NULL DEFAULT TRUE,
    command_prefix       TEXT NOT NULL DEFAULT '.',
    scope                TEXT NOT NULL DEFAULT 'semua',
    disabled_features    JSONB NOT NULL DEFAULT '[]'::jsonb,
    owner_wa_jids        JSONB NOT NULL DEFAULT '[]'::jsonb,
    allowed_wa_jids      JSONB NOT NULL DEFAULT '[]'::jsonb,
    owner_telegram_ids   JSONB NOT NULL DEFAULT '[]'::jsonb,
    allowed_telegram_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE bot_access_policies
    ADD COLUMN IF NOT EXISTS command_prefix TEXT NOT NULL DEFAULT '.',
    ADD COLUMN IF NOT EXISTS scope TEXT NOT NULL DEFAULT 'semua',
    ADD COLUMN IF NOT EXISTS sticker_pack_name TEXT NOT NULL DEFAULT 'sticker by',
    ADD COLUMN IF NOT EXISTS sticker_pack_publisher TEXT NOT NULL DEFAULT 'Pibot.id',
    ADD COLUMN IF NOT EXISTS disabled_features JSONB NOT NULL DEFAULT '[]'::jsonb;

CREATE INDEX IF NOT EXISTS idx_bot_access_tenant_id ON bot_access_policies (tenant_id);

CREATE TABLE IF NOT EXISTS audit_logs (
    id          BIGSERIAL PRIMARY KEY,
    tenant_id   TEXT NOT NULL,
    bot_id      TEXT NOT NULL DEFAULT '',
    actor_type  TEXT NOT NULL,
    actor_id    TEXT NOT NULL,
    action      TEXT NOT NULL,
    detail      JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_audit_logs_tenant_created ON audit_logs (tenant_id, created_at DESC);

CREATE TABLE IF NOT EXISTS bot_bus_messages (
    id          BIGSERIAL PRIMARY KEY,
    channel     TEXT NOT NULL,
    payload     JSONB NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_bot_bus_channel_id ON bot_bus_messages (channel, id);

CREATE TABLE IF NOT EXISTS bot_instance_leases (
    bot_id      TEXT PRIMARY KEY,
    instance_id TEXT NOT NULL,
    token       TEXT NOT NULL,
    expires_at  TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_bot_instance_leases_expires ON bot_instance_leases (expires_at);

CREATE TABLE IF NOT EXISTS bot_groups (
    bot_id            TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    group_jid         TEXT NOT NULL,
    tenant_id         TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    subject           TEXT NOT NULL DEFAULT '',
    participant_count INT NOT NULL DEFAULT 0,
    registered        BOOLEAN NOT NULL DEFAULT FALSE,
    active            BOOLEAN NOT NULL DEFAULT FALSE,
    mode              TEXT NOT NULL DEFAULT 'aktif',
    require_mention   BOOLEAN NOT NULL DEFAULT FALSE,
    welcome           BOOLEAN NOT NULL DEFAULT FALSE,
    goodbye           BOOLEAN NOT NULL DEFAULT FALSE,
    anti_link         BOOLEAN NOT NULL DEFAULT FALSE,
    anti_spam         BOOLEAN NOT NULL DEFAULT FALSE,
    anti_toxic        BOOLEAN NOT NULL DEFAULT FALSE,
    anti_virtex       BOOLEAN NOT NULL DEFAULT FALSE,
    anti_sticker_spam BOOLEAN NOT NULL DEFAULT FALSE,
    auto_kick         BOOLEAN NOT NULL DEFAULT FALSE,
    welcome_text      TEXT NOT NULL DEFAULT '',
    goodbye_text      TEXT NOT NULL DEFAULT '',
    mod_config        JSONB NOT NULL DEFAULT '{}'::jsonb,
    expires_at        TIMESTAMPTZ,
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (bot_id, group_jid)
);

ALTER TABLE bot_groups
    ADD COLUMN IF NOT EXISTS mod_config JSONB NOT NULL DEFAULT '{}'::jsonb;

CREATE TABLE IF NOT EXISTS group_auto_replies (
    id         BIGSERIAL PRIMARY KEY,
    bot_id     TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    group_jid  TEXT NOT NULL,
    keyword    TEXT NOT NULL,
    reply_text TEXT NOT NULL,
    match_type TEXT NOT NULL DEFAULT 'exact',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (bot_id, group_jid, keyword)
);

CREATE INDEX IF NOT EXISTS idx_group_auto_replies_lookup
    ON group_auto_replies (bot_id, group_jid);

CREATE TABLE IF NOT EXISTS group_mod_logs (
    id         BIGSERIAL PRIMARY KEY,
    bot_id     TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    group_jid  TEXT NOT NULL,
    user_jid   TEXT NOT NULL DEFAULT '',
    action     TEXT NOT NULL,
    reason     TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_group_mod_logs_lookup
    ON group_mod_logs (bot_id, group_jid, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_bot_groups_tenant ON bot_groups (tenant_id, bot_id);

CREATE TABLE IF NOT EXISTS bot_metrics (
    bot_id         TEXT PRIMARY KEY REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id      TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    inbound_count  BIGINT NOT NULL DEFAULT 0,
    outbound_count BIGINT NOT NULL DEFAULT 0,
    command_counts JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS bot_daily_metrics (
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    day DATE NOT NULL,
    inbound BIGINT NOT NULL DEFAULT 0,
    outbound BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (bot_id, day)
);
CREATE TABLE IF NOT EXISTS bot_daily_users (
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    day DATE NOT NULL,
    user_jid TEXT NOT NULL,
    messages BIGINT NOT NULL DEFAULT 0,
    commands BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (bot_id, day, user_jid)
);
CREATE TABLE IF NOT EXISTS bot_daily_features (
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    day DATE NOT NULL,
    feature TEXT NOT NULL,
    hits BIGINT NOT NULL DEFAULT 0,
    successes BIGINT NOT NULL DEFAULT 0,
    latency_us BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (bot_id, day, feature)
);
CREATE TABLE IF NOT EXISTS bot_daily_groups (
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    day DATE NOT NULL,
    group_jid TEXT NOT NULL,
    messages BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (bot_id, day, group_jid)
);

CREATE TABLE IF NOT EXISTS bot_user_stats (
    bot_id        TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id     TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_jid      TEXT NOT NULL,
    display_name  TEXT NOT NULL DEFAULT '',
    message_count BIGINT NOT NULL DEFAULT 0,
    command_count BIGINT NOT NULL DEFAULT 0,
    last_seen     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (bot_id, user_jid)
);

CREATE INDEX IF NOT EXISTS idx_bot_user_stats_bot_total ON bot_user_stats (bot_id, (message_count + command_count) DESC);

CREATE TABLE IF NOT EXISTS shared_bans (
    subject    TEXT PRIMARY KEY,
    reason     TEXT NOT NULL DEFAULT '',
    banned_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS shared_quota_usage (
    day_key    TEXT NOT NULL,
    subject    TEXT NOT NULL,
    used_count INT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (day_key, subject)
);

CREATE TABLE IF NOT EXISTS shared_analytics (
    platform         TEXT NOT NULL,
    feature          TEXT NOT NULL,
    total_hits       BIGINT NOT NULL DEFAULT 0,
    success_hits     BIGINT NOT NULL DEFAULT 0,
    error_hits       BIGINT NOT NULL DEFAULT 0,
    total_latency_us BIGINT NOT NULL DEFAULT 0,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (platform, feature)
);

ALTER TABLE bot_groups
    ADD COLUMN IF NOT EXISTS rules_text   TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS max_warnings INT  NOT NULL DEFAULT 3;

CREATE TABLE IF NOT EXISTS group_warnings (
    id         BIGSERIAL PRIMARY KEY,
    bot_id     TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    group_jid  TEXT NOT NULL,
    user_jid   TEXT NOT NULL,
    reason     TEXT NOT NULL DEFAULT '',
    issued_by  TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_group_warnings_lookup
    ON group_warnings (bot_id, group_jid, user_jid, created_at DESC);
-- 0011_owner_platform_systems.sql
-- Expand-only tables for Owner Panel: global maintenance mode, feature flags,
-- dynamic SaaS plans, promo codes, invoices, broadcasts, and support tickets.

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
    ('free', 'Free Plan', 0, 0, 1, 50, TRUE, 1)
ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS promo_codes (
    code           TEXT PRIMARY KEY,
    discount_type  TEXT NOT NULL DEFAULT 'percent', -- 'percent' | 'fixed' | 'days'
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
    status         TEXT NOT NULL DEFAULT 'pending', -- 'pending' | 'paid' | 'expired' | 'canceled'
    payment_method TEXT NOT NULL DEFAULT 'manual',
    note           TEXT NOT NULL DEFAULT '',
    paid_at        TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_invoices_status_created ON invoices (status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_invoices_tenant ON invoices (tenant_id);

ALTER TABLE invoices ADD COLUMN IF NOT EXISTS entitlement_applied_at TIMESTAMPTZ;
CREATE TABLE IF NOT EXISTS billing_webhook_events (
 event_id TEXT PRIMARY KEY,
 invoice_id TEXT NOT NULL REFERENCES invoices(id),
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS broadcasts (
    id              BIGSERIAL PRIMARY KEY,
    channel         TEXT NOT NULL DEFAULT 'all', -- 'website' | 'telegram' | 'whatsapp' | 'all'
    target_segment  TEXT NOT NULL DEFAULT 'all', -- 'all' | 'paid' | 'free' | 'expiring_soon' | 'offline_bots'
    title           TEXT NOT NULL,
    message         TEXT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'queued', -- 'draft' | 'queued' | 'sent'
    recipient_count INT NOT NULL DEFAULT 0,
    created_by      TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS support_tickets (
    id          BIGSERIAL PRIMARY KEY,
    tenant_id   TEXT NOT NULL DEFAULT '',
    subject     TEXT NOT NULL,
    category    TEXT NOT NULL DEFAULT 'general', -- 'bug' | 'billing' | 'feature' | 'general'
    status      TEXT NOT NULL DEFAULT 'open',    -- 'open' | 'replied' | 'closed'
    priority    TEXT NOT NULL DEFAULT 'normal',  -- 'low' | 'normal' | 'high'
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_support_tickets_status ON support_tickets (status, updated_at DESC);

CREATE TABLE IF NOT EXISTS support_messages (
    id          BIGSERIAL PRIMARY KEY,
    ticket_id   BIGINT NOT NULL REFERENCES support_tickets(id) ON DELETE CASCADE,
    sender_type TEXT NOT NULL DEFAULT 'user', -- 'user' | 'owner'
    sender_id   TEXT NOT NULL DEFAULT '',
    message     TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_support_messages_ticket ON support_messages (ticket_id, created_at ASC);


CREATE TABLE IF NOT EXISTS tenant_notes (
    id         BIGSERIAL PRIMARY KEY,
    tenant_id  TEXT NOT NULL,
    tags       TEXT NOT NULL DEFAULT '',
    note       TEXT NOT NULL,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE TABLE IF NOT EXISTS cms_articles (
    id         BIGSERIAL PRIMARY KEY,
    type       TEXT NOT NULL DEFAULT 'changelog',
    title      TEXT NOT NULL,
    body_md    TEXT NOT NULL,
    published  BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE TABLE IF NOT EXISTS global_auto_replies (
    id         BIGSERIAL PRIMARY KEY,
    keyword    TEXT NOT NULL UNIQUE,
    reply_text TEXT NOT NULL,
    match_type TEXT NOT NULL DEFAULT 'exact',
    is_active  BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE TABLE IF NOT EXISTS broadcast_recipients (
    broadcast_id BIGINT NOT NULL REFERENCES broadcasts(id) ON DELETE CASCADE,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    PRIMARY KEY (broadcast_id, tenant_id)
);
CREATE INDEX IF NOT EXISTS idx_broadcast_recipients_tenant ON broadcast_recipients (tenant_id, broadcast_id DESC);


CREATE TABLE IF NOT EXISTS user_wallets (
    tenant_id   TEXT PRIMARY KEY,
    balance_idr BIGINT NOT NULL DEFAULT 0,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE TABLE IF NOT EXISTS wallet_ledger (
    id            BIGSERIAL PRIMARY KEY,
    tenant_id     TEXT NOT NULL,
    delta_idr     BIGINT NOT NULL,
    balance_after BIGINT NOT NULL,
    reason        TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_wallet_ledger_tenant ON wallet_ledger (tenant_id, created_at DESC);

CREATE TABLE IF NOT EXISTS referral_codes (
    code            TEXT PRIMARY KEY,
    owner_tenant_id TEXT NOT NULL,
    commission_pct  INT NOT NULL DEFAULT 10,
    uses_count      INT NOT NULL DEFAULT 0,
    earned_idr      BIGINT NOT NULL DEFAULT 0,
    is_active       BOOLEAN NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS tenant_addons (
    id         BIGSERIAL PRIMARY KEY,
    tenant_id  TEXT NOT NULL,
    addon_type TEXT NOT NULL DEFAULT 'extra_bot',
    qty        INT NOT NULL DEFAULT 1,
    expires_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS invoice_refunds (
    id           BIGSERIAL PRIMARY KEY,
    invoice_id   TEXT NOT NULL,
    amount_idr   BIGINT NOT NULL DEFAULT 0,
    reason       TEXT NOT NULL DEFAULT '',
    processed_by TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS ip_rules (
    id         BIGSERIAL PRIMARY KEY,
    cidr       TEXT NOT NULL,
    action     TEXT NOT NULL DEFAULT 'block',
    reason     TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE TABLE IF NOT EXISTS global_domain_rules (
    pattern    TEXT PRIMARY KEY,
    action     TEXT NOT NULL DEFAULT 'block',
    reason     TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE TABLE IF NOT EXISTS login_history (
    id         BIGSERIAL PRIMARY KEY,
    actor_type TEXT NOT NULL DEFAULT 'owner',
    email      TEXT NOT NULL DEFAULT '',
    ip         TEXT NOT NULL DEFAULT '',
    user_agent TEXT NOT NULL DEFAULT '',
    success    BOOLEAN NOT NULL DEFAULT FALSE,
    reason     TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_login_history_created ON login_history (created_at DESC);
`
	fullDDL := ddl + "\n" + runtimeRulesDDL + "\n" + messageQueueDDL + "\n" + scheduleBroadcastDDL + "\n" + checkoutSubscriptionDDL + "\n" + groupOperationsDDL
	if _, err := pool.Exec(ctx, fullDDL); err != nil {
		return fmt.Errorf("ensure schema: %w", err)
	}
	return nil
}
