package guard

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"pibot/shared/core/tenant"
)

type QuotaUsage struct {
	Used  int `json:"used"`
	Limit int `json:"limit"`
}
type ScopedQuota struct {
	User   QuotaUsage `json:"user"`
	Bot    QuotaUsage `json:"bot"`
	Tenant QuotaUsage `json:"tenant"`
}

func (q *QuotaLedger) ScopedUsage(ctx context.Context, tenantID, botID, subject, plan string) (ScopedQuota, error) {
	if q.pool == nil || botID == "" {
		used, limit := q.UsageForTenant(subject, tenantID, plan)
		return ScopedQuota{User: QuotaUsage{Used: used, Limit: limit}}, nil
	}
	tx, err := q.pool.Begin(ctx)
	if err != nil {
		return ScopedQuota{}, err
	}
	defer tx.Rollback(ctx)
	return q.scopedUsageTx(ctx, tx, tenantID, botID, subject)
}

// ScopedUsageBatch returns per-subject quota usage for up to hundreds of contacts in a single
// non-transactional query, avoiding N+1 transactions when listing contacts.
func (q *QuotaLedger) ScopedUsageBatch(ctx context.Context, tenantID, botID, plan string, subjects []string) (map[string]ScopedQuota, error) {
	out := make(map[string]ScopedQuota, len(subjects))
	if len(subjects) == 0 {
		return out, nil
	}
	if q.pool == nil || botID == "" {
		for _, raw := range subjects {
			used, limit := q.UsageForTenant(raw, tenantID, plan)
			out[normalizeSubject(raw)] = ScopedQuota{User: QuotaUsage{Used: used, Limit: limit}}
		}
		return out, nil
	}

	normSubjects := make([]string, 0, len(subjects))
	userKeys := make([]string, 0, len(subjects))
	seen := make(map[string]struct{}, len(subjects))
	for _, raw := range subjects {
		norm := normalizeSubject(raw)
		if norm == "" {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		normSubjects = append(normSubjects, norm)
		userKeys = append(userKeys, "user:"+botID+"|"+norm)
	}
	if len(normSubjects) == 0 {
		return out, nil
	}

	dayKey := q.nowFn().Format("2006-01-02")
	botKey := "bot:" + botID
	tenantKey := normalizeSubject(tenantID)
	allKeys := make([]string, 0, len(userKeys)+2)
	allKeys = append(allKeys, userKeys...)
	allKeys = append(allKeys, botKey, tenantKey)

	var botLimit, tenantLimit, extra int
	err := q.pool.QueryRow(ctx, `SELECT
		CASE WHEN bp.is_active THEN bp.daily_quota ELSE -1 END,
		CASE WHEN tp.is_active THEN tp.daily_quota ELSE -1 END,
		COALESCE((SELECT SUM(qty)::int FROM tenant_addons WHERE tenant_id=t.id AND addon_type='extra_quota' AND (expires_at IS NULL OR expires_at>NOW())),0)
	FROM bots b
	JOIN tenants t ON t.id=b.tenant_id
	JOIN plans bp ON bp.id=b.pool
	JOIN plans tp ON tp.id=t.plan
	WHERE t.id=$1 AND b.id=$2`, tenantID, botID).Scan(&botLimit, &tenantLimit, &extra)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, tenant.ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if botLimit > 0 {
		botLimit += extra
	}
	if tenantLimit > 0 {
		tenantLimit += extra
	}

	overrides := make(map[string]int)
	if rows, oErr := q.pool.Query(ctx,
		`SELECT subject, daily_limit FROM bot_user_quota_overrides WHERE bot_id=$1 AND tenant_id=$2 AND subject = ANY($3::text[])`,
		botID, tenantID, normSubjects,
	); oErr == nil {
		for rows.Next() {
			var subj string
			var lim int
			if rows.Scan(&subj, &lim) == nil {
				overrides[subj] = lim
			}
		}
		rows.Close()
	}

	usedMap := make(map[string]int, len(allKeys))
	if rows, uErr := q.pool.Query(ctx,
		`SELECT subject, used_count FROM shared_quota_usage WHERE day_key=$1 AND subject = ANY($2::text[])`,
		dayKey, allKeys,
	); uErr == nil {
		for rows.Next() {
			var subj string
			var used int
			if rows.Scan(&subj, &used) == nil {
				usedMap[subj] = used
			}
		}
		rows.Close()
	}

	botUsed := usedMap[botKey]
	tenantUsed := usedMap[tenantKey]
	for i, norm := range normSubjects {
		userLimit := botLimit
		if ov, ok := overrides[norm]; ok {
			userLimit = ov
		}
		out[norm] = ScopedQuota{
			User:   QuotaUsage{Used: usedMap[userKeys[i]], Limit: userLimit},
			Bot:    QuotaUsage{Used: botUsed, Limit: botLimit},
			Tenant: QuotaUsage{Used: tenantUsed, Limit: tenantLimit},
		}
	}
	return out, nil
}

func (q *QuotaLedger) ConsumeScoped(ctx context.Context, tenantID, botID, subject, plan string) (ScopedQuota, bool, error) {
	if q.pool == nil || botID == "" {
		remaining, limit, allowed, err := q.ConsumeTrackedContext(ctx, subject, tenantID, plan)
		return ScopedQuota{User: QuotaUsage{Used: max(0, limit-remaining), Limit: limit}}, allowed, err
	}
	if normalizeSubject(subject) == "" {
		return ScopedQuota{}, false, errors.New("subject required")
	}
	tx, err := q.pool.Begin(ctx)
	if err != nil {
		return ScopedQuota{}, false, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,7391))`, tenantID); err != nil {
		return ScopedQuota{}, false, err
	}
	usage, err := q.scopedUsageTx(ctx, tx, tenantID, botID, subject)
	if err != nil {
		return usage, false, err
	}
	for _, level := range []QuotaUsage{usage.User, usage.Bot, usage.Tenant} {
		if level.Limit < 0 || (level.Limit > 0 && level.Used >= level.Limit) {
			return usage, false, nil
		}
	}
	keys := quotaKeys(tenantID, botID, subject)
	if _, err = tx.Exec(ctx, `INSERT INTO shared_quota_usage(day_key,subject,used_count,updated_at)
 SELECT $1,k,1,NOW() FROM unnest($2::text[]) AS k ON CONFLICT(day_key,subject) DO UPDATE SET used_count=shared_quota_usage.used_count+1,updated_at=NOW()`, q.nowFn().Format("2006-01-02"), keys); err != nil {
		return usage, false, err
	}
	usage.User.Used++
	usage.Bot.Used++
	usage.Tenant.Used++
	if err = tx.Commit(ctx); err != nil {
		return usage, false, err
	}
	return usage, true, nil
}

func quotaKeys(tenantID, botID, subject string) []string {
	return []string{"user:" + botID + "|" + normalizeSubject(subject), "bot:" + botID, normalizeSubject(tenantID)}
}

func (q *QuotaLedger) scopedUsageTx(ctx context.Context, tx pgx.Tx, tenantID, botID, subject string) (ScopedQuota, error) {
	var usage ScopedQuota
	var extra int
	var override *int
	keys := quotaKeys(tenantID, botID, subject)
	dayKey := q.nowFn().Format("2006-01-02")
	err := tx.QueryRow(ctx, `SELECT
		CASE WHEN bp.is_active THEN bp.daily_quota ELSE -1 END,
		CASE WHEN tp.is_active THEN tp.daily_quota ELSE -1 END,
		COALESCE((SELECT SUM(qty)::int FROM tenant_addons WHERE tenant_id=t.id AND addon_type='extra_quota' AND (expires_at IS NULL OR expires_at>NOW())),0),
		(SELECT daily_limit FROM bot_user_quota_overrides WHERE bot_id=b.id AND tenant_id=t.id AND subject=$3),
		COALESCE((SELECT used_count FROM shared_quota_usage WHERE day_key=$4 AND subject=$5),0),
		COALESCE((SELECT used_count FROM shared_quota_usage WHERE day_key=$4 AND subject=$6),0),
		COALESCE((SELECT used_count FROM shared_quota_usage WHERE day_key=$4 AND subject=$7),0)
	FROM bots b
	JOIN tenants t ON t.id=b.tenant_id
	JOIN plans bp ON bp.id=b.pool
	JOIN plans tp ON tp.id=t.plan
	WHERE t.id=$1 AND b.id=$2`,
		tenantID, botID, normalizeSubject(subject), dayKey, keys[0], keys[1], keys[2],
	).Scan(&usage.Bot.Limit, &usage.Tenant.Limit, &extra, &override, &usage.User.Used, &usage.Bot.Used, &usage.Tenant.Used)
	if errors.Is(err, pgx.ErrNoRows) {
		return usage, tenant.ErrNotFound
	}
	if err != nil {
		return usage, err
	}
	if usage.Bot.Limit > 0 {
		usage.Bot.Limit += extra
	}
	if usage.Tenant.Limit > 0 {
		usage.Tenant.Limit += extra
	}
	usage.User.Limit = usage.Bot.Limit
	if override != nil {
		usage.User.Limit = *override
	}
	return usage, nil
}

func (q *QuotaLedger) SetUserQuota(ctx context.Context, tenantID, botID, subject string, limit *int) error {
	subject = normalizeSubject(subject)
	if q.pool == nil || subject == "" || len(subject) > 128 || strings.Contains(subject, "|") || (limit != nil && *limit < 0) {
		return errors.New("kuota tidak valid")
	}
	tx, err := q.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var id string
	if err = tx.QueryRow(ctx, `SELECT id FROM bots WHERE id=$1 AND tenant_id=$2`, botID, tenantID).Scan(&id); err != nil {
		return err
	}
	if limit == nil {
		_, err = tx.Exec(ctx, `DELETE FROM bot_user_quota_overrides WHERE tenant_id=$1 AND bot_id=$2 AND subject=$3`, tenantID, botID, subject)
	} else {
		_, err = tx.Exec(ctx, `INSERT INTO bot_user_quota_overrides(tenant_id,bot_id,subject,daily_limit) VALUES($1,$2,$3,$4)
 ON CONFLICT(bot_id,subject) DO UPDATE SET daily_limit=EXCLUDED.daily_limit,updated_at=NOW()`, tenantID, botID, subject, *limit)
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO audit_logs(tenant_id,bot_id,actor_type,actor_id,action,detail) VALUES($1,$2,'website',$1,'quota.override',jsonb_build_object('subject',$3::text,'limit',$4::int))`, tenantID, botID, subject, limit); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (q *QuotaLedger) ResetScopedUserUsage(ctx context.Context, tenantID, botID, subject string) (int64, error) {
	if q.pool == nil {
		return 0, errors.New("quota unavailable")
	}
	tx, err := q.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	var id string
	if err = tx.QueryRow(ctx, `SELECT id FROM bots WHERE tenant_id=$1 AND id=$2`, tenantID, botID).Scan(&id); err != nil {
		return 0, err
	}
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,7391))`, tenantID); err != nil {
		return 0, err
	}
	prefix := "user:" + botID + "|"
	subject = normalizeSubject(subject)
	dayKey := q.nowFn().Format("2006-01-02")
	var tag interface{ RowsAffected() int64 }
	if subject == "all" {
		tag, err = tx.Exec(ctx, `DELETE FROM shared_quota_usage WHERE day_key=$1 AND subject >= $2 AND subject < $3`, dayKey, prefix, prefix+"\U0010ffff")
	} else {
		tag, err = tx.Exec(ctx, `DELETE FROM shared_quota_usage WHERE day_key=$1 AND subject = $2`, dayKey, prefix+subject)
	}
	if err != nil {
		return 0, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO audit_logs(tenant_id,bot_id,actor_type,actor_id,action,detail) VALUES($1,$2,'website',$1,'quota.reset_user',jsonb_build_object('subject',$3::text,'count',$4::bigint))`, tenantID, botID, subject, tag.RowsAffected()); err != nil {
		return 0, err
	}
	return tag.RowsAffected(), tx.Commit(ctx)
}
