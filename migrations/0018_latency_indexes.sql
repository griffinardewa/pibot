-- 0018_latency_indexes.sql
-- Targeted partial/composite indexes for hot paths, scheduler cleanup, and login lookups.
-- Note: For large production tables run each statement with CREATE INDEX CONCURRENTLY outside a transaction.

-- Case-insensitive login lookups (GetTenantByIdentifier)
CREATE INDEX IF NOT EXISTS idx_tenants_lower_email ON tenants (LOWER(email));
CREATE INDEX IF NOT EXISTS idx_tenants_lower_name ON tenants (LOWER(name));

-- Session / audit / mod-log retention cleanup
CREATE INDEX IF NOT EXISTS idx_web_sessions_expires_at ON web_sessions (expires_at);
CREATE INDEX IF NOT EXISTS idx_audit_logs_created_at ON audit_logs (created_at);
CREATE INDEX IF NOT EXISTS idx_group_mod_logs_created_at ON group_mod_logs (created_at);

-- Hot bot_jobs queue polling, claim recovery, and sent-rate metrics
CREATE INDEX IF NOT EXISTS idx_bot_jobs_active_due
    ON bot_jobs (bot_id, state, run_at, priority, created_at, claim_until)
    WHERE state IN ('queued', 'retrying', 'sending');
CREATE INDEX IF NOT EXISTS idx_bot_jobs_sent_recent
    ON bot_jobs (bot_id, updated_at DESC)
    WHERE state = 'sent';

-- Hot bot_group_actions claim & expiry recovery
CREATE INDEX IF NOT EXISTS idx_group_actions_active_claim
    ON bot_group_actions (bot_id, run_at, claim_until, expires_at)
    WHERE status IN ('queued', 'sending');

-- Expired media pruning & auto-reply media reference lookup
CREATE INDEX IF NOT EXISTS idx_bot_media_assets_expires_at ON bot_media_assets (expires_at);
CREATE INDEX IF NOT EXISTS idx_group_auto_replies_media_id
    ON group_auto_replies (media_id)
    WHERE media_id IS NOT NULL;

-- Tenant add-ons (queried by settings reload, createBot, and scoped quota)
CREATE INDEX IF NOT EXISTS idx_tenant_addons_active_lookup
    ON tenant_addons (tenant_id, addon_type, expires_at);

-- Support tickets & schedules & group reports
CREATE INDEX IF NOT EXISTS idx_support_tickets_tenant_updated
    ON support_tickets (tenant_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_support_tickets_tenant_created
    ON support_tickets (tenant_id, created_at);
CREATE INDEX IF NOT EXISTS idx_bot_schedules_tenant_bot_next
    ON bot_schedules (tenant_id, bot_id, next_run_at);
CREATE INDEX IF NOT EXISTS idx_bot_group_reports_rate_limit
    ON bot_group_reports (bot_id, reporter_jid, created_at);

-- Group warnings & moderation log sorting + expiry cleanup
CREATE INDEX IF NOT EXISTS idx_group_warnings_group_created
    ON group_warnings (bot_id, group_jid, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_group_warnings_expires_at
    ON group_warnings (expires_at)
    WHERE expires_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_group_mod_logs_bot_created
    ON group_mod_logs (bot_id, created_at DESC, id DESC);

-- Active bans lookup & cleanup
CREATE INDEX IF NOT EXISTS idx_shared_bans_expires_at
    ON shared_bans (expires_at)
    WHERE expires_at IS NOT NULL;

-- Group member daily aggregation lookup by member_jid before day
CREATE INDEX IF NOT EXISTS idx_group_member_daily_member
    ON bot_group_member_daily (bot_id, group_jid, member_jid, day DESC);

-- Bot list ordering & top user tie-breaker
CREATE INDEX IF NOT EXISTS idx_bots_tenant_created
    ON bots (tenant_id, created_at DESC);
