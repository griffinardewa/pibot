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

