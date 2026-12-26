-- 0023_remove_legacy_paid_plan.sql
-- Permanently remove legacy duplicate 'paid' plan (superseded by 'pro30').
-- Migrate any referencing records to 'pro30' first, then delete the 'paid' plan row.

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
