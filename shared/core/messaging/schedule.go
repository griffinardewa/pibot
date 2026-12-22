package messaging

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/jackc/pgx/v5"
	"pibot/shared/core/bot"
	"pibot/shared/core/tenant"
)

const DefaultTimezone = "Asia/Jakarta"

type ScheduleInput struct {
	Target         string `json:"target"`
	Text           string `json:"text"`
	Time           string `json:"time"`
	Timezone       string `json:"timezone"`
	Frequency      string `json:"frequency"`
	IdempotencyKey string `json:"idempotencyKey"`
}

type Schedule struct {
	ID            string    `json:"id"`
	TenantID      string    `json:"-"`
	BotID         string    `json:"botId"`
	Target        string    `json:"chatJid"`
	Text          string    `json:"text"`
	Timezone      string    `json:"timezone"`
	Frequency     string    `json:"frequency"`
	State         string    `json:"status"`
	NextRunAt     time.Time `json:"nextRunAt"`
	CreatorJID    string    `json:"creatorJid,omitempty"`
	Source        string    `json:"source"`
	Revision      int64     `json:"revision"`
	NextRunAtText string    `json:"nextRunAtText"`
}

const scheduleColumns = `id,tenant_id,bot_id,target_jid,text,timezone,frequency,state,next_run_at,creator_jid,source,revision`

func scanSchedule(row pgx.Row) (Schedule, error) {
	var item Schedule
	err := row.Scan(&item.ID, &item.TenantID, &item.BotID, &item.Target, &item.Text, &item.Timezone, &item.Frequency, &item.State, &item.NextRunAt, &item.CreatorJID, &item.Source, &item.Revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return Schedule{}, tenant.ErrNotFound
	}
	if err != nil {
		return Schedule{}, err
	}
	loc, err := time.LoadLocation(item.Timezone)
	if err != nil {
		loc = time.UTC
	}
	item.NextRunAtText = item.NextRunAt.In(loc).Format("02 Jan 2006 15:04 MST")
	return item, nil
}

// ParseScheduleTime resolves user-friendly durations and clock times in the configured timezone.
func ParseScheduleTime(raw, timezone string, now time.Time) (time.Time, error) {
	if timezone == "" {
		timezone = DefaultTimezone
	}
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return time.Time{}, ErrInvalid
	}
	raw = strings.TrimSpace(raw)
	lower := strings.ToLower(raw)
	local := now.In(loc)
	if duration, err := time.ParseDuration(lower); err == nil && duration > 0 && duration <= 365*24*time.Hour {
		return now.Add(duration).UTC(), nil
	}
	if parsed, err := time.Parse(time.RFC3339, raw); err == nil && parsed.After(now) {
		return parsed.UTC(), nil
	}
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04"} {
		if parsed, err := time.ParseInLocation(layout, raw, loc); err == nil && parsed.After(now) {
			return parsed.UTC(), nil
		}
	}
	day := local
	if strings.HasPrefix(lower, "besok ") {
		day = day.AddDate(0, 0, 1)
		lower = strings.TrimSpace(strings.TrimPrefix(lower, "besok "))
	}
	clock, err := time.Parse("15:04", lower)
	if err != nil {
		return time.Time{}, ErrInvalid
	}
	result := time.Date(day.Year(), day.Month(), day.Day(), clock.Hour(), clock.Minute(), 0, 0, loc)
	if !result.After(now) {
		result = result.AddDate(0, 0, 1)
	}
	return result.UTC(), nil
}

func scheduleFrequency(raw string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "" {
		value = "once"
	}
	switch value {
	case "once", "daily", "weekly":
		return value, nil
	default:
		return "", ErrInvalid
	}
}

func (s *Store) CreateSchedule(ctx context.Context, tenantID, botID, source, creator string, input ScheduleInput) (Schedule, error) {
	if s == nil {
		return Schedule{}, ErrUnavailable
	}
	target, err := NormalizeTarget(input.Target)
	if err != nil {
		return Schedule{}, err
	}
	if strings.TrimSpace(input.Text) == "" || len(input.Text) > 64000 || len(input.IdempotencyKey) > 128 {
		return Schedule{}, ErrInvalid
	}
	if input.Timezone == "" {
		input.Timezone = DefaultTimezone
	}
	frequency, err := scheduleFrequency(input.Frequency)
	if err != nil {
		return Schedule{}, err
	}
	if input.IdempotencyKey == "" {
		input.IdempotencyKey = randomID()
	}
	keyHash := sha256.Sum256([]byte(strings.Join([]string{source, creator, target, input.Text, input.Time, input.Timezone, frequency}, "\x00")))
	requestHash := hex.EncodeToString(keyHash[:])
	id := randomID()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Schedule{}, err
	}
	defer tx.Rollback(ctx)
	var owned string
	if err = tx.QueryRow(ctx, `SELECT id FROM bots WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, botID).Scan(&owned); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = tenant.ErrNotFound
		}
		return Schedule{}, err
	}
	var existing, existingHash string
	err = tx.QueryRow(ctx, `SELECT id,request_hash FROM bot_schedules WHERE tenant_id=$1 AND bot_id=$2 AND idempotency_key=$3`, tenantID, botID, input.IdempotencyKey).Scan(&existing, &existingHash)
	if err == nil {
		if existingHash != requestHash {
			return Schedule{}, ErrConflict
		}
		return scanSchedule(tx.QueryRow(ctx, `SELECT `+scheduleColumns+` FROM bot_schedules WHERE id=$1`, existing))
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Schedule{}, err
	}
	run, err := ParseScheduleTime(input.Time, input.Timezone, time.Now())
	if err != nil {
		return Schedule{}, err
	}
	item, err := scanSchedule(tx.QueryRow(ctx, `INSERT INTO bot_schedules(id,tenant_id,bot_id,target_jid,text,timezone,frequency,next_run_at,creator_jid,source,idempotency_key,request_hash) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING `+scheduleColumns, id, tenantID, botID, target, input.Text, input.Timezone, frequency, run, creator, source, input.IdempotencyKey, requestHash))
	if err != nil {
		return Schedule{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Schedule{}, err
	}
	s.publishSchedule(ctx, item)
	return item, nil
}

func (s *Store) ListSchedules(ctx context.Context, tenantID, botID, creator string) ([]Schedule, error) {
	if s == nil {
		return nil, ErrUnavailable
	}
	rows, err := s.pool.Query(ctx, `SELECT `+scheduleColumns+` FROM bot_schedules WHERE tenant_id=$1 AND bot_id=$2 AND ($3='' OR creator_jid=$3) AND (state IN ('active','paused') OR (state='completed' AND EXISTS(SELECT 1 FROM bot_schedule_runs r JOIN bot_jobs j ON j.id=r.job_id WHERE r.schedule_id=bot_schedules.id AND j.state IN ('queued','retrying','sending')))) ORDER BY next_run_at,id LIMIT 200`, tenantID, botID, creator)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Schedule{}
	for rows.Next() {
		item, err := scanSchedule(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) ChangeSchedule(ctx context.Context, tenantID, botID, scheduleID, creator, action string) (Schedule, error) {
	if s == nil {
		return Schedule{}, ErrUnavailable
	}
	var state string
	switch action {
	case "pause":
		state = "paused"
	case "resume":
		state = "active"
	case "cancel":
		state = "canceled"
	default:
		return Schedule{}, ErrInvalid
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Schedule{}, err
	}
	defer tx.Rollback(ctx)
	item, err := scanSchedule(tx.QueryRow(ctx, `UPDATE bot_schedules SET state=$1,revision=revision+1 WHERE tenant_id=$2 AND bot_id=$3 AND id=$4 AND ($5='' OR creator_jid=$5) AND (($1='active' AND state='paused') OR ($1='paused' AND state='active') OR ($1='canceled' AND state IN ('active','paused','completed'))) RETURNING `+scheduleColumns, state, tenantID, botID, scheduleID, creator))
	if err != nil {
		return Schedule{}, err
	}
	if action == "cancel" || action == "pause" {
		if _, err = tx.Exec(ctx, `WITH canceled AS (UPDATE bot_jobs SET state='canceled',updated_at=NOW() WHERE tenant_id=$1 AND bot_id=$2 AND state IN ('queued','retrying') AND id IN (SELECT job_id FROM bot_schedule_runs WHERE schedule_id=$3) RETURNING message_id) UPDATE bot_messages SET status='canceled',revision=revision+1,updated_at=NOW() WHERE id IN (SELECT message_id FROM canceled)`, tenantID, botID, scheduleID); err != nil {
			return Schedule{}, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return Schedule{}, err
	}
	s.publishSchedule(ctx, item)
	return item, nil
}

func nextScheduleRun(item Schedule, now time.Time) (time.Time, string, error) {
	if item.Frequency == "once" {
		return item.NextRunAt, "completed", nil
	}
	loc, err := time.LoadLocation(item.Timezone)
	if err != nil {
		return time.Time{}, "", err
	}
	step := 1
	if item.Frequency == "weekly" {
		step = 7
	}
	next := item.NextRunAt.In(loc).AddDate(0, 0, step)
	for !next.After(now) {
		next = next.AddDate(0, 0, step)
	}
	return next.UTC(), "active", nil
}

// RunDueSchedules claims and commits a schedule occurrence and its outbound job atomically.
func (s *Store) RunDueSchedules(ctx context.Context, now time.Time, limit int) (int, error) {
	if s == nil {
		return 0, ErrUnavailable
	}
	processed := 0
	for range limit {
		item, job, err := s.runOneSchedule(ctx, now)
		if errors.Is(err, tenant.ErrNotFound) {
			return processed, nil
		}
		if err != nil {
			return processed, err
		}
		processed++
		s.publishSchedule(ctx, item)
		if job != nil {
			s.publish(ctx, job.TenantID, job.Message)
		}
	}
	return processed, nil
}

func (s *Store) runOneSchedule(ctx context.Context, now time.Time) (Schedule, *Job, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Schedule{}, nil, err
	}
	defer tx.Rollback(ctx)
	item, err := scanSchedule(tx.QueryRow(ctx, `SELECT `+scheduleColumns+` FROM bot_schedules WHERE state='active' AND next_run_at<=$1 ORDER BY next_run_at LIMIT 1 FOR UPDATE SKIP LOCKED`, now))
	if err != nil {
		return Schedule{}, nil, err
	}
	var status, reason string
	var jobID *string
	var linkedJob *Job
	deadline := item.NextRunAt.Add(time.Hour)
	if now.After(deadline) {
		status, reason = "skipped", "Waktu jadwal telah terlewat"
	} else {
		payload := []byte{}
		if item.CreatorJID != "" {
			payload, _ = json.Marshal(Payload{Feature: "reminder", ActorJID: item.CreatorJID})
		}
		job, err := s.enqueueTx(ctx, tx, Request{TenantID: item.TenantID, BotID: item.BotID, Target: item.Target, Type: "text", Body: item.Text, Payload: payload, Source: "schedule", Priority: 20, IdempotencyKey: fmt.Sprintf("schedule:%s:%d", item.ID, item.NextRunAt.Unix()), RunAt: item.NextRunAt, ExpiresAt: &deadline})
		if err != nil {
			return Schedule{}, nil, err
		}
		jobID = &job.ID
		linkedJob = &job
		status = "queued"
	}
	if _, err = tx.Exec(ctx, `INSERT INTO bot_schedule_runs(schedule_id,occurrence_at,job_id,status,reason) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, item.ID, item.NextRunAt, jobID, status, reason); err != nil {
		return Schedule{}, nil, err
	}
	next, state, err := nextScheduleRun(item, now)
	if err != nil {
		return Schedule{}, nil, err
	}
	item, err = scanSchedule(tx.QueryRow(ctx, `UPDATE bot_schedules SET next_run_at=$1,state=$2,revision=revision+1 WHERE id=$3 RETURNING `+scheduleColumns, next, state, item.ID))
	if err != nil {
		return Schedule{}, nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Schedule{}, nil, err
	}
	return item, linkedJob, nil
}

func (s *Store) UpdateSchedule(ctx context.Context, tenantID, botID, id string, input ScheduleInput) (Schedule, error) {
	if s == nil {
		return Schedule{}, ErrUnavailable
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Schedule{}, err
	}
	defer tx.Rollback(ctx)
	item, err := scanSchedule(tx.QueryRow(ctx, `SELECT `+scheduleColumns+` FROM bot_schedules WHERE tenant_id=$1 AND bot_id=$2 AND id=$3 AND state IN ('active','paused') FOR UPDATE`, tenantID, botID, id))
	if err != nil {
		return Schedule{}, err
	}
	if input.Target != "" {
		item.Target, err = NormalizeTarget(input.Target)
		if err != nil {
			return Schedule{}, err
		}
	}
	if input.Text != "" {
		if strings.TrimSpace(input.Text) == "" || len(input.Text) > 64000 {
			return Schedule{}, ErrInvalid
		}
		item.Text = input.Text
	}
	if input.Timezone != "" {
		if _, err = time.LoadLocation(input.Timezone); err != nil {
			return Schedule{}, ErrInvalid
		}
		item.Timezone = input.Timezone
	}
	if input.Frequency != "" {
		item.Frequency, err = scheduleFrequency(input.Frequency)
		if err != nil {
			return Schedule{}, err
		}
	}
	if input.Time != "" {
		item.NextRunAt, err = ParseScheduleTime(input.Time, item.Timezone, time.Now())
		if err != nil {
			return Schedule{}, err
		}
	}
	item, err = scanSchedule(tx.QueryRow(ctx, `UPDATE bot_schedules SET target_jid=$1,text=$2,timezone=$3,frequency=$4,next_run_at=$5,revision=revision+1 WHERE id=$6 RETURNING `+scheduleColumns, item.Target, item.Text, item.Timezone, item.Frequency, item.NextRunAt, item.ID))
	if err != nil {
		return Schedule{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Schedule{}, err
	}
	s.publishSchedule(ctx, item)
	return item, nil
}

type ScheduleRun struct {
	ScheduleID string    `json:"scheduleId"`
	Occurrence time.Time `json:"occurrenceAt"`
	JobID      string    `json:"jobId"`
	Status     string    `json:"status"`
	Reason     string    `json:"reason"`
}

func (s *Store) ListScheduleRuns(ctx context.Context, tenantID, botID string) ([]ScheduleRun, error) {
	if s == nil {
		return nil, ErrUnavailable
	}
	rows, err := s.pool.Query(ctx, `SELECT r.schedule_id,r.occurrence_at,COALESCE(r.job_id,''),COALESCE(j.state,r.status),r.reason FROM bot_schedule_runs r JOIN bot_schedules s ON s.id=r.schedule_id LEFT JOIN bot_jobs j ON j.id=r.job_id WHERE s.tenant_id=$1 AND s.bot_id=$2 ORDER BY r.occurrence_at DESC LIMIT 200`, tenantID, botID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ScheduleRun{}
	for rows.Next() {
		var item ScheduleRun
		if err = rows.Scan(&item.ScheduleID, &item.Occurrence, &item.JobID, &item.Status, &item.Reason); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) RunScheduler(ctx context.Context) {
	if s == nil {
		return
	}
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			_, err := s.RunDueSchedules(runCtx, now, 50)
			if _, groupErr := s.RunDueGroupSchedules(runCtx, now, 50); groupErr != nil && ctx.Err() == nil {
				log.Printf("group scheduler: %v", groupErr)
			}
			cancel()
			if err != nil && ctx.Err() == nil {
				log.Printf("bot scheduler: %v", err)
			}
		}
	}
}

func (s *Store) publishSchedule(ctx context.Context, item Schedule) {
	if s.bus != nil {
		_ = s.bus.PublishEvent(ctx, bot.Event{Version: 1, Type: bot.EventScheduleUpdated, TenantID: item.TenantID, BotID: item.BotID, ResourceID: item.ID, ResourceStatus: item.State, Revision: item.Revision, Timestamp: time.Now().UTC()})
	}
}
