package billing

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// AssignAccountPlan is the account-wide entitlement used by legacy and manual Owner controls.
func AssignAccountPlan(ctx context.Context, tx pgx.Tx, tenantID, planID string, expiry *time.Time) error {
	var plan string
	if err := tx.QueryRow(ctx, `SELECT id FROM plans WHERE id=$1 AND is_active`, planID).Scan(&plan); err != nil {
		return err
	}
	if planID == "free" {
		expiry = nil
	}
	tag, err := tx.Exec(ctx, `UPDATE tenants SET plan=$2,plan_scope='legacy',expires_at=$3,updated_at=NOW() WHERE id=$1`, tenantID, planID, expiry)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	if _, err = tx.Exec(ctx, `UPDATE bots SET pool=$2,updated_at=NOW() WHERE tenant_id=$1`, tenantID, planID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO bot_subscriptions(bot_id,tenant_id,plan_id,status,active_until)
 SELECT id,tenant_id,$2,'active',$3 FROM bots WHERE tenant_id=$1
 ON CONFLICT(bot_id) DO UPDATE SET plan_id=EXCLUDED.plan_id,status='active',active_until=EXCLUDED.active_until,last_invoice_id=NULL,updated_at=NOW()`, tenantID, planID, expiry); err != nil {
		return err
	}
	if err = enforceGroupLimit(ctx, tx, tenantID, ""); err != nil {
		return err
	}
	return recordSubscriptionChange(ctx, tx, tenantID, "", "updated")
}

// AssignBotPlan changes one bot's entitlement and updates account capacity from its subscriptions.
func AssignBotPlan(ctx context.Context, tx pgx.Tx, tenantID, botID, planID string) error {
	var days int
	if err := tx.QueryRow(ctx, `SELECT duration_days FROM plans WHERE id=$1 AND is_active`, planID).Scan(&days); err != nil {
		return err
	}
	var account string
	if err := tx.QueryRow(ctx, `SELECT id FROM tenants WHERE id=$1 FOR UPDATE`, tenantID).Scan(&account); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE bots SET pool=$3,updated_at=NOW() WHERE tenant_id=$1 AND id=$2`, tenantID, botID, planID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	if _, err = tx.Exec(ctx, `INSERT INTO bot_subscriptions(bot_id,tenant_id,plan_id,status,active_until) VALUES($1,$2,$3,'active',
 CASE WHEN $3='free' OR $4<=0 THEN NULL ELSE NOW()+make_interval(days=>$4) END)
 ON CONFLICT(bot_id) DO UPDATE SET plan_id=EXCLUDED.plan_id,status='active',active_until=EXCLUDED.active_until,last_invoice_id=NULL,updated_at=NOW()`, botID, tenantID, planID, days); err != nil {
		return err
	}
	if err = refreshTenantEntitlement(ctx, tx, tenantID); err != nil {
		return err
	}
	if err = enforceGroupLimit(ctx, tx, tenantID, botID); err != nil {
		return err
	}
	return recordSubscriptionChange(ctx, tx, tenantID, botID, "updated")
}
