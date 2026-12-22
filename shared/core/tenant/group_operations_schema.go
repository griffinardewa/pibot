package tenant

const groupOperationsDDL = `
CREATE TABLE IF NOT EXISTS bot_group_action_schedules (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    group_jid TEXT NOT NULL,
    action TEXT NOT NULL,
    source TEXT NOT NULL,
    actor_jid TEXT NOT NULL DEFAULT '',
    timezone TEXT NOT NULL,
    frequency TEXT NOT NULL,
    next_run_at TIMESTAMPTZ NOT NULL,
    state TEXT NOT NULL DEFAULT 'active',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_group_action_schedule_due ON bot_group_action_schedules(next_run_at) WHERE state='active';
CREATE TABLE IF NOT EXISTS bot_group_actions (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    group_jid TEXT NOT NULL,
    action TEXT NOT NULL,
    argument TEXT NOT NULL DEFAULT '',
    source TEXT NOT NULL,
    actor_jid TEXT NOT NULL DEFAULT '',
    schedule_id TEXT REFERENCES bot_group_action_schedules(id) ON DELETE SET NULL,
    idempotency_key TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'queued',
    result JSONB NOT NULL DEFAULT '{}'::jsonb,
    error TEXT NOT NULL DEFAULT '',
    run_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    claim_token TEXT NOT NULL DEFAULT '',
    claim_until TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(bot_id,idempotency_key)
);
CREATE INDEX IF NOT EXISTS idx_group_actions_due ON bot_group_actions(bot_id,run_at) WHERE status IN ('queued','sending');
CREATE INDEX IF NOT EXISTS idx_group_actions_history ON bot_group_actions(bot_id,group_jid,created_at DESC);
ALTER TABLE group_warnings ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ;
ALTER TABLE group_auto_replies ADD COLUMN IF NOT EXISTS media_id TEXT REFERENCES bot_media_assets(id) ON DELETE SET NULL;
ALTER TABLE group_auto_replies ADD COLUMN IF NOT EXISTS media_type TEXT NOT NULL DEFAULT '';
ALTER TABLE group_auto_replies ADD COLUMN IF NOT EXISTS min_role TEXT NOT NULL DEFAULT 'all';
ALTER TABLE group_auto_replies ADD COLUMN IF NOT EXISTS cooldown_sec INT NOT NULL DEFAULT 0;
CREATE TABLE IF NOT EXISTS bot_group_member_daily (
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    group_jid TEXT NOT NULL,
    member_jid TEXT NOT NULL,
    day DATE NOT NULL,
    messages BIGINT NOT NULL DEFAULT 0,
    commands BIGINT NOT NULL DEFAULT 0,
    last_seen TIMESTAMPTZ NOT NULL,
    PRIMARY KEY(bot_id,group_jid,day,member_jid)
);
CREATE TABLE IF NOT EXISTS bot_group_members (
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    group_jid TEXT NOT NULL,
    member_jid TEXT NOT NULL,
    native_jid TEXT NOT NULL,
    role TEXT NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    active BOOLEAN NOT NULL DEFAULT TRUE,
    synced_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY(bot_id,group_jid,member_jid)
);
CREATE TABLE IF NOT EXISTS bot_group_reports (
    id BIGSERIAL PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    group_jid TEXT NOT NULL,
    reporter_jid TEXT NOT NULL,
    target_jid TEXT NOT NULL,
    message_id TEXT NOT NULL,
    reason TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'open',
    resolved_by TEXT NOT NULL DEFAULT '',
    resolution TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(bot_id,group_jid,reporter_jid,message_id)
);
CREATE INDEX IF NOT EXISTS idx_group_reports_lookup ON bot_group_reports(bot_id,group_jid,status,created_at DESC);
CREATE TABLE IF NOT EXISTS bot_group_member_mutes (
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    group_jid TEXT NOT NULL,
    member_jid TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    PRIMARY KEY(bot_id,group_jid,member_jid)
);
CREATE TABLE IF NOT EXISTS bot_contacts (
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    jid TEXT NOT NULL,
    label TEXT NOT NULL DEFAULT '',
    tier TEXT NOT NULL DEFAULT 'free',
    note TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ,
    hidden BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY(bot_id,jid)
);
`
