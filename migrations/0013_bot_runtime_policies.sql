CREATE TABLE IF NOT EXISTS bot_runtime_policy_revisions (
    bot_id TEXT PRIMARY KEY REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    revision BIGINT NOT NULL DEFAULT 0
);
ALTER TABLE bot_runtime_policy_revisions ADD COLUMN IF NOT EXISTS applied_revision BIGINT NOT NULL DEFAULT 0;
CREATE TABLE IF NOT EXISTS bot_command_policies (
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    command TEXT NOT NULL,
    enabled BOOLEAN,
    min_role TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (bot_id,command)
);
CREATE TABLE IF NOT EXISTS bot_feature_overrides (
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    target_scope TEXT NOT NULL CHECK (target_scope IN ('group','user')),
    target_jid TEXT NOT NULL,
    feature TEXT NOT NULL,
    enabled BOOLEAN NOT NULL,
    PRIMARY KEY (bot_id,target_scope,target_jid,feature)
);
