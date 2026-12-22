-- 0003_unified_ecosystem.sql
-- Unifies bans, daily quota usage, feature analytics, and active bot profile across Website, Telegram, and WhatsApp.

ALTER TABLE tenants
    ADD COLUMN IF NOT EXISTS active_bot_id TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS shared_bans (
    subject    TEXT PRIMARY KEY,
    reason     TEXT NOT NULL DEFAULT '',
    banned_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS shared_quota_usage (
    day_key    TEXT NOT NULL,
    subject    TEXT NOT NULL,
    used_count INT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (day_key, subject)
);

CREATE TABLE IF NOT EXISTS shared_analytics (
    platform         TEXT NOT NULL,
    feature          TEXT NOT NULL,
    total_hits       BIGINT NOT NULL DEFAULT 0,
    success_hits     BIGINT NOT NULL DEFAULT 0,
    error_hits       BIGINT NOT NULL DEFAULT 0,
    total_latency_us BIGINT NOT NULL DEFAULT 0,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (platform, feature)
);
