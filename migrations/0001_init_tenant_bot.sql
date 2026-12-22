-- 0001_init_tenant_bot.sql
-- Expand-only initial schema for multi-tenant Pibot WhatsApp & control plane.

CREATE TABLE IF NOT EXISTS tenants (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    email       TEXT NOT NULL UNIQUE,
    plan        TEXT NOT NULL DEFAULT 'free',
    expires_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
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
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_bots_wa_jid_unique
    ON bots (wa_jid)
    WHERE wa_jid <> '';

CREATE INDEX IF NOT EXISTS idx_bots_tenant_id ON bots (tenant_id);

CREATE TABLE IF NOT EXISTS bot_access_policies (
    bot_id              TEXT PRIMARY KEY REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id           TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    public_features     BOOLEAN NOT NULL DEFAULT TRUE,
    group_enabled       BOOLEAN NOT NULL DEFAULT TRUE,
    owner_wa_jids       JSONB NOT NULL DEFAULT '[]'::jsonb,
    allowed_wa_jids     JSONB NOT NULL DEFAULT '[]'::jsonb,
    owner_telegram_ids  JSONB NOT NULL DEFAULT '[]'::jsonb,
    allowed_telegram_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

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
