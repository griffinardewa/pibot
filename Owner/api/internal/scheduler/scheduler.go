package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"pibot/owner/api/internal/auth"
	corebilling "pibot/shared/core/billing"
	coreruntime "pibot/shared/core/runtime"
)

var ErrNotFound = errors.New("job tidak ditemukan")

// Job describes a built-in automated maintenance job.
type Job struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	IntervalSec int        `json:"interval_sec"`
	Enabled     bool       `json:"enabled"`
	LastRunAt   *time.Time `json:"last_run_at,omitempty"`
	LastStatus  string     `json:"last_status"`
	LastError   string     `json:"last_error"`
}

// Engine persists and executes built-in scheduled maintenance jobs.
type Engine struct {
	pool *pgxpool.Pool
}

// New creates a new scheduler Engine backed by pool.
func New(pool *pgxpool.Pool) *Engine {
	return &Engine{pool: pool}
}

// EnsureSchema creates scheduled_jobs and seeds default automation jobs idempotently.
func (e *Engine) EnsureSchema(ctx context.Context) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS scheduled_jobs (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    interval_sec INT NOT NULL DEFAULT 3600,
    enabled      BOOLEAN NOT NULL DEFAULT TRUE,
    last_run_at  TIMESTAMPTZ,
    last_status  TEXT NOT NULL DEFAULT 'idle',
    last_error   TEXT NOT NULL DEFAULT ''
);
INSERT INTO scheduled_jobs (id, name, interval_sec, enabled) VALUES
    ('cleanup_expired_sessions', 'Hapus Sesi Web Kedaluwarsa', 3600, TRUE),
    ('cleanup_expired_leases', 'Bersihkan Lease Bot Expired', 300, TRUE),
    ('cleanup_bus_messages', 'Bersihkan Event Bus (>48h)', 3600, TRUE),
    ('cleanup_expired_tokens_and_rules', 'Bersihkan Token, Warning, Mute & Kuota Lama', 3600, TRUE),
    ('cleanup_old_queues', 'Retensi Pesan, Aksi Grup & Event Lama', 21600, TRUE),
    ('cleanup_temp_media', 'Bersihkan Temp Media WA (>24h)', 86400, TRUE),
    ('retention_old_logs', 'Data Retention (Audit & Mod Logs)', 86400, FALSE),
    ('expire_paid_plans', 'Downgrade paket berakhir ke Free', 60, FALSE)
ON CONFLICT (id) DO NOTHING;`
	_, err := e.pool.Exec(ctx, ddl)
	return err
}

// Start polls every 30 seconds and executes enabled jobs whose interval has elapsed.
func (e *Engine) Start(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			jobs, err := e.ListJobs(ctx)
			if err != nil {
				continue
			}
			now := time.Now().UTC()
			for _, j := range jobs {
				if !j.Enabled || j.IntervalSec <= 0 {
					continue
				}
				if j.LastRunAt == nil || now.Sub(*j.LastRunAt) >= time.Duration(j.IntervalSec)*time.Second {
					_, _ = e.execute(ctx, j.ID)
				}
			}
		}
	}
}

// ListJobs returns all scheduled jobs ordered by id.
func (e *Engine) ListJobs(ctx context.Context) ([]Job, error) {
	rows, err := e.pool.Query(ctx, `
		SELECT id, name, interval_sec, enabled, last_run_at, last_status, last_error
		FROM scheduled_jobs ORDER BY id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Job, 0)
	for rows.Next() {
		var j Job
		if err := rows.Scan(&j.ID, &j.Name, &j.IntervalSec, &j.Enabled, &j.LastRunAt, &j.LastStatus, &j.LastError); err == nil {
			items = append(items, j)
		}
	}
	return items, rows.Err()
}

// SetEnabled toggles a job on or off and writes an audit log entry.
func (e *Engine) SetEnabled(ctx context.Context, actor auth.Identity, id string, enabled bool) error {
	tag, err := e.pool.Exec(ctx, `UPDATE scheduled_jobs SET enabled = $2 WHERE id = $1`, strings.TrimSpace(id), enabled)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	e.audit(ctx, actor, "owner.job.toggle", map[string]any{"job_id": id, "enabled": enabled})
	return nil
}

// RunNow executes a job immediately at the Owner's request and records an audit log entry.
func (e *Engine) RunNow(ctx context.Context, actor auth.Identity, id string) (string, error) {
	msg, err := e.execute(ctx, strings.TrimSpace(id))
	e.audit(ctx, actor, "owner.job.run_now", map[string]any{"job_id": id, "result": msg})
	return msg, err
}

func (e *Engine) execute(ctx context.Context, id string) (string, error) {
	var (
		summary string
		execErr error
	)

	switch id {
	case "expire_paid_plans":
		count, err := corebilling.ExpireSubscriptions(ctx, e.pool)
		execErr = err
		if err == nil {
			summary = fmt.Sprintf("%d akun dengan langganan berakhir diproses", count)
		}
	case "cleanup_expired_sessions":
		n, err := e.deleteBatched(ctx, `DELETE FROM web_sessions WHERE ctid IN (SELECT ctid FROM web_sessions WHERE expires_at < NOW() LIMIT 5000)`)
		execErr = err
		if err == nil {
			summary = fmt.Sprintf("%d sesi expired dihapus", n)
		}
	case "cleanup_expired_leases":
		tag, err := e.pool.Exec(ctx, `DELETE FROM bot_instance_leases WHERE expires_at < NOW()`)
		execErr = err
		if err == nil {
			summary = fmt.Sprintf("%d lease expired dibersihkan", tag.RowsAffected())
		}
	case "cleanup_bus_messages":
		n, err := e.deleteBatched(ctx, `DELETE FROM bot_bus_messages WHERE ctid IN (SELECT ctid FROM bot_bus_messages WHERE created_at < NOW() - INTERVAL '48 hours' LIMIT 5000)`)
		execErr = err
		if err == nil {
			summary = fmt.Sprintf("%d pesan event bus (>48j) dibersihkan", n)
		}
	case "cleanup_expired_tokens_and_rules":
		tok, err1 := e.deleteBatched(ctx, `DELETE FROM telegram_link_tokens WHERE ctid IN (SELECT ctid FROM telegram_link_tokens WHERE expires_at < NOW() LIMIT 5000)`)
		warn, err2 := e.deleteBatched(ctx, `DELETE FROM group_warnings WHERE ctid IN (SELECT ctid FROM group_warnings WHERE expires_at IS NOT NULL AND expires_at < NOW() LIMIT 5000)`)
		mute, err3 := e.deleteBatched(ctx, `DELETE FROM bot_group_member_mutes WHERE ctid IN (SELECT ctid FROM bot_group_member_mutes WHERE expires_at < NOW() LIMIT 5000)`)
		quota, err4 := e.deleteBatched(ctx, `DELETE FROM shared_quota_usage WHERE ctid IN (SELECT ctid FROM shared_quota_usage WHERE day_key < to_char((NOW() AT TIME ZONE 'UTC') - INTERVAL '14 days', 'YYYY-MM-DD') LIMIT 5000)`)
		execErr = errors.Join(err1, err2, err3, err4)
		if execErr == nil {
			summary = fmt.Sprintf("%d token, %d warning, %d mute, %d kuota lama dibersihkan", tok, warn, mute, quota)
		}
	case "cleanup_old_queues":
		msgs, err1 := e.deleteBatched(ctx, `DELETE FROM bot_messages WHERE ctid IN (SELECT ctid FROM bot_messages WHERE status IN ('sent','failed','canceled') AND updated_at < NOW() - INTERVAL '90 days' LIMIT 5000)`)
		acts, err2 := e.deleteBatched(ctx, `DELETE FROM bot_group_actions WHERE ctid IN (SELECT ctid FROM bot_group_actions WHERE status IN ('completed','failed','canceled','expired') AND updated_at < NOW() - INTERVAL '30 days' LIMIT 5000)`)
		subEv, err3 := e.deleteBatched(ctx, `DELETE FROM subscription_events WHERE ctid IN (SELECT ctid FROM subscription_events WHERE dispatched_at IS NOT NULL AND dispatched_at < NOW() - INTERVAL '30 days' LIMIT 5000)`)
		logins, err4 := e.deleteBatched(ctx, `DELETE FROM login_history WHERE ctid IN (SELECT ctid FROM login_history WHERE created_at < NOW() - INTERVAL '90 days' LIMIT 5000)`)
		execErr = errors.Join(err1, err2, err3, err4)
		if execErr == nil {
			summary = fmt.Sprintf("%d pesan, %d aksi grup, %d event langganan, %d login history dibersihkan", msgs, acts, subEv, logins)
		}
	case "cleanup_temp_media":
		removed, err := coreruntime.CleanupStaleMediaDirs()
		execErr = err
		if err == nil {
			summary = fmt.Sprintf("%d folder temp dibersihkan", removed)
		}
	case "retention_old_logs":
		days := e.retentionDays(ctx)
		n1, err1 := e.deleteBatchedWithArg(ctx, `DELETE FROM audit_logs WHERE ctid IN (SELECT ctid FROM audit_logs WHERE created_at < NOW() - ($1::int * INTERVAL '1 day') LIMIT 5000)`, days)
		n2, err2 := e.deleteBatchedWithArg(ctx, `DELETE FROM group_mod_logs WHERE ctid IN (SELECT ctid FROM group_mod_logs WHERE created_at < NOW() - ($1::int * INTERVAL '1 day') LIMIT 5000)`, days)
		if err1 != nil {
			execErr = err1
		} else if err2 != nil {
			execErr = err2
		} else {
			summary = fmt.Sprintf("%d audit + %d mod log (>%d hari) dihapus", n1, n2, days)
		}
	default:
		return "", ErrNotFound
	}

	status := "ok"
	errMsg := summary
	if execErr != nil {
		status = "error"
		errMsg = execErr.Error()
	}
	_, _ = e.pool.Exec(ctx, `
		UPDATE scheduled_jobs
		SET last_run_at = NOW(), last_status = $2, last_error = $3
		WHERE id = $1
	`, id, status, errMsg)

	return summary, execErr
}

func (e *Engine) deleteBatched(ctx context.Context, query string) (int64, error) {
	var total int64
	for range 10 {
		tag, err := e.pool.Exec(ctx, query)
		if err != nil {
			return total, err
		}
		n := tag.RowsAffected()
		total += n
		if n < 5000 || ctx.Err() != nil {
			break
		}
	}
	return total, nil
}

func (e *Engine) deleteBatchedWithArg(ctx context.Context, query string, arg any) (int64, error) {
	var total int64
	for range 10 {
		tag, err := e.pool.Exec(ctx, query, arg)
		if err != nil {
			return total, err
		}
		n := tag.RowsAffected()
		total += n
		if n < 5000 || ctx.Err() != nil {
			break
		}
	}
	return total, nil
}

func (e *Engine) retentionDays(ctx context.Context) int {
	var raw []byte
	if err := e.pool.QueryRow(ctx, `SELECT value FROM system_settings WHERE key = 'retention'`).Scan(&raw); err == nil {
		var cfg struct {
			Days int `json:"days"`
		}
		if json.Unmarshal(raw, &cfg) == nil && cfg.Days >= 7 {
			return cfg.Days
		}
	}
	return 90
}

func (e *Engine) audit(ctx context.Context, actor auth.Identity, action string, detail map[string]any) {
	actorID := actor.ID
	if actorID == "" {
		actorID = actor.Email
	}
	raw, _ := json.Marshal(detail)
	_, _ = e.pool.Exec(ctx, `
		INSERT INTO audit_logs (tenant_id, bot_id, actor_type, actor_id, action, detail, created_at)
		VALUES ('system', '', 'owner', $1, $2, $3::jsonb, NOW())
	`, actorID, action, string(raw))
}
