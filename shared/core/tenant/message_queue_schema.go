package tenant

const messageQueueDDL = `
CREATE TABLE IF NOT EXISTS bot_messages (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    target_jid TEXT NOT NULL,
    direction TEXT NOT NULL DEFAULT 'outbound',
    message_type TEXT NOT NULL,
    body TEXT NOT NULL DEFAULT '',
    source TEXT NOT NULL,
    wa_message_id TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'queued',
    revision BIGINT NOT NULL DEFAULT 1,
    error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_bot_messages_history ON bot_messages (tenant_id,bot_id,created_at DESC,id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_bot_messages_wa_id ON bot_messages (bot_id, target_jid, direction, wa_message_id) WHERE wa_message_id <> '';
CREATE INDEX IF NOT EXISTS idx_bot_messages_wa_lookup ON bot_messages (bot_id,wa_message_id) WHERE wa_message_id <> '';
CREATE TABLE IF NOT EXISTS bot_jobs (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    message_id TEXT NOT NULL REFERENCES bot_messages(id) ON DELETE CASCADE,
    idempotency_key TEXT NOT NULL,
    payload_hash TEXT NOT NULL,
    payload BYTEA NOT NULL DEFAULT '',
    priority INT NOT NULL DEFAULT 10,
    state TEXT NOT NULL DEFAULT 'queued',
    attempts INT NOT NULL DEFAULT 0,
    run_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    claim_token TEXT NOT NULL DEFAULT '',
    claim_until TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (bot_id, idempotency_key)
);
CREATE INDEX IF NOT EXISTS idx_bot_jobs_due ON bot_jobs (bot_id,state,run_at,priority,created_at);
CREATE UNIQUE INDEX IF NOT EXISTS idx_bot_jobs_message ON bot_jobs (message_id);
CREATE TABLE IF NOT EXISTS bot_job_attempts (
    job_id TEXT NOT NULL REFERENCES bot_jobs(id) ON DELETE CASCADE,
    attempt INT NOT NULL,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ,
    status TEXT NOT NULL DEFAULT 'sending',
    error TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (job_id,attempt)
);
CREATE TABLE IF NOT EXISTS bot_message_receipts (
    message_id TEXT NOT NULL REFERENCES bot_messages(id) ON DELETE CASCADE,
    recipient_jid TEXT NOT NULL,
    receipt_type TEXT NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (message_id,recipient_jid,receipt_type)
);
CREATE TABLE IF NOT EXISTS bot_queue_settings (
    bot_id TEXT PRIMARY KEY REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    paused BOOLEAN NOT NULL DEFAULT FALSE,
    safe_mode BOOLEAN NOT NULL DEFAULT FALSE,
    min_interval_ms INT NOT NULL DEFAULT 1500,
    max_interval_ms INT NOT NULL DEFAULT 3000,
    rate_per_minute INT NOT NULL DEFAULT 20
);
ALTER TABLE bot_queue_settings ADD COLUMN IF NOT EXISTS typing_enabled BOOLEAN NOT NULL DEFAULT TRUE;
CREATE TABLE IF NOT EXISTS bot_media_assets (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    filename TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    content BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL DEFAULT NOW()+INTERVAL '7 days'
);
ALTER TABLE bot_jobs ADD COLUMN IF NOT EXISTS media_id TEXT REFERENCES bot_media_assets(id) ON DELETE SET NULL;
ALTER TABLE bot_jobs ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS idx_bot_jobs_media_id ON bot_jobs (media_id) WHERE media_id IS NOT NULL;
`
