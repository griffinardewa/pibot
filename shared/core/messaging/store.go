// Package messaging owns the durable outbound jobs and their delivery history.
package messaging

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"pibot/shared/core/bot"
	"pibot/shared/core/bus"
	"pibot/shared/core/tenant"
)

var (
	ErrUnavailable = errors.New("message storage unavailable")
	ErrConflict    = errors.New("idempotency key used for another message")
	ErrInvalid     = errors.New("invalid message request")
	ErrJobState    = errors.New("job cannot transition from its current state")
)

const (
	Queued    = "queued"
	Sending   = "sending"
	Sent      = "sent"
	Retrying  = "retrying"
	Failed    = "failed"
	Unknown   = "unknown"
	Canceled  = "canceled"
	Delivered = "delivered"
	Read      = "read"
)

type Store struct {
	pool *pgxpool.Pool
	bus  bus.EventBus
}

func NewStore(pool *pgxpool.Pool, eventBus bus.EventBus) *Store {
	if pool == nil {
		return nil
	}
	return &Store{pool: pool, bus: eventBus}
}

type Request struct {
	TenantID       string
	BotID          string
	Target         string
	Type           string // text, media, or internal serialized WA proto
	Body           string
	Payload        []byte
	Source         string
	Priority       int
	IdempotencyKey string
	WAMessageID    string
	RunAt          time.Time
	ExpiresAt      *time.Time
}

type Message struct {
	ID          string    `json:"id"`
	BotID       string    `json:"botId"`
	Target      string    `json:"target"`
	Type        string    `json:"type"`
	Body        string    `json:"text"`
	Source      string    `json:"source"`
	WAMessageID string    `json:"waMessageId,omitempty"`
	Status      string    `json:"status"`
	Revision    int64     `json:"revision"`
	Error       string    `json:"error,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type Job struct {
	ID         string     `json:"id"`
	TenantID   string     `json:"-"`
	Message    Message    `json:"message"`
	Payload    []byte     `json:"-"`
	State      string     `json:"status"`
	Attempts   int        `json:"attempts"`
	RunAt      time.Time  `json:"runAt"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty"`
	ClaimToken string     `json:"-"`
}

const messageColumns = `m.id,m.bot_id,m.target_jid,m.message_type,m.body,m.source,m.wa_message_id,m.status,m.revision,m.error,m.created_at,m.updated_at`
const jobColumns = `j.id,j.tenant_id,` + messageColumns + `,j.payload,j.state,j.attempts,j.run_at,j.expires_at,j.claim_token`

func scanMessage(row pgx.Row) (Message, error) {
	var m Message
	err := row.Scan(&m.ID, &m.BotID, &m.Target, &m.Type, &m.Body, &m.Source, &m.WAMessageID, &m.Status, &m.Revision, &m.Error, &m.CreatedAt, &m.UpdatedAt)
	return m, err
}

func scanJob(row pgx.Row) (Job, error) {
	var j Job
	m := &j.Message
	err := row.Scan(&j.ID, &j.TenantID, &m.ID, &m.BotID, &m.Target, &m.Type, &m.Body, &m.Source, &m.WAMessageID, &m.Status, &m.Revision, &m.Error, &m.CreatedAt, &m.UpdatedAt, &j.Payload, &j.State, &j.Attempts, &j.RunAt, &j.ExpiresAt, &j.ClaimToken)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tenant.ErrNotFound
	}
	return j, err
}

func randomID() string {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(bytes[:])
}

// NormalizeTarget accepts a phone number, group JID or known WhatsApp user JID.
func NormalizeTarget(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ErrInvalid
	}
	var jid string
	if strings.Contains(raw, "@") {
		jid = tenant.NormalizeWAJID(raw)
	} else {
		if strings.IndexFunc(raw, func(r rune) bool {
			return !(r >= '0' && r <= '9') && r != '+' && r != '-' && r != ' ' && r != '(' && r != ')'
		}) >= 0 {
			return "", ErrInvalid
		}
		jid = tenant.NormalizeWAJID(raw)
	}
	user, server, ok := strings.Cut(jid, "@")
	if !ok || len(user) < 3 || len(user) > 40 {
		return "", ErrInvalid
	}
	if server != "s.whatsapp.net" && server != "lid" && server != "g.us" {
		return "", ErrInvalid
	}
	if strings.IndexFunc(user, func(r rune) bool { return !(r >= '0' && r <= '9') && !(server == "g.us" && r == '-') }) >= 0 {
		return "", ErrInvalid
	}
	return jid, nil
}

func (s *Store) Enqueue(ctx context.Context, r Request) (Job, error) {
	if s == nil {
		return Job{}, ErrUnavailable
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback(ctx)
	job, err := s.enqueueTx(ctx, tx, r)
	if err != nil {
		return Job{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Job{}, err
	}
	s.publish(ctx, job.TenantID, job.Message)
	return job, nil
}

// enqueueTx lets a scheduled occurrence or broadcast recipient commit together
// with its outbound job in the same transaction.
func (s *Store) enqueueTx(ctx context.Context, tx pgx.Tx, r Request) (Job, error) {
	var err error
	r.Target, err = NormalizeTarget(r.Target)
	if err != nil {
		return Job{}, err
	}
	if r.TenantID == "" || r.BotID == "" || r.Source == "" || len(r.IdempotencyKey) > 128 {
		return Job{}, ErrInvalid
	}
	switch r.Type {
	case "text":
		if strings.TrimSpace(r.Body) == "" || len(r.Body) > 64000 {
			return Job{}, ErrInvalid
		}
	case "media", "proto":
		if len(r.Payload) == 0 {
			return Job{}, ErrInvalid
		}
	default:
		return Job{}, ErrInvalid
	}
	if r.IdempotencyKey == "" {
		r.IdempotencyKey = randomID()
	}
	if r.Payload == nil {
		r.Payload = []byte{}
	}
	if r.WAMessageID == "" {
		r.WAMessageID = "3EB0" + strings.ToUpper(randomID())
	}
	if r.RunAt.IsZero() {
		r.RunAt = time.Now().UTC()
	}
	hash := sha256.New()
	fmt.Fprintf(hash, "%s\x00%s\x00%s\x00%s\x00%d\x00", r.Target, r.Type, r.Body, r.Source, r.Priority)
	hash.Write(r.Payload)
	payloadHash := hex.EncodeToString(hash.Sum(nil))
	var id string
	if err = tx.QueryRow(ctx, `SELECT id FROM bots WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, r.TenantID, r.BotID).Scan(&id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Job{}, tenant.ErrNotFound
		}
		return Job{}, err
	}
	var jobID, existingHash string
	err = tx.QueryRow(ctx, `SELECT id,payload_hash FROM bot_jobs WHERE tenant_id=$1 AND bot_id=$2 AND idempotency_key=$3`, r.TenantID, r.BotID, r.IdempotencyKey).Scan(&jobID, &existingHash)
	if err == nil {
		if existingHash != payloadHash {
			return Job{}, ErrConflict
		}
		job, err := scanJob(tx.QueryRow(ctx, `SELECT `+jobColumns+` FROM bot_jobs j JOIN bot_messages m ON m.id=j.message_id WHERE j.id=$1`, jobID))
		return job, err
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Job{}, err
	}
	messageID := randomID()
	jobID = randomID()
	var mediaID *string
	if r.Type == "media" {
		var payload Payload
		if err = json.Unmarshal(r.Payload, &payload); err != nil || payload.AssetID == "" {
			return Job{}, ErrInvalid
		}
		var assetID string
		if err = tx.QueryRow(ctx, `UPDATE bot_media_assets a SET expires_at=GREATEST(expires_at,$4::timestamptz+INTERVAL '7 days') WHERE tenant_id=$1 AND bot_id=$2 AND id=$3 AND (expires_at>NOW() OR EXISTS(SELECT 1 FROM group_auto_replies n WHERE n.media_id=a.id AND n.bot_id=a.bot_id)) RETURNING id`, r.TenantID, r.BotID, payload.AssetID, r.RunAt).Scan(&assetID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return Job{}, tenant.ErrNotFound
			}
			return Job{}, err
		}
		mediaID = &assetID
	}
	if _, err = tx.Exec(ctx, `INSERT INTO bot_messages(id,tenant_id,bot_id,target_jid,message_type,body,source,wa_message_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, messageID, r.TenantID, r.BotID, r.Target, r.Type, r.Body, r.Source, r.WAMessageID); err != nil {
		return Job{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO bot_jobs(id,tenant_id,bot_id,message_id,idempotency_key,payload_hash,payload,priority,run_at,media_id,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, jobID, r.TenantID, r.BotID, messageID, r.IdempotencyKey, payloadHash, r.Payload, r.Priority, r.RunAt, mediaID, r.ExpiresAt); err != nil {
		return Job{}, err
	}
	job, err := scanJob(tx.QueryRow(ctx, `SELECT `+jobColumns+` FROM bot_jobs j JOIN bot_messages m ON m.id=j.message_id WHERE j.id=$1`, jobID))
	if err != nil {
		return Job{}, err
	}
	return job, nil
}

func (s *Store) GetJob(ctx context.Context, tenantID, botID, jobID string) (Job, error) {
	if s == nil {
		return Job{}, ErrUnavailable
	}
	return scanJob(s.pool.QueryRow(ctx, `SELECT `+jobColumns+` FROM bot_jobs j JOIN bot_messages m ON m.id=j.message_id WHERE j.tenant_id=$1 AND j.bot_id=$2 AND j.id=$3`, tenantID, botID, jobID))
}

// DueBots keeps fleet polling bounded: one batch query finds available bots with work.
func (s *Store) DueBots(ctx context.Context, botIDs []string) ([]string, error) {
	if s == nil || len(botIDs) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT j.bot_id FROM bot_jobs j LEFT JOIN bot_queue_settings q ON q.bot_id=j.bot_id
	WHERE j.bot_id=ANY($1::text[]) AND ((j.state IN ('queued','retrying') AND j.run_at<=NOW() AND NOT COALESCE(q.paused,false)) OR (j.state='sending' AND j.claim_until<=NOW()))
 UNION SELECT DISTINCT bot_id FROM bot_group_actions WHERE bot_id=ANY($1::text[]) AND ((status='queued' AND run_at<=NOW()) OR (status='sending' AND claim_until<=NOW()))`, botIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// Claim selects one due job, keeping order inside each conversation. Expired sends
// become unknown because WhatsApp may already have accepted them before the worker failed.
func (s *Store) Claim(ctx context.Context, tenantID, botID, token string) (Job, error) {
	if s == nil || token == "" {
		return Job{}, ErrUnavailable
	}
	if err := s.recoverExpired(ctx, tenantID, botID); err != nil {
		return Job{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback(ctx)
	var id string
	err = tx.QueryRow(ctx, `SELECT j.id FROM bot_jobs j JOIN bot_messages m ON m.id=j.message_id LEFT JOIN bot_queue_settings q ON q.bot_id=j.bot_id
	WHERE j.tenant_id=$1 AND j.bot_id=$2 AND j.state IN ('queued','retrying') AND j.run_at<=NOW() AND NOT COALESCE(q.paused,false)
	AND NOT EXISTS(SELECT 1 FROM bot_jobs previous JOIN bot_messages pm ON pm.id=previous.message_id WHERE previous.bot_id=j.bot_id AND pm.target_jid=m.target_jid AND previous.state IN ('queued','retrying','sending') AND (previous.created_at,previous.id)<(j.created_at,j.id))
	ORDER BY j.priority,j.created_at,j.id LIMIT 1 FOR UPDATE OF j SKIP LOCKED`, tenantID, botID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, tenant.ErrNotFound
	}
	if err != nil {
		return Job{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE bot_jobs SET state='sending',claim_token=$2,claim_until=NOW()+INTERVAL '2 minutes',attempts=attempts+1,updated_at=NOW() WHERE id=$1`, id, token); err != nil {
		return Job{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE bot_messages SET status=CASE WHEN status IN ('delivered','read') THEN status ELSE 'sending' END,revision=revision+1,updated_at=NOW() WHERE id=(SELECT message_id FROM bot_jobs WHERE id=$1)`, id); err != nil {
		return Job{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO bot_job_attempts(job_id,attempt) SELECT id,attempts FROM bot_jobs WHERE id=$1`, id); err != nil {
		return Job{}, err
	}
	job, err := scanJob(tx.QueryRow(ctx, `SELECT `+jobColumns+` FROM bot_jobs j JOIN bot_messages m ON m.id=j.message_id WHERE j.id=$1`, id))
	if err != nil {
		return Job{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Job{}, err
	}
	s.publish(ctx, tenantID, job.Message)
	return job, nil
}

func (s *Store) recoverExpired(ctx context.Context, tenantID, botID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `UPDATE bot_jobs SET state='unknown',claim_token='',claim_until=NULL,updated_at=NOW() WHERE tenant_id=$1 AND bot_id=$2 AND state='sending' AND claim_until<=NOW() RETURNING id,message_id,attempts`, tenantID, botID)
	if err != nil {
		return err
	}
	type expired struct {
		id, message string
		attempt     int
	}
	var items []expired
	for rows.Next() {
		var item expired
		if err = rows.Scan(&item.id, &item.message, &item.attempt); err != nil {
			rows.Close()
			return err
		}
		items = append(items, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	var messages []Message
	for _, item := range items {
		if _, err = tx.Exec(ctx, `UPDATE bot_job_attempts SET status='unknown',error='worker lease expired',finished_at=NOW() WHERE job_id=$1 AND attempt=$2`, item.id, item.attempt); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE bot_messages SET status='unknown',error='worker lease expired',revision=revision+1,updated_at=NOW() WHERE id=$1 AND status NOT IN ('delivered','read')`, item.message); err != nil {
			return err
		}
		msg, err := scanMessage(tx.QueryRow(ctx, `SELECT `+messageColumns+` FROM bot_messages m WHERE m.id=$1`, item.message))
		if err != nil {
			return err
		}
		if msg.Status == Delivered || msg.Status == Read {
			if _, err = tx.Exec(ctx, `UPDATE bot_jobs SET state='sent' WHERE id=$1`, item.id); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `UPDATE bot_job_attempts SET status='sent',error='' WHERE job_id=$1 AND attempt=$2`, item.id, item.attempt); err != nil {
				return err
			}
		}
		messages = append(messages, msg)
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	for _, msg := range messages {
		s.publish(ctx, tenantID, msg)
	}
	return nil
}

func (s *Store) Finish(ctx context.Context, job Job, state, reason string) (Job, error) {
	if s == nil {
		return Job{}, ErrUnavailable
	}
	switch state {
	case Sent, Failed, Unknown, Retrying, Canceled:
	default:
		return Job{}, ErrInvalid
	}
	if state == Retrying && job.Attempts >= 3 {
		state = Failed
	}
	if len(reason) > 500 {
		reason = reason[:500]
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback(ctx)
	when := time.Now().UTC()
	if state == Retrying {
		when = when.Add(time.Duration(job.Attempts*5) * time.Second)
	}
	tag, err := tx.Exec(ctx, `UPDATE bot_jobs SET state=$1,run_at=$2,claim_token='',claim_until=NULL,updated_at=NOW() WHERE id=$3 AND tenant_id=$4 AND bot_id=$5 AND state='sending' AND claim_token=$6 AND attempts=$7`, state, when, job.ID, job.TenantID, job.Message.BotID, job.ClaimToken, job.Attempts)
	if err != nil {
		return Job{}, err
	}
	if tag.RowsAffected() != 1 {
		return Job{}, ErrJobState
	}
	var delivery string
	if err = tx.QueryRow(ctx, `SELECT status FROM bot_messages WHERE id=$1 FOR UPDATE`, job.Message.ID).Scan(&delivery); err != nil {
		return Job{}, err
	}
	if delivery == Delivered || delivery == Read {
		state, reason = Sent, ""
		if _, err = tx.Exec(ctx, `UPDATE bot_jobs SET state='sent' WHERE id=$1`, job.ID); err != nil {
			return Job{}, err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE bot_job_attempts SET status=$1,error=$2,finished_at=NOW() WHERE job_id=$3 AND attempt=$4`, state, reason, job.ID, job.Attempts); err != nil {
		return Job{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE bot_messages SET status=CASE WHEN status IN ('delivered','read') THEN status ELSE $1 END,error=$2,revision=revision+1,updated_at=NOW() WHERE id=$3`, state, reason, job.Message.ID); err != nil {
		return Job{}, err
	}
	result, err := scanJob(tx.QueryRow(ctx, `SELECT `+jobColumns+` FROM bot_jobs j JOIN bot_messages m ON m.id=j.message_id WHERE j.id=$1`, job.ID))
	if err != nil {
		return Job{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Job{}, err
	}
	s.publish(ctx, job.TenantID, result.Message)
	return result, nil
}

func (s *Store) ListMessages(ctx context.Context, tenantID, botID string, limit int) ([]Message, error) {
	if s == nil {
		return nil, ErrUnavailable
	}
	limit = max(1, min(200, limit))
	rows, err := s.pool.Query(ctx, `SELECT `+messageColumns+` FROM bot_messages m WHERE m.tenant_id=$1 AND m.bot_id=$2 ORDER BY m.created_at DESC,m.id LIMIT $3`, tenantID, botID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Message{}
	for rows.Next() {
		msg, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, msg)
	}
	return result, rows.Err()
}

func (s *Store) GetMessage(ctx context.Context, tenantID, botID, id string) (Message, error) {
	if s == nil {
		return Message{}, ErrUnavailable
	}
	msg, err := scanMessage(s.pool.QueryRow(ctx, `SELECT `+messageColumns+` FROM bot_messages m WHERE m.tenant_id=$1 AND m.bot_id=$2 AND m.id=$3`, tenantID, botID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		err = tenant.ErrNotFound
	}
	return msg, err
}

// Receipt records each recipient's actual WA delivery/read event. Duplicate receipts
// don't advance revision, and a late delivery cannot downgrade a previously read message.
func (s *Store) Receipt(ctx context.Context, tenantID, botID, chat, waID, recipient, status string) error {
	if s == nil {
		return ErrUnavailable
	}
	if status != Delivered && status != Read {
		return ErrInvalid
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var id string
	err = tx.QueryRow(ctx, `SELECT id FROM bot_messages WHERE tenant_id=$1 AND bot_id=$2 AND wa_message_id=$4 AND direction='outbound'
	AND (target_jid=$3 OR (SELECT count(*) FROM bot_messages WHERE tenant_id=$1 AND bot_id=$2 AND wa_message_id=$4 AND direction='outbound')=1) FOR UPDATE`, tenantID, botID, chat, waID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO bot_message_receipts(message_id,recipient_jid,receipt_type) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, id, recipient, status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 0 {
		if _, err = tx.Exec(ctx, `UPDATE bot_messages SET status=CASE WHEN status='read' THEN status ELSE $2 END,error='',revision=revision+1,updated_at=NOW() WHERE id=$1`, id, status); err != nil {
			return err
		}
	}
	msg, err := scanMessage(tx.QueryRow(ctx, `SELECT `+messageColumns+` FROM bot_messages m WHERE id=$1`, id))
	if err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	// A late receipt is proof of delivery even if the transport result was ambiguous.
	// Do this after releasing the message row lock because claim/finish lock jobs first.
	if _, err = s.pool.Exec(ctx, `UPDATE bot_jobs SET state='sent',updated_at=NOW() WHERE message_id=$1 AND state IN ('unknown','retrying','failed','queued')`, id); err != nil {
		return err
	}
	if tag.RowsAffected() != 0 {
		s.publish(ctx, tenantID, msg)
	}
	return nil
}

func (s *Store) publish(ctx context.Context, tenantID string, msg Message) {
	if s.bus == nil {
		return
	}
	_ = s.bus.PublishEvent(ctx, bot.Event{Version: 1, Type: bot.EventMessageUpdated, TenantID: tenantID, BotID: msg.BotID, ResourceID: msg.ID, ResourceStatus: msg.Status, Revision: msg.Revision, EventID: fmt.Sprintf("%s-%d", msg.ID, msg.Revision), Timestamp: time.Now().UTC()})
}
