package tenant

import (
	"context"
	"time"
)

type BotContact struct {
	JID       string     `json:"jid"`
	Display   string     `json:"display"`
	Tier      string     `json:"tier"`
	Note      string     `json:"note"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	Messages  int64      `json:"messagesCount"`
	Commands  int64      `json:"commandsCount"`
	LastSeen  *time.Time `json:"lastSeen,omitempty"`
}
type ContactStore interface {
	ListContacts(context.Context, string, string, string, int, int) ([]BotContact, int, error)
	SaveContact(context.Context, string, string, BotContact, bool) error
	HideContact(context.Context, string, string, string) error
}

const contactsQuery = `WITH contacts AS (
 SELECT COALESCE(c.jid,u.user_jid) jid,COALESCE(NULLIF(c.label,''),NULLIF(u.display_name,''),c.jid,u.user_jid) display,
 COALESCE(c.tier,'free') tier,COALESCE(c.note,'') note,c.expires_at,COALESCE(u.message_count,0) messages,COALESCE(u.command_count,0) commands,u.last_seen
 FROM (SELECT * FROM bot_contacts WHERE tenant_id=$1 AND bot_id=$2) c
 FULL JOIN (SELECT * FROM bot_user_stats WHERE tenant_id=$1 AND bot_id=$2) u ON c.jid=u.user_jid
 WHERE NOT COALESCE(c.hidden,FALSE)
 AND NOT EXISTS (SELECT 1 FROM bots b WHERE b.id=$2 AND b.tenant_id=$1 AND b.wa_jid <> '' AND COALESCE(c.jid,u.user_jid)=b.wa_jid)
 )`

func (r *PostgresRepository) ListContacts(ctx context.Context, tenantID, botID, query string, limit, offset int) ([]BotContact, int, error) {
	limit = min(100, max(1, limit))
	offset = max(0, offset)
	var total int
	if err := r.pool.QueryRow(ctx, contactsQuery+` SELECT count(*) FROM contacts WHERE $3='' OR jid ILIKE '%'||$3||'%' OR display ILIKE '%'||$3||'%'`, tenantID, botID, query).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx, contactsQuery+` SELECT jid,display,tier,note,expires_at,messages,commands,last_seen FROM contacts WHERE $3='' OR jid ILIKE '%'||$3||'%' OR display ILIKE '%'||$3||'%' ORDER BY last_seen DESC NULLS LAST,jid LIMIT $4 OFFSET $5`, tenantID, botID, query, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []BotContact{}
	for rows.Next() {
		var c BotContact
		if err = rows.Scan(&c.JID, &c.Display, &c.Tier, &c.Note, &c.ExpiresAt, &c.Messages, &c.Commands, &c.LastSeen); err != nil {
			return nil, 0, err
		}
		items = append(items, c)
	}
	return items, total, rows.Err()
}
func (r *PostgresRepository) SaveContact(ctx context.Context, tenantID, botID string, c BotContact, tierOnly bool) error {
	c.JID = NormalizeWAJID(c.JID)
	if c.JID == "" {
		return ErrNotFound
	}
	tag, err := r.pool.Exec(ctx, `INSERT INTO bot_contacts(tenant_id,bot_id,jid,label,tier,note,expires_at)
 SELECT tenant_id,id,$3,$4,$5,$6,$7 FROM bots WHERE tenant_id=$1 AND id=$2
 ON CONFLICT(bot_id,jid) DO UPDATE SET tier=EXCLUDED.tier,label=CASE WHEN $8 THEN bot_contacts.label ELSE EXCLUDED.label END,
 note=CASE WHEN $8 THEN bot_contacts.note ELSE EXCLUDED.note END,expires_at=CASE WHEN $8 THEN bot_contacts.expires_at ELSE EXCLUDED.expires_at END,hidden=FALSE,updated_at=NOW()`, tenantID, botID, c.JID, c.Display, c.Tier, c.Note, c.ExpiresAt, tierOnly)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
func (r *PostgresRepository) HideContact(ctx context.Context, tenantID, botID, jid string) error {
	tag, err := r.pool.Exec(ctx, `INSERT INTO bot_contacts(tenant_id,bot_id,jid,hidden) SELECT tenant_id,id,$3,TRUE FROM bots WHERE tenant_id=$1 AND id=$2
 ON CONFLICT(bot_id,jid) DO UPDATE SET hidden=TRUE,updated_at=NOW()`, tenantID, botID, NormalizeWAJID(jid))
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
