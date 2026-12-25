-- Fase 2: Auto-Reply / FAQ, Pelanggan (CRM), dan Label Segmentasi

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
