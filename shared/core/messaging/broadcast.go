package messaging

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"pibot/shared/core/bot"
	"pibot/shared/core/tenant"
)

const MaxBroadcastRecipients = 500

type BroadcastInput struct {
	TargetType     string `json:"targetType"`
	Text           string `json:"text"`
	Type           string `json:"type"`
	MediaID        string `json:"mediaId"`
	MediaType      string `json:"mediaType"`
	ScheduledAt    string `json:"scheduledAt"`
	Timezone       string `json:"timezone"`
	ExpectedCount  *int   `json:"expectedCount"`
	IdempotencyKey string `json:"idempotencyKey"`
}

type Broadcast struct {
	ID          string    `json:"id"`
	BotID       string    `json:"botId"`
	TargetType  string    `json:"targetType"`
	Message     string    `json:"message"`
	At          time.Time `json:"at"`
	ScheduledAt time.Time `json:"scheduledAt"`
	Total       int       `json:"total"`
	Sent        int       `json:"sent"`
	Failed      int       `json:"failed"`
	Unknown     int       `json:"unknown"`
	Canceled    int       `json:"canceled"`
	Pending     int       `json:"pending"`
	Status      string    `json:"status"`
}

type BroadcastRecipient struct {
	JID    string `json:"jid"`
	JobID  string `json:"jobId"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

type broadcastQuery interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func (s *Store) SetBroadcastOptIn(ctx context.Context, tenantID, botID, user string, enabled bool) error {
	if s == nil {
		return ErrUnavailable
	}
	user, err := NormalizeTarget(user)
	if err != nil || strings.HasSuffix(user, "@g.us") {
		return ErrInvalid
	}
	tag, err := s.pool.Exec(ctx, `INSERT INTO bot_broadcast_optins(tenant_id,bot_id,user_jid,enabled) SELECT tenant_id,id,$3,$4 FROM bots WHERE tenant_id=$1 AND id=$2 ON CONFLICT(bot_id,user_jid) DO UPDATE SET enabled=EXCLUDED.enabled,updated_at=NOW()`, tenantID, botID, user, enabled)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return tenant.ErrNotFound
	}
	return nil
}

func (s *Store) BroadcastAllowed(ctx context.Context, tenantID, botID, target string) (bool, error) {
	if s == nil {
		return false, ErrUnavailable
	}
	if strings.HasSuffix(target, "@g.us") {
		return true, nil
	}
	var allowed bool
	err := s.pool.QueryRow(ctx, `SELECT enabled FROM bot_broadcast_optins WHERE tenant_id=$1 AND bot_id=$2 AND user_jid=$3`, tenantID, botID, target).Scan(&allowed)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return allowed, err
}

func broadcastTargets(ctx context.Context, query broadcastQuery, tenantID, botID, targetType, scope string) ([]string, error) {
	if targetType != "users" && targetType != "groups" && targetType != "all" {
		return nil, ErrInvalid
	}
	rows, err := query.Query(ctx, `SELECT target FROM (
	SELECT user_jid AS target FROM bot_broadcast_optins WHERE tenant_id=$1 AND bot_id=$2 AND enabled AND $3 IN ('users','all') AND $4<>'grup'
	UNION SELECT group_jid FROM bot_groups WHERE tenant_id=$1 AND bot_id=$2 AND active AND registered AND (expires_at IS NULL OR expires_at>NOW()) AND $3 IN ('groups','all') AND $4<>'pribadi'
	) recipients ORDER BY target LIMIT $5`, tenantID, botID, targetType, scope, MaxBroadcastRecipients+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []string{}
	for rows.Next() {
		var target string
		if err = rows.Scan(&target); err != nil {
			return nil, err
		}
		items = append(items, target)
	}
	return items, rows.Err()
}

func (s *Store) PreviewBroadcast(ctx context.Context, tenantID, botID, targetType, scope string) ([]string, error) {
	if s == nil {
		return nil, ErrUnavailable
	}
	return broadcastTargets(ctx, s.pool, tenantID, botID, targetType, scope)
}

const broadcastSummary = `SELECT b.id,b.bot_id,b.target_type,b.body,b.created_at,b.scheduled_at,count(r.job_id),count(*) FILTER(WHERE j.state='sent'),count(*) FILTER(WHERE j.state='failed'),count(*) FILTER(WHERE j.state='unknown'),count(*) FILTER(WHERE j.state='canceled'),count(*) FILTER(WHERE j.state IN ('queued','retrying','sending')) FROM bot_broadcasts b LEFT JOIN bot_broadcast_recipients r ON r.broadcast_id=b.id LEFT JOIN bot_jobs j ON j.id=r.job_id`

func scanBroadcast(row pgx.Row) (Broadcast, error) {
	var b Broadcast
	err := row.Scan(&b.ID, &b.BotID, &b.TargetType, &b.Message, &b.At, &b.ScheduledAt, &b.Total, &b.Sent, &b.Failed, &b.Unknown, &b.Canceled, &b.Pending)
	if errors.Is(err, pgx.ErrNoRows) {
		return Broadcast{}, tenant.ErrNotFound
	}
	if err != nil {
		return Broadcast{}, err
	}
	switch {
	case b.Pending > 0 && b.ScheduledAt.After(time.Now()):
		b.Status = "scheduled"
	case b.Pending > 0:
		b.Status = "queued"
	case b.Canceled == b.Total:
		b.Status = "canceled"
	case b.Failed+b.Unknown+b.Canceled > 0:
		b.Status = "partial"
	default:
		b.Status = "completed"
	}
	return b, nil
}

func (s *Store) CreateBroadcast(ctx context.Context, tenantID, botID, scope string, input BroadcastInput) (Broadcast, error) {
	if s == nil {
		return Broadcast{}, ErrUnavailable
	}
	if len(input.IdempotencyKey) > 128 || len(input.Text) > 64000 {
		return Broadcast{}, ErrInvalid
	}
	if input.IdempotencyKey == "" {
		input.IdempotencyKey = randomID()
	}
	if input.Type == "" {
		input.Type = "text"
	}
	if input.Type != "text" && input.Type != "media" {
		return Broadcast{}, ErrInvalid
	}
	if input.Type == "text" && strings.TrimSpace(input.Text) == "" {
		return Broadcast{}, ErrInvalid
	}
	payload := []byte{}
	if input.Type == "media" {
		if input.MediaID == "" {
			return Broadcast{}, ErrInvalid
		}
		payload, _ = json.Marshal(Payload{AssetID: input.MediaID, MediaType: input.MediaType, Caption: input.Text})
	}
	fingerprint := sha256.Sum256([]byte(strings.Join([]string{scope, input.TargetType, input.Type, input.Text, string(payload), input.ScheduledAt, input.Timezone}, "\x00")))
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Broadcast{}, err
	}
	defer tx.Rollback(ctx)
	var botIDCheck string
	if err = tx.QueryRow(ctx, `SELECT id FROM bots WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, botID).Scan(&botIDCheck); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = tenant.ErrNotFound
		}
		return Broadcast{}, err
	}
	var existing, hash string
	err = tx.QueryRow(ctx, `SELECT id,request_hash FROM bot_broadcasts WHERE tenant_id=$1 AND bot_id=$2 AND idempotency_key=$3`, tenantID, botID, input.IdempotencyKey).Scan(&existing, &hash)
	if err == nil {
		if hash != hex.EncodeToString(fingerprint[:]) {
			return Broadcast{}, ErrConflict
		}
		return scanBroadcast(tx.QueryRow(ctx, broadcastSummary+` WHERE b.id=$1 GROUP BY b.id`, existing))
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Broadcast{}, err
	}
	runAt := time.Now().UTC()
	if input.ScheduledAt != "" {
		runAt, err = ParseScheduleTime(input.ScheduledAt, input.Timezone, runAt)
		if err != nil {
			return Broadcast{}, err
		}
	}
	targets, err := broadcastTargets(ctx, tx, tenantID, botID, input.TargetType, scope)
	if err != nil {
		return Broadcast{}, err
	}
	if len(targets) == 0 || len(targets) > MaxBroadcastRecipients {
		return Broadcast{}, ErrInvalid
	}
	if input.ExpectedCount != nil && *input.ExpectedCount != len(targets) {
		return Broadcast{}, ErrConflict
	}
	id := randomID()
	if _, err = tx.Exec(ctx, `INSERT INTO bot_broadcasts(id,tenant_id,bot_id,idempotency_key,target_type,message_type,body,payload,scheduled_at,request_hash) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, id, tenantID, botID, input.IdempotencyKey, input.TargetType, input.Type, input.Text, payload, runAt, hex.EncodeToString(fingerprint[:])); err != nil {
		return Broadcast{}, err
	}
	deadline := runAt.Add(24 * time.Hour)
	var mediaID *string
	if input.Type == "media" {
		var p Payload
		if err = json.Unmarshal(payload, &p); err != nil || p.AssetID == "" {
			return Broadcast{}, ErrInvalid
		}
		var assetID string
		if err = tx.QueryRow(ctx, `UPDATE bot_media_assets a SET expires_at=GREATEST(expires_at,$4::timestamptz+INTERVAL '7 days') WHERE tenant_id=$1 AND bot_id=$2 AND id=$3 AND (expires_at>NOW() OR EXISTS(SELECT 1 FROM group_auto_replies n WHERE n.media_id=a.id AND n.bot_id=a.bot_id)) RETURNING id`, tenantID, botID, p.AssetID, runAt).Scan(&assetID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return Broadcast{}, tenant.ErrNotFound
			}
			return Broadcast{}, err
		}
		mediaID = &assetID
	}

	n := len(targets)
	msgIDs := make([]string, n)
	jobIDs := make([]string, n)
	waIDs := make([]string, n)
	idemKeys := make([]string, n)
	payloadHashes := make([]string, n)
	for i, target := range targets {
		msgIDs[i] = randomID()
		jobIDs[i] = randomID()
		waIDs[i] = "3EB0" + strings.ToUpper(randomID())
		idemKeys[i] = fmt.Sprintf("broadcast:%s:%s", id, target)
		h := sha256.New()
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%d\x00", target, input.Type, input.Text, "broadcast", 30)
		h.Write(payload)
		payloadHashes[i] = hex.EncodeToString(h.Sum(nil))
	}
	if _, err = tx.Exec(ctx, `INSERT INTO bot_messages(id,tenant_id,bot_id,target_jid,message_type,body,source,wa_message_id)
		SELECT mid,$1,$2,tgt,$3,$4,'broadcast',waid
		FROM unnest($5::text[],$6::text[],$7::text[]) AS t(mid,tgt,waid)`,
		tenantID, botID, input.Type, input.Text, msgIDs, targets, waIDs); err != nil {
		return Broadcast{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO bot_jobs(id,tenant_id,bot_id,message_id,idempotency_key,payload_hash,payload,priority,run_at,media_id,expires_at)
		SELECT jid,$1,$2,mid,ikey,phash,$3,30,$4,$5,$6
		FROM unnest($7::text[],$8::text[],$9::text[],$10::text[]) AS t(jid,mid,ikey,phash)`,
		tenantID, botID, payload, runAt, mediaID, &deadline, jobIDs, msgIDs, idemKeys, payloadHashes); err != nil {
		return Broadcast{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO bot_broadcast_recipients(broadcast_id,recipient_jid,job_id)
		SELECT $1,tgt,jid
		FROM unnest($2::text[],$3::text[]) AS t(tgt,jid)`,
		id, targets, jobIDs); err != nil {
		return Broadcast{}, err
	}
	result, err := scanBroadcast(tx.QueryRow(ctx, broadcastSummary+` WHERE b.id=$1 GROUP BY b.id`, id))
	if err != nil {
		return Broadcast{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Broadcast{}, err
	}
	s.publishBroadcast(ctx, tenantID, result)
	return result, nil
}

func (s *Store) ListBroadcasts(ctx context.Context, tenantID, botID string) ([]Broadcast, error) {
	if s == nil {
		return nil, ErrUnavailable
	}
	rows, err := s.pool.Query(ctx, broadcastSummary+` WHERE b.tenant_id=$1 AND b.bot_id=$2 GROUP BY b.id ORDER BY b.created_at DESC LIMIT 100`, tenantID, botID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Broadcast{}
	for rows.Next() {
		item, err := scanBroadcast(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) GetBroadcast(ctx context.Context, tenantID, botID, id string) (Broadcast, []BroadcastRecipient, error) {
	if s == nil {
		return Broadcast{}, nil, ErrUnavailable
	}
	item, err := scanBroadcast(s.pool.QueryRow(ctx, broadcastSummary+` WHERE b.tenant_id=$1 AND b.bot_id=$2 AND b.id=$3 GROUP BY b.id`, tenantID, botID, id))
	if err != nil {
		return item, nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT r.recipient_jid,j.id,j.state,m.error FROM bot_broadcast_recipients r JOIN bot_jobs j ON j.id=r.job_id JOIN bot_messages m ON m.id=j.message_id WHERE r.broadcast_id=$1 AND j.tenant_id=$2 AND j.bot_id=$3 ORDER BY r.recipient_jid`, id, tenantID, botID)
	if err != nil {
		return item, nil, err
	}
	defer rows.Close()
	result := []BroadcastRecipient{}
	for rows.Next() {
		var recipient BroadcastRecipient
		if err = rows.Scan(&recipient.JID, &recipient.JobID, &recipient.Status, &recipient.Error); err != nil {
			return item, nil, err
		}
		result = append(result, recipient)
	}
	return item, result, rows.Err()
}

func (s *Store) ChangeBroadcast(ctx context.Context, tenantID, botID, id, action string) (Broadcast, error) {
	if s == nil {
		return Broadcast{}, ErrUnavailable
	}
	state := ""
	switch action {
	case "cancel":
		state = Canceled
	case "retry":
		state = Queued
	default:
		return Broadcast{}, ErrInvalid
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Broadcast{}, err
	}
	defer tx.Rollback(ctx)
	var existing string
	if err = tx.QueryRow(ctx, `SELECT id FROM bot_broadcasts WHERE tenant_id=$1 AND bot_id=$2 AND id=$3 FOR UPDATE`, tenantID, botID, id).Scan(&existing); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = tenant.ErrNotFound
		}
		return Broadcast{}, err
	}
	if _, err = tx.Exec(ctx, `WITH changed AS (UPDATE bot_jobs SET state=$1,run_at=NOW(),updated_at=NOW() WHERE tenant_id=$2 AND bot_id=$3 AND id IN (SELECT job_id FROM bot_broadcast_recipients WHERE broadcast_id=$4) AND (($1='canceled' AND state IN ('queued','retrying')) OR ($1='queued' AND state='failed')) RETURNING message_id) UPDATE bot_messages SET status=$1,error='',revision=revision+1,updated_at=NOW() WHERE id IN (SELECT message_id FROM changed)`, state, tenantID, botID, id); err != nil {
		return Broadcast{}, err
	}
	item, err := scanBroadcast(tx.QueryRow(ctx, broadcastSummary+` WHERE b.id=$1 GROUP BY b.id`, id))
	if err != nil {
		return Broadcast{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Broadcast{}, err
	}
	s.publishBroadcast(ctx, tenantID, item)
	return item, nil
}

func (s *Store) publishBroadcast(ctx context.Context, tenantID string, item Broadcast) {
	if s.bus != nil {
		_ = s.bus.PublishEvent(ctx, bot.Event{Version: 1, Type: bot.EventBroadcastUpdated, TenantID: tenantID, BotID: item.BotID, ResourceID: item.ID, ResourceStatus: item.Status, Timestamp: time.Now().UTC()})
	}
}
