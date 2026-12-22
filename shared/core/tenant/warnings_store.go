package tenant

import (
	"context"
	"strings"
	"time"
)

// GroupWarning represents a persistent moderation warning recorded for a group member.
type GroupWarning struct {
	ID        int64      `json:"id"`
	BotID     string     `json:"bot_id"`
	GroupJID  string     `json:"group_jid"`
	UserJID   string     `json:"user_jid"`
	Reason    string     `json:"reason,omitempty"`
	IssuedBy  string     `json:"issued_by,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// GroupModerationStore is an optional Repository extension backed by PostgreSQL
// for persistent group warnings and customizable group rules.
type GroupModerationStore interface {
	AddGroupWarning(ctx context.Context, botID, groupJID, userJID, reason, issuedBy string) (int, error)
	RemoveLatestGroupWarning(ctx context.Context, botID, groupJID, userJID string) (int, bool, error)
	ClearGroupWarnings(ctx context.Context, botID, groupJID, userJID string) error
	ListGroupWarnings(ctx context.Context, botID, groupJID, userJID string) ([]GroupWarning, error)
	GetGroupRules(ctx context.Context, botID, groupJID string) (string, int, error)
	SetGroupRules(ctx context.Context, botID, groupJID, rules string) error
	SetGroupMaxWarnings(ctx context.Context, botID, groupJID string, maxWarn int) error
}

func (s *PostgresRepository) AddGroupWarning(ctx context.Context, botID, groupJID, userJID, reason, issuedBy string) (int, error) {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO group_warnings (bot_id, group_jid, user_jid, reason, issued_by,expires_at)
		SELECT $1,$2,$3,$4,$5,CASE WHEN COALESCE((mod_config->>'warningExpiryDays')::int,0)>0 THEN NOW()+make_interval(days=LEAST(365,(mod_config->>'warningExpiryDays')::int)) END
		FROM bot_groups WHERE bot_id=$1 AND group_jid=$2`,
		strings.TrimSpace(botID),
		strings.TrimSpace(groupJID),
		strings.TrimSpace(userJID),
		strings.TrimSpace(reason),
		strings.TrimSpace(issuedBy),
	)
	if err != nil {
		return 0, err
	}
	var count int
	err = s.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM group_warnings
		WHERE bot_id = $1 AND group_jid = $2 AND user_jid = $3 AND (expires_at IS NULL OR expires_at>NOW())`,
		strings.TrimSpace(botID), strings.TrimSpace(groupJID), strings.TrimSpace(userJID),
	).Scan(&count)
	return count, err
}

func (s *PostgresRepository) RemoveLatestGroupWarning(ctx context.Context, botID, groupJID, userJID string) (int, bool, error) {
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM group_warnings
		WHERE id = (
			SELECT id FROM group_warnings
			WHERE bot_id = $1 AND group_jid = $2 AND user_jid = $3 AND (expires_at IS NULL OR expires_at>NOW())
			ORDER BY created_at DESC, id DESC
			LIMIT 1
		)`,
		strings.TrimSpace(botID), strings.TrimSpace(groupJID), strings.TrimSpace(userJID),
	)
	if err != nil {
		return 0, false, err
	}
	removed := tag.RowsAffected() > 0
	var count int
	err = s.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM group_warnings
		WHERE bot_id = $1 AND group_jid = $2 AND user_jid = $3 AND (expires_at IS NULL OR expires_at>NOW())`,
		strings.TrimSpace(botID), strings.TrimSpace(groupJID), strings.TrimSpace(userJID),
	).Scan(&count)
	return count, removed, err
}

func (s *PostgresRepository) ClearGroupWarnings(ctx context.Context, botID, groupJID, userJID string) error {
	_, err := s.pool.Exec(ctx, `
		DELETE FROM group_warnings
		WHERE bot_id = $1 AND group_jid = $2 AND user_jid = $3`,
		strings.TrimSpace(botID), strings.TrimSpace(groupJID), strings.TrimSpace(userJID),
	)
	return err
}

func (s *PostgresRepository) ListGroupWarnings(ctx context.Context, botID, groupJID, userJID string) ([]GroupWarning, error) {
	u := strings.TrimSpace(userJID)
	var (
		rows interface {
			Next() bool
			Scan(dest ...any) error
			Err() error
			Close()
		}
		err error
	)
	if u == "" {
		rows, err = s.pool.Query(ctx, `
			SELECT id, bot_id, group_jid, user_jid, reason, issued_by, created_at,expires_at
			FROM group_warnings
			WHERE bot_id = $1 AND group_jid = $2
			ORDER BY created_at DESC, id DESC
			LIMIT 50`,
			strings.TrimSpace(botID), strings.TrimSpace(groupJID),
		)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT id, bot_id, group_jid, user_jid, reason, issued_by, created_at,expires_at
			FROM group_warnings
			WHERE bot_id = $1 AND group_jid = $2 AND user_jid = $3
			ORDER BY created_at DESC, id DESC
			LIMIT 20`,
			strings.TrimSpace(botID), strings.TrimSpace(groupJID), u,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []GroupWarning
	for rows.Next() {
		var w GroupWarning
		if err := rows.Scan(&w.ID, &w.BotID, &w.GroupJID, &w.UserJID, &w.Reason, &w.IssuedBy, &w.CreatedAt, &w.ExpiresAt); err != nil {
			continue
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *PostgresRepository) GetGroupRules(ctx context.Context, botID, groupJID string) (string, int, error) {
	var rules string
	var maxWarn int
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(rules_text, ''), COALESCE(NULLIF(max_warnings, 0), 3)
		FROM bot_groups
		WHERE bot_id = $1 AND group_jid = $2
		LIMIT 1`,
		strings.TrimSpace(botID), strings.TrimSpace(groupJID),
	).Scan(&rules, &maxWarn)
	if err != nil {
		return "", 3, err
	}
	return rules, maxWarn, nil
}

func (s *PostgresRepository) SetGroupRules(ctx context.Context, botID, groupJID, rules string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE bot_groups
		SET rules_text = $3, updated_at = NOW()
		WHERE bot_id = $1 AND group_jid = $2`,
		strings.TrimSpace(botID), strings.TrimSpace(groupJID), strings.TrimSpace(rules),
	)
	return err
}

func (s *PostgresRepository) SetGroupMaxWarnings(ctx context.Context, botID, groupJID string, maxWarn int) error {
	if maxWarn < 1 {
		maxWarn = 3
	}
	if maxWarn > 20 {
		maxWarn = 20
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE bot_groups
		SET max_warnings = $3, updated_at = NOW()
		WHERE bot_id = $1 AND group_jid = $2`,
		strings.TrimSpace(botID), strings.TrimSpace(groupJID), maxWarn,
	)
	return err
}
