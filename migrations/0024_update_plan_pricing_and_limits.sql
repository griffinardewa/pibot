-- 0024_update_plan_pricing_and_limits.sql
-- Set final launch pricing & limits for free, pro30, and max30.

UPDATE plans SET
    max_bots = 1,
    max_groups = 2
WHERE id = 'free';

UPDATE plans SET
    price_idr = 25000,
    duration_days = 30,
    max_bots = 2,
    max_groups = 25,
    daily_quota = 1000
WHERE id = 'pro30';

UPDATE plans SET
    price_idr = 65000,
    duration_days = 30,
    max_bots = 8,
    max_groups = 100,
    daily_quota = 5000
WHERE id = 'max30';
