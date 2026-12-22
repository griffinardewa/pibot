package messaging

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"pibot/shared/core/bot"
	"pibot/shared/core/tenant"
)

type QueueSettings struct {
	Enabled       bool `json:"enabled"`
	Paused        bool `json:"paused"`
	SafeMode      bool `json:"safeMode"`
	TypingEnabled bool `json:"typingEnabled"`
	MinIntervalMS int  `json:"minIntervalMs"`
	MaxIntervalMS int  `json:"maxIntervalMs"`
	RatePerMinute int  `json:"rateLimitPerMinute"`
}

type QueuePatch struct {
	Enabled       *bool `json:"enabled"`
	Paused        *bool `json:"paused"`
	SafeMode      *bool `json:"safeMode"`
	TypingEnabled *bool `json:"typingEnabled"`
	MinIntervalMS *int  `json:"minIntervalMs"`
	MaxIntervalMS *int  `json:"maxIntervalMs"`
	RatePerMinute *int  `json:"rateLimitPerMinute"`
}

type QueueSnapshot struct {
	QueueSettings
	EffectiveRate  int   `json:"effectiveRateLimit"`
	Pending        int   `json:"pending"`
	PendingQueue   int   `json:"pendingQueue"`
	Processing     bool  `json:"processing"`
	RecentOutbound int   `json:"recentOutboundPerMinute"`
	Sent           int   `json:"totalSent"`
	Failed         int   `json:"totalFailed"`
	Unknown        int   `json:"totalUnknown"`
	Items          []Job `json:"items"`
}

func DefaultQueueSettings() QueueSettings {
	return QueueSettings{Enabled: true, TypingEnabled: true, MinIntervalMS: 1500, MaxIntervalMS: 3000, RatePerMinute: 20}
}
func (q QueueSettings) EffectiveRate() int {
	if q.SafeMode {
		return min(q.RatePerMinute, 20)
	}
	return q.RatePerMinute
}

func (s *Store) QueueSettings(ctx context.Context, tenantID, botID string) (QueueSettings, error) {
	if s == nil {
		return QueueSettings{}, ErrUnavailable
	}
	q := DefaultQueueSettings()
	err := s.pool.QueryRow(ctx, `SELECT enabled,paused,safe_mode,min_interval_ms,max_interval_ms,rate_per_minute,typing_enabled FROM bot_queue_settings WHERE tenant_id=$1 AND bot_id=$2`, tenantID, botID).Scan(&q.Enabled, &q.Paused, &q.SafeMode, &q.MinIntervalMS, &q.MaxIntervalMS, &q.RatePerMinute, &q.TypingEnabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return q, nil
	}
	return q, err
}

func (s *Store) UpdateQueueSettings(ctx context.Context, tenantID, botID string, patch QueuePatch) (QueueSettings, error) {
	if s == nil {
		return QueueSettings{}, ErrUnavailable
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return QueueSettings{}, err
	}
	defer tx.Rollback(ctx)
	var id string
	if err = tx.QueryRow(ctx, `SELECT id FROM bots WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, botID).Scan(&id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = tenant.ErrNotFound
		}
		return QueueSettings{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO bot_queue_settings(tenant_id,bot_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, tenantID, botID); err != nil {
		return QueueSettings{}, err
	}
	var q QueueSettings
	err = tx.QueryRow(ctx, `UPDATE bot_queue_settings SET enabled=COALESCE($3,enabled),paused=COALESCE($4,paused),safe_mode=COALESCE($5,safe_mode),min_interval_ms=COALESCE($6,min_interval_ms),max_interval_ms=COALESCE($7,max_interval_ms),rate_per_minute=COALESCE($8,rate_per_minute),typing_enabled=COALESCE($9,typing_enabled) WHERE tenant_id=$1 AND bot_id=$2 RETURNING enabled,paused,safe_mode,min_interval_ms,max_interval_ms,rate_per_minute,typing_enabled`, tenantID, botID, patch.Enabled, patch.Paused, patch.SafeMode, patch.MinIntervalMS, patch.MaxIntervalMS, patch.RatePerMinute, patch.TypingEnabled).Scan(&q.Enabled, &q.Paused, &q.SafeMode, &q.MinIntervalMS, &q.MaxIntervalMS, &q.RatePerMinute, &q.TypingEnabled)
	if err != nil {
		return q, err
	}
	if q.MinIntervalMS < 200 || q.MaxIntervalMS < q.MinIntervalMS || q.MaxIntervalMS > 60000 || q.RatePerMinute < 1 || q.RatePerMinute > 120 {
		return QueueSettings{}, ErrInvalid
	}
	if err = tx.Commit(ctx); err != nil {
		return q, err
	}
	s.publishQueue(ctx, tenantID, botID)
	return q, nil
}

func (s *Store) Queue(ctx context.Context, tenantID, botID string) (QueueSnapshot, error) {
	q, err := s.QueueSettings(ctx, tenantID, botID)
	if err != nil {
		return QueueSnapshot{}, err
	}
	result := QueueSnapshot{QueueSettings: q, EffectiveRate: q.EffectiveRate(), Items: []Job{}}
	var processing int
	err = s.pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE state IN ('queued','retrying')),count(*) FILTER(WHERE state='sending'),count(*) FILTER(WHERE state='sent'),count(*) FILTER(WHERE state='failed'),count(*) FILTER(WHERE state='unknown'),count(*) FILTER(WHERE state='sent' AND updated_at>NOW()-INTERVAL '1 minute') FROM bot_jobs WHERE tenant_id=$1 AND bot_id=$2`, tenantID, botID).Scan(&result.Pending, &processing, &result.Sent, &result.Failed, &result.Unknown, &result.RecentOutbound)
	if err != nil {
		return result, err
	}
	result.PendingQueue = result.Pending
	result.Processing = processing > 0
	rows, err := s.pool.Query(ctx, `SELECT `+jobColumns+` FROM bot_jobs j JOIN bot_messages m ON m.id=j.message_id WHERE j.tenant_id=$1 AND j.bot_id=$2 AND j.state IN ('queued','retrying','sending','failed','unknown') ORDER BY j.created_at DESC LIMIT 50`, tenantID, botID)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return result, err
		}
		result.Items = append(result.Items, job)
	}
	return result, rows.Err()
}

func (s *Store) ChangePendingJob(ctx context.Context, tenantID, botID, jobID, action string) (Job, error) {
	if s == nil {
		return Job{}, ErrUnavailable
	}
	var next string
	switch action {
	case "cancel":
		next = Canceled
	case "retry":
		next = Queued
	default:
		return Job{}, ErrInvalid
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback(ctx)
	var messageID string
	err = tx.QueryRow(ctx, `UPDATE bot_jobs SET state=$1,run_at=NOW(),updated_at=NOW() WHERE tenant_id=$2 AND bot_id=$3 AND id=$4 AND ((state IN ('queued','retrying') AND $1='canceled') OR (state='failed' AND $1='queued')) RETURNING message_id`, next, tenantID, botID, jobID).Scan(&messageID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrJobState
	}
	if err != nil {
		return Job{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE bot_messages SET status=$1,error='',revision=revision+1,updated_at=NOW() WHERE id=$2`, next, messageID); err != nil {
		return Job{}, err
	}
	job, err := scanJob(tx.QueryRow(ctx, `SELECT `+jobColumns+` FROM bot_jobs j JOIN bot_messages m ON m.id=j.message_id WHERE j.id=$1`, jobID))
	if err != nil {
		return Job{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Job{}, err
	}
	s.publish(ctx, tenantID, job.Message)
	return job, nil
}

func (s *Store) ClearQueue(ctx context.Context, tenantID, botID string) (int64, error) {
	if s == nil {
		return 0, ErrUnavailable
	}
	tag, err := s.pool.Exec(ctx, `WITH canceled AS (UPDATE bot_jobs SET state='canceled',updated_at=NOW() WHERE tenant_id=$1 AND bot_id=$2 AND state IN ('queued','retrying') RETURNING message_id) UPDATE bot_messages SET status='canceled',revision=revision+1,updated_at=NOW() WHERE id IN (SELECT message_id FROM canceled)`, tenantID, botID)
	if err != nil {
		return 0, err
	}
	s.publishQueue(ctx, tenantID, botID)
	return tag.RowsAffected(), nil
}

func (s *Store) publishQueue(ctx context.Context, tenantID, botID string) {
	if s.bus != nil {
		_ = s.bus.PublishEvent(ctx, bot.Event{Version: 1, Type: bot.EventQueueUpdated, TenantID: tenantID, BotID: botID, Timestamp: time.Now().UTC()})
	}
}
