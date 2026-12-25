-- 0023_remove_legacy_paid_plan.sql
-- Remove legacy duplicate 'paid' plan (superseded by 'pro30').
-- If referenced by existing subscriptions or invoices, deactivate instead of deleting.

DELETE FROM plans p
WHERE p.id = 'paid'
  AND NOT EXISTS (SELECT 1 FROM bot_subscriptions bs WHERE bs.plan_id = p.id)
  AND NOT EXISTS (SELECT 1 FROM invoices i WHERE i.plan_id = p.id);

UPDATE plans
SET is_active = FALSE, updated_at = NOW()
WHERE id = 'paid' AND is_active = TRUE;
