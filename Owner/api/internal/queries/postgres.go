package queries

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound is returned when a requested entity does not exist.
var ErrNotFound = errors.New("not found")

// PostgresStore executes read-only monitoring queries against the shared Pibot PostgreSQL pool.
type PostgresStore struct {
	pool *pgxpool.Pool
}

// NewPostgresStore creates a PostgresStore backed by pool.
func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

// GetOverview collects ecosystem-wide counts in concise aggregate queries.
func (s *PostgresStore) GetOverview(ctx context.Context) (Overview, error) {
	ov := Overview{GeneratedAt: time.Now().UTC()}

	err := s.pool.QueryRow(ctx, `
		SELECT
			COUNT(*)::bigint AS total_users,
			COUNT(*) FILTER (WHERE LOWER(plan) = 'free')::bigint AS free_users,
			COUNT(*) FILTER (WHERE LOWER(plan) <> 'free')::bigint AS paid_users,
			COUNT(*) FILTER (WHERE expires_at IS NOT NULL AND expires_at < NOW())::bigint AS expired_users,
			COUNT(*) FILTER (WHERE telegram_id IS NOT NULL)::bigint AS linked_telegram,
			COUNT(*) FILTER (WHERE personal_wa_phone <> '')::bigint AS linked_personal_wa
		FROM tenants
	`).Scan(
		&ov.TotalUsers,
		&ov.FreeUsers,
		&ov.PaidUsers,
		&ov.ExpiredUsers,
		&ov.LinkedTelegram,
		&ov.LinkedPersonalWA,
	)
	if err != nil {
		return ov, fmt.Errorf("overview tenants: %w", err)
	}

	err = s.pool.QueryRow(ctx, `
		SELECT
			COUNT(*)::bigint AS total_bots,
			COUNT(*) FILTER (WHERE LOWER(status) = 'connected')::bigint AS connected_bots,
			COUNT(*) FILTER (WHERE LOWER(status) = 'pairing')::bigint AS pairing_bots,
			COUNT(*) FILTER (WHERE LOWER(status) = 'reconnecting')::bigint AS reconnecting_bots
		FROM bots
	`).Scan(&ov.TotalBots, &ov.ConnectedBots, &ov.PairingBots, &ov.ReconnectingBots)
	if err != nil {
		return ov, fmt.Errorf("overview bots: %w", err)
	}

	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*)::bigint FROM web_sessions WHERE expires_at > NOW()
	`).Scan(&ov.ActiveWebSessions)

	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*)::bigint FROM bot_instance_leases WHERE expires_at > NOW()
	`).Scan(&ov.ActiveBotLeases)

	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*)::bigint FROM shared_bans WHERE expires_at IS NULL OR expires_at > NOW()
	`).Scan(&ov.ActiveBans)

	_ = s.pool.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(inbound), 0)::bigint,
			COALESCE(SUM(outbound), 0)::bigint
		FROM bot_daily_metrics
		WHERE day = CURRENT_DATE
	`).Scan(&ov.TodayInbound, &ov.TodayOutbound)

	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(DISTINCT user_jid)::bigint
		FROM bot_daily_users
		WHERE day = CURRENT_DATE
	`).Scan(&ov.TodayUniqueUsers)

	var totalLatencyUS int64
	_ = s.pool.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(total_hits), 0)::bigint,
			COALESCE(SUM(error_hits), 0)::bigint,
			COALESCE(SUM(total_latency_us), 0)::bigint
		FROM shared_analytics
	`).Scan(&ov.TotalFeatureHits, &ov.TotalFeatureErrs, &totalLatencyUS)
	if ov.TotalFeatureHits > 0 {
		ov.AvgLatencyMS = float64(totalLatencyUS) / float64(ov.TotalFeatureHits) / 1000.0
	}

	return ov, nil
}

// ListUsers returns paginated tenants with bot count and active web session count.
func (s *PostgresStore) ListUsers(ctx context.Context, filter UserFilter) (UserList, error) {
	limit := clampLimit(filter.Limit, 50, 200)
	offset := clampOffset(filter.Offset)
	q := strings.TrimSpace(filter.Query)
	plan := strings.ToLower(strings.TrimSpace(filter.Plan))

	var where []string
	var args []any
	if q != "" {
		args = append(args, "%"+q+"%")
		n := len(args)
		where = append(where, fmt.Sprintf(`(t.name ILIKE $%d OR t.email ILIKE $%d OR t.personal_wa_phone ILIKE $%d OR t.telegram_username ILIKE $%d OR t.id ILIKE $%d)`, n, n, n, n, n))
	}
	if plan != "" {
		args = append(args, plan)
		where = append(where, fmt.Sprintf(`LOWER(t.plan) = $%d`, len(args)))
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = "WHERE " + strings.Join(where, " AND ")
	}

	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*)::bigint FROM tenants t `+whereSQL, args...).Scan(&total); err != nil {
		return UserList{}, fmt.Errorf("count users: %w", err)
	}

	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT
			t.id, t.name, t.email, t.role, t.plan,
			t.telegram_id, t.telegram_username, t.personal_wa_phone, t.active_bot_id,
			COALESCE(bc.cnt, 0)::bigint AS bot_count,
			COALESCE(sc.cnt, 0)::bigint AS active_sessions,
			t.expires_at, t.created_at, t.updated_at
		FROM tenants t
		LEFT JOIN (
			SELECT tenant_id, COUNT(*)::bigint AS cnt FROM bots GROUP BY tenant_id
		) bc ON bc.tenant_id = t.id
		LEFT JOIN (
			SELECT tenant_id, COUNT(*)::bigint AS cnt FROM web_sessions WHERE expires_at > NOW() GROUP BY tenant_id
		) sc ON sc.tenant_id = t.id
		%s
		ORDER BY t.created_at DESC
		LIMIT $%d OFFSET $%d
	`, whereSQL, len(args)-1, len(args)), args...)
	if err != nil {
		return UserList{}, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	items := make([]UserSummary, 0)
	for rows.Next() {
		var u UserSummary
		if err := rows.Scan(
			&u.ID, &u.Name, &u.Email, &u.Role, &u.Plan,
			&u.TelegramID, &u.TelegramUsername, &u.PersonalWAPhone, &u.ActiveBotID,
			&u.BotCount, &u.ActiveSessions,
			&u.ExpiresAt, &u.CreatedAt, &u.UpdatedAt,
		); err != nil {
			return UserList{}, fmt.Errorf("scan user: %w", err)
		}
		items = append(items, u)
	}
	if err := rows.Err(); err != nil {
		return UserList{}, err
	}

	return UserList{Total: total, Limit: limit, Offset: offset, Items: items}, nil
}

// GetUserDetail fetches one user profile plus all bots owned by that tenant.
func (s *PostgresStore) GetUserDetail(ctx context.Context, tenantID string) (UserDetail, error) {
	var u UserSummary
	err := s.pool.QueryRow(ctx, `
		SELECT
			t.id, t.name, t.email, t.role, t.plan,
			t.telegram_id, t.telegram_username, t.personal_wa_phone, t.active_bot_id,
			(SELECT COUNT(*)::bigint FROM bots b WHERE b.tenant_id = t.id),
			(SELECT COUNT(*)::bigint FROM web_sessions ws WHERE ws.tenant_id = t.id AND ws.expires_at > NOW()),
			t.expires_at, t.created_at, t.updated_at
		FROM tenants t
		WHERE t.id = $1
		LIMIT 1
	`, tenantID).Scan(
		&u.ID, &u.Name, &u.Email, &u.Role, &u.Plan,
		&u.TelegramID, &u.TelegramUsername, &u.PersonalWAPhone, &u.ActiveBotID,
		&u.BotCount, &u.ActiveSessions,
		&u.ExpiresAt, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return UserDetail{}, ErrNotFound
		}
		return UserDetail{}, fmt.Errorf("get user: %w", err)
	}

	bots, err := s.queryBots(ctx, `WHERE b.tenant_id = $1`, []any{tenantID}, 100, 0)
	if err != nil {
		return UserDetail{}, err
	}

	return UserDetail{User: u, Bots: bots}, nil
}

// ListBots returns paginated bot profiles joined with owner metadata, access policy, and lease status.
func (s *PostgresStore) ListBots(ctx context.Context, filter BotFilter) (BotList, error) {
	limit := clampLimit(filter.Limit, 50, 200)
	offset := clampOffset(filter.Offset)
	q := strings.TrimSpace(filter.Query)
	status := strings.ToLower(strings.TrimSpace(filter.Status))
	pool := strings.ToLower(strings.TrimSpace(filter.Pool))

	var where []string
	var args []any
	if q != "" {
		args = append(args, "%"+q+"%")
		n := len(args)
		where = append(where, fmt.Sprintf(`(b.label ILIKE $%d OR b.phone_number ILIKE $%d OR b.wa_jid ILIKE $%d OR b.id ILIKE $%d OR t.email ILIKE $%d OR t.name ILIKE $%d)`, n, n, n, n, n, n))
	}
	if status != "" {
		args = append(args, status)
		where = append(where, fmt.Sprintf(`LOWER(b.status) = $%d`, len(args)))
	}
	if pool != "" {
		args = append(args, pool)
		where = append(where, fmt.Sprintf(`LOWER(b.pool) = $%d`, len(args)))
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = "WHERE " + strings.Join(where, " AND ")
	}

	var total int64
	if err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*)::bigint
		FROM bots b
		LEFT JOIN tenants t ON t.id = b.tenant_id
	`+whereSQL, args...).Scan(&total); err != nil {
		return BotList{}, fmt.Errorf("count bots: %w", err)
	}

	items, err := s.queryBots(ctx, whereSQL, args, limit, offset)
	if err != nil {
		return BotList{}, err
	}
	return BotList{Total: total, Limit: limit, Offset: offset, Items: items}, nil
}

// GetBotDetail returns full bot configuration, policy allowlists, lease state, and 7-day stats.
func (s *PostgresStore) GetBotDetail(ctx context.Context, botID string) (BotDetail, error) {
	items, err := s.queryBots(ctx, `WHERE b.id = $1`, []any{botID}, 1, 0)
	if err != nil {
		return BotDetail{}, err
	}
	if len(items) == 0 {
		return BotDetail{}, ErrNotFound
	}

	detail := BotDetail{
		Bot:                items[0],
		OwnerWAJIDs:        []string{},
		AllowedWAJIDs:      []string{},
		OwnerTelegramIDs:   []int64{},
		AllowedTelegramIDs: []int64{},
		TopFeatures:        []TopFeature{},
		TopGroups:          []BotTopGroup{},
		TopUsers:           []BotTopUser{},
	}

	var ownerWARaw, allowedWARaw, ownerTGRaw, allowedTGRaw []byte
	err = s.pool.QueryRow(ctx, `
		SELECT
			COALESCE(owner_wa_jids, '[]'::jsonb),
			COALESCE(allowed_wa_jids, '[]'::jsonb),
			COALESCE(owner_telegram_ids, '[]'::jsonb),
			COALESCE(allowed_telegram_ids, '[]'::jsonb)
		FROM bot_access_policies
		WHERE bot_id = $1
		LIMIT 1
	`, botID).Scan(&ownerWARaw, &allowedWARaw, &ownerTGRaw, &allowedTGRaw)
	if err == nil {
		_ = json.Unmarshal(ownerWARaw, &detail.OwnerWAJIDs)
		_ = json.Unmarshal(allowedWARaw, &detail.AllowedWAJIDs)
		_ = json.Unmarshal(ownerTGRaw, &detail.OwnerTelegramIDs)
		_ = json.Unmarshal(allowedTGRaw, &detail.AllowedTelegramIDs)
	}

	_ = s.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(inbound), 0)::bigint, COALESCE(SUM(outbound), 0)::bigint
		FROM bot_daily_metrics
		WHERE bot_id = $1 AND day >= CURRENT_DATE - 6
	`, botID).Scan(&detail.WeekInbound, &detail.WeekOutbound)

	fRows, err := s.pool.Query(ctx, `
		SELECT feature, SUM(hits)::bigint, SUM(successes)::bigint, SUM(latency_us)::bigint
		FROM bot_daily_features
		WHERE bot_id = $1 AND day >= CURRENT_DATE - 6
		GROUP BY feature
		ORDER BY SUM(hits) DESC
		LIMIT 5
	`, botID)
	if err == nil {
		defer fRows.Close()
		for fRows.Next() {
			var f TopFeature
			var latUS int64
			if err := fRows.Scan(&f.Feature, &f.Hits, &f.Successes, &latUS); err == nil {
				if f.Hits > 0 {
					f.AvgLatencyMS = float64(latUS) / float64(f.Hits) / 1000.0
				}
				detail.TopFeatures = append(detail.TopFeatures, f)
			}
		}
	}

	gRows, err := s.pool.Query(ctx, `
		SELECT group_jid, SUM(messages)::bigint
		FROM bot_daily_groups
		WHERE bot_id = $1 AND day >= CURRENT_DATE - 6
		GROUP BY group_jid
		ORDER BY SUM(messages) DESC
		LIMIT 5
	`, botID)
	if err == nil {
		defer gRows.Close()
		for gRows.Next() {
			var g BotTopGroup
			if err := gRows.Scan(&g.GroupJID, &g.Messages); err == nil {
				detail.TopGroups = append(detail.TopGroups, g)
			}
		}
	}

	uRows, err := s.pool.Query(ctx, `
		SELECT user_jid, SUM(messages)::bigint, SUM(commands)::bigint
		FROM bot_daily_users
		WHERE bot_id = $1 AND day >= CURRENT_DATE - 6
		GROUP BY user_jid
		ORDER BY SUM(commands) DESC, SUM(messages) DESC
		LIMIT 5
	`, botID)
	if err == nil {
		defer uRows.Close()
		for uRows.Next() {
			var u BotTopUser
			if err := uRows.Scan(&u.UserJID, &u.Messages, &u.Commands); err == nil {
				detail.TopUsers = append(detail.TopUsers, u)
			}
		}
	}

	return detail, nil
}

func (s *PostgresStore) queryBots(ctx context.Context, whereSQL string, args []any, limit, offset int) ([]BotInfo, error) {
	queryArgs := append(append([]any(nil), args...), limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT
			b.id, b.tenant_id,
			COALESCE(t.name, ''), COALESCE(t.email, ''), COALESCE(t.plan, ''),
			b.label, b.wa_jid, COALESCE(b.wa_device_jid, ''), b.phone_number,
			b.status, b.power_level, b.pool,
			COALESCE(p.public_features, TRUE),
			COALESCE(p.group_enabled, TRUE),
			COALESCE(p.command_prefix, '.'),
			COALESCE(p.scope, 'semua'),
			COALESCE(p.sticker_pack_name, ''),
			COALESCE(p.sticker_pack_publisher, ''),
			COALESCE(p.disabled_features, '[]'::jsonb),
			COALESCE(l.instance_id, ''),
			l.expires_at,
			(l.expires_at IS NOT NULL AND l.expires_at > NOW()),
			b.created_at, b.updated_at
		FROM bots b
		LEFT JOIN tenants t ON t.id = b.tenant_id
		LEFT JOIN bot_access_policies p ON p.bot_id = b.id
		LEFT JOIN bot_instance_leases l ON l.bot_id = b.id
		%s
		ORDER BY b.updated_at DESC
		LIMIT $%d OFFSET $%d
	`, whereSQL, len(queryArgs)-1, len(queryArgs)), queryArgs...)
	if err != nil {
		return nil, fmt.Errorf("list bots: %w", err)
	}
	defer rows.Close()

	items := make([]BotInfo, 0)
	for rows.Next() {
		var b BotInfo
		var disabledRaw []byte
		if err := rows.Scan(
			&b.ID, &b.TenantID,
			&b.OwnerName, &b.OwnerEmail, &b.OwnerPlan,
			&b.Label, &b.WAJID, &b.WADeviceJID, &b.PhoneNumber,
			&b.Status, &b.PowerLevel, &b.Pool,
			&b.PublicFeatures, &b.GroupEnabled, &b.CommandPrefix, &b.Scope,
			&b.StickerPackName, &b.StickerPackPublisher, &disabledRaw,
			&b.LeaseInstanceID, &b.LeaseExpiresAt, &b.LeaseActive,
			&b.CreatedAt, &b.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan bot: %w", err)
		}
		b.DisabledFeatures = []string{}
		if len(disabledRaw) > 0 {
			_ = json.Unmarshal(disabledRaw, &b.DisabledFeatures)
		}
		items = append(items, b)
	}
	return items, rows.Err()
}

// GetAnalytics aggregates shared_analytics and bot_daily_* tables over the requested day window.
func (s *PostgresStore) GetAnalytics(ctx context.Context, days int) (AnalyticsReport, error) {
	if days <= 0 {
		days = 7
	}
	if days > 90 {
		days = 90
	}
	report := AnalyticsReport{
		Days:            days,
		ByPlatform:      make([]PlatformFeatureStat, 0),
		PlatformSummary: make([]PlatformSummary, 0),
		Daily:           make([]DailyMetric, 0),
		TopFeatures:     make([]TopFeature, 0),
		TopUsers:        make([]BotTopUser, 0),
		TopGroups:       make([]BotTopGroup, 0),
		ErrorFeatures:   make([]PlatformFeatureStat, 0),
		SlowestFeatures: make([]PlatformFeatureStat, 0),
		GeneratedAt:     time.Now().UTC(),
	}

	pRows, err := s.pool.Query(ctx, `
		SELECT platform, feature, total_hits, success_hits, error_hits, total_latency_us
		FROM shared_analytics
		ORDER BY total_hits DESC
		LIMIT 100
	`)
	if err == nil {
		defer pRows.Close()
		for pRows.Next() {
			var st PlatformFeatureStat
			var latUS int64
			if err := pRows.Scan(&st.Platform, &st.Feature, &st.TotalHits, &st.SuccessHits, &st.ErrorHits, &latUS); err == nil {
				if st.TotalHits > 0 {
					st.AvgLatencyMS = float64(latUS) / float64(st.TotalHits) / 1000.0
				}
				report.ByPlatform = append(report.ByPlatform, st)
			}
		}
	}

	psRows, err := s.pool.Query(ctx, `
		SELECT
			platform,
			SUM(total_hits)::bigint,
			SUM(success_hits)::bigint,
			SUM(error_hits)::bigint,
			SUM(total_latency_us)::bigint
		FROM shared_analytics
		GROUP BY platform
		ORDER BY SUM(total_hits) DESC
	`)
	if err == nil {
		defer psRows.Close()
		for psRows.Next() {
			var ps PlatformSummary
			var latUS int64
			if err := psRows.Scan(&ps.Platform, &ps.TotalHits, &ps.SuccessHits, &ps.ErrorHits, &latUS); err == nil {
				if ps.TotalHits > 0 {
					ps.AvgLatencyMS = float64(latUS) / float64(ps.TotalHits) / 1000.0
					ps.ErrorRatePct = float64(ps.ErrorHits) * 100.0 / float64(ps.TotalHits)
				}
				report.PlatformSummary = append(report.PlatformSummary, ps)
			}
		}
	}

	eRows, err := s.pool.Query(ctx, `
		SELECT platform, feature, total_hits, success_hits, error_hits, total_latency_us
		FROM shared_analytics
		WHERE error_hits > 0
		ORDER BY error_hits DESC, total_hits DESC
		LIMIT 15
	`)
	if err == nil {
		defer eRows.Close()
		for eRows.Next() {
			var st PlatformFeatureStat
			var latUS int64
			if err := eRows.Scan(&st.Platform, &st.Feature, &st.TotalHits, &st.SuccessHits, &st.ErrorHits, &latUS); err == nil {
				if st.TotalHits > 0 {
					st.AvgLatencyMS = float64(latUS) / float64(st.TotalHits) / 1000.0
				}
				report.ErrorFeatures = append(report.ErrorFeatures, st)
			}
		}
	}

	sRows, err := s.pool.Query(ctx, `
		SELECT platform, feature, total_hits, success_hits, error_hits, total_latency_us
		FROM shared_analytics
		WHERE total_hits > 0
		ORDER BY (total_latency_us::float / NULLIF(total_hits, 0)) DESC
		LIMIT 15
	`)
	if err == nil {
		defer sRows.Close()
		for sRows.Next() {
			var st PlatformFeatureStat
			var latUS int64
			if err := sRows.Scan(&st.Platform, &st.Feature, &st.TotalHits, &st.SuccessHits, &st.ErrorHits, &latUS); err == nil {
				if st.TotalHits > 0 {
					st.AvgLatencyMS = float64(latUS) / float64(st.TotalHits) / 1000.0
				}
				report.SlowestFeatures = append(report.SlowestFeatures, st)
			}
		}
	}

	uRows, err := s.pool.Query(ctx, `
		SELECT user_jid, SUM(messages)::bigint, SUM(commands)::bigint
		FROM bot_daily_users
		WHERE day >= CURRENT_DATE - ($1::int - 1)
		GROUP BY user_jid
		ORDER BY SUM(commands) DESC, SUM(messages) DESC
		LIMIT 20
	`, days)
	if err == nil {
		defer uRows.Close()
		for uRows.Next() {
			var u BotTopUser
			if err := uRows.Scan(&u.UserJID, &u.Messages, &u.Commands); err == nil {
				report.TopUsers = append(report.TopUsers, u)
			}
		}
	}

	gRows, err := s.pool.Query(ctx, `
		SELECT group_jid, SUM(messages)::bigint
		FROM bot_daily_groups
		WHERE day >= CURRENT_DATE - ($1::int - 1)
		GROUP BY group_jid
		ORDER BY SUM(messages) DESC
		LIMIT 20
	`, days)
	if err == nil {
		defer gRows.Close()
		for gRows.Next() {
			var g BotTopGroup
			if err := gRows.Scan(&g.GroupJID, &g.Messages); err == nil {
				report.TopGroups = append(report.TopGroups, g)
			}
		}
	}

	dRows, err := s.pool.Query(ctx, `
		SELECT
			m.day::text,
			COALESCE(m.inbound, 0)::bigint,
			COALESCE(m.outbound, 0)::bigint,
			COALESCE(u.unique_users, 0)::bigint,
			COALESCE(g.unique_groups, 0)::bigint
		FROM (
			SELECT day, SUM(inbound) AS inbound, SUM(outbound) AS outbound
			FROM bot_daily_metrics
			WHERE day >= CURRENT_DATE - ($1::int - 1)
			GROUP BY day
		) m
		LEFT JOIN (
			SELECT day, COUNT(DISTINCT user_jid) AS unique_users
			FROM bot_daily_users
			WHERE day >= CURRENT_DATE - ($1::int - 1)
			GROUP BY day
		) u ON u.day = m.day
		LEFT JOIN (
			SELECT day, COUNT(DISTINCT group_jid) AS unique_groups
			FROM bot_daily_groups
			WHERE day >= CURRENT_DATE - ($1::int - 1)
			GROUP BY day
		) g ON g.day = m.day
		ORDER BY m.day DESC
	`, days)
	if err == nil {
		defer dRows.Close()
		for dRows.Next() {
			var d DailyMetric
			if err := dRows.Scan(&d.Day, &d.Inbound, &d.Outbound, &d.UniqueUsers, &d.UniqueGroups); err == nil {
				report.Daily = append(report.Daily, d)
			}
		}
	}

	fRows, err := s.pool.Query(ctx, `
		SELECT feature, SUM(hits)::bigint AS hits, SUM(successes)::bigint AS successes, SUM(latency_us)::bigint AS lat
		FROM bot_daily_features
		WHERE day >= CURRENT_DATE - ($1::int - 1)
		GROUP BY feature
		ORDER BY hits DESC
		LIMIT 25
	`, days)
	if err == nil {
		defer fRows.Close()
		for fRows.Next() {
			var f TopFeature
			var latUS int64
			if err := fRows.Scan(&f.Feature, &f.Hits, &f.Successes, &latUS); err == nil {
				if f.Hits > 0 {
					f.AvgLatencyMS = float64(latUS) / float64(f.Hits) / 1000.0
				}
				report.TopFeatures = append(report.TopFeatures, f)
			}
		}
	}

	return report, nil
}

// GetModeration lists active bans, today's top quota usage, and recent group moderation logs.
func (s *PostgresStore) GetModeration(ctx context.Context, limit, offset int) (ModerationReport, error) {
	limit = clampLimit(limit, 50, 200)
	offset = clampOffset(offset)
	rep := ModerationReport{
		Limit:       limit,
		Offset:      offset,
		Bans:        make([]BanRecord, 0),
		TodayQuota:  make([]QuotaRecord, 0),
		GroupLogs:   make([]GroupModLog, 0),
		GeneratedAt: time.Now().UTC(),
	}

	bRows, err := s.pool.Query(ctx, `
		SELECT subject, reason, banned_at, expires_at
		FROM shared_bans
		WHERE expires_at IS NULL OR expires_at > NOW()
		ORDER BY banned_at DESC
		LIMIT $1 OFFSET $2
	`, limit, offset)
	if err == nil {
		defer bRows.Close()
		for bRows.Next() {
			var b BanRecord
			if err := bRows.Scan(&b.Subject, &b.Reason, &b.BannedAt, &b.ExpiresAt); err == nil {
				rep.Bans = append(rep.Bans, b)
			}
		}
	}

	todayKey := time.Now().UTC().Format("2006-01-02")
	qRows, err := s.pool.Query(ctx, `
		SELECT day_key, subject, used_count, updated_at
		FROM shared_quota_usage
		WHERE day_key = $1
		ORDER BY used_count DESC
		LIMIT $2
	`, todayKey, limit)
	if err == nil {
		defer qRows.Close()
		for qRows.Next() {
			var q QuotaRecord
			if err := qRows.Scan(&q.DayKey, &q.Subject, &q.UsedCount, &q.UpdatedAt); err == nil {
				rep.TodayQuota = append(rep.TodayQuota, q)
			}
		}
	}

	gRows, err := s.pool.Query(ctx, `
		SELECT id, bot_id, group_jid, user_jid, action, reason, created_at
		FROM group_mod_logs
		ORDER BY created_at DESC
		LIMIT $1 OFFSET $2
	`, limit, offset)
	if err == nil {
		defer gRows.Close()
		for gRows.Next() {
			var g GroupModLog
			if err := gRows.Scan(&g.ID, &g.BotID, &g.GroupJID, &g.UserJID, &g.Action, &g.Reason, &g.CreatedAt); err == nil {
				rep.GroupLogs = append(rep.GroupLogs, g)
			}
		}
	}

	return rep, nil
}

// ListGroups returns paginated bot_groups across all bots joined with warning & auto-reply counts.
func (s *PostgresStore) ListGroups(ctx context.Context, filter GroupFilter) (GroupList, error) {
	limit := clampLimit(filter.Limit, 50, 200)
	offset := clampOffset(filter.Offset)
	q := strings.TrimSpace(filter.Query)
	botID := strings.TrimSpace(filter.BotID)

	var where []string
	var args []any
	if q != "" {
		args = append(args, "%"+q+"%")
		n := len(args)
		where = append(where, fmt.Sprintf(`(g.subject ILIKE $%d OR g.group_jid ILIKE $%d OR COALESCE(b.label, '') ILIKE $%d OR COALESCE(t.email, '') ILIKE $%d)`, n, n, n, n))
	}
	if botID != "" {
		args = append(args, botID)
		where = append(where, fmt.Sprintf(`g.bot_id = $%d`, len(args)))
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = "WHERE " + strings.Join(where, " AND ")
	}

	var total int64
	if err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*)::bigint
		FROM bot_groups g
		LEFT JOIN bots b ON b.id = g.bot_id
		LEFT JOIN tenants t ON t.id = g.tenant_id
	`+whereSQL, args...).Scan(&total); err != nil {
		return GroupList{}, fmt.Errorf("count groups: %w", err)
	}

	items, err := s.queryGroups(ctx, whereSQL, args, limit, offset)
	if err != nil {
		return GroupList{}, err
	}
	return GroupList{Total: total, Limit: limit, Offset: offset, Items: items}, nil
}

// GetGroupDetail loads one group plus its warnings, auto-replies, and recent moderation logs.
func (s *PostgresStore) GetGroupDetail(ctx context.Context, botID, groupJID string) (GroupDetail, error) {
	items, err := s.queryGroups(ctx, `WHERE g.bot_id = $1 AND g.group_jid = $2`, []any{botID, groupJID}, 1, 0)
	if err != nil {
		return GroupDetail{}, err
	}
	if len(items) == 0 {
		return GroupDetail{}, ErrNotFound
	}

	detail := GroupDetail{
		Group:       items[0],
		Warnings:    make([]GroupWarning, 0),
		AutoReplies: make([]GroupAutoReply, 0),
		ModLogs:     make([]GroupModLog, 0),
	}

	wRows, err := s.pool.Query(ctx, `
		SELECT id, bot_id, group_jid, user_jid, reason, issued_by, created_at
		FROM group_warnings
		WHERE bot_id = $1 AND group_jid = $2
		ORDER BY created_at DESC
		LIMIT 100
	`, botID, groupJID)
	if err == nil {
		defer wRows.Close()
		for wRows.Next() {
			var w GroupWarning
			if err := wRows.Scan(&w.ID, &w.BotID, &w.GroupJID, &w.UserJID, &w.Reason, &w.IssuedBy, &w.CreatedAt); err == nil {
				detail.Warnings = append(detail.Warnings, w)
			}
		}
	}

	aRows, err := s.pool.Query(ctx, `
		SELECT id, bot_id, group_jid, keyword, reply_text, match_type, updated_at
		FROM group_auto_replies
		WHERE bot_id = $1 AND group_jid = $2
		ORDER BY keyword ASC
		LIMIT 100
	`, botID, groupJID)
	if err == nil {
		defer aRows.Close()
		for aRows.Next() {
			var a GroupAutoReply
			if err := aRows.Scan(&a.ID, &a.BotID, &a.GroupJID, &a.Keyword, &a.ReplyText, &a.MatchType, &a.UpdatedAt); err == nil {
				detail.AutoReplies = append(detail.AutoReplies, a)
			}
		}
	}

	mRows, err := s.pool.Query(ctx, `
		SELECT id, bot_id, group_jid, user_jid, action, reason, created_at
		FROM group_mod_logs
		WHERE bot_id = $1 AND group_jid = $2
		ORDER BY created_at DESC
		LIMIT 50
	`, botID, groupJID)
	if err == nil {
		defer mRows.Close()
		for mRows.Next() {
			var m GroupModLog
			if err := mRows.Scan(&m.ID, &m.BotID, &m.GroupJID, &m.UserJID, &m.Action, &m.Reason, &m.CreatedAt); err == nil {
				detail.ModLogs = append(detail.ModLogs, m)
			}
		}
	}

	return detail, nil
}

func (s *PostgresStore) queryGroups(ctx context.Context, whereSQL string, args []any, limit, offset int) ([]GroupSummary, error) {
	queryArgs := append(append([]any(nil), args...), limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT
			g.bot_id, COALESCE(b.label, ''), g.tenant_id, COALESCE(t.email, ''),
			g.group_jid, g.subject, g.participant_count,
			g.registered, g.active, g.mode,
			g.welcome, g.goodbye, g.anti_link, g.anti_spam, g.anti_toxic,
			g.anti_virtex, g.anti_sticker_spam, g.auto_kick,
			COALESCE(g.max_warnings, 3), COALESCE(g.rules_text, ''),
			COALESCE(wc.cnt, 0)::bigint,
			COALESCE(ac.cnt, 0)::bigint
		FROM bot_groups g
		LEFT JOIN bots b ON b.id = g.bot_id
		LEFT JOIN tenants t ON t.id = g.tenant_id
		LEFT JOIN (
			SELECT bot_id, group_jid, COUNT(*)::bigint AS cnt
			FROM group_warnings GROUP BY bot_id, group_jid
		) wc ON wc.bot_id = g.bot_id AND wc.group_jid = g.group_jid
		LEFT JOIN (
			SELECT bot_id, group_jid, COUNT(*)::bigint AS cnt
			FROM group_auto_replies GROUP BY bot_id, group_jid
		) ac ON ac.bot_id = g.bot_id AND ac.group_jid = g.group_jid
		%s
		ORDER BY g.participant_count DESC, g.subject ASC
		LIMIT $%d OFFSET $%d
	`, whereSQL, len(queryArgs)-1, len(queryArgs)), queryArgs...)
	if err != nil {
		return nil, fmt.Errorf("list groups: %w", err)
	}
	defer rows.Close()

	items := make([]GroupSummary, 0)
	for rows.Next() {
		var g GroupSummary
		if err := rows.Scan(
			&g.BotID, &g.BotLabel, &g.TenantID, &g.OwnerEmail,
			&g.GroupJID, &g.Subject, &g.ParticipantCount,
			&g.Registered, &g.Active, &g.Mode,
			&g.Welcome, &g.Goodbye, &g.AntiLink, &g.AntiSpam, &g.AntiToxic,
			&g.AntiVirtex, &g.AntiStickerSpam, &g.AutoKick,
			&g.MaxWarnings, &g.RulesText,
			&g.WarningCount, &g.AutoReplyCount,
		); err != nil {
			return nil, fmt.Errorf("scan group: %w", err)
		}
		items = append(items, g)
	}
	return items, rows.Err()
}

// ListActiveSessions returns all currently valid web_sessions across all users.
func (s *PostgresStore) ListActiveSessions(ctx context.Context, limit int) ([]WebSessionInfo, error) {
	limit = clampLimit(limit, 100, 300)
	rows, err := s.pool.Query(ctx, `
		SELECT ws.tenant_id, COALESCE(t.name, ''), COALESCE(t.email, ''), COALESCE(t.role, 'user'), ws.created_at, ws.expires_at
		FROM web_sessions ws
		LEFT JOIN tenants t ON t.id = ws.tenant_id
		WHERE ws.expires_at > NOW()
		ORDER BY ws.created_at DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer rows.Close()

	items := make([]WebSessionInfo, 0)
	for rows.Next() {
		var s WebSessionInfo
		if err := rows.Scan(&s.TenantID, &s.TenantName, &s.Email, &s.Role, &s.CreatedAt, &s.ExpiresAt); err != nil {
			return nil, fmt.Errorf("scan session: %w", err)
		}
		items = append(items, s)
	}
	return items, rows.Err()
}

// ListAuditLogs returns paginated audit_logs entries filtered by optional tenant, bot, or action.
func (s *PostgresStore) ListAuditLogs(ctx context.Context, filter LogFilter) (AuditLogList, error) {
	limit := clampLimit(filter.Limit, 50, 200)
	offset := clampOffset(filter.Offset)

	var where []string
	var args []any
	if v := strings.TrimSpace(filter.TenantID); v != "" {
		args = append(args, v)
		where = append(where, fmt.Sprintf(`tenant_id = $%d`, len(args)))
	}
	if v := strings.TrimSpace(filter.BotID); v != "" {
		args = append(args, v)
		where = append(where, fmt.Sprintf(`bot_id = $%d`, len(args)))
	}
	if v := strings.TrimSpace(filter.Action); v != "" {
		args = append(args, "%"+v+"%")
		where = append(where, fmt.Sprintf(`action ILIKE $%d`, len(args)))
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = "WHERE " + strings.Join(where, " AND ")
	}

	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*)::bigint FROM audit_logs `+whereSQL, args...).Scan(&total); err != nil {
		return AuditLogList{}, fmt.Errorf("count audit_logs: %w", err)
	}

	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT id, tenant_id, bot_id, actor_type, actor_id, action, detail, created_at
		FROM audit_logs
		%s
		ORDER BY created_at DESC
		LIMIT $%d OFFSET $%d
	`, whereSQL, len(args)-1, len(args)), args...)
	if err != nil {
		return AuditLogList{}, fmt.Errorf("list audit_logs: %w", err)
	}
	defer rows.Close()

	items := make([]AuditLogEntry, 0)
	for rows.Next() {
		var e AuditLogEntry
		var detail []byte
		if err := rows.Scan(&e.ID, &e.TenantID, &e.BotID, &e.ActorType, &e.ActorID, &e.Action, &detail, &e.CreatedAt); err != nil {
			return AuditLogList{}, fmt.Errorf("scan audit_log: %w", err)
		}
		if len(detail) == 0 {
			e.Detail = json.RawMessage(`{}`)
		} else {
			e.Detail = json.RawMessage(detail)
		}
		items = append(items, e)
	}
	return AuditLogList{Total: total, Limit: limit, Offset: offset, Items: items}, rows.Err()
}
