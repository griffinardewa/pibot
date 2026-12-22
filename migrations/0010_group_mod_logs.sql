-- 0010_group_mod_logs.sql
-- Expand-only persistent moderation action logs per group.
CREATE TABLE IF NOT EXISTS group_mod_logs (
    id         BIGSERIAL PRIMARY KEY,
    bot_id     TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    group_jid  TEXT NOT NULL,
    user_jid   TEXT NOT NULL DEFAULT '',
    action     TEXT NOT NULL, -- 'delete' | 'warn' | 'kick' | 'foreign_kick' | 'lockdown'
    reason     TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_group_mod_logs_lookup
    ON group_mod_logs (bot_id, group_jid, created_at DESC);
