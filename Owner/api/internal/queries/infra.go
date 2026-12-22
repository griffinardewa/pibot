package queries

import (
	"context"
	"os"
	"sort"
	"strings"
	"time"
)

// DBTableStat describes row count and disk footprint of a PostgreSQL table.
type DBTableStat struct {
	TableName  string `json:"table_name"`
	ApproxRows int64  `json:"approx_rows"`
	TotalSize  string `json:"total_size"`
}

// DBActivity summarizes an active PostgreSQL session/query.
type DBActivity struct {
	PID        int32   `json:"pid"`
	State      string  `json:"state"`
	DurationMS float64 `json:"duration_ms"`
	Query      string  `json:"query"`
}

// DBHealthReport summarizes PostgreSQL connections, cache hit ratio, tables, and slow/active queries.
type DBHealthReport struct {
	TotalConnections int           `json:"total_connections"`
	ActiveQueries    int           `json:"active_queries"`
	CacheHitRatioPct float64       `json:"cache_hit_ratio_pct"`
	DatabaseSize     string        `json:"database_size"`
	Tables           []DBTableStat `json:"tables"`
	Activities       []DBActivity  `json:"activities"`
	GeneratedAt      time.Time     `json:"generated_at"`
}

// MigrationFile lists a SQL migration file found in migrations/.
type MigrationFile struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
}

// ErrorEvent represents one grouped error/panic record in error_events.
type ErrorEvent struct {
	ID          int64     `json:"id"`
	Fingerprint string    `json:"fingerprint"`
	Service     string    `json:"service"`
	Message     string    `json:"message"`
	Stack       string    `json:"stack"`
	Count       int64     `json:"count"`
	Status      string    `json:"status"`
	LastSeen    time.Time `json:"last_seen"`
}

// GetDBHealth collects PostgreSQL observability metrics via read-only pg_stat_* views.
func (s *PostgresStore) GetDBHealth(ctx context.Context) (DBHealthReport, error) {
	rep := DBHealthReport{
		Tables:      make([]DBTableStat, 0),
		Activities:  make([]DBActivity, 0),
		GeneratedAt: time.Now().UTC(),
	}

	_ = s.pool.QueryRow(ctx, `SELECT pg_size_pretty(pg_database_size(current_database()))`).Scan(&rep.DatabaseSize)
	_ = s.pool.QueryRow(ctx, `
		SELECT
			COUNT(*)::int,
			COUNT(*) FILTER (WHERE state = 'active')::int
		FROM pg_stat_activity
		WHERE datname = current_database()
	`).Scan(&rep.TotalConnections, &rep.ActiveQueries)

	_ = s.pool.QueryRow(ctx, `
		SELECT COALESCE(
			SUM(heap_blks_hit) * 100.0 / NULLIF(SUM(heap_blks_hit) + SUM(heap_blks_read), 0),
			100.0
		)
		FROM pg_statio_user_tables
	`).Scan(&rep.CacheHitRatioPct)

	tRows, err := s.pool.Query(ctx, `
		SELECT
			relname,
			n_live_tup::bigint,
			pg_size_pretty(pg_total_relation_size(relid))
		FROM pg_stat_user_tables
		ORDER BY pg_total_relation_size(relid) DESC
		LIMIT 15
	`)
	if err == nil {
		defer tRows.Close()
		for tRows.Next() {
			var t DBTableStat
			if err := tRows.Scan(&t.TableName, &t.ApproxRows, &t.TotalSize); err == nil {
				rep.Tables = append(rep.Tables, t)
			}
		}
	}

	aRows, err := s.pool.Query(ctx, `
		SELECT
			pid,
			COALESCE(state, ''),
			COALESCE(EXTRACT(EPOCH FROM (NOW() - query_start)) * 1000.0, 0),
			LEFT(COALESCE(query, ''), 240)
		FROM pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid() AND state IS NOT NULL
		ORDER BY query_start ASC NULLS LAST
		LIMIT 20
	`)
	if err == nil {
		defer aRows.Close()
		for aRows.Next() {
			var a DBActivity
			if err := aRows.Scan(&a.PID, &a.State, &a.DurationMS, &a.Query); err == nil {
				rep.Activities = append(rep.Activities, a)
			}
		}
	}

	return rep, nil
}

// EnsureErrorEventsTable idempotently creates the error_events table for centralized tracking.
func (s *PostgresStore) EnsureErrorEventsTable(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS error_events (
			id          BIGSERIAL PRIMARY KEY,
			fingerprint TEXT NOT NULL UNIQUE,
			service     TEXT NOT NULL DEFAULT 'unknown',
			message     TEXT NOT NULL,
			stack       TEXT NOT NULL DEFAULT '',
			count       BIGINT NOT NULL DEFAULT 1,
			status      TEXT NOT NULL DEFAULT 'open',
			last_seen   TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`)
	return err
}

// ListErrorEvents lists tracked errors ordered by latest occurrence.
func (s *PostgresStore) ListErrorEvents(ctx context.Context, status string, limit int) ([]ErrorEvent, error) {
	limit = clampLimit(limit, 50, 200)

	querySQL := `
		SELECT id, fingerprint, service, message, stack, count, status, last_seen
		FROM error_events
		ORDER BY last_seen DESC
		LIMIT $1
	`
	args := []any{limit}
	if st := strings.ToLower(strings.TrimSpace(status)); st != "" {
		querySQL = `
			SELECT id, fingerprint, service, message, stack, count, status, last_seen
			FROM error_events
			WHERE status = $1
			ORDER BY last_seen DESC
			LIMIT $2
		`
		args = []any{st, limit}
	}

	rows, err := s.pool.Query(ctx, querySQL, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]ErrorEvent, 0)
	for rows.Next() {
		var e ErrorEvent
		if err := rows.Scan(&e.ID, &e.Fingerprint, &e.Service, &e.Message, &e.Stack, &e.Count, &e.Status, &e.LastSeen); err == nil {
			items = append(items, e)
		}
	}
	return items, rows.Err()
}

// SetErrorEventStatus updates an error event's status ("open", "resolved", "muted").
func (s *PostgresStore) SetErrorEventStatus(ctx context.Context, id int64, status string) error {
	status = strings.ToLower(strings.TrimSpace(status))
	if id <= 0 || (status != "open" && status != "resolved" && status != "muted") {
		return ErrNotFound
	}
	tag, err := s.pool.Exec(ctx, `UPDATE error_events SET status = $2 WHERE id = $1`, id, status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ListMigrationFiles discovers *.sql files inside the migrations directory.
func ListMigrationFiles(dirs ...string) []MigrationFile {
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		items := make([]MigrationFile, 0, len(entries))
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".sql") {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			items = append(items, MigrationFile{
				Name:      e.Name(),
				SizeBytes: info.Size(),
			})
		}
		sort.Slice(items, func(i, j int) bool {
			return items[i].Name < items[j].Name
		})
		return items
	}
	return []MigrationFile{}
}
