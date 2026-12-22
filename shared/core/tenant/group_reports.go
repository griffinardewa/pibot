package tenant

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"strings"
	"time"
)

var ErrReportLimit = errors.New("batas laporan per jam tercapai")
var ErrReportInvalid = errors.New("data laporan tidak valid")

type GroupReport struct {
	ID         int64     `json:"id"`
	GroupJID   string    `json:"groupJid"`
	Reporter   string    `json:"reporter"`
	Target     string    `json:"target"`
	MessageID  string    `json:"messageId"`
	Reason     string    `json:"reason"`
	Status     string    `json:"status"`
	ResolvedBy string    `json:"resolvedBy,omitempty"`
	Resolution string    `json:"resolution,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

const groupReportColumns = `id,group_jid,reporter_jid,target_jid,message_id,reason,status,resolved_by,resolution,created_at`

func scanGroupReport(row pgx.Row) (GroupReport, error) {
	var x GroupReport
	err := row.Scan(&x.ID, &x.GroupJID, &x.Reporter, &x.Target, &x.MessageID, &x.Reason, &x.Status, &x.ResolvedBy, &x.Resolution, &x.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return x, err
}

type GroupReportStore interface {
	CreateGroupReport(context.Context, string, string, string, string, string, string, string) (GroupReport, error)
	ListGroupReports(context.Context, string, string, string) ([]GroupReport, error)
	ResolveGroupReport(context.Context, string, string, string, int64, string, string, string) (GroupReport, error)
}

func (r *PostgresRepository) CreateGroupReport(ctx context.Context, tenantID, botID, groupID, reporter, target, messageID, reason string) (GroupReport, error) {
	reporter = NormalizeWAJID(reporter)
	target = NormalizeWAJID(target)
	reason = strings.TrimSpace(reason)
	if reporter == "" || target == "" || reporter == target || messageID == "" || len(messageID) > 128 || reason == "" || len(reason) > 1000 {
		return GroupReport{}, ErrReportInvalid
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return GroupReport{}, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,7393))`, botID+"|"+reporter); err != nil {
		return GroupReport{}, err
	}
	item, err := scanGroupReport(tx.QueryRow(ctx, `SELECT `+groupReportColumns+` FROM bot_group_reports WHERE tenant_id=$1 AND bot_id=$2 AND group_jid=$3 AND reporter_jid=$4 AND message_id=$5`, tenantID, botID, groupID, reporter, messageID))
	if err == nil {
		return item, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return item, err
	}
	var recent int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM bot_group_reports WHERE tenant_id=$1 AND bot_id=$2 AND reporter_jid=$3 AND created_at>NOW()-INTERVAL '1 hour'`, tenantID, botID, reporter).Scan(&recent); err != nil {
		return item, err
	}
	if recent >= 3 {
		return item, ErrReportLimit
	}
	item, err = scanGroupReport(tx.QueryRow(ctx, `INSERT INTO bot_group_reports(tenant_id,bot_id,group_jid,reporter_jid,target_jid,message_id,reason)
 SELECT tenant_id,bot_id,group_jid,$4,$5,$6,$7 FROM bot_groups WHERE tenant_id=$1 AND bot_id=$2 AND group_jid=$3 AND active AND registered AND (expires_at IS NULL OR expires_at>NOW())
 RETURNING `+groupReportColumns, tenantID, botID, groupID, reporter, target, messageID, reason))
	if err != nil {
		return item, err
	}
	return item, tx.Commit(ctx)
}
func (r *PostgresRepository) ListGroupReports(ctx context.Context, tenantID, botID, groupID string) ([]GroupReport, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+groupReportColumns+` FROM bot_group_reports WHERE tenant_id=$1 AND bot_id=$2 AND group_jid=$3 ORDER BY (status='open') DESC,created_at DESC LIMIT 100`, tenantID, botID, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []GroupReport{}
	for rows.Next() {
		item, err := scanGroupReport(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
func (r *PostgresRepository) ResolveGroupReport(ctx context.Context, tenantID, botID, groupID string, id int64, actor, decision, note string) (GroupReport, error) {
	if (decision != "dismiss" && decision != "resolve" && decision != "warn") || len(note) > 1000 {
		return GroupReport{}, ErrReportInvalid
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return GroupReport{}, err
	}
	defer tx.Rollback(ctx)
	item, err := scanGroupReport(tx.QueryRow(ctx, `SELECT `+groupReportColumns+` FROM bot_group_reports WHERE tenant_id=$1 AND bot_id=$2 AND group_jid=$3 AND id=$4 FOR UPDATE`, tenantID, botID, groupID, id))
	if err != nil {
		return item, err
	}
	if item.Status != "open" {
		return item, ErrReportInvalid
	}
	if decision == "warn" {
		var protected bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM bot_group_members WHERE tenant_id=$1 AND bot_id=$2 AND group_jid=$3 AND member_jid=$4 AND role IN ('admin','owner') AND active)`, tenantID, botID, groupID, item.Target).Scan(&protected); err != nil {
			return item, err
		}
		if protected {
			return item, ErrForbidden
		}
		if _, err = tx.Exec(ctx, `INSERT INTO group_warnings(bot_id,group_jid,user_jid,reason,issued_by,expires_at)
 SELECT bot_id,group_jid,$4,$5,$6,CASE WHEN COALESCE((mod_config->>'warningExpiryDays')::int,0)>0 THEN NOW()+make_interval(days=LEAST(365,(mod_config->>'warningExpiryDays')::int)) END
 FROM bot_groups WHERE tenant_id=$1 AND bot_id=$2 AND group_jid=$3`, tenantID, botID, groupID, item.Target, item.Reason, actor); err != nil {
			return item, err
		}
	}
	status := "resolved"
	if decision == "dismiss" {
		status = "dismissed"
	}
	item, err = scanGroupReport(tx.QueryRow(ctx, `UPDATE bot_group_reports SET status=$2,resolved_by=$3,resolution=$4,updated_at=NOW() WHERE id=$1 RETURNING `+groupReportColumns, id, status, actor, decision+": "+strings.TrimSpace(note)))
	if err != nil {
		return item, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO group_mod_logs(bot_id,group_jid,user_jid,action,reason) VALUES($1,$2,$3,$4,$5)`, botID, groupID, item.Target, "report_"+decision, item.Reason); err != nil {
		return item, err
	}
	return item, tx.Commit(ctx)
}
