package tenant

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"strings"
	"time"
)

type GroupMember struct {
	JID       string     `json:"jid"`
	NativeJID string     `json:"nativeJid"`
	Name      string     `json:"name"`
	Role      string     `json:"role"`
	Active    bool       `json:"active"`
	Messages  int64      `json:"messages"`
	Commands  int64      `json:"commands"`
	LastSeen  *time.Time `json:"lastSeen,omitempty"`
	SyncedAt  time.Time  `json:"syncedAt"`
}
type GroupMemberStore interface {
	SyncGroupMembers(context.Context, string, string, string, []GroupMember) error
	ListGroupMembers(context.Context, string, string, string, string, int, int, int) ([]GroupMember, error)
}

func (r *PostgresRepository) SyncGroupMembers(ctx context.Context, tenantID, botID, groupID string, members []GroupMember) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var found string
	if err = tx.QueryRow(ctx, `SELECT group_jid FROM bot_groups WHERE tenant_id=$1 AND bot_id=$2 AND group_jid=$3 FOR UPDATE`, tenantID, botID, groupID).Scan(&found); err != nil {
		return err
	}
	// Resolve duplicate identities from a native snapshot before the upsert.
	seen := map[string]bool{}
	unique := make([]GroupMember, 0, len(members))
	for _, m := range members {
		if m.JID != "" && !seen[m.JID] {
			unique = append(unique, m)
			seen[m.JID] = true
		}
	}
	data, err := json.Marshal(unique)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE bot_group_members SET active=FALSE,synced_at=NOW() WHERE tenant_id=$1 AND bot_id=$2 AND group_jid=$3`, tenantID, botID, groupID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO bot_group_members(tenant_id,bot_id,group_jid,member_jid,native_jid,role,display_name,active,synced_at)
 SELECT $1,$2,$3,m.jid,m."nativeJid",m.role,m.name,TRUE,NOW()
 FROM jsonb_to_recordset($4::jsonb) AS m(jid text,"nativeJid" text,role text,name text)
 ON CONFLICT(bot_id,group_jid,member_jid) DO UPDATE SET native_jid=EXCLUDED.native_jid,role=EXCLUDED.role,display_name=EXCLUDED.display_name,active=TRUE,synced_at=NOW()`, tenantID, botID, groupID, string(data))
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (r *PostgresRepository) ListGroupMembers(ctx context.Context, tenantID, botID, groupID, query string, days, limit, offset int) ([]GroupMember, error) {
	days = min(365, max(1, days))
	limit = min(500, max(1, limit))
	offset = max(0, offset)
	rows, err := r.pool.Query(ctx, `WITH daily AS (
		SELECT member_jid,
			SUM(messages) FILTER (WHERE day >= ((NOW() AT TIME ZONE 'UTC')::date - ($5::int)))::bigint AS messages,
			SUM(commands) FILTER (WHERE day >= ((NOW() AT TIME ZONE 'UTC')::date - ($5::int)))::bigint AS commands,
			MAX(last_seen) AS last_seen
		FROM bot_group_member_daily
		WHERE tenant_id=$1 AND bot_id=$2 AND group_jid=$3
		GROUP BY member_jid
	)
	SELECT m.member_jid,m.native_jid,m.display_name,m.role,m.active,
		COALESCE(s1.messages,0) + CASE WHEN m.native_jid <> m.member_jid THEN COALESCE(s2.messages,0) ELSE 0 END,
		COALESCE(s1.commands,0) + CASE WHEN m.native_jid <> m.member_jid THEN COALESCE(s2.commands,0) ELSE 0 END,
		CASE WHEN s1.last_seen IS NULL THEN s2.last_seen WHEN s2.last_seen IS NULL THEN s1.last_seen ELSE GREATEST(s1.last_seen, s2.last_seen) END,
		m.synced_at
	FROM bot_group_members m
	JOIN bots b ON b.id = m.bot_id AND b.tenant_id = m.tenant_id
	LEFT JOIN daily s1 ON s1.member_jid = m.member_jid
	LEFT JOIN daily s2 ON m.native_jid <> m.member_jid AND s2.member_jid = m.native_jid
	WHERE m.tenant_id=$1 AND m.bot_id=$2 AND m.group_jid=$3
		AND (b.wa_jid = '' OR (m.member_jid <> b.wa_jid AND m.native_jid <> b.wa_jid))
		AND ($4='' OR m.member_jid ILIKE '%'||$4||'%' OR m.display_name ILIKE '%'||$4||'%' OR m.role=$4)
	ORDER BY m.active DESC,(COALESCE(s1.messages,0) + CASE WHEN m.native_jid <> m.member_jid THEN COALESCE(s2.messages,0) ELSE 0 END) DESC,m.member_jid
	LIMIT $6 OFFSET $7`, tenantID, botID, groupID, strings.TrimSpace(query), days-1, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []GroupMember{}
	for rows.Next() {
		var m GroupMember
		if err = rows.Scan(&m.JID, &m.NativeJID, &m.Name, &m.Role, &m.Active, &m.Messages, &m.Commands, &m.LastSeen, &m.SyncedAt); err != nil {
			return nil, err
		}
		items = append(items, m)
	}
	return items, rows.Err()
}

func (r *PostgresRepository) SetGroupMute(ctx context.Context, tenantID, botID, groupID, member, reason string, until *time.Time) error {
	member = NormalizeWAJID(member)
	if member == "" {
		return ErrNotFound
	}
	return r.updateRuntimeRule(ctx, tenantID, botID, func(tx pgx.Tx) error {
		if until == nil {
			_, err := tx.Exec(ctx, `DELETE FROM bot_group_member_mutes WHERE tenant_id=$1 AND bot_id=$2 AND group_jid=$3 AND member_jid=$4`, tenantID, botID, groupID, member)
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO bot_group_member_mutes(tenant_id,bot_id,group_jid,member_jid,expires_at,reason)
 SELECT tenant_id,bot_id,group_jid,$4,$5,$6 FROM bot_groups WHERE tenant_id=$1 AND bot_id=$2 AND group_jid=$3
 ON CONFLICT(bot_id,group_jid,member_jid) DO UPDATE SET expires_at=EXCLUDED.expires_at,reason=EXCLUDED.reason`, tenantID, botID, groupID, member, until, reason)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return err
	})
}
func (r *PostgresRepository) GroupMute(ctx context.Context, tenantID, botID, groupID, member string) (*time.Time, error) {
	var until time.Time
	err := r.pool.QueryRow(ctx, `SELECT expires_at FROM bot_group_member_mutes WHERE tenant_id=$1 AND bot_id=$2 AND group_jid=$3 AND member_jid=$4 AND expires_at>NOW()`, tenantID, botID, groupID, NormalizeWAJID(member)).Scan(&until)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &until, nil
}
