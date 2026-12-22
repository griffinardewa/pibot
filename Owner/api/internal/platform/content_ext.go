package platform

import (
	"context"
	"strings"
	"time"

	"pibot/owner/api/internal/auth"
)

// TenantNote records an internal CRM note & tags attached to a tenant.
type TenantNote struct {
	ID        int64     `json:"id"`
	TenantID  string    `json:"tenant_id"`
	Tags      string    `json:"tags"`
	Note      string    `json:"note"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

// CMSArticle represents a published FAQ or Changelog entry.
type CMSArticle struct {
	ID        int64     `json:"id"`
	Type      string    `json:"type"` // 'faq' | 'changelog'
	Title     string    `json:"title"`
	BodyMD    string    `json:"body_md"`
	Published bool      `json:"published"`
	UpdatedAt time.Time `json:"updated_at"`
}

// GlobalAutoReply represents a system-wide keyword reply rule.
type GlobalAutoReply struct {
	ID        int64     `json:"id"`
	Keyword   string    `json:"keyword"`
	ReplyText string    `json:"reply_text"`
	MatchType string    `json:"match_type"` // 'exact' | 'contains'
	IsActive  bool      `json:"is_active"`
	UpdatedAt time.Time `json:"updated_at"`
}

// EnsureContentExtSchema idempotently creates Fase 6 CRM & Content tables.
func (s *PostgresStore) EnsureContentExtSchema(ctx context.Context) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS tenant_notes (
    id         BIGSERIAL PRIMARY KEY,
    tenant_id  TEXT NOT NULL,
    tags       TEXT NOT NULL DEFAULT '',
    note       TEXT NOT NULL,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE TABLE IF NOT EXISTS cms_articles (
    id         BIGSERIAL PRIMARY KEY,
    type       TEXT NOT NULL DEFAULT 'changelog',
    title      TEXT NOT NULL,
    body_md    TEXT NOT NULL,
    published  BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE TABLE IF NOT EXISTS global_auto_replies (
    id         BIGSERIAL PRIMARY KEY,
    keyword    TEXT NOT NULL UNIQUE,
    reply_text TEXT NOT NULL,
    match_type TEXT NOT NULL DEFAULT 'exact',
    is_active  BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);`
	_, err := s.pool.Exec(ctx, ddl)
	return err
}

func (s *PostgresStore) ListTenantNotes(ctx context.Context, tenantID string) ([]TenantNote, error) {
	var err error
	tenantID = strings.TrimSpace(tenantID)
	items := make([]TenantNote, 0)
	if tenantID != "" {
		rows, qErr := s.pool.Query(ctx, `SELECT id, tenant_id, tags, note, created_by, created_at FROM tenant_notes WHERE tenant_id = $1 ORDER BY created_at DESC LIMIT 100`, tenantID)
		err = qErr
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var n TenantNote
				if rows.Scan(&n.ID, &n.TenantID, &n.Tags, &n.Note, &n.CreatedBy, &n.CreatedAt) == nil {
					items = append(items, n)
				}
			}
		}
		return items, err
	}
	rows, qErr := s.pool.Query(ctx, `SELECT id, tenant_id, tags, note, created_by, created_at FROM tenant_notes ORDER BY created_at DESC LIMIT 100`)
	err = qErr
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var n TenantNote
			if rows.Scan(&n.ID, &n.TenantID, &n.Tags, &n.Note, &n.CreatedBy, &n.CreatedAt) == nil {
				items = append(items, n)
			}
		}
	}
	return items, err
}

func (s *PostgresStore) AddTenantNote(ctx context.Context, actor auth.Identity, tenantID, tags, note string) error {
	tenantID = strings.TrimSpace(tenantID)
	note = strings.TrimSpace(note)
	if tenantID == "" || note == "" {
		return ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `INSERT INTO tenant_notes (tenant_id, tags, note, created_by, created_at) VALUES ($1, $2, $3, $4, NOW())`, tenantID, strings.TrimSpace(tags), note, actorID(actor)); err != nil {
		return err
	}
	if err := audit(ctx, tx, actor, "owner.crm.note_add", map[string]any{"tenant_id": tenantID}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) ListCMSArticles(ctx context.Context) ([]CMSArticle, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, type, title, body_md, published, updated_at FROM cms_articles ORDER BY updated_at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]CMSArticle, 0)
	for rows.Next() {
		var a CMSArticle
		if rows.Scan(&a.ID, &a.Type, &a.Title, &a.BodyMD, &a.Published, &a.UpdatedAt) == nil {
			items = append(items, a)
		}
	}
	return items, rows.Err()
}

func (s *PostgresStore) CreateCMSArticle(ctx context.Context, actor auth.Identity, a CMSArticle) error {
	a.Type = strings.ToLower(strings.TrimSpace(a.Type))
	a.Title = strings.TrimSpace(a.Title)
	a.BodyMD = strings.TrimSpace(a.BodyMD)
	if a.Title == "" || a.BodyMD == "" || (a.Type != "faq" && a.Type != "changelog") {
		return ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `INSERT INTO cms_articles (type, title, body_md, published, updated_at) VALUES ($1, $2, $3, $4, NOW())`, a.Type, a.Title, a.BodyMD, a.Published); err != nil {
		return err
	}
	if err := audit(ctx, tx, actor, "owner.cms.create", map[string]any{"type": a.Type, "title": a.Title}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) DeleteCMSArticle(ctx context.Context, actor auth.Identity, id int64) error {
	if id <= 0 {
		return ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `DELETE FROM cms_articles WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := audit(ctx, tx, actor, "owner.cms.delete", map[string]any{"id": id}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) ListGlobalAutoReplies(ctx context.Context) ([]GlobalAutoReply, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, keyword, reply_text, match_type, is_active, updated_at FROM global_auto_replies ORDER BY keyword ASC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]GlobalAutoReply, 0)
	for rows.Next() {
		var r GlobalAutoReply
		if rows.Scan(&r.ID, &r.Keyword, &r.ReplyText, &r.MatchType, &r.IsActive, &r.UpdatedAt) == nil {
			items = append(items, r)
		}
	}
	return items, rows.Err()
}

func (s *PostgresStore) UpsertGlobalAutoReply(ctx context.Context, actor auth.Identity, r GlobalAutoReply) error {
	r.Keyword = strings.TrimSpace(r.Keyword)
	r.ReplyText = strings.TrimSpace(r.ReplyText)
	r.MatchType = strings.ToLower(strings.TrimSpace(r.MatchType))
	if r.Keyword == "" || r.ReplyText == "" {
		return ErrInvalidInput
	}
	if r.MatchType != "contains" {
		r.MatchType = "exact"
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
		INSERT INTO global_auto_replies (keyword, reply_text, match_type, is_active, updated_at)
		VALUES ($1, $2, $3, $4, NOW())
		ON CONFLICT (keyword) DO UPDATE SET reply_text = EXCLUDED.reply_text, match_type = EXCLUDED.match_type, is_active = EXCLUDED.is_active, updated_at = NOW()
	`, r.Keyword, r.ReplyText, r.MatchType, r.IsActive); err != nil {
		return err
	}
	if err := audit(ctx, tx, actor, "owner.global_autoreply.upsert", map[string]any{"keyword": r.Keyword}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) DeleteGlobalAutoReply(ctx context.Context, actor auth.Identity, id int64) error {
	if id <= 0 {
		return ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `DELETE FROM global_auto_replies WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := audit(ctx, tx, actor, "owner.global_autoreply.delete", map[string]any{"id": id}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
