package tenant

const scheduleBroadcastDDL = `
CREATE TABLE IF NOT EXISTS bot_schedules (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    target_jid TEXT NOT NULL,
    text TEXT NOT NULL,
    timezone TEXT NOT NULL DEFAULT 'Asia/Jakarta',
    frequency TEXT NOT NULL DEFAULT 'once',
    state TEXT NOT NULL DEFAULT 'active',
    next_run_at TIMESTAMPTZ NOT NULL,
    creator_jid TEXT NOT NULL DEFAULT '',
    source TEXT NOT NULL,
    idempotency_key TEXT NOT NULL,
    request_hash TEXT NOT NULL DEFAULT '',
    revision BIGINT NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (bot_id,idempotency_key)
);
ALTER TABLE bot_schedules ADD COLUMN IF NOT EXISTS request_hash TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_bot_schedules_due ON bot_schedules (state,next_run_at);
CREATE TABLE IF NOT EXISTS bot_schedule_runs (
    schedule_id TEXT NOT NULL REFERENCES bot_schedules(id) ON DELETE CASCADE,
    occurrence_at TIMESTAMPTZ NOT NULL,
    job_id TEXT REFERENCES bot_jobs(id) ON DELETE SET NULL,
    status TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (schedule_id,occurrence_at)
);
CREATE TABLE IF NOT EXISTS bot_broadcasts (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    idempotency_key TEXT NOT NULL,
    request_hash TEXT NOT NULL DEFAULT '',
    target_type TEXT NOT NULL,
    message_type TEXT NOT NULL,
    body TEXT NOT NULL DEFAULT '',
    payload BYTEA NOT NULL DEFAULT '',
    scheduled_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (bot_id,idempotency_key)
);
ALTER TABLE bot_broadcasts ADD COLUMN IF NOT EXISTS request_hash TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_bot_broadcasts_history ON bot_broadcasts (tenant_id,bot_id,created_at DESC);
CREATE TABLE IF NOT EXISTS bot_broadcast_recipients (
    broadcast_id TEXT NOT NULL REFERENCES bot_broadcasts(id) ON DELETE CASCADE,
    recipient_jid TEXT NOT NULL,
    job_id TEXT NOT NULL REFERENCES bot_jobs(id) ON DELETE CASCADE,
    PRIMARY KEY (broadcast_id,recipient_jid),
    UNIQUE (job_id)
);
CREATE TABLE IF NOT EXISTS bot_broadcast_optins (
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    user_jid TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (bot_id,user_jid)
);
`
