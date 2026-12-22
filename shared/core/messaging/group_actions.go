package messaging

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"pibot/shared/core/bot"
	"pibot/shared/core/tenant"
)

type GroupActionInput struct {
	Action         string `json:"action"`
	Argument       string `json:"argument"`
	IdempotencyKey string `json:"idempotencyKey"`
}
type GroupAction struct {
	ID         string          `json:"id"`
	TenantID   string          `json:"-"`
	BotID      string          `json:"botId"`
	GroupJID   string          `json:"groupJid"`
	Action     string          `json:"action"`
	Argument   string          `json:"argument"`
	Source     string          `json:"source"`
	ActorJID   string          `json:"actorJid,omitempty"`
	ScheduleID string          `json:"scheduleId,omitempty"`
	Status     string          `json:"status"`
	Result     json.RawMessage `json:"result"`
	Error      string          `json:"error,omitempty"`
	ClaimToken string          `json:"-"`
	CreatedAt  time.Time       `json:"createdAt"`
	UpdatedAt  time.Time       `json:"updatedAt"`
}

const groupActionColumns = `id,tenant_id,bot_id,group_jid,action,argument,source,actor_jid,COALESCE(schedule_id,''),status,result,error,claim_token,created_at,updated_at`

func scanGroupAction(row pgx.Row) (GroupAction, error) {
	var a GroupAction
	err := row.Scan(&a.ID, &a.TenantID, &a.BotID, &a.GroupJID, &a.Action, &a.Argument, &a.Source, &a.ActorJID, &a.ScheduleID, &a.Status, &a.Result, &a.Error, &a.ClaimToken, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tenant.ErrNotFound
	}
	return a, err
}

func normalizeGroupAction(input GroupActionInput) (GroupActionInput, error) {
	input.Action = strings.ToLower(strings.TrimSpace(input.Action))
	input.Argument = strings.TrimSpace(input.Argument)
	if len(input.IdempotencyKey) > 128 || len(input.Argument) > 512 {
		return input, ErrInvalid
	}
	switch input.Action {
	case "open", "close", "invite", "reset_invite", "join_requests", "members":
		if input.Argument != "" {
			return input, ErrInvalid
		}
	case "approval":
		if input.Argument != "on" && input.Argument != "off" {
			return input, ErrInvalid
		}
	case "approve", "reject":
		target, err := NormalizeTarget(input.Argument)
		if err != nil || strings.HasSuffix(target, "@g.us") {
			return input, ErrInvalid
		}
		input.Argument = target
	default:
		return input, ErrInvalid
	}
	if input.IdempotencyKey == "" {
		input.IdempotencyKey = randomID()
	}
	return input, nil
}

func (s *Store) CreateGroupAction(ctx context.Context, tenantID, botID, groupID, source, actor string, input GroupActionInput) (GroupAction, error) {
	if s == nil {
		return GroupAction{}, ErrUnavailable
	}
	input, err := normalizeGroupAction(input)
	if err != nil {
		return GroupAction{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return GroupAction{}, err
	}
	defer tx.Rollback(ctx)
	a, err := s.enqueueGroupAction(ctx, tx, tenantID, botID, groupID, source, actor, "", input, time.Now().UTC())
	if err != nil {
		return a, err
	}
	if err = tx.Commit(ctx); err != nil {
		return a, err
	}
	s.publishGroupAction(ctx, a)
	return a, nil
}

func (s *Store) enqueueGroupAction(ctx context.Context, tx pgx.Tx, tenantID, botID, groupID, source, actor, scheduleID string, input GroupActionInput, runAt time.Time) (GroupAction, error) {
	if source != "website" && source != "wa" && source != "telegram" {
		return GroupAction{}, ErrInvalid
	}
	target, err := NormalizeTarget(groupID)
	if err != nil || !strings.HasSuffix(target, "@g.us") {
		return GroupAction{}, ErrInvalid
	}
	var found string
	err = tx.QueryRow(ctx, `SELECT id FROM bots WHERE id=$1 AND tenant_id=$2 FOR UPDATE`, botID, tenantID).Scan(&found)
	if errors.Is(err, pgx.ErrNoRows) {
		return GroupAction{}, tenant.ErrNotFound
	}
	if err != nil {
		return GroupAction{}, err
	}
	hash := sha256.Sum256([]byte(strings.Join([]string{target, source, actor, input.Action, input.Argument}, "\x00")))
	fingerprint := hex.EncodeToString(hash[:])
	var existingID, storedHash string
	err = tx.QueryRow(ctx, `SELECT id,request_hash FROM bot_group_actions WHERE bot_id=$1 AND tenant_id=$2 AND idempotency_key=$3`, botID, tenantID, input.IdempotencyKey).Scan(&existingID, &storedHash)
	if err == nil {
		if storedHash != fingerprint {
			return GroupAction{}, ErrConflict
		}
		return scanGroupAction(tx.QueryRow(ctx, `SELECT `+groupActionColumns+` FROM bot_group_actions WHERE id=$1`, existingID))
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return GroupAction{}, err
	}
	var active bool
	if err = tx.QueryRow(ctx, `SELECT registered AND active AND (expires_at IS NULL OR expires_at>NOW()) FROM bot_groups WHERE tenant_id=$1 AND bot_id=$2 AND group_jid=$3`, tenantID, botID, target).Scan(&active); err != nil || !active {
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return GroupAction{}, err
		}
		return GroupAction{}, tenant.ErrNotFound
	}
	return scanGroupAction(tx.QueryRow(ctx, `INSERT INTO bot_group_actions(id,tenant_id,bot_id,group_jid,action,argument,source,actor_jid,schedule_id,idempotency_key,request_hash,run_at,expires_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,''),$10,$11,$12::timestamptz,$12::timestamptz+INTERVAL '1 hour') RETURNING `+groupActionColumns, randomID(), tenantID, botID, target, input.Action, input.Argument, source, actor, scheduleID, input.IdempotencyKey, fingerprint, runAt))
}

func (s *Store) GetGroupAction(ctx context.Context, tenantID, botID, id string) (GroupAction, error) {
	if s == nil {
		return GroupAction{}, ErrUnavailable
	}
	return scanGroupAction(s.pool.QueryRow(ctx, `SELECT `+groupActionColumns+` FROM bot_group_actions WHERE tenant_id=$1 AND bot_id=$2 AND id=$3`, tenantID, botID, id))
}

func (s *Store) ListGroupActions(ctx context.Context, tenantID, botID, groupID string) ([]GroupAction, error) {
	if s == nil {
		return nil, ErrUnavailable
	}
	rows, err := s.pool.Query(ctx, `SELECT `+groupActionColumns+` FROM bot_group_actions WHERE tenant_id=$1 AND bot_id=$2 AND group_jid=$3 ORDER BY created_at DESC,id DESC LIMIT 50`, tenantID, botID, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []GroupAction{}
	for rows.Next() {
		a, err := scanGroupAction(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, a)
	}
	return items, rows.Err()
}

func (s *Store) ClaimGroupAction(ctx context.Context, tenantID, botID, leaseToken string) (GroupAction, error) {
	if s == nil || leaseToken == "" {
		return GroupAction{}, ErrUnavailable
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return GroupAction{}, err
	}
	defer tx.Rollback(ctx)
	var id string
	if err = tx.QueryRow(ctx, `SELECT id FROM bots WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, botID).Scan(&id); err != nil {
		return GroupAction{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE bot_group_actions SET status=CASE WHEN status='sending' THEN 'unknown' ELSE 'failed' END,error=CASE WHEN status='sending' THEN 'Hasil WhatsApp belum diketahui' ELSE 'Waktu eksekusi terlewat' END,updated_at=NOW()
 WHERE tenant_id=$1 AND bot_id=$2 AND ((status='sending' AND claim_until<=NOW()) OR (status='queued' AND expires_at<=NOW()))`, tenantID, botID); err != nil {
		return GroupAction{}, err
	}
	a, err := scanGroupAction(tx.QueryRow(ctx, `UPDATE bot_group_actions SET status='sending',claim_token=$3,claim_until=NOW()+INTERVAL '1 minute',updated_at=NOW()
 WHERE id=(SELECT id FROM bot_group_actions WHERE tenant_id=$1 AND bot_id=$2 AND status='queued' AND run_at<=NOW()
 AND NOT EXISTS(SELECT 1 FROM bot_group_actions WHERE bot_id=$2 AND status='sending') ORDER BY created_at,id LIMIT 1 FOR UPDATE SKIP LOCKED)
 RETURNING `+groupActionColumns, tenantID, botID, leaseToken))
	if errors.Is(err, tenant.ErrNotFound) {
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return a, commitErr
		}
		return a, err
	}
	if err != nil {
		return a, err
	}
	if err = tx.Commit(ctx); err != nil {
		return a, err
	}
	s.publishGroupAction(ctx, a)
	return a, nil
}

func (s *Store) FinishGroupAction(ctx context.Context, a GroupAction, status string, result any, reason string) (GroupAction, error) {
	if status != Sent && status != Failed && status != Unknown {
		return GroupAction{}, ErrInvalid
	}
	payload, err := json.Marshal(result)
	if err != nil {
		return GroupAction{}, err
	}
	if len(payload) > 512*1024 {
		return GroupAction{}, ErrInvalid
	}
	if len(reason) > 1000 {
		reason = reason[:1000]
	}
	item, err := scanGroupAction(s.pool.QueryRow(ctx, `UPDATE bot_group_actions SET status=$4,result=$5::jsonb,error=$6,updated_at=NOW(),claim_until=NULL
 WHERE id=$1 AND bot_id=$2 AND tenant_id=$3 AND status='sending' AND claim_token=$7 RETURNING `+groupActionColumns, a.ID, a.BotID, a.TenantID, status, string(payload), reason, a.ClaimToken))
	if err == nil {
		s.publishGroupAction(ctx, item)
	}
	return item, err
}

func (s *Store) publishGroupAction(ctx context.Context, a GroupAction) {
	if s.bus != nil {
		_ = s.bus.PublishEvent(ctx, bot.Event{Version: 1, Type: bot.EventGroupActionUpdated, TenantID: a.TenantID, BotID: a.BotID, ResourceID: a.ID, ResourceStatus: a.Status, Timestamp: time.Now().UTC()})
	}
}
