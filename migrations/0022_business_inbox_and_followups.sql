-- Fase 4: Inbox CS Live Chat & Follow-Up Otomatis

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
