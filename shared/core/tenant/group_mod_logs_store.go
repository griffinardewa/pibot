package tenant

import (
	"context"
	"strings"
	"time"
)

// GroupModLog represents a single automated or admin moderation event in a group.
type GroupModLog struct {
	ID        int64     `json:"id"`
	BotID     string    `json:"bot_id"`
	GroupJID  string    `json:"group_jid"`
	UserJID   string    `json:"user_jid"`
	Action    string    `json:"action"`
	Reason    string    `json:"reason,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// GroupModLogStore is an optional Repository extension backed by PostgreSQL
// for per-group moderation history.
type GroupModLogStore interface {
	AddGroupModLog(ctx context.Context, botID, groupJID, userJID, action, reason string) error
	ListGroupModLogs(ctx context.Context, botID, groupJID string, limit int) ([]GroupModLog, error)
}

func (s *PostgresRepository) AddGroupModLog(ctx context.Context, botID, groupJID, userJID, action, reason string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO group_mod_logs (bot_id, group_jid, user_jid, action, reason)
		VALUES ($1, $2, $3, $4, $5)`,
		strings.TrimSpace(botID),
		strings.TrimSpace(groupJID),
		strings.TrimSpace(userJID),
		strings.TrimSpace(action),
		strings.TrimSpace(reason),
	)
	return err
}

func (s *PostgresRepository) ListGroupModLogs(ctx context.Context, botID, groupJID string, limit int) ([]GroupModLog, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, bot_id, group_jid, user_jid, action, reason, created_at
		FROM group_mod_logs
		WHERE bot_id = $1 AND group_jid = $2
		ORDER BY created_at DESC, id DESC
		LIMIT $3`,
		strings.TrimSpace(botID), strings.TrimSpace(groupJID), limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GroupModLog
	for rows.Next() {
		var l GroupModLog
		if err := rows.Scan(&l.ID, &l.BotID, &l.GroupJID, &l.UserJID, &l.Action, &l.Reason, &l.CreatedAt); err != nil {
			continue
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *PostgresRepository) SearchGroupModLogs(ctx context.Context, tenantID, botID, groupID, action, query string, since time.Time, limit, offset int) ([]GroupModLog, error) {
	limit = min(500, max(1, limit))
	offset = max(0, offset)
	rows, err := s.pool.Query(ctx, `SELECT l.id,l.bot_id,l.group_jid,l.user_jid,l.action,l.reason,l.created_at FROM group_mod_logs l JOIN bots b ON b.id=l.bot_id
 WHERE b.tenant_id=$1 AND b.id=$2 AND ($3='' OR l.group_jid=$3) AND ($4='' OR l.action=$4)
 AND ($5='' OR l.reason ILIKE '%'||$5||'%' OR l.user_jid ILIKE '%'||$5||'%') AND l.created_at>=$6
 ORDER BY l.created_at DESC,l.id DESC LIMIT $7 OFFSET $8`, tenantID, botID, groupID, action, query, since, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []GroupModLog{}
	for rows.Next() {
		var l GroupModLog
		if err = rows.Scan(&l.ID, &l.BotID, &l.GroupJID, &l.UserJID, &l.Action, &l.Reason, &l.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, l)
	}
	return items, rows.Err()
}
