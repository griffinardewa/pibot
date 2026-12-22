CREATE TABLE IF NOT EXISTS bot_instance_leases (
    bot_id      TEXT PRIMARY KEY,
    instance_id TEXT NOT NULL,
    token       TEXT NOT NULL,
    expires_at  TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_bot_instance_leases_expires
    ON bot_instance_leases (expires_at);
