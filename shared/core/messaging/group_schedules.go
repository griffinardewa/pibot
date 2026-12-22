package messaging

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"pibot/shared/core/tenant"
)

type GroupScheduleInput struct {
	Action    string `json:"action"`
	Time      string `json:"time"`
	Timezone  string `json:"timezone"`
	Frequency string `json:"frequency"`
}
type GroupSchedule struct {
	ID        string    `json:"id"`
	TenantID  string    `json:"-"`
	BotID     string    `json:"botId"`
	GroupJID  string    `json:"groupJid"`
	Action    string    `json:"action"`
	Source    string    `json:"source"`
	ActorJID  string    `json:"actorJid,omitempty"`
	Timezone  string    `json:"timezone"`
	Frequency string    `json:"frequency"`
	NextRunAt time.Time `json:"nextRunAt"`
	State     string    `json:"status"`
}

const groupScheduleColumns = `id,tenant_id,bot_id,group_jid,action,source,actor_jid,timezone,frequency,next_run_at,state`

func scanGroupSchedule(row pgx.Row) (GroupSchedule, error) {
	var s GroupSchedule
	err := row.Scan(&s.ID, &s.TenantID, &s.BotID, &s.GroupJID, &s.Action, &s.Source, &s.ActorJID, &s.Timezone, &s.Frequency, &s.NextRunAt, &s.State)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tenant.ErrNotFound
	}
	return s, err
}
func (s *Store) CreateGroupSchedule(ctx context.Context, tenantID, botID, groupID, source, actor string, input GroupScheduleInput) (GroupSchedule, error) {
	if s == nil {
		return GroupSchedule{}, ErrUnavailable
	}
	if input.Action != "open" && input.Action != "close" {
		return GroupSchedule{}, ErrInvalid
	}
	target, err := NormalizeTarget(groupID)
	if err != nil || !strings.HasSuffix(target, "@g.us") {
		return GroupSchedule{}, ErrInvalid
	}
	if input.Timezone == "" {
		input.Timezone = DefaultTimezone
	}
	freq, err := scheduleFrequency(input.Frequency)
	if err != nil {
		return GroupSchedule{}, err
	}
	next, err := ParseScheduleTime(input.Time, input.Timezone, time.Now())
	if err != nil {
		return GroupSchedule{}, err
	}
	return scanGroupSchedule(s.pool.QueryRow(ctx, `INSERT INTO bot_group_action_schedules(id,tenant_id,bot_id,group_jid,action,source,actor_jid,timezone,frequency,next_run_at)
 SELECT $1,tenant_id,bot_id,group_jid,$5,$6,$7,$8,$9,$10 FROM bot_groups WHERE tenant_id=$2 AND bot_id=$3 AND group_jid=$4 AND active AND registered AND (expires_at IS NULL OR expires_at>NOW())
 RETURNING `+groupScheduleColumns, randomID(), tenantID, botID, target, input.Action, source, actor, input.Timezone, freq, next))
}
func (s *Store) ListGroupSchedules(ctx context.Context, tenantID, botID, groupID string) ([]GroupSchedule, error) {
	if s == nil {
		return nil, ErrUnavailable
	}
	rows, err := s.pool.Query(ctx, `SELECT `+groupScheduleColumns+` FROM bot_group_action_schedules WHERE tenant_id=$1 AND bot_id=$2 AND group_jid=$3 ORDER BY next_run_at LIMIT 100`, tenantID, botID, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []GroupSchedule{}
	for rows.Next() {
		item, err := scanGroupSchedule(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
func (s *Store) CancelGroupSchedule(ctx context.Context, tenantID, botID, groupID, id, actor string) error {
	if s == nil {
		return ErrUnavailable
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE bot_group_action_schedules SET state='canceled' WHERE tenant_id=$1 AND bot_id=$2 AND group_jid=$3 AND id=$4 AND ($5='' OR actor_jid=$5) AND state IN ('active','completed')`, tenantID, botID, groupID, id, actor)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return tenant.ErrNotFound
	}
	if _, err = tx.Exec(ctx, `UPDATE bot_group_actions SET status='canceled',updated_at=NOW(),error='Jadwal dibatalkan' WHERE schedule_id=$1 AND tenant_id=$2 AND bot_id=$3 AND status='queued'`, id, tenantID, botID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (s *Store) RunDueGroupSchedules(ctx context.Context, now time.Time, limit int) (int, error) {
	processed := 0
	for range limit {
		item, err := s.runGroupSchedule(ctx, now)
		if errors.Is(err, tenant.ErrNotFound) {
			return processed, nil
		}
		if err != nil {
			return processed, err
		}
		processed++
		if item.ID != "" {
			s.publishGroupAction(ctx, item)
		}
	}
	return processed, nil
}
func (s *Store) runGroupSchedule(ctx context.Context, now time.Time) (GroupAction, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return GroupAction{}, err
	}
	defer tx.Rollback(ctx)
	sch, err := scanGroupSchedule(tx.QueryRow(ctx, `SELECT `+groupScheduleColumns+` FROM bot_group_action_schedules WHERE state='active' AND next_run_at<=$1 ORDER BY next_run_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`, now))
	if err != nil {
		return GroupAction{}, err
	}
	next, state, err := nextScheduleRun(Schedule{Frequency: sch.Frequency, Timezone: sch.Timezone, NextRunAt: sch.NextRunAt}, now)
	if err != nil {
		return GroupAction{}, err
	}
	var item GroupAction
	if now.Sub(sch.NextRunAt) <= time.Hour {
		key := fmt.Sprintf("group-schedule:%s:%d", sch.ID, sch.NextRunAt.Unix())
		item, err = s.enqueueGroupAction(ctx, tx, sch.TenantID, sch.BotID, sch.GroupJID, sch.Source, sch.ActorJID, sch.ID, GroupActionInput{Action: sch.Action, IdempotencyKey: key}, sch.NextRunAt)
		if errors.Is(err, tenant.ErrNotFound) {
			state = "canceled"
		} else if err != nil {
			return item, err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE bot_group_action_schedules SET next_run_at=$2,state=$3 WHERE id=$1`, sch.ID, next, state); err != nil {
		return item, err
	}
	return item, tx.Commit(ctx)
}
