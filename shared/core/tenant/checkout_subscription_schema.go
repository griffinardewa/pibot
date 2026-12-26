package tenant

const checkoutSubscriptionDDL = `
ALTER TABLE plans ADD COLUMN IF NOT EXISTS max_groups INT;
UPDATE plans SET max_groups=CASE WHEN id LIKE 'max%' THEN 100 WHEN id LIKE 'pro%' THEN 20 ELSE 2 END WHERE max_groups IS NULL;
ALTER TABLE plans ALTER COLUMN max_groups SET DEFAULT 2;
ALTER TABLE plans ALTER COLUMN max_groups SET NOT NULL;
INSERT INTO plans(id,name,price_idr,duration_days,max_bots,daily_quota,max_groups,is_active,sort_order) VALUES
 ('pro30','Pro (30 Hari)',25000,30,2,1000,25,TRUE,3),
 ('max30','Max (30 Hari)',65000,30,8,5000,100,TRUE,4)
ON CONFLICT(id) DO UPDATE SET
 price_idr=EXCLUDED.price_idr,
 max_bots=EXCLUDED.max_bots,
 max_groups=EXCLUDED.max_groups,
 daily_quota=EXCLUDED.daily_quota;
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM plans WHERE id = 'pro30') THEN
        UPDATE tenants SET plan = 'pro30' WHERE plan = 'paid';
        UPDATE bots SET pool = 'pro30' WHERE pool = 'paid';
        IF to_regclass('public.bot_subscriptions') IS NOT NULL THEN
            UPDATE bot_subscriptions SET plan_id = 'pro30' WHERE plan_id = 'paid';
        END IF;
        IF to_regclass('public.invoices') IS NOT NULL THEN
            UPDATE invoices SET plan_id = 'pro30' WHERE plan_id = 'paid';
        END IF;
    END IF;
    DELETE FROM plans WHERE id = 'paid';
END $$;
ALTER TABLE tenants ADD COLUMN IF NOT EXISTS plan_scope TEXT NOT NULL DEFAULT 'legacy';
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS bot_id TEXT;
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS idempotency_key TEXT NOT NULL DEFAULT '';
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS request_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS duration_snapshot_days INT;
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS bonus_days INT NOT NULL DEFAULT 0;
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS promo_reserved BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ;
CREATE UNIQUE INDEX IF NOT EXISTS idx_invoices_checkout_idempotency ON invoices(tenant_id,idempotency_key) WHERE idempotency_key<>'';
CREATE TABLE IF NOT EXISTS bot_subscriptions (
    bot_id TEXT PRIMARY KEY REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    plan_id TEXT NOT NULL REFERENCES plans(id),
    status TEXT NOT NULL DEFAULT 'active',
    active_until TIMESTAMPTZ,
    last_invoice_id TEXT,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_bot_subscriptions_expiry ON bot_subscriptions (status,active_until);
INSERT INTO bot_subscriptions(bot_id,tenant_id,plan_id,active_until)
 SELECT b.id,b.tenant_id,b.pool,t.expires_at FROM bots b JOIN tenants t ON t.id=b.tenant_id JOIN plans p ON p.id=b.pool
 WHERE b.pool<>'free' ON CONFLICT(bot_id) DO NOTHING;
CREATE TABLE IF NOT EXISTS billing_reminders_sent (
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    active_until TIMESTAMPTZ NOT NULL,
    days_before INT NOT NULL,
    sent_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (bot_id,active_until,days_before)
);
CREATE TABLE IF NOT EXISTS bot_user_quota_overrides (
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    subject TEXT NOT NULL,
    daily_limit INT NOT NULL CHECK(daily_limit>=0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY(bot_id,subject)
);
CREATE TABLE IF NOT EXISTS subscription_events (
    id BIGSERIAL PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    status TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    dispatched_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_subscription_events_pending ON subscription_events(id) WHERE dispatched_at IS NULL;
`
