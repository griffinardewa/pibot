-- 0008_group_moderation_config.sql
-- Expand-only per-group customizable moderation configuration (JSONB).
ALTER TABLE bot_groups
    ADD COLUMN IF NOT EXISTS mod_config JSONB NOT NULL DEFAULT '{}'::jsonb;
