package business

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = errors.New("business record not found")

// Profile holds store identity, hours, and DM automation settings for a business-mode bot.
type Profile struct {
	BotID               string         `json:"bot_id"`
	TenantID            string         `json:"tenant_id"`
	BusinessName        string         `json:"business_name"`
	Category            string         `json:"category"`
	Description         string         `json:"description"`
	Address             string         `json:"address"`
	Timezone            string         `json:"timezone"`
	OperatingHours      OperatingHours `json:"operating_hours"`
	AwayMessage         string         `json:"away_message"`
	GreetingMessage     string         `json:"greeting_message"`
	PaymentInfo         map[string]any `json:"payment_info"`
	OrderNotifyGroupJID string         `json:"order_notify_group_jid"`
	AutoPauseMinutes    int            `json:"auto_pause_minutes"`
	UpdatedAt           time.Time      `json:"updated_at"`
}

// FAQRule defines a keyword-based auto-reply rule.
type FAQRule struct {
	ID        int64     `json:"id"`
	BotID     string    `json:"bot_id"`
	TenantID  string    `json:"tenant_id"`
	Keywords  []string  `json:"keywords"`
	MatchType string    `json:"match_type"`
	ReplyText string    `json:"reply_text"`
	Priority  int       `json:"priority"`
	Enabled   bool      `json:"enabled"`
	HitCount  int64     `json:"hit_count"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Tag is a customer segmentation label scoped to one bot.
type Tag struct {
	ID        int64     `json:"id"`
	BotID     string    `json:"bot_id"`
	TenantID  string    `json:"tenant_id"`
	Name      string    `json:"name"`
	Color     string    `json:"color"`
	CreatedAt time.Time `json:"created_at"`
}

// Customer represents a CRM contact for a business-mode bot.
type Customer struct {
	ID            int64      `json:"id"`
	BotID         string     `json:"bot_id"`
	TenantID      string     `json:"tenant_id"`
	JID           string     `json:"jid"`
	Phone         string     `json:"phone"`
	Name          string     `json:"name"`
	Address       string     `json:"address"`
	Notes         string     `json:"notes"`
	Source        string     `json:"source"`
	TotalOrders   int        `json:"total_orders"`
	TotalSpent    int64      `json:"total_spent"`
	LastMessageAt *time.Time `json:"last_message_at,omitempty"`
	HandoffActive bool       `json:"handoff_active"`
	HandoffUntil  *time.Time `json:"handoff_until,omitempty"`
	Tags          []Tag      `json:"tags"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// Store persists business-mode profiles, FAQs, customers, and tags in PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore creates a Store backed by pool.
func NewStore(pool *pgxpool.Pool) *Store {
	if pool == nil {
		return nil
	}
	return &Store{pool: pool}
}

func (s *Store) GetProfile(ctx context.Context, tenantID, botID string) (Profile, error) {
	if s == nil {
		return Profile{BotID: botID, TenantID: tenantID, Timezone: "Asia/Jakarta", OperatingHours: OperatingHours{}, PaymentInfo: map[string]any{}, AutoPauseMinutes: 30}, nil
	}
	var p Profile
	var hoursRaw, payRaw []byte
	err := s.pool.QueryRow(ctx, `
		SELECT bot_id, tenant_id, business_name, category, description, address,
		       timezone, operating_hours, away_message, greeting_message,
		       payment_info, order_notify_group_jid, auto_pause_minutes, updated_at
		FROM business_profiles
		WHERE tenant_id = $1 AND bot_id = $2`, tenantID, botID,
	).Scan(
		&p.BotID, &p.TenantID, &p.BusinessName, &p.Category, &p.Description, &p.Address,
		&p.Timezone, &hoursRaw, &p.AwayMessage, &p.GreetingMessage,
		&payRaw, &p.OrderNotifyGroupJID, &p.AutoPauseMinutes, &p.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Profile{
			BotID:            botID,
			TenantID:         tenantID,
			Timezone:         "Asia/Jakarta",
			OperatingHours:   OperatingHours{},
			PaymentInfo:      map[string]any{},
			AutoPauseMinutes: 30,
		}, nil
	}
	if err != nil {
		return Profile{}, fmt.Errorf("get business profile: %w", err)
	}
	p.OperatingHours = OperatingHours{}
	if len(hoursRaw) > 0 {
		_ = json.Unmarshal(hoursRaw, &p.OperatingHours)
	}
	p.PaymentInfo = map[string]any{}
	if len(payRaw) > 0 {
		_ = json.Unmarshal(payRaw, &p.PaymentInfo)
	}
	return p, nil
}

func (s *Store) UpsertProfile(ctx context.Context, p Profile) (Profile, error) {
	if s == nil {
		return Profile{}, ErrNotFound
	}
	if strings.TrimSpace(p.Timezone) == "" {
		p.Timezone = "Asia/Jakarta"
	}
	if p.OperatingHours == nil {
		p.OperatingHours = OperatingHours{}
	}
	if p.PaymentInfo == nil {
		p.PaymentInfo = map[string]any{}
	}
	if p.AutoPauseMinutes < 0 {
		p.AutoPauseMinutes = 0
	}
	hoursJSON, _ := json.Marshal(p.OperatingHours)
	payJSON, _ := json.Marshal(p.PaymentInfo)
	now := time.Now().UTC()
	p.UpdatedAt = now
	_, err := s.pool.Exec(ctx, `
		INSERT INTO business_profiles (
			bot_id, tenant_id, business_name, category, description, address,
			timezone, operating_hours, away_message, greeting_message,
			payment_info, order_notify_group_jid, auto_pause_minutes, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		ON CONFLICT (bot_id) DO UPDATE SET
			business_name = EXCLUDED.business_name,
			category = EXCLUDED.category,
			description = EXCLUDED.description,
			address = EXCLUDED.address,
			timezone = EXCLUDED.timezone,
			operating_hours = EXCLUDED.operating_hours,
			away_message = EXCLUDED.away_message,
			greeting_message = EXCLUDED.greeting_message,
			payment_info = EXCLUDED.payment_info,
			order_notify_group_jid = EXCLUDED.order_notify_group_jid,
			auto_pause_minutes = EXCLUDED.auto_pause_minutes,
			updated_at = EXCLUDED.updated_at
		WHERE business_profiles.tenant_id = EXCLUDED.tenant_id`,
		p.BotID, p.TenantID, strings.TrimSpace(p.BusinessName), strings.TrimSpace(p.Category),
		strings.TrimSpace(p.Description), strings.TrimSpace(p.Address),
		p.Timezone, hoursJSON, strings.TrimSpace(p.AwayMessage), strings.TrimSpace(p.GreetingMessage),
		payJSON, strings.TrimSpace(p.OrderNotifyGroupJID), p.AutoPauseMinutes, now,
	)
	if err != nil {
		return Profile{}, fmt.Errorf("upsert business profile: %w", err)
	}
	return p, nil
}

func (s *Store) ListFAQs(ctx context.Context, tenantID, botID string) ([]FAQRule, error) {
	if s == nil {
		return []FAQRule{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, bot_id, tenant_id, keywords, match_type, reply_text, priority, enabled, hit_count, created_at, updated_at
		FROM business_faqs
		WHERE tenant_id = $1 AND bot_id = $2
		ORDER BY priority DESC, id ASC`, tenantID, botID)
	if err != nil {
		return nil, fmt.Errorf("list faqs: %w", err)
	}
	defer rows.Close()
	out := make([]FAQRule, 0)
	for rows.Next() {
		var r FAQRule
		if err := rows.Scan(&r.ID, &r.BotID, &r.TenantID, &r.Keywords, &r.MatchType, &r.ReplyText, &r.Priority, &r.Enabled, &r.HitCount, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan faq: %w", err)
		}
		if r.Keywords == nil {
			r.Keywords = []string{}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) CreateFAQ(ctx context.Context, r FAQRule) (FAQRule, error) {
	if s == nil {
		return FAQRule{}, ErrNotFound
	}
	r.MatchType = NormalizeMatchType(r.MatchType)
	r.ReplyText = strings.TrimSpace(r.ReplyText)
	if r.Keywords == nil {
		r.Keywords = []string{}
	}
	now := time.Now().UTC()
	err := s.pool.QueryRow(ctx, `
		INSERT INTO business_faqs (bot_id, tenant_id, keywords, match_type, reply_text, priority, enabled, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$8)
		RETURNING id, hit_count, created_at, updated_at`,
		r.BotID, r.TenantID, r.Keywords, r.MatchType, r.ReplyText, r.Priority, r.Enabled, now,
	).Scan(&r.ID, &r.HitCount, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		return FAQRule{}, fmt.Errorf("create faq: %w", err)
	}
	return r, nil
}

func (s *Store) UpdateFAQ(ctx context.Context, r FAQRule) (FAQRule, error) {
	if s == nil {
		return FAQRule{}, ErrNotFound
	}
	r.MatchType = NormalizeMatchType(r.MatchType)
	r.ReplyText = strings.TrimSpace(r.ReplyText)
	now := time.Now().UTC()
	err := s.pool.QueryRow(ctx, `
		UPDATE business_faqs
		SET keywords = $4, match_type = $5, reply_text = $6, priority = $7, enabled = $8, updated_at = $9
		WHERE id = $1 AND tenant_id = $2 AND bot_id = $3
		RETURNING hit_count, created_at, updated_at`,
		r.ID, r.TenantID, r.BotID, r.Keywords, r.MatchType, r.ReplyText, r.Priority, r.Enabled, now,
	).Scan(&r.HitCount, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return FAQRule{}, ErrNotFound
	}
	if err != nil {
		return FAQRule{}, fmt.Errorf("update faq: %w", err)
	}
	return r, nil
}

func (s *Store) DeleteFAQ(ctx context.Context, tenantID, botID string, id int64) error {
	if s == nil {
		return ErrNotFound
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM business_faqs WHERE id = $1 AND tenant_id = $2 AND bot_id = $3`, id, tenantID, botID)
	if err != nil {
		return fmt.Errorf("delete faq: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) IncrementFAQHit(ctx context.Context, id int64) {
	if s == nil || id <= 0 {
		return
	}
	_, _ = s.pool.Exec(ctx, `UPDATE business_faqs SET hit_count = hit_count + 1 WHERE id = $1`, id)
}

func (s *Store) ListTags(ctx context.Context, tenantID, botID string) ([]Tag, error) {
	if s == nil {
		return []Tag{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, bot_id, tenant_id, name, color, created_at
		FROM business_tags
		WHERE tenant_id = $1 AND bot_id = $2
		ORDER BY name ASC`, tenantID, botID)
	if err != nil {
		return nil, fmt.Errorf("list tags: %w", err)
	}
	defer rows.Close()
	out := make([]Tag, 0)
	for rows.Next() {
		var t Tag
		if err := rows.Scan(&t.ID, &t.BotID, &t.TenantID, &t.Name, &t.Color, &t.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan tag: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) CreateTag(ctx context.Context, tenantID, botID, name, color string) (Tag, error) {
	if s == nil {
		return Tag{}, ErrNotFound
	}
	name = strings.TrimSpace(name)
	if color = strings.TrimSpace(color); color == "" {
		color = "#16a34a"
	}
	var t Tag
	err := s.pool.QueryRow(ctx, `
		INSERT INTO business_tags (bot_id, tenant_id, name, color)
		VALUES ($1,$2,$3,$4)
		ON CONFLICT (bot_id, name) DO UPDATE SET color = EXCLUDED.color
		WHERE business_tags.tenant_id = EXCLUDED.tenant_id
		RETURNING id, bot_id, tenant_id, name, color, created_at`,
		botID, tenantID, name, color,
	).Scan(&t.ID, &t.BotID, &t.TenantID, &t.Name, &t.Color, &t.CreatedAt)
	if err != nil {
		return Tag{}, fmt.Errorf("create tag: %w", err)
	}
	return t, nil
}

func (s *Store) DeleteTag(ctx context.Context, tenantID, botID string, id int64) error {
	if s == nil {
		return ErrNotFound
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM business_tags WHERE id = $1 AND tenant_id = $2 AND bot_id = $3`, id, tenantID, botID)
	if err != nil {
		return fmt.Errorf("delete tag: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListCustomers(ctx context.Context, tenantID, botID, query string, tagID int64, limit int) ([]Customer, error) {
	if s == nil {
		return []Customer{}, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	qLike := "%" + strings.ToLower(strings.TrimSpace(query)) + "%"
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.bot_id, c.tenant_id, c.jid, c.phone, c.name, c.address, c.notes, c.source,
		       c.total_orders, c.total_spent, c.last_message_at, c.handoff_active, c.handoff_until,
		       c.created_at, c.updated_at
		FROM business_customers c
		WHERE c.tenant_id = $1 AND c.bot_id = $2
		  AND ($3 = '%%' OR LOWER(c.name) LIKE $3 OR LOWER(c.phone) LIKE $3 OR LOWER(c.notes) LIKE $3)
		  AND ($4 = 0 OR EXISTS (
		      SELECT 1 FROM business_customer_tags ct
		      WHERE ct.customer_id = c.id AND ct.tag_id = $4
		  ))
		ORDER BY c.last_message_at DESC NULLS LAST, c.updated_at DESC
		LIMIT $5`, tenantID, botID, qLike, tagID, limit)
	if err != nil {
		return nil, fmt.Errorf("list customers: %w", err)
	}
	defer rows.Close()

	list := make([]Customer, 0)
	ids := make([]int64, 0)
	idx := make(map[int64]int)
	for rows.Next() {
		var c Customer
		if err := rows.Scan(
			&c.ID, &c.BotID, &c.TenantID, &c.JID, &c.Phone, &c.Name, &c.Address, &c.Notes, &c.Source,
			&c.TotalOrders, &c.TotalSpent, &c.LastMessageAt, &c.HandoffActive, &c.HandoffUntil,
			&c.CreatedAt, &c.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan customer: %w", err)
		}
		c.Tags = []Tag{}
		idx[c.ID] = len(list)
		ids = append(ids, c.ID)
		list = append(list, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) > 0 {
		tagRows, err := s.pool.Query(ctx, `
			SELECT ct.customer_id, t.id, t.bot_id, t.tenant_id, t.name, t.color, t.created_at
			FROM business_customer_tags ct
			JOIN business_tags t ON t.id = ct.tag_id
			WHERE ct.customer_id = ANY($1) AND t.tenant_id = $2`, ids, tenantID)
		if err == nil {
			defer tagRows.Close()
			for tagRows.Next() {
				var cid int64
				var t Tag
				if tagRows.Scan(&cid, &t.ID, &t.BotID, &t.TenantID, &t.Name, &t.Color, &t.CreatedAt) == nil {
					if pos, ok := idx[cid]; ok {
						list[pos].Tags = append(list[pos].Tags, t)
					}
				}
			}
		}
	}
	return list, nil
}

// UpsertCustomerFromDM records an incoming DM sender and reports whether this customer is brand new.
func (s *Store) UpsertCustomerFromDM(ctx context.Context, tenantID, botID, jid, phone, name string) (Customer, bool, error) {
	if s == nil {
		return Customer{}, false, ErrNotFound
	}
	now := time.Now().UTC()
	var c Customer
	var inserted bool
	err := s.pool.QueryRow(ctx, `
		INSERT INTO business_customers (bot_id, tenant_id, jid, phone, name, source, last_message_at, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,'wa_dm',$6,$6,$6)
		ON CONFLICT (bot_id, jid) DO UPDATE SET
			phone = CASE WHEN EXCLUDED.phone <> '' THEN EXCLUDED.phone ELSE business_customers.phone END,
			name = CASE WHEN business_customers.name = '' AND EXCLUDED.name <> '' THEN EXCLUDED.name ELSE business_customers.name END,
			last_message_at = EXCLUDED.last_message_at,
			updated_at = EXCLUDED.updated_at
		RETURNING id, bot_id, tenant_id, jid, phone, name, address, notes, source,
		          total_orders, total_spent, last_message_at, handoff_active, handoff_until,
		          created_at, updated_at, (xmax = 0)`,
		botID, tenantID, strings.TrimSpace(jid), strings.TrimSpace(phone), strings.TrimSpace(name), now,
	).Scan(
		&c.ID, &c.BotID, &c.TenantID, &c.JID, &c.Phone, &c.Name, &c.Address, &c.Notes, &c.Source,
		&c.TotalOrders, &c.TotalSpent, &c.LastMessageAt, &c.HandoffActive, &c.HandoffUntil,
		&c.CreatedAt, &c.UpdatedAt, &inserted,
	)
	if err != nil {
		return Customer{}, false, fmt.Errorf("upsert customer from dm: %w", err)
	}
	c.Tags = []Tag{}
	return c, inserted, nil
}

func (s *Store) UpdateCustomer(ctx context.Context, tenantID, botID string, id int64, name, address, notes *string, handoffActive *bool) (Customer, error) {
	if s == nil {
		return Customer{}, ErrNotFound
	}
	var trimmedName, trimmedAddr, trimmedNotes *string
	if name != nil {
		v := strings.TrimSpace(*name)
		trimmedName = &v
	}
	if address != nil {
		v := strings.TrimSpace(*address)
		trimmedAddr = &v
	}
	if notes != nil {
		v := strings.TrimSpace(*notes)
		trimmedNotes = &v
	}
	var c Customer
	err := s.pool.QueryRow(ctx, `
		UPDATE business_customers
		SET name = COALESCE($4, name),
		    address = COALESCE($5, address),
		    notes = COALESCE($6, notes),
		    handoff_active = COALESCE($7, handoff_active),
		    updated_at = NOW()
		WHERE id = $1 AND tenant_id = $2 AND bot_id = $3
		RETURNING id, bot_id, tenant_id, jid, phone, name, address, notes, source,
		          total_orders, total_spent, last_message_at, handoff_active, handoff_until,
		          created_at, updated_at`,
		id, tenantID, botID, trimmedName, trimmedAddr, trimmedNotes, handoffActive,
	).Scan(
		&c.ID, &c.BotID, &c.TenantID, &c.JID, &c.Phone, &c.Name, &c.Address, &c.Notes, &c.Source,
		&c.TotalOrders, &c.TotalSpent, &c.LastMessageAt, &c.HandoffActive, &c.HandoffUntil,
		&c.CreatedAt, &c.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Customer{}, ErrNotFound
	}
	if err != nil {
		return Customer{}, fmt.Errorf("update customer: %w", err)
	}
	c.Tags = []Tag{}
	return c, nil
}

func (s *Store) SetCustomerHandoff(ctx context.Context, tenantID, botID, jid string, active bool, until *time.Time) error {
	if s == nil {
		return ErrNotFound
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE business_customers
		SET handoff_active = $4, handoff_until = $5, updated_at = NOW()
		WHERE tenant_id = $1 AND bot_id = $2 AND jid = $3`,
		tenantID, botID, strings.TrimSpace(jid), active, until,
	)
	return err
}

func (s *Store) SetCustomerTags(ctx context.Context, tenantID, botID string, customerID int64, tagIDs []int64) error {
	if s == nil {
		return ErrNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM business_customers WHERE id=$1 AND tenant_id=$2 AND bot_id=$3)`, customerID, tenantID, botID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	if _, err := tx.Exec(ctx, `DELETE FROM business_customer_tags WHERE customer_id = $1`, customerID); err != nil {
		return err
	}
	for _, tid := range tagIDs {
		if _, err := tx.Exec(ctx, `
			INSERT INTO business_customer_tags (customer_id, tag_id)
			SELECT $1, id FROM business_tags WHERE id = $2 AND tenant_id = $3 AND bot_id = $4
			ON CONFLICT DO NOTHING`, customerID, tid, tenantID, botID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
