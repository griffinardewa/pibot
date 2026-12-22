-- Persistent group warnings and customizable group rules.
ALTER TABLE bot_groups
    ADD COLUMN IF NOT EXISTS rules_text   TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS max_warnings INT  NOT NULL DEFAULT 3;

CREATE TABLE IF NOT EXISTS group_warnings (
    id         BIGSERIAL PRIMARY KEY,
    bot_id     TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    group_jid  TEXT NOT NULL,
    user_jid   TEXT NOT NULL,
    reason     TEXT NOT NULL DEFAULT '',
    issued_by  TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_group_warnings_lookup
    ON group_warnings (bot_id, group_jid, user_jid, created_at DESC);
