package communication

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"strings"
	"time"
)

var ErrInvalid = errors.New("pesan atau subjek tidak valid")

type Store struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

type Announcement struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"created_at"`
}
type Ticket struct {
	ID          int64     `json:"id"`
	Subject     string    `json:"subject"`
	Status      string    `json:"status"`
	LastMessage string    `json:"last_message"`
	LastSender  string    `json:"last_sender"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (s *Store) Inbox(ctx context.Context, tenantID, channel string) ([]Announcement, error) {
	items := []Announcement{}
	if s == nil || s.pool == nil || tenantID == "" {
		return items, errors.New("inbox belum tersedia")
	}
	rows, err := s.pool.Query(ctx, `SELECT b.id,b.title,b.message,b.created_at FROM broadcast_recipients r JOIN broadcasts b ON b.id=r.broadcast_id
        WHERE r.tenant_id=$1 AND b.status='published' AND b.channel IN ('all',$2) ORDER BY b.created_at DESC LIMIT 20`, tenantID, channel)
	if err != nil {
		return items, err
	}
	defer rows.Close()
	for rows.Next() {
		var a Announcement
		if err = rows.Scan(&a.ID, &a.Title, &a.Message, &a.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, a)
	}
	return items, rows.Err()
}
func (s *Store) Tickets(ctx context.Context, tenantID string) ([]Ticket, error) {
	items := []Ticket{}
	if s == nil || s.pool == nil || tenantID == "" {
		return items, errors.New("tiket belum tersedia")
	}
	rows, err := s.pool.Query(ctx, `SELECT t.id,t.subject,t.status,COALESCE(m.message,''),COALESCE(m.sender_type,''),t.updated_at
        FROM support_tickets t LEFT JOIN LATERAL (SELECT message,sender_type FROM support_messages WHERE ticket_id=t.id ORDER BY id DESC LIMIT 1) m ON TRUE
        WHERE t.tenant_id=$1 ORDER BY t.updated_at DESC LIMIT 20`, tenantID)
	if err != nil {
		return items, err
	}
	defer rows.Close()
	for rows.Next() {
		var t Ticket
		if err = rows.Scan(&t.ID, &t.Subject, &t.Status, &t.LastMessage, &t.LastSender, &t.UpdatedAt); err != nil {
			return nil, err
		}
		items = append(items, t)
	}
	return items, rows.Err()
}
func (s *Store) CreateTicket(ctx context.Context, tenantID, subject, message string) (int64, error) {
	if s == nil || s.pool == nil || tenantID == "" {
		return 0, errors.New("tiket belum tersedia")
	}
	subject = strings.TrimSpace(subject)
	message = strings.TrimSpace(message)
	if subject == "" || message == "" || len([]rune(subject)) > 160 || len([]rune(message)) > 1500 {
		return 0, ErrInvalid
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Serialize new tickets per tenant to prevent simultaneous spam submissions.
	var account string
	if err = tx.QueryRow(ctx, `SELECT id FROM tenants WHERE id=$1 FOR UPDATE`, tenantID).Scan(&account); err != nil {
		return 0, err
	}
	var recent int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM support_tickets WHERE tenant_id=$1 AND created_at>NOW()-INTERVAL '1 hour'`, tenantID).Scan(&recent); err != nil {
		return 0, err
	}
	if recent >= 5 {
		return 0, errors.New("batas lima tiket baru per jam tercapai")
	}
	var id int64
	if err = tx.QueryRow(ctx, `INSERT INTO support_tickets (tenant_id,subject) VALUES($1,$2) RETURNING id`, tenantID, subject).Scan(&id); err != nil {
		return 0, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO support_messages (ticket_id,sender_type,sender_id,message) VALUES($1,'user',$2,$3)`, id, tenantID, message); err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}
func FormatInbox(items []Announcement) string {
	if len(items) == 0 {
		return "Belum ada pengumuman untuk akun ini."
	}
	var b strings.Builder
	b.WriteString("*Pengumuman Pibot*\n")
	for _, a := range items[:min(5, len(items))] {
		fmt.Fprintf(&b, "\n• *%s*\n%s\n", a.Title, truncate(a.Message, 400))
	}
	return b.String()
}

func FormatTickets(items []Ticket) string {
	if len(items) == 0 {
		return "Belum ada tiket bantuan.\nKirim laporan dengan `/lapor <pesan>`."
	}
	var b strings.Builder
	b.WriteString("*Tiket Bantuan*\n")
	for _, t := range items[:min(5, len(items))] {
		status := friendlyTicketStatus(t.Status)
		sender := friendlySender(t.LastSender)
		fmt.Fprintf(&b, "\n#%d · %s (%s)\n%s: %s\n", t.ID, t.Subject, status, sender, truncate(t.LastMessage, 350))
	}
	return b.String()
}

func friendlyTicketStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "open", "pending":
		return "Menunggu"
	case "replied", "answered":
		return "Dibalas"
	case "closed", "resolved":
		return "Selesai"
	default:
		return s
	}
}

func friendlySender(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "user", "tenant":
		return "Kamu"
	case "admin", "owner", "support":
		return "Tim Pibot"
	default:
		return s
	}
}
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
