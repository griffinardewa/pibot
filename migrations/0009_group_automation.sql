-- 0009_group_automation.sql
-- Expand-only per-group keyword auto-replies / notes.
CREATE TABLE IF NOT EXISTS group_auto_replies (
    id         BIGSERIAL PRIMARY KEY,
    bot_id     TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    group_jid  TEXT NOT NULL,
    keyword    TEXT NOT NULL,
    reply_text TEXT NOT NULL,
    match_type TEXT NOT NULL DEFAULT 'exact', -- 'exact' | 'contains'
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (bot_id, group_jid, keyword)
);

CREATE INDEX IF NOT EXISTS idx_group_auto_replies_lookup
    ON group_auto_replies (bot_id, group_jid);
