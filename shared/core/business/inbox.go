package business

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Message represents one DM entry in the business CS inbox.
type Message struct {
	ID         int64     `json:"id"`
	BotID      string    `json:"bot_id"`
	TenantID   string    `json:"tenant_id"`
	CustomerID *int64    `json:"customer_id,omitempty"`
	JID        string    `json:"jid"`
	Direction  string    `json:"direction"`   // "in" | "out"
	SenderType string    `json:"sender_type"` // "customer" | "bot" | "admin"
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"created_at"`
}

// InboxThread summarizes a customer's conversation in the Inbox CS list.
type InboxThread struct {
	CustomerID    int64     `json:"customer_id"`
	JID           string    `json:"jid"`
	Phone         string    `json:"phone"`
	Name          string    `json:"name"`
	HandoffActive bool      `json:"handoff_active"`
	LastMessage   string    `json:"last_message"`
	LastDirection string    `json:"last_direction"`
	LastAt        time.Time `json:"last_at"`
}

// FollowupRule defines an automated follow-up rule for orders.
type FollowupRule struct {
	ID              int64     `json:"id"`
	BotID           string    `json:"bot_id"`
	TenantID        string    `json:"tenant_id"`
	Name            string    `json:"name"`
	TriggerType     string    `json:"trigger_type"` // "unpaid_order" | "completed_order"
	DelayHours      int       `json:"delay_hours"`
	MessageTemplate string    `json:"message_template"`
	Enabled         bool      `json:"enabled"`
	SentCount       int64     `json:"sent_count"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// Analytics summarizes key business metrics for a bot.
type Analytics struct {
	TotalCustomers int64 `json:"total_customers"`
	ActiveHandoffs int64 `json:"active_handoffs"`
	TotalOrders    int64 `json:"total_orders"`
	PaidOrders     int64 `json:"paid_orders"`
	TotalRevenue   int64 `json:"total_revenue"`
	TotalFAQHits   int64 `json:"total_faq_hits"`
	ActiveProducts int64 `json:"active_products"`
	MessagesToday  int64 `json:"messages_today"`
}

// NormalizeFollowupTrigger constrains trigger_type to valid values.
func NormalizeFollowupTrigger(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "completed_order":
		return "completed_order"
	default:
		return "unpaid_order"
	}
}

func (s *Store) RecordMessage(ctx context.Context, m Message) (Message, error) {
	if s == nil {
		return Message{}, ErrNotFound
	}
	now := time.Now().UTC()
	m.Body = strings.TrimSpace(m.Body)
	if m.Body == "" {
		return m, nil
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO business_messages (bot_id, tenant_id, customer_id, jid, direction, sender_type, body, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING id, created_at`,
		m.BotID, m.TenantID, m.CustomerID, strings.TrimSpace(m.JID), m.Direction, m.SenderType, m.Body, now,
	).Scan(&m.ID, &m.CreatedAt)
	if err != nil {
		return Message{}, fmt.Errorf("record business message: %w", err)
	}
	return m, nil
}

func (s *Store) ListInboxThreads(ctx context.Context, tenantID, botID, filter string, limit int) ([]InboxThread, error) {
	if s == nil {
		return []InboxThread{}, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	filter = strings.ToLower(strings.TrimSpace(filter))
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.jid, c.phone, c.name, c.handoff_active,
		       COALESCE(lm.body, ''), COALESCE(lm.direction, ''), COALESCE(lm.created_at, c.last_message_at, c.updated_at)
		FROM business_customers c
		LEFT JOIN LATERAL (
			SELECT body, direction, created_at
			FROM business_messages m
			WHERE m.bot_id = c.bot_id AND m.jid = c.jid
			ORDER BY m.created_at DESC, m.id DESC
			LIMIT 1
		) lm ON TRUE
		WHERE c.tenant_id = $1 AND c.bot_id = $2
		  AND ($3 = '' OR $3 = 'all'
		       OR ($3 = 'handoff' AND c.handoff_active = TRUE)
		       OR ($3 = 'bot' AND c.handoff_active = FALSE))
		ORDER BY COALESCE(lm.created_at, c.last_message_at, c.updated_at) DESC
		LIMIT $4`, tenantID, botID, filter, limit)
	if err != nil {
		return nil, fmt.Errorf("list inbox threads: %w", err)
	}
	defer rows.Close()
	out := make([]InboxThread, 0)
	for rows.Next() {
		var t InboxThread
		if err := rows.Scan(&t.CustomerID, &t.JID, &t.Phone, &t.Name, &t.HandoffActive, &t.LastMessage, &t.LastDirection, &t.LastAt); err != nil {
			return nil, fmt.Errorf("scan inbox thread: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) ListThreadMessages(ctx context.Context, tenantID, botID, jid string, limit int) ([]Message, error) {
	if s == nil {
		return []Message{}, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 80
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, bot_id, tenant_id, customer_id, jid, direction, sender_type, body, created_at
		FROM (
			SELECT id, bot_id, tenant_id, customer_id, jid, direction, sender_type, body, created_at
			FROM business_messages
			WHERE tenant_id = $1 AND bot_id = $2 AND jid = $3
			ORDER BY created_at DESC, id DESC
			LIMIT $4
		) sub
		ORDER BY created_at ASC, id ASC`, tenantID, botID, strings.TrimSpace(jid), limit)
	if err != nil {
		return nil, fmt.Errorf("list thread messages: %w", err)
	}
	defer rows.Close()
	out := make([]Message, 0)
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.BotID, &m.TenantID, &m.CustomerID, &m.JID, &m.Direction, &m.SenderType, &m.Body, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan thread message: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) ListFollowups(ctx context.Context, tenantID, botID string) ([]FollowupRule, error) {
	if s == nil {
		return []FollowupRule{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, bot_id, tenant_id, name, trigger_type, delay_hours, message_template, enabled, sent_count, created_at, updated_at
		FROM business_followups
		WHERE tenant_id = $1 AND bot_id = $2
		ORDER BY id ASC`, tenantID, botID)
	if err != nil {
		return nil, fmt.Errorf("list followups: %w", err)
	}
	defer rows.Close()
	out := make([]FollowupRule, 0)
	for rows.Next() {
		var f FollowupRule
		if err := rows.Scan(&f.ID, &f.BotID, &f.TenantID, &f.Name, &f.TriggerType, &f.DelayHours, &f.MessageTemplate, &f.Enabled, &f.SentCount, &f.CreatedAt, &f.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan followup: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) CreateFollowup(ctx context.Context, f FollowupRule) (FollowupRule, error) {
	if s == nil {
		return FollowupRule{}, ErrNotFound
	}
	f.TriggerType = NormalizeFollowupTrigger(f.TriggerType)
	if f.DelayHours < 1 {
		f.DelayHours = 1
	}
	if f.DelayHours > 720 {
		f.DelayHours = 720
	}
	now := time.Now().UTC()
	err := s.pool.QueryRow(ctx, `
		INSERT INTO business_followups (bot_id, tenant_id, name, trigger_type, delay_hours, message_template, enabled, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$8)
		RETURNING id, sent_count, created_at, updated_at`,
		f.BotID, f.TenantID, strings.TrimSpace(f.Name), f.TriggerType, f.DelayHours, strings.TrimSpace(f.MessageTemplate), f.Enabled, now,
	).Scan(&f.ID, &f.SentCount, &f.CreatedAt, &f.UpdatedAt)
	if err != nil {
		return FollowupRule{}, fmt.Errorf("create followup: %w", err)
	}
	return f, nil
}

func (s *Store) UpdateFollowup(ctx context.Context, f FollowupRule) (FollowupRule, error) {
	if s == nil {
		return FollowupRule{}, ErrNotFound
	}
	f.TriggerType = NormalizeFollowupTrigger(f.TriggerType)
	if f.DelayHours < 1 {
		f.DelayHours = 1
	}
	if f.DelayHours > 720 {
		f.DelayHours = 720
	}
	now := time.Now().UTC()
	err := s.pool.QueryRow(ctx, `
		UPDATE business_followups
		SET name = $4, trigger_type = $5, delay_hours = $6, message_template = $7, enabled = $8, updated_at = $9
		WHERE id = $1 AND tenant_id = $2 AND bot_id = $3
		RETURNING sent_count, created_at, updated_at`,
		f.ID, f.TenantID, f.BotID, strings.TrimSpace(f.Name), f.TriggerType, f.DelayHours, strings.TrimSpace(f.MessageTemplate), f.Enabled, now,
	).Scan(&f.SentCount, &f.CreatedAt, &f.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return FollowupRule{}, ErrNotFound
	}
	if err != nil {
		return FollowupRule{}, fmt.Errorf("update followup: %w", err)
	}
	return f, nil
}

func (s *Store) DeleteFollowup(ctx context.Context, tenantID, botID string, id int64) error {
	if s == nil {
		return ErrNotFound
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM business_followups WHERE id = $1 AND tenant_id = $2 AND bot_id = $3`, id, tenantID, botID)
	if err != nil {
		return fmt.Errorf("delete followup: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetAnalytics(ctx context.Context, tenantID, botID string) (Analytics, error) {
	if s == nil {
		return Analytics{}, nil
	}
	var a Analytics
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*), COUNT(*) FILTER (WHERE handoff_active = TRUE)
		FROM business_customers WHERE tenant_id = $1 AND bot_id = $2`, tenantID, botID).Scan(&a.TotalCustomers, &a.ActiveHandoffs)
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*),
		       COUNT(*) FILTER (WHERE status IN ('paid','shipped','completed')),
		       COALESCE(SUM(total) FILTER (WHERE status IN ('paid','shipped','completed')), 0)
		FROM business_orders WHERE tenant_id = $1 AND bot_id = $2`, tenantID, botID).Scan(&a.TotalOrders, &a.PaidOrders, &a.TotalRevenue)
	_ = s.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(hit_count), 0)
		FROM business_faqs WHERE tenant_id = $1 AND bot_id = $2`, tenantID, botID).Scan(&a.TotalFAQHits)
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM business_products WHERE tenant_id = $1 AND bot_id = $2 AND active = TRUE`, tenantID, botID).Scan(&a.ActiveProducts)
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM business_messages WHERE tenant_id = $1 AND bot_id = $2 AND created_at >= DATE_TRUNC('day', NOW())`, tenantID, botID).Scan(&a.MessagesToday)
	return a, nil
}
