package tenant

import (
	"context"
	"sort"
	"time"
)

type BotFeatureDelta struct {
	Hits      int64 `json:"hits"`
	Successes int64 `json:"successes"`
	LatencyUS int64 `json:"latency_us"`
}

type DailyActivity struct {
	Day      string `json:"day"`
	Inbound  int64  `json:"inbound"`
	Outbound int64  `json:"outbound"`
}

type ActivityRank struct {
	Name     string `json:"name"`
	Messages int64  `json:"messages"`
	Commands int64  `json:"commands"`
}

type FeatureRank struct {
	Name      string  `json:"name"`
	Hits      int64   `json:"hits"`
	Successes int64   `json:"successes"`
	AvgMS     float64 `json:"avgMs"`
}

// BotActivityChart contains only the data needed to draw the message chart.
type BotActivityChart struct {
	Lifetime LifetimeActivity `json:"lifetime"`
	FirstDay string           `json:"firstDay"`
	Days     []DailyActivity  `json:"days"`
}

type ActivityChartRepository interface {
	GetBotActivityChart(context.Context, string, string, int) (BotActivityChart, error)
}

type BotActivityReport struct {
	Lifetime    LifetimeActivity `json:"lifetime"`
	FirstDay    string           `json:"firstDay"`
	Days        []DailyActivity  `json:"days"`
	ActiveUsers int64            `json:"activeUsers"`
	Members     []ActivityRank   `json:"members"`
	Groups      []ActivityRank   `json:"groups"`
	Features    []FeatureRank    `json:"features"`
}

type CommandRank struct {
	Name string `json:"name"`
	Hits int64  `json:"hits"`
}

type LifetimeActivity struct {
	Inbound     int64          `json:"inbound"`
	Outbound    int64          `json:"outbound"`
	ActiveUsers int64          `json:"activeUsers"`
	Members     []ActivityRank `json:"members"`
	Commands    []CommandRank  `json:"commands"`
}

type ActivityRepository interface {
	RecordBotActivityDetails(context.Context, string, string, map[string]int64, map[string]BotFeatureDelta) error
	GetBotActivityReport(context.Context, string, string, int) (BotActivityReport, error)
}

func (r *PostgresRepository) RecordBotActivityDetails(ctx context.Context, tenantID, botID string, groups map[string]int64, features map[string]BotFeatureDelta) error {
	return r.RecordBotMetricsBatch(ctx, []BotMetricsDelta{{BotID: botID, TenantID: tenantID, Groups: groups, Features: features}})
}

// GetBotActivityChart loads at most 90 daily points without aggregating rankings.
func (r *PostgresRepository) GetBotActivityChart(ctx context.Context, tenantID, botID string, days int) (BotActivityChart, error) {
	out := BotActivityChart{Days: []DailyActivity{}}
	if days != 1 && days != 7 && days != 30 && days != 90 {
		days = 90
	}
	var first *time.Time
	err := r.pool.QueryRow(ctx, `
		SELECT COALESCE((SELECT inbound_count FROM bot_metrics WHERE tenant_id=$1 AND bot_id=$2), 0),
		       COALESCE((SELECT outbound_count FROM bot_metrics WHERE tenant_id=$1 AND bot_id=$2), 0),
		       (SELECT MIN(day) FROM bot_daily_metrics WHERE tenant_id=$1 AND bot_id=$2)`,
		tenantID, botID).Scan(&out.Lifetime.Inbound, &out.Lifetime.Outbound, &first)
	if err != nil {
		return out, err
	}
	if first == nil {
		return out, nil
	}
	out.FirstDay = first.Format("2006-01-02")
	rows, err := r.pool.Query(ctx, `
		SELECT day::text, inbound, outbound FROM bot_daily_metrics
		WHERE tenant_id=$1 AND bot_id=$2
		  AND day >= (NOW() AT TIME ZONE 'UTC')::date - ($3::int - 1)
		ORDER BY day`, tenantID, botID, days)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var day DailyActivity
		if err := rows.Scan(&day.Day, &day.Inbound, &day.Outbound); err != nil {
			return out, err
		}
		out.Days = append(out.Days, day)
	}
	return out, rows.Err()
}

func (r *PostgresRepository) GetBotActivityReport(ctx context.Context, tenantID, botID string, days int) (BotActivityReport, error) {
	allTime := days == 0
	if allTime {
		days = 365000
	} else if days != 1 && days != 7 && days != 30 && days != 90 {
		days = 7
	}
	out := BotActivityReport{Days: []DailyActivity{}, Members: []ActivityRank{}, Groups: []ActivityRank{}, Features: []FeatureRank{}}
	metrics, err := r.GetBotMetrics(ctx, tenantID, botID)
	if err != nil {
		return out, err
	}
	members, err := r.ListTopBotUsers(ctx, tenantID, botID, 10)
	if err != nil {
		return out, err
	}
	out.Lifetime = LifetimeActivity{Inbound: metrics.InboundCount, Outbound: metrics.OutboundCount,
		ActiveUsers: metrics.ActiveUsers, Members: []ActivityRank{}, Commands: []CommandRank{}}
	for _, member := range members {
		name := member.DisplayName
		if name == "" {
			name = member.UserJID
		}
		out.Lifetime.Members = append(out.Lifetime.Members, ActivityRank{Name: name, Messages: member.MessageCount, Commands: member.CommandCount})
	}
	for name, hits := range metrics.CommandCounts {
		out.Lifetime.Commands = append(out.Lifetime.Commands, CommandRank{Name: name, Hits: hits})
	}
	sort.Slice(out.Lifetime.Commands, func(i, j int) bool {
		if out.Lifetime.Commands[i].Hits == out.Lifetime.Commands[j].Hits {
			return out.Lifetime.Commands[i].Name < out.Lifetime.Commands[j].Name
		}
		return out.Lifetime.Commands[i].Hits > out.Lifetime.Commands[j].Hits
	})
	if len(out.Lifetime.Commands) > 10 {
		out.Lifetime.Commands = out.Lifetime.Commands[:10]
	}
	var first *time.Time
	if err = r.pool.QueryRow(ctx, `SELECT MIN(day) FROM bot_daily_metrics WHERE tenant_id=$1 AND bot_id=$2`, tenantID, botID).Scan(&first); err != nil {
		return out, err
	}
	if first == nil {
		return out, nil
	}
	out.FirstDay = first.Format("2006-01-02")
	const since = `((NOW() AT TIME ZONE 'UTC')::date - ($3::int - 1))`
	rows, err := r.pool.Query(ctx, `SELECT day::text, inbound, outbound FROM bot_daily_metrics
		WHERE tenant_id=$1 AND bot_id=$2 AND day >= `+since+` ORDER BY day`, tenantID, botID, min(days, 90))
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var d DailyActivity
		if err = rows.Scan(&d.Day, &d.Inbound, &d.Outbound); err != nil {
			rows.Close()
			return out, err
		}
		out.Days = append(out.Days, d)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	if err = r.pool.QueryRow(ctx, `SELECT COUNT(DISTINCT d.user_jid)
		FROM bot_daily_users d JOIN bots b ON b.id=d.bot_id AND b.tenant_id=d.tenant_id
		WHERE d.tenant_id=$1 AND d.bot_id=$2 AND d.day >= `+since+`
		  AND (b.wa_jid = '' OR d.user_jid <> b.wa_jid)`, tenantID, botID, days).Scan(&out.ActiveUsers); err != nil {
		return out, err
	}
	rows, err = r.pool.Query(ctx, `SELECT COALESCE(NULLIF(u.display_name,''), d.user_jid), SUM(d.messages), SUM(d.commands)
		FROM bot_daily_users d
		JOIN bots b ON b.id=d.bot_id AND b.tenant_id=d.tenant_id
		LEFT JOIN bot_user_stats u ON u.bot_id=d.bot_id AND u.tenant_id=d.tenant_id AND u.user_jid=d.user_jid
		WHERE d.tenant_id=$1 AND d.bot_id=$2 AND d.day >= `+since+`
		  AND (b.wa_jid = '' OR d.user_jid <> b.wa_jid)
		GROUP BY d.user_jid, u.display_name ORDER BY SUM(d.messages) DESC, SUM(d.commands) DESC LIMIT 10`, tenantID, botID, days)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var v ActivityRank
		if err = rows.Scan(&v.Name, &v.Messages, &v.Commands); err != nil {
			rows.Close()
			return out, err
		}
		out.Members = append(out.Members, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	rows, err = r.pool.Query(ctx, `SELECT COALESCE(NULLIF(g.subject,''), d.group_jid), SUM(d.messages)
		FROM bot_daily_groups d LEFT JOIN bot_groups g ON g.bot_id=d.bot_id AND g.tenant_id=d.tenant_id AND g.group_jid=d.group_jid
		WHERE d.tenant_id=$1 AND d.bot_id=$2 AND d.day >= `+since+`
		GROUP BY d.group_jid, g.subject ORDER BY SUM(d.messages) DESC LIMIT 10`, tenantID, botID, days)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var v ActivityRank
		if err = rows.Scan(&v.Name, &v.Messages); err != nil {
			rows.Close()
			return out, err
		}
		out.Groups = append(out.Groups, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	rows, err = r.pool.Query(ctx, `SELECT feature, SUM(hits), SUM(successes),
		SUM(latency_us)::double precision / NULLIF(SUM(hits),0) / 1000
		FROM bot_daily_features WHERE tenant_id=$1 AND bot_id=$2 AND day >= `+since+`
		GROUP BY feature ORDER BY SUM(hits) DESC LIMIT 10`, tenantID, botID, days)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var v FeatureRank
		if err = rows.Scan(&v.Name, &v.Hits, &v.Successes, &v.AvgMS); err != nil {
			return out, err
		}
		out.Features = append(out.Features, v)
	}
	return out, rows.Err()
}
