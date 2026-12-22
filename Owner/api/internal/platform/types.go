package platform

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"pibot/owner/api/internal/auth"
)

var (
	ErrNotFound     = errors.New("data tidak ditemukan")
	ErrInvalidInput = errors.New("input tidak valid")
)

// Store manages global maintenance, feature flags, templates, alerts, SaaS plans,
// promo codes, invoices, broadcasts, support tickets, and JSON database backups.
type Store interface {
	EnsureSchema(ctx context.Context) error

	GetAllSettings(ctx context.Context) (map[string]json.RawMessage, error)
	SetSetting(ctx context.Context, actor auth.Identity, key string, value json.RawMessage) error

	ListPlans(ctx context.Context) ([]Plan, error)
	UpsertPlan(ctx context.Context, actor auth.Identity, p Plan) error
	DeletePlan(ctx context.Context, actor auth.Identity, id string) error

	ListPromoCodes(ctx context.Context) ([]PromoCode, error)
	UpsertPromoCode(ctx context.Context, actor auth.Identity, pc PromoCode) error
	DeletePromoCode(ctx context.Context, actor auth.Identity, code string) error

	ListInvoices(ctx context.Context, status string, limit int) (InvoiceList, error)
	CreateInvoice(ctx context.Context, actor auth.Identity, inv Invoice) (Invoice, error)
	UpdateInvoiceStatus(ctx context.Context, actor auth.Identity, id, status string) error

	ListBroadcasts(ctx context.Context, limit int) ([]Broadcast, error)
	CreateBroadcast(ctx context.Context, actor auth.Identity, b Broadcast) (Broadcast, error)

	ListTickets(ctx context.Context, status string, limit int) ([]SupportTicket, error)
	GetTicketDetail(ctx context.Context, id int64) (TicketDetail, error)
	CreateTicket(ctx context.Context, actor auth.Identity, tenantID, subject, category, priority, message string) (SupportTicket, error)
	ReplyTicket(ctx context.Context, actor auth.Identity, ticketID int64, message, nextStatus string) error
	SetTicketStatus(ctx context.Context, actor auth.Identity, ticketID int64, status string) error

	ExportBackup(ctx context.Context, actor auth.Identity, tables []string) (map[string]any, error)

	EnsureBillingExtSchema(ctx context.Context) error
	ListWallets(ctx context.Context) ([]Wallet, error)
	AdjustWallet(ctx context.Context, actor auth.Identity, tenantID string, deltaIDR int64, reason string) (Wallet, error)
	ListReferrals(ctx context.Context) ([]ReferralCode, error)
	UpsertReferral(ctx context.Context, actor auth.Identity, r ReferralCode) error
	ListAddons(ctx context.Context) ([]TenantAddon, error)
	GrantAddon(ctx context.Context, actor auth.Identity, tenantID, addonType string, qty int) error
	ListRefunds(ctx context.Context) ([]InvoiceRefund, error)
	CreateRefund(ctx context.Context, actor auth.Identity, invoiceID string, amountIDR int64, reason string) error

	EnsureContentExtSchema(ctx context.Context) error
	ListTenantNotes(ctx context.Context, tenantID string) ([]TenantNote, error)
	AddTenantNote(ctx context.Context, actor auth.Identity, tenantID, tags, note string) error
	ListCMSArticles(ctx context.Context) ([]CMSArticle, error)
	CreateCMSArticle(ctx context.Context, actor auth.Identity, a CMSArticle) error
	DeleteCMSArticle(ctx context.Context, actor auth.Identity, id int64) error
	ListGlobalAutoReplies(ctx context.Context) ([]GlobalAutoReply, error)
	UpsertGlobalAutoReply(ctx context.Context, actor auth.Identity, r GlobalAutoReply) error
	DeleteGlobalAutoReply(ctx context.Context, actor auth.Identity, id int64) error
}

// Plan represents a dynamic SaaS subscription tier.
type Plan struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	PriceIDR        int64     `json:"price_idr"`
	DurationDays    int       `json:"duration_days"`
	MaxBots         int       `json:"max_bots"`
	MaxGroups       *int      `json:"max_groups,omitempty"`
	DailyQuota      int       `json:"daily_quota"`
	AllowedFeatures []string  `json:"allowed_features"`
	IsActive        bool      `json:"is_active"`
	SortOrder       int       `json:"sort_order"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// PromoCode represents a discount or bonus-days voucher code.
type PromoCode struct {
	Code          string     `json:"code"`
	DiscountType  string     `json:"discount_type"`
	DiscountValue int64      `json:"discount_value"`
	MaxUses       int        `json:"max_uses"`
	UsedCount     int        `json:"used_count"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	IsActive      bool       `json:"is_active"`
	CreatedAt     time.Time  `json:"created_at"`
}

// Invoice represents a billing transaction.
type Invoice struct {
	ID            string     `json:"id"`
	TenantID      string     `json:"tenant_id"`
	PlanID        string     `json:"plan_id"`
	AmountIDR     int64      `json:"amount_idr"`
	DiscountIDR   int64      `json:"discount_idr"`
	PromoCode     string     `json:"promo_code"`
	Status        string     `json:"status"`
	PaymentMethod string     `json:"payment_method"`
	Note          string     `json:"note"`
	PaidAt        *time.Time `json:"paid_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

// InvoiceList summarizes revenue totals and invoice rows.
type InvoiceList struct {
	TotalRevenueIDR int64     `json:"total_revenue_idr"`
	PendingCount    int64     `json:"pending_count"`
	PaidCount       int64     `json:"paid_count"`
	Items           []Invoice `json:"items"`
}

// Broadcast represents an announcement sent/queued to a user segment.
type Broadcast struct {
	ID             int64     `json:"id"`
	Channel        string    `json:"channel"`
	TargetSegment  string    `json:"target_segment"`
	Title          string    `json:"title"`
	Message        string    `json:"message"`
	Status         string    `json:"status"`
	RecipientCount int       `json:"recipient_count"`
	CreatedBy      string    `json:"created_by"`
	CreatedAt      time.Time `json:"created_at"`
}

// SupportTicket represents one support inbox thread.
type SupportTicket struct {
	ID        int64     `json:"id"`
	TenantID  string    `json:"tenant_id"`
	Subject   string    `json:"subject"`
	Category  string    `json:"category"`
	Status    string    `json:"status"`
	Priority  string    `json:"priority"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SupportMessage represents one message inside a support ticket.
type SupportMessage struct {
	ID         int64     `json:"id"`
	TicketID   int64     `json:"ticket_id"`
	SenderType string    `json:"sender_type"`
	SenderID   string    `json:"sender_id"`
	Message    string    `json:"message"`
	CreatedAt  time.Time `json:"created_at"`
}

// TicketDetail bundles a ticket and all its messages.
type TicketDetail struct {
	Ticket   SupportTicket    `json:"ticket"`
	Messages []SupportMessage `json:"messages"`
}
