package billing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ApplyInvoiceEntitlement applies the invoice once inside the same transaction as its paid status.
func ApplyInvoiceEntitlement(ctx context.Context, tx pgx.Tx, id string) error {
	var tenantID, planID, botID, status string
	var applied *time.Time
	var duration int
	if err := tx.QueryRow(ctx, `SELECT i.tenant_id,i.plan_id,COALESCE(i.bot_id,''),i.status,i.entitlement_applied_at,
 COALESCE(i.duration_snapshot_days,p.duration_days)+i.bonus_days FROM invoices i JOIN plans p ON p.id=i.plan_id WHERE i.id=$1 FOR UPDATE OF i`, id).Scan(&tenantID, &planID, &botID, &status, &applied, &duration); err != nil {
		return err
	}
	if applied != nil {
		return nil
	}
	if status != "paid" {
		return errors.New("invoice belum lunas")
	}
	var account string
	if err := tx.QueryRow(ctx, `SELECT id FROM tenants WHERE id=$1 FOR UPDATE`, tenantID).Scan(&account); err != nil {
		return err
	}
	if botID == "" {
		if _, err := tx.Exec(ctx, `UPDATE tenants SET plan=$2,plan_scope='legacy',expires_at=CASE WHEN $2='free' OR $3<=0 THEN NULL
 ELSE GREATEST(NOW(),COALESCE(expires_at,NOW()))+make_interval(days=>$3) END,updated_at=NOW() WHERE id=$1`, tenantID, planID, duration); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO bot_subscriptions(bot_id,tenant_id,plan_id,status,active_until,last_invoice_id)
 SELECT b.id,b.tenant_id,t.plan,'active',t.expires_at,$2 FROM bots b JOIN tenants t ON b.tenant_id=t.id WHERE b.tenant_id=$1
 ON CONFLICT(bot_id) DO UPDATE SET plan_id=EXCLUDED.plan_id,status='active',active_until=EXCLUDED.active_until,last_invoice_id=EXCLUDED.last_invoice_id,updated_at=NOW()`, tenantID, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE bots SET pool=$2,updated_at=NOW() WHERE tenant_id=$1`, tenantID, planID); err != nil {
			return err
		}
	} else {
		tag, err := tx.Exec(ctx, `UPDATE bots SET pool=$3,updated_at=NOW() WHERE tenant_id=$1 AND id=$2`, tenantID, botID, planID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		if _, err := tx.Exec(ctx, `INSERT INTO bot_subscriptions(bot_id,tenant_id,plan_id,active_until,last_invoice_id)
 VALUES($1,$2,$3,CASE WHEN $3='free' OR $4<=0 THEN NULL ELSE NOW()+make_interval(days=>$4) END,$5)
 ON CONFLICT(bot_id) DO UPDATE SET plan_id=EXCLUDED.plan_id,status='active',
 active_until=CASE WHEN $3='free' OR $4<=0 THEN NULL ELSE GREATEST(NOW(),COALESCE(bot_subscriptions.active_until,NOW()))+make_interval(days=>$4) END,
 last_invoice_id=EXCLUDED.last_invoice_id,updated_at=NOW()`, botID, tenantID, planID, duration, id); err != nil {
			return err
		}
		if err := refreshTenantEntitlement(ctx, tx, tenantID); err != nil {
			return err
		}
	}
	if err := enforceGroupLimit(ctx, tx, tenantID, botID); err != nil {
		return err
	}
	if err := recordSubscriptionChange(ctx, tx, tenantID, botID, "active"); err != nil {
		return err
	}
	if err := billingNotice(ctx, tx, tenantID, "Pembayaran diterima", fmt.Sprintf("Invoice %s lunas. Paket %s sudah diterapkan.", id, planID)); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE invoices SET entitlement_applied_at=NOW(),promo_reserved=FALSE WHERE id=$1`, id)
	return err
}

func refreshTenantEntitlement(ctx context.Context, tx pgx.Tx, tenantID string) error {
	_, err := tx.Exec(ctx, `UPDATE tenants SET plan_scope='per_bot',
 plan=COALESCE((SELECT s.plan_id FROM bot_subscriptions s JOIN plans p ON p.id=s.plan_id
 WHERE s.tenant_id=$1 AND s.status='active' AND (s.active_until IS NULL OR s.active_until>NOW()) AND p.is_active
 ORDER BY p.max_bots DESC,p.max_groups DESC,p.price_idr DESC,s.plan_id LIMIT 1),'free'),
 expires_at=(SELECT CASE WHEN bool_or(active_until IS NULL) THEN NULL ELSE max(active_until) END FROM bot_subscriptions
 WHERE tenant_id=$1 AND plan_id<>'free' AND status='active' AND (active_until IS NULL OR active_until>NOW())),
 updated_at=NOW() WHERE id=$1`, tenantID)
	return err
}

func enforceGroupLimit(ctx context.Context, tx pgx.Tx, tenantID, botID string) error {
	_, err := tx.Exec(ctx, `WITH ranked AS (
 SELECT g.bot_id,g.group_jid,ROW_NUMBER() OVER(PARTITION BY g.bot_id ORDER BY g.expires_at DESC NULLS FIRST,g.group_jid) AS priority,
 COALESCE(p.max_groups,2) AS allowed FROM bot_groups g JOIN bots b ON b.id=g.bot_id LEFT JOIN plans p ON p.id=b.pool
 WHERE g.tenant_id=$1 AND ($2='' OR g.bot_id=$2) AND g.active AND g.registered)
 UPDATE bot_groups g SET active=FALSE,updated_at=NOW() FROM ranked r
 WHERE g.bot_id=r.bot_id AND g.group_jid=r.group_jid AND r.priority>r.allowed`, tenantID, botID)
	return err
}

// SettleWebhook atomically applies an invoice and records the event ID for durable idempotency.
func SettleWebhook(ctx context.Context, pool *pgxpool.Pool, eventID, invoiceID, tenantID, planID string) (bool, error) {
	return settleWebhook(ctx, pool, eventID, invoiceID, tenantID, planID, nil)
}

func SettleWebhookVerified(ctx context.Context, pool *pgxpool.Pool, eventID, invoiceID, tenantID, planID string, amount int64, currency string) (bool, error) {
	if currency != "IDR" || amount < 0 {
		return false, errors.New("nominal atau mata uang tidak valid")
	}
	return settleWebhook(ctx, pool, eventID, invoiceID, tenantID, planID, &amount)
}

func settleWebhook(ctx context.Context, pool *pgxpool.Pool, eventID, invoiceID, tenantID, planID string, amount *int64) (bool, error) {
	if eventID == "" || invoiceID == "" || tenantID == "" || planID == "" {
		return false, errors.New("event, invoice, tenant dan paket wajib diisi")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var actualTenant, actualPlan, status string
	var alreadyApplied *time.Time
	var expectedAmount int64
	var expired bool
	if err = tx.QueryRow(ctx, `SELECT tenant_id,plan_id,status,entitlement_applied_at,amount_idr-discount_idr,COALESCE(expires_at<=NOW(),FALSE) FROM invoices WHERE id=$1 FOR UPDATE`, invoiceID).Scan(&actualTenant, &actualPlan, &status, &alreadyApplied, &expectedAmount, &expired); err != nil {
		return false, err
	}
	if actualTenant != tenantID || actualPlan != planID || (amount != nil && expectedAmount != *amount) {
		return false, errors.New("data invoice tidak cocok")
	}
	if (status != "pending" && status != "paid") || (status == "pending" && expired) {
		return false, errors.New("invoice tidak dapat dibayar")
	}
	tag, err := tx.Exec(ctx, `INSERT INTO billing_webhook_events(event_id,invoice_id) VALUES($1,$2) ON CONFLICT(event_id) DO NOTHING`, eventID, invoiceID)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		var previous string
		if err = tx.QueryRow(ctx, `SELECT invoice_id FROM billing_webhook_events WHERE event_id=$1`, eventID).Scan(&previous); err != nil {
			return false, err
		}
		if previous != invoiceID {
			return false, errors.New("event sudah terikat invoice lain")
		}
		return false, tx.Commit(ctx)
	}
	if _, err = tx.Exec(ctx, `UPDATE invoices SET status='paid',paid_at=COALESCE(paid_at,NOW()) WHERE id=$1`, invoiceID); err != nil {
		return false, err
	}
	if err = ApplyInvoiceEntitlement(ctx, tx, invoiceID); err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO audit_logs (tenant_id,bot_id,actor_type,actor_id,action,detail,created_at) VALUES($1,'','billing',$2,'invoice.paid',jsonb_build_object('invoice_id',$3::text),NOW())`, tenantID, eventID, invoiceID); err != nil {
		return false, err
	}
	return alreadyApplied == nil, tx.Commit(ctx)
}
