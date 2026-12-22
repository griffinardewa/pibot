package billing

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"pibot/shared/core/bot"
	"pibot/shared/core/bus"
)

// ReleaseInvoicePromo returns a pending checkout's reserved voucher once.
func ReleaseInvoicePromo(ctx context.Context, tx pgx.Tx, id string) error {
	_, err := tx.Exec(ctx, `WITH released AS (
 UPDATE invoices SET promo_reserved=FALSE WHERE id=$1 AND promo_reserved AND status IN ('expired','canceled') RETURNING promo_code
 ) UPDATE promo_codes SET used_count=GREATEST(0,used_count-1) WHERE code IN (SELECT promo_code FROM released)`, id)
	return err
}

func ExpireSubscriptions(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,plan_scope FROM tenants t WHERE
 (t.plan_scope='legacy' AND t.plan<>'free' AND t.expires_at<=NOW()) OR
 EXISTS(SELECT 1 FROM bot_subscriptions s WHERE s.tenant_id=t.id AND s.status='active' AND s.active_until<=NOW())
 ORDER BY id LIMIT 100 FOR UPDATE OF t SKIP LOCKED`)
	if err != nil {
		return 0, err
	}
	type account struct{ id, scope string }
	var accounts []account
	for rows.Next() {
		var a account
		if err = rows.Scan(&a.id, &a.scope); err != nil {
			rows.Close()
			return 0, err
		}
		accounts = append(accounts, a)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	for _, a := range accounts {
		if _, err = tx.Exec(ctx, `WITH due AS (
 UPDATE bot_subscriptions SET status='expired',updated_at=NOW() WHERE tenant_id=$1 AND status='active' AND active_until<=NOW() RETURNING bot_id
 ) UPDATE bots SET pool='free',updated_at=NOW() WHERE id IN (SELECT bot_id FROM due)`, a.id); err != nil {
			return 0, err
		}
		if a.scope == "legacy" {
			if _, err = tx.Exec(ctx, `WITH due AS (
 UPDATE tenants SET plan='free',expires_at=NULL,updated_at=NOW() WHERE id=$1 AND expires_at<=NOW() RETURNING id
 ) UPDATE bots SET pool='free',updated_at=NOW() WHERE tenant_id IN (SELECT id FROM due)`, a.id); err != nil {
				return 0, err
			}
		} else if err = refreshTenantEntitlement(ctx, tx, a.id); err != nil {
			return 0, err
		}
		if err = enforceGroupLimit(ctx, tx, a.id, ""); err != nil {
			return 0, err
		}
		if err = recordSubscriptionChange(ctx, tx, a.id, "", "updated"); err != nil {
			return 0, err
		}
		if err = billingNotice(ctx, tx, a.id, "Langganan berakhir", "Masa aktif salah satu paket Anda telah berakhir. Periksa paket dan grup aktif di dashboard."); err != nil {
			return 0, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO audit_logs(tenant_id,bot_id,actor_type,actor_id,action,detail) VALUES($1,'','system','scheduler','plan.expired','{}'::jsonb)`, a.id); err != nil {
			return 0, err
		}
	}
	return len(accounts), tx.Commit(ctx)
}

func ExpirePendingInvoices(ctx context.Context, pool *pgxpool.Pool) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `UPDATE invoices SET status='expired' WHERE id IN (SELECT id FROM invoices WHERE status='pending' AND expires_at<=NOW() ORDER BY expires_at LIMIT 100 FOR UPDATE SKIP LOCKED) RETURNING id`)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err = ReleaseInvoicePromo(ctx, tx, id); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func recordSubscriptionChange(ctx context.Context, tx pgx.Tx, tenantID, botID, status string) error {
	_, err := tx.Exec(ctx, `INSERT INTO subscription_events(tenant_id,bot_id,status) SELECT tenant_id,id,$3 FROM bots WHERE tenant_id=$1 AND ($2='' OR id=$2)`, tenantID, botID, status)
	return err
}

func billingNotice(ctx context.Context, tx pgx.Tx, tenantID, title, message string) error {
	_, err := tx.Exec(ctx, `WITH notice AS (
 INSERT INTO broadcasts(channel,target_segment,title,message,status,recipient_count,created_by)
 VALUES('all','individual',$2,$3,'published',1,'billing') RETURNING id
 ) INSERT INTO broadcast_recipients(broadcast_id,tenant_id) SELECT id,$1 FROM notice`, tenantID, title, message)
	return err
}

func CreateRenewalNotices(ctx context.Context, pool *pgxpool.Pool) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `WITH due AS (
 SELECT s.bot_id,s.tenant_id,s.active_until,CEIL(EXTRACT(EPOCH FROM(s.active_until-NOW()))/86400)::int AS days
 FROM bot_subscriptions s WHERE s.status='active' AND s.active_until>NOW() AND s.active_until<=NOW()+INTERVAL '7 days'
 ), created AS (
 INSERT INTO billing_reminders_sent(bot_id,active_until,days_before) SELECT bot_id,active_until,days FROM due WHERE days IN(7,3,1)
 ON CONFLICT DO NOTHING RETURNING bot_id,active_until,days_before
 ) SELECT b.tenant_id,b.label,c.days_before FROM created c JOIN bots b ON b.id=c.bot_id`)
	if err != nil {
		return err
	}
	type notice struct {
		tenantID, label string
		days            int
	}
	var notices []notice
	for rows.Next() {
		var n notice
		if err = rows.Scan(&n.tenantID, &n.label, &n.days); err != nil {
			rows.Close()
			return err
		}
		notices = append(notices, n)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, n := range notices {
		if err = billingNotice(ctx, tx, n.tenantID, "Pengingat perpanjangan", fmt.Sprintf("Paket bot %s berakhir dalam %d hari. Perpanjang di dashboard.", n.label, n.days)); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// DispatchSubscriptionEvents replays committed billing changes until the cross-service bus accepts them.
func DispatchSubscriptionEvents(ctx context.Context, pool *pgxpool.Pool, eventBus bus.EventBus) error {
	if eventBus == nil {
		return nil
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,tenant_id,bot_id,status,created_at FROM subscription_events WHERE dispatched_at IS NULL ORDER BY id LIMIT 100 FOR UPDATE SKIP LOCKED`)
	if err != nil {
		return err
	}
	var events []bot.Event
	var ids []int64
	for rows.Next() {
		var id int64
		evt := bot.Event{Version: 1, Type: bot.EventSubscriptionUpdated}
		if err = rows.Scan(&id, &evt.TenantID, &evt.BotID, &evt.ResourceStatus, &evt.Timestamp); err != nil {
			rows.Close()
			return err
		}
		evt.EventID = fmt.Sprintf("subscription-%d", id)
		evt.ResourceID = evt.BotID
		events = append(events, evt)
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, evt := range events {
		cmd := evt
		cmd.Type = bot.EventControlCmd
		cmd.Command = "reload_policy"
		if err = eventBus.PublishCommand(ctx, cmd); err != nil {
			return err
		}
		cmd.Command = "reload_groups"
		if err = eventBus.PublishCommand(ctx, cmd); err != nil {
			return err
		}
		if err = eventBus.PublishEvent(ctx, evt); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE subscription_events SET dispatched_at=NOW() WHERE id=ANY($1::bigint[])`, ids); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func RunLifecycle(ctx context.Context, pool *pgxpool.Pool, eventBus bus.EventBus) {
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			if err := DispatchSubscriptionEvents(ctx, pool, eventBus); err != nil && ctx.Err() == nil {
				log.Printf("subscription events: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		if _, err := ExpireSubscriptions(ctx, pool); err != nil && ctx.Err() == nil {
			log.Printf("subscription expiry: %v", err)
		}
		if err := ExpirePendingInvoices(ctx, pool); err != nil && ctx.Err() == nil {
			log.Printf("invoice expiry: %v", err)
		}
		if err := CreateRenewalNotices(ctx, pool); err != nil && ctx.Err() == nil {
			log.Printf("billing notices: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
