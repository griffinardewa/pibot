package tenant

import (
	"context"
	"strings"
	"time"
)

// GroupAutoReply represents a per-group keyword trigger / note.
type GroupAutoReply struct {
	ID          int64     `json:"id"`
	BotID       string    `json:"bot_id"`
	GroupJID    string    `json:"group_jid"`
	Keyword     string    `json:"keyword"`
	ReplyText   string    `json:"replyText"`
	MatchType   string    `json:"matchType"`
	UpdatedAt   time.Time `json:"updatedAt"`
	MediaID     string    `json:"mediaId,omitempty"`
	MediaType   string    `json:"mediaType,omitempty"`
	MinRole     string    `json:"minRole"`
	CooldownSec int       `json:"cooldownSec"`
}
type GroupNoteInput struct {
	Keyword     string `json:"keyword"`
	ReplyText   string `json:"replyText"`
	MatchType   string `json:"matchType"`
	MediaID     string `json:"mediaId"`
	MediaType   string `json:"mediaType"`
	MinRole     string `json:"minRole"`
	CooldownSec int    `json:"cooldownSec"`
}
type GroupMediaAutomationStore interface {
	UpsertGroupNote(context.Context, string, string, string, GroupNoteInput) (GroupAutoReply, error)
}

// GroupAutomationStore is an optional Repository extension backed by PostgreSQL
// for per-group keyword auto-replies / notes.
type GroupAutomationStore interface {
	ListGroupAutoReplies(ctx context.Context, botID, groupJID string) ([]GroupAutoReply, error)
	UpsertGroupAutoReply(ctx context.Context, botID, groupJID, keyword, replyText, matchType string) (GroupAutoReply, error)
	DeleteGroupAutoReply(ctx context.Context, botID, groupJID, keyword string) error
}

func (s *PostgresRepository) ListGroupAutoReplies(ctx context.Context, botID, groupJID string) ([]GroupAutoReply, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, bot_id, group_jid, keyword, reply_text, match_type, updated_at,COALESCE(media_id,''),media_type,min_role,cooldown_sec
		FROM group_auto_replies
		WHERE bot_id = $1 AND group_jid = $2
		ORDER BY keyword ASC
		LIMIT 100`,
		strings.TrimSpace(botID), strings.TrimSpace(groupJID),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GroupAutoReply
	for rows.Next() {
		var r GroupAutoReply
		if err := rows.Scan(&r.ID, &r.BotID, &r.GroupJID, &r.Keyword, &r.ReplyText, &r.MatchType, &r.UpdatedAt, &r.MediaID, &r.MediaType, &r.MinRole, &r.CooldownSec); err != nil {
			continue
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresRepository) UpsertGroupNote(ctx context.Context, tenantID, botID, groupID string, input GroupNoteInput) (GroupAutoReply, error) {
	input.Keyword = strings.ToLower(strings.TrimSpace(input.Keyword))
	input.ReplyText = strings.TrimSpace(input.ReplyText)
	if input.Keyword == "" || len(input.Keyword) > 64 || len(input.ReplyText) > 64000 || (input.ReplyText == "" && input.MediaID == "") {
		return GroupAutoReply{}, ErrReportInvalid
	}
	if input.MatchType != "contains" && input.MatchType != "trigger" {
		input.MatchType = "exact"
	}
	switch input.MinRole {
	case "admin", "owner":
	default:
		input.MinRole = "all"
	}
	input.CooldownSec = min(3600, max(0, input.CooldownSec))
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return GroupAutoReply{}, err
	}
	defer tx.Rollback(ctx)
	var found string
	if err = tx.QueryRow(ctx, `SELECT group_jid FROM bot_groups WHERE tenant_id=$1 AND bot_id=$2 AND group_jid=$3`, tenantID, botID, groupID).Scan(&found); err != nil {
		return GroupAutoReply{}, err
	}
	if input.MediaID != "" {
		var mime string
		if err = tx.QueryRow(ctx, `SELECT mime_type FROM bot_media_assets WHERE id=$1 AND tenant_id=$2 AND bot_id=$3 FOR UPDATE`, input.MediaID, tenantID, botID).Scan(&mime); err != nil {
			return GroupAutoReply{}, err
		}
		switch input.MediaType {
		case "image", "video", "audio":
			if !strings.HasPrefix(mime, input.MediaType+"/") {
				return GroupAutoReply{}, ErrReportInvalid
			}
		case "document":
		default:
			return GroupAutoReply{}, ErrReportInvalid
		}
		if len(input.ReplyText) > 2048 {
			return GroupAutoReply{}, ErrReportInvalid
		}
	} else {
		input.MediaType = ""
	}
	var out GroupAutoReply
	err = tx.QueryRow(ctx, `INSERT INTO group_auto_replies(bot_id,group_jid,keyword,reply_text,match_type,media_id,media_type,min_role,cooldown_sec)
 VALUES($1,$2,$3,$4,$5,NULLIF($6,''),$7,$8,$9) ON CONFLICT(bot_id,group_jid,keyword) DO UPDATE SET
 reply_text=EXCLUDED.reply_text,match_type=EXCLUDED.match_type,media_id=EXCLUDED.media_id,media_type=EXCLUDED.media_type,min_role=EXCLUDED.min_role,cooldown_sec=EXCLUDED.cooldown_sec,updated_at=NOW()
 RETURNING id,bot_id,group_jid,keyword,reply_text,match_type,updated_at,COALESCE(media_id,''),media_type,min_role,cooldown_sec`, botID, groupID, input.Keyword, input.ReplyText, input.MatchType, input.MediaID, input.MediaType, input.MinRole, input.CooldownSec).Scan(&out.ID, &out.BotID, &out.GroupJID, &out.Keyword, &out.ReplyText, &out.MatchType, &out.UpdatedAt, &out.MediaID, &out.MediaType, &out.MinRole, &out.CooldownSec)
	if err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

func (s *PostgresRepository) UpsertGroupAutoReply(ctx context.Context, botID, groupJID, keyword, replyText, matchType string) (GroupAutoReply, error) {
	kw := strings.ToLower(strings.TrimSpace(keyword))
	mt := strings.ToLower(strings.TrimSpace(matchType))
	if mt != "contains" {
		mt = "exact"
	}
	var out GroupAutoReply
	err := s.pool.QueryRow(ctx, `
		INSERT INTO group_auto_replies (bot_id, group_jid, keyword, reply_text, match_type, updated_at)
		VALUES ($1, $2, $3, $4, $5, NOW())
		ON CONFLICT (bot_id, group_jid, keyword) DO UPDATE SET
			reply_text = EXCLUDED.reply_text,
			match_type = EXCLUDED.match_type,
			updated_at = NOW()
		RETURNING id, bot_id, group_jid, keyword, reply_text, match_type, updated_at`,
		strings.TrimSpace(botID), strings.TrimSpace(groupJID), kw, strings.TrimSpace(replyText), mt,
	).Scan(&out.ID, &out.BotID, &out.GroupJID, &out.Keyword, &out.ReplyText, &out.MatchType, &out.UpdatedAt)
	return out, err
}

func (s *PostgresRepository) DeleteGroupAutoReply(ctx context.Context, botID, groupJID, keyword string) error {
	_, err := s.pool.Exec(ctx, `
		DELETE FROM group_auto_replies
		WHERE bot_id = $1 AND group_jid = $2 AND keyword = $3`,
		strings.TrimSpace(botID), strings.TrimSpace(groupJID), strings.ToLower(strings.TrimSpace(keyword)),
	)
	return err
}
