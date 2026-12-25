-- Fase 1: Mode Bisnis (UMKM) & Profil Bisnis per Bot

ALTER TABLE bots
    ADD COLUMN IF NOT EXISTS bot_mode TEXT NOT NULL DEFAULT 'community';

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'chk_bots_bot_mode'
    ) THEN
        ALTER TABLE bots
            ADD CONSTRAINT chk_bots_bot_mode CHECK (bot_mode IN ('community', 'business'));
    END IF;
END $$;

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
