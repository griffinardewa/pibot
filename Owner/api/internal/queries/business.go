package queries

import (
	"context"
	"encoding/json"
	"time"
)

// FunnelStep represents one stage in the onboarding conversion funnel.
type FunnelStep struct {
	Stage string  `json:"stage"`
	Count int64   `json:"count"`
	Pct   float64 `json:"pct"`
}

// BotReliability summarizes a bot's health score (0-100) based on status, lease, and feature success rate.
type BotReliability struct {
	BotID       string  `json:"bot_id"`
	Label       string  `json:"label"`
	Status      string  `json:"status"`
	LeaseActive bool    `json:"lease_active"`
	Hits7d      int64   `json:"hits_7d"`
	SuccessPct  float64 `json:"success_pct"`
	Score       int     `json:"score"`
}

// UserGrowthDay tracks daily active, new, returning, and cumulative WA users plus active groups.
type UserGrowthDay struct {
	Day             string `json:"day"`
	ActiveUsers     int64  `json:"active_users"`
	NewUsers        int64  `json:"new_users"`
	ReturningUsers  int64  `json:"returning_users"`
	CumulativeUsers int64  `json:"cumulative_users"`
	ActiveGroups    int64  `json:"active_groups"`
}

// PlanBreakdown summarizes tenant and WA bot counts per subscription plan.
type PlanBreakdown struct {
	Plan          string `json:"plan"`
	Tenants       int64  `json:"tenants"`
	Bots          int64  `json:"bots"`
	ConnectedBots int64  `json:"connected_bots"`
}

// DormantBot identifies WA bots that have gone inactive or disconnected.
type DormantBot struct {
	BotID         string `json:"bot_id"`
	Label         string `json:"label"`
	Status        string `json:"status"`
	LastActiveDay string `json:"last_active_day"`
	DaysIdle      int64  `json:"days_idle"`
}

// UserGrowthReport aggregates WA bot user acquisition, retention, engagement, and churn-risk metrics.
type UserGrowthReport struct {
	Days                 int             `json:"days"`
	TotalWAUsers         int64           `json:"total_wa_users"`
	TotalGroups          int64           `json:"total_groups"`
	DAU                  int64           `json:"dau"`
	WAU                  int64           `json:"wau"`
	MAU                  int64           `json:"mau"`
	StickinessPct        float64         `json:"stickiness_pct"`
	NewUsersPeriod       int64           `json:"new_users_period"`
	ReturningUsersPeriod int64           `json:"returning_users_period"`
	ActiveGroupsPeriod   int64           `json:"active_groups_period"`
	TotalTenants         int64           `json:"total_tenants"`
	TotalBots            int64           `json:"total_bots"`
	ConnectedBots        int64           `json:"connected_bots"`
	DormantBotsCount     int64           `json:"dormant_bots_count"`
	AvgMsgsPerUser       float64         `json:"avg_msgs_per_user"`
	Daily                []UserGrowthDay `json:"daily"`
	PlanBreakdown        []PlanBreakdown `json:"plan_breakdown"`
	DormantBots          []DormantBot    `json:"dormant_bots"`
	GeneratedAt          time.Time       `json:"generated_at"`
}

// GetUserGrowth calculates WA bot user growth, retention split (new vs returning), plan breakdown, and dormant bots.
func (s *PostgresStore) GetUserGrowth(ctx context.Context, days int) (UserGrowthReport, error) {
	if days <= 0 {
		days = 30
	}
	if days > 365 {
		days = 365
	}

	report := UserGrowthReport{
		Days:          days,
		Daily:         make([]UserGrowthDay, 0),
		PlanBreakdown: make([]PlanBreakdown, 0),
		DormantBots:   make([]DormantBot, 0),
		GeneratedAt:   time.Now().UTC(),
	}

	// Core WA user KPIs: all-time, DAU, WAU, MAU.
	_ = s.pool.QueryRow(ctx, `
		SELECT
			COUNT(DISTINCT user_jid)::bigint,
			COUNT(DISTINCT user_jid) FILTER (WHERE day = CURRENT_DATE)::bigint,
			COUNT(DISTINCT user_jid) FILTER (WHERE day >= CURRENT_DATE - 6)::bigint,
			COUNT(DISTINCT user_jid) FILTER (WHERE day >= CURRENT_DATE - 29)::bigint
		FROM bot_daily_users
	`).Scan(&report.TotalWAUsers, &report.DAU, &report.WAU, &report.MAU)
	if report.MAU > 0 {
		report.StickinessPct = float64(report.DAU) * 100.0 / float64(report.MAU)
	}

	_ = s.pool.QueryRow(ctx, `
		SELECT
			COUNT(DISTINCT group_jid)::bigint,
			COUNT(DISTINCT group_jid) FILTER (WHERE day >= CURRENT_DATE - ($1::int - 1))::bigint
		FROM bot_daily_groups
	`, days).Scan(&report.TotalGroups, &report.ActiveGroupsPeriod)

	// New vs Returning users and average messages per active user in the selected window.
	var totalWindowMsgs int64
	_ = s.pool.QueryRow(ctx, `
		WITH first_seen AS (
			SELECT user_jid, MIN(day) AS first_day
			FROM bot_daily_users
			GROUP BY user_jid
		),
		window_users AS (
			SELECT u.user_jid, SUM(u.messages)::bigint AS msgs, f.first_day
			FROM bot_daily_users u
			JOIN first_seen f ON f.user_jid = u.user_jid
			WHERE u.day >= CURRENT_DATE - ($1::int - 1)
			GROUP BY u.user_jid, f.first_day
		)
		SELECT
			COUNT(*) FILTER (WHERE first_day >= CURRENT_DATE - ($1::int - 1))::bigint,
			COUNT(*) FILTER (WHERE first_day < CURRENT_DATE - ($1::int - 1))::bigint,
			COALESCE(SUM(msgs), 0)::bigint
		FROM window_users
	`, days).Scan(&report.NewUsersPeriod, &report.ReturningUsersPeriod, &totalWindowMsgs)
	if totalActive := report.NewUsersPeriod + report.ReturningUsersPeriod; totalActive > 0 {
		report.AvgMsgsPerUser = float64(totalWindowMsgs) / float64(totalActive)
	}

	// Tenant & bot totals.
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*)::bigint FROM tenants`).Scan(&report.TotalTenants)
	_ = s.pool.QueryRow(ctx, `
		SELECT
			COUNT(*)::bigint,
			COUNT(*) FILTER (WHERE LOWER(status) = 'connected')::bigint
		FROM bots
	`).Scan(&report.TotalBots, &report.ConnectedBots)

	// Daily series: active, new, returning, cumulative WA users + active groups.
	dRows, err := s.pool.Query(ctx, `
		WITH first_seen AS (
			SELECT user_jid, MIN(day) AS first_day
			FROM bot_daily_users
			GROUP BY user_jid
		),
		days_series AS (
			SELECT generate_series(CURRENT_DATE - ($1::int - 1), CURRENT_DATE, INTERVAL '1 day')::date AS day
		),
		daily_users AS (
			SELECT
				u.day,
				COUNT(DISTINCT u.user_jid)::bigint AS active_users,
				COUNT(DISTINCT u.user_jid) FILTER (WHERE f.first_day = u.day)::bigint AS new_users,
				COUNT(DISTINCT u.user_jid) FILTER (WHERE f.first_day < u.day)::bigint AS returning_users
			FROM bot_daily_users u
			JOIN first_seen f ON f.user_jid = u.user_jid
			WHERE u.day >= CURRENT_DATE - ($1::int - 1)
			GROUP BY u.day
		),
		daily_new_all AS (
			SELECT first_day AS day, COUNT(*)::bigint AS new_count
			FROM first_seen
			GROUP BY first_day
		),
		cum_users AS (
			SELECT d.day, COALESCE((SELECT SUM(n.new_count) FROM daily_new_all n WHERE n.day <= d.day), 0)::bigint AS cumulative_users
			FROM days_series d
		),
		daily_groups AS (
			SELECT day, COUNT(DISTINCT group_jid)::bigint AS active_groups
			FROM bot_daily_groups
			WHERE day >= CURRENT_DATE - ($1::int - 1)
			GROUP BY day
		)
		SELECT
			ds.day::text,
			COALESCE(du.active_users, 0)::bigint,
			COALESCE(du.new_users, 0)::bigint,
			COALESCE(du.returning_users, 0)::bigint,
			COALESCE(cu.cumulative_users, 0)::bigint,
			COALESCE(dg.active_groups, 0)::bigint
		FROM days_series ds
		LEFT JOIN daily_users du ON du.day = ds.day
		LEFT JOIN cum_users cu ON cu.day = ds.day
		LEFT JOIN daily_groups dg ON dg.day = ds.day
		ORDER BY ds.day ASC
	`, days)
	if err == nil {
		defer dRows.Close()
		for dRows.Next() {
			var row UserGrowthDay
			if scanErr := dRows.Scan(&row.Day, &row.ActiveUsers, &row.NewUsers, &row.ReturningUsers, &row.CumulativeUsers, &row.ActiveGroups); scanErr == nil {
				report.Daily = append(report.Daily, row)
			}
		}
	}

	// Plan breakdown across tenants and bots.
	pRows, err := s.pool.Query(ctx, `
		SELECT
			COALESCE(NULLIF(LOWER(t.plan), ''), 'free') AS plan,
			COUNT(DISTINCT t.id)::bigint AS tenants,
			COUNT(b.id)::bigint AS bots,
			COUNT(b.id) FILTER (WHERE LOWER(b.status) = 'connected')::bigint AS connected_bots
		FROM tenants t
		LEFT JOIN bots b ON b.tenant_id = t.id
		GROUP BY 1
		ORDER BY tenants DESC, plan ASC
	`)
	if err == nil {
		defer pRows.Close()
		for pRows.Next() {
			var p PlanBreakdown
			if scanErr := pRows.Scan(&p.Plan, &p.Tenants, &p.Bots, &p.ConnectedBots); scanErr == nil {
				report.PlanBreakdown = append(report.PlanBreakdown, p)
			}
		}
	}

	// Dormant / at-risk bots (no activity in >= 7 days or disconnected).
	bRows, err := s.pool.Query(ctx, `
		WITH last_act AS (
			SELECT bot_id, MAX(day) AS last_day
			FROM bot_daily_metrics
			GROUP BY bot_id
		)
		SELECT
			b.id,
			b.label,
			b.status,
			COALESCE(la.last_day::text, ''),
			CASE WHEN la.last_day IS NULL THEN -1 ELSE (CURRENT_DATE - la.last_day)::bigint END AS days_idle
		FROM bots b
		LEFT JOIN last_act la ON la.bot_id = b.id
		WHERE LOWER(b.status) <> 'connected' OR la.last_day IS NULL OR la.last_day < CURRENT_DATE - 6
		ORDER BY la.last_day ASC NULLS FIRST, b.updated_at ASC
		LIMIT 20
	`)
	if err == nil {
		defer bRows.Close()
		for bRows.Next() {
			var d DormantBot
			if scanErr := bRows.Scan(&d.BotID, &d.Label, &d.Status, &d.LastActiveDay, &d.DaysIdle); scanErr == nil {
				report.DormantBots = append(report.DormantBots, d)
			}
		}
	}
	report.DormantBotsCount = int64(len(report.DormantBots))

	return report, nil
}

// GetOnboardingFunnel calculates real conversion counts across tenants and bots.
func (s *PostgresStore) GetOnboardingFunnel(ctx context.Context) ([]FunnelStep, error) {
	var total, linkedTG, hasBot, connectedBot, paid int64
	_ = s.pool.QueryRow(ctx, `
		SELECT
			COUNT(*)::bigint,
			COUNT(*) FILTER (WHERE telegram_id IS NOT NULL)::bigint,
			COUNT(*) FILTER (WHERE LOWER(plan) <> 'free')::bigint
		FROM tenants
	`).Scan(&total, &linkedTG, &paid)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(DISTINCT tenant_id)::bigint FROM bots`).Scan(&hasBot)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(DISTINCT tenant_id)::bigint FROM bots WHERE LOWER(status) = 'connected'`).Scan(&connectedBot)

	pct := func(v int64) float64 {
		if total <= 0 {
			return 0
		}
		return float64(v) * 100.0 / float64(total)
	}

	return []FunnelStep{
		{Stage: "1. Daftar Akun", Count: total, Pct: pct(total)},
		{Stage: "2. Tautkan Telegram", Count: linkedTG, Pct: pct(linkedTG)},
		{Stage: "3. Membuat Bot WA", Count: hasBot, Pct: pct(hasBot)},
		{Stage: "4. Bot Connected", Count: connectedBot, Pct: pct(connectedBot)},
		{Stage: "5. Upgrade Paid", Count: paid, Pct: pct(paid)},
	}, nil
}

// GetBotReliability computes a 0-100 reliability score for up to 50 bots.
func (s *PostgresStore) GetBotReliability(ctx context.Context) ([]BotReliability, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT
			b.id,
			b.label,
			b.status,
			(l.expires_at IS NOT NULL AND l.expires_at > NOW()) AS lease_active,
			COALESCE(f.hits, 0)::bigint,
			COALESCE(f.successes, 0)::bigint
		FROM bots b
		LEFT JOIN bot_instance_leases l ON l.bot_id = b.id
		LEFT JOIN (
			SELECT bot_id, SUM(hits) AS hits, SUM(successes) AS successes
			FROM bot_daily_features
			WHERE day >= CURRENT_DATE - 6
			GROUP BY bot_id
		) f ON f.bot_id = b.id
		ORDER BY b.updated_at DESC
		LIMIT 50
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]BotReliability, 0)
	for rows.Next() {
		var r BotReliability
		var hits, successes int64
		if err := rows.Scan(&r.BotID, &r.Label, &r.Status, &r.LeaseActive, &hits, &successes); err != nil {
			continue
		}
		r.Hits7d = hits
		if hits > 0 {
			r.SuccessPct = float64(successes) * 100.0 / float64(hits)
		} else {
			r.SuccessPct = 100.0
		}
		score := 0
		if r.Status == "connected" {
			score += 50
		} else if r.Status == "reconnecting" || r.Status == "pairing" {
			score += 20
		}
		if r.LeaseActive {
			score += 20
		}
		score += int(r.SuccessPct * 0.30)
		if score > 100 {
			score = 100
		}
		r.Score = score
		items = append(items, r)
	}
	return items, rows.Err()
}

// ExportUserGDPR bundles all core data belonging to a single tenant into a JSON-ready map.
func (s *PostgresStore) ExportUserGDPR(ctx context.Context, tenantID string) (map[string]any, error) {
	detail, err := s.GetUserDetail(ctx, tenantID)
	if err != nil {
		return nil, err
	}

	logs, _ := s.ListAuditLogs(ctx, LogFilter{TenantID: tenantID, Limit: 200, Offset: 0})

	invoices := make([]map[string]any, 0)
	iRows, err := s.pool.Query(ctx, `SELECT id, plan_id, amount_idr, discount_idr, status, created_at FROM invoices WHERE tenant_id = $1 ORDER BY created_at DESC LIMIT 100`, tenantID)
	if err == nil {
		defer iRows.Close()
		for iRows.Next() {
			var id, planID, status string
			var amt, disc int64
			var created time.Time
			if iRows.Scan(&id, &planID, &amt, &disc, &status, &created) == nil {
				invoices = append(invoices, map[string]any{
					"id": id, "plan_id": planID, "amount_idr": amt, "discount_idr": disc, "status": status, "created_at": created,
				})
			}
		}
	}

	out := map[string]any{
		"exported_at": time.Now().UTC().Format(time.RFC3339),
		"tenant":      detail.User,
		"bots":        detail.Bots,
		"invoices":    invoices,
		"audit_logs":  logs.Items,
	}
	_, _ = json.Marshal(out) // sanity check serializable
	return out, nil
}
