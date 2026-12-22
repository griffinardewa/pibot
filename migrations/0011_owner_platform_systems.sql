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
    ('free', 'Free Plan', 0, 0, 1, 50, TRUE, 1),
    ('paid', 'Paid Plan', 25000, 30, 5, 1000, TRUE, 2)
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
