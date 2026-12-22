package security

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"pibot/owner/api/internal/auth"
)

var (
	ErrInvalidInput = errors.New("input tidak valid")
	ErrNotFound     = errors.New("data tidak ditemukan")
)

// IPRule represents a WAF allow/block rule for an IP or CIDR.
type IPRule struct {
	ID        int64      `json:"id"`
	CIDR      string     `json:"cidr"`
	Action    string     `json:"action"` // 'block' | 'allow'
	Reason    string     `json:"reason"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

// DomainRule represents a global blacklist/whitelist rule for phishing/spam domains.
type DomainRule struct {
	Pattern   string    `json:"pattern"`
	Action    string    `json:"action"` // 'block' | 'allow'
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

// LoginEvent represents one recorded authentication attempt.
type LoginEvent struct {
	ID        int64     `json:"id"`
	ActorType string    `json:"actor_type"`
	Email     string    `json:"email"`
	IP        string    `json:"ip"`
	UserAgent string    `json:"user_agent"`
	Success   bool      `json:"success"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

// Store exposes WAF, domain rules, and login history operations.
type Store interface {
	EnsureSchema(ctx context.Context) error
	ListIPRules(ctx context.Context) ([]IPRule, error)
	AddIPRule(ctx context.Context, actor auth.Identity, cidr, action, reason string, expiresAt *time.Time) error
	DeleteIPRule(ctx context.Context, actor auth.Identity, id int64) error
	IsIPBlocked(ipStr string) bool
	RefreshIPCache(ctx context.Context)

	ListDomainRules(ctx context.Context) ([]DomainRule, error)
	UpsertDomainRule(ctx context.Context, actor auth.Identity, pattern, action, reason string) error
	DeleteDomainRule(ctx context.Context, actor auth.Identity, pattern string) error

	RecordLogin(ctx context.Context, actorType, email, ip, userAgent string, success bool, reason string)
	ListLoginHistory(ctx context.Context, limit int) ([]LoginEvent, error)
}

// PostgresStore implements Store on the shared PostgreSQL pool with in-memory IP cache.
type PostgresStore struct {
	pool *pgxpool.Pool

	mu           sync.RWMutex
	blockedCIDRs []*net.IPNet
	blockedIPs   map[string]bool
	allowedIPs   map[string]bool
}

// NewPostgresStore creates a PostgresStore backed by pool.
func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{
		pool:       pool,
		blockedIPs: make(map[string]bool),
		allowedIPs: make(map[string]bool),
	}
}

func (s *PostgresStore) EnsureSchema(ctx context.Context) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS ip_rules (
    id         BIGSERIAL PRIMARY KEY,
    cidr       TEXT NOT NULL,
    action     TEXT NOT NULL DEFAULT 'block',
    reason     TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE TABLE IF NOT EXISTS global_domain_rules (
    pattern    TEXT PRIMARY KEY,
    action     TEXT NOT NULL DEFAULT 'block',
    reason     TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE TABLE IF NOT EXISTS login_history (
    id         BIGSERIAL PRIMARY KEY,
    actor_type TEXT NOT NULL DEFAULT 'owner',
    email      TEXT NOT NULL DEFAULT '',
    ip         TEXT NOT NULL DEFAULT '',
    user_agent TEXT NOT NULL DEFAULT '',
    success    BOOLEAN NOT NULL DEFAULT FALSE,
    reason     TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_login_history_created ON login_history (created_at DESC);`
	if _, err := s.pool.Exec(ctx, ddl); err != nil {
		return err
	}
	s.RefreshIPCache(ctx)
	return nil
}

func (s *PostgresStore) RefreshIPCache(ctx context.Context) {
	rules, err := s.ListIPRules(ctx)
	if err != nil {
		return
	}
	now := time.Now()
	var cidrs []*net.IPNet
	blocked := make(map[string]bool)
	allowed := make(map[string]bool)
	for _, r := range rules {
		if r.ExpiresAt != nil && now.After(*r.ExpiresAt) {
			continue
		}
		if r.Action == "allow" {
			allowed[r.CIDR] = true
			continue
		}
		if strings.Contains(r.CIDR, "/") {
			if _, ipNet, err := net.ParseCIDR(r.CIDR); err == nil {
				cidrs = append(cidrs, ipNet)
			}
		} else {
			blocked[r.CIDR] = true
		}
	}
	s.mu.Lock()
	s.blockedCIDRs = cidrs
	s.blockedIPs = blocked
	s.allowedIPs = allowed
	s.mu.Unlock()
}

func (s *PostgresStore) IsIPBlocked(ipStr string) bool {
	ipStr = strings.TrimSpace(ipStr)
	if ipStr == "" || ipStr == "127.0.0.1" || ipStr == "::1" {
		return false // Never lock out loopback operator.
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.allowedIPs[ipStr] {
		return false
	}
	if s.blockedIPs[ipStr] {
		return true
	}
	parsed := net.ParseIP(ipStr)
	if parsed != nil {
		for _, n := range s.blockedCIDRs {
			if n.Contains(parsed) {
				return true
			}
		}
	}
	return false
}

func (s *PostgresStore) ListIPRules(ctx context.Context) ([]IPRule, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, cidr, action, reason, expires_at, created_at
		FROM ip_rules ORDER BY created_at DESC LIMIT 200
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]IPRule, 0)
	for rows.Next() {
		var r IPRule
		if err := rows.Scan(&r.ID, &r.CIDR, &r.Action, &r.Reason, &r.ExpiresAt, &r.CreatedAt); err == nil {
			items = append(items, r)
		}
	}
	return items, rows.Err()
}

func (s *PostgresStore) AddIPRule(ctx context.Context, actor auth.Identity, cidr, action, reason string, expiresAt *time.Time) error {
	cidr = strings.TrimSpace(cidr)
	action = strings.ToLower(strings.TrimSpace(action))
	if cidr == "" || (action != "block" && action != "allow") {
		return ErrInvalidInput
	}
	if strings.Contains(cidr, "/") {
		if _, _, err := net.ParseCIDR(cidr); err != nil {
			return ErrInvalidInput
		}
	} else if net.ParseIP(cidr) == nil {
		return ErrInvalidInput
	}
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO ip_rules (cidr, action, reason, expires_at, created_at)
		VALUES ($1, $2, $3, $4, NOW())
	`, cidr, action, strings.TrimSpace(reason), expiresAt); err != nil {
		return err
	}
	s.audit(ctx, actor, "owner.security.ip_rule_add", map[string]any{"cidr": cidr, "action": action})
	s.RefreshIPCache(ctx)
	return nil
}

func (s *PostgresStore) DeleteIPRule(ctx context.Context, actor auth.Identity, id int64) error {
	if id <= 0 {
		return ErrInvalidInput
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM ip_rules WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	s.audit(ctx, actor, "owner.security.ip_rule_delete", map[string]any{"id": id})
	s.RefreshIPCache(ctx)
	return nil
}

func (s *PostgresStore) ListDomainRules(ctx context.Context) ([]DomainRule, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT pattern, action, reason, created_at
		FROM global_domain_rules ORDER BY created_at DESC LIMIT 300
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]DomainRule, 0)
	for rows.Next() {
		var r DomainRule
		if err := rows.Scan(&r.Pattern, &r.Action, &r.Reason, &r.CreatedAt); err == nil {
			items = append(items, r)
		}
	}
	return items, rows.Err()
}

func (s *PostgresStore) UpsertDomainRule(ctx context.Context, actor auth.Identity, pattern, action, reason string) error {
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	action = strings.ToLower(strings.TrimSpace(action))
	if pattern == "" || (action != "block" && action != "allow") {
		return ErrInvalidInput
	}
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO global_domain_rules (pattern, action, reason, created_at)
		VALUES ($1, $2, $3, NOW())
		ON CONFLICT (pattern) DO UPDATE SET action = EXCLUDED.action, reason = EXCLUDED.reason
	`, pattern, action, strings.TrimSpace(reason)); err != nil {
		return err
	}
	s.audit(ctx, actor, "owner.security.domain_rule_upsert", map[string]any{"pattern": pattern, "action": action})
	return nil
}

func (s *PostgresStore) DeleteDomainRule(ctx context.Context, actor auth.Identity, pattern string) error {
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	if pattern == "" {
		return ErrInvalidInput
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM global_domain_rules WHERE pattern = $1`, pattern)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	s.audit(ctx, actor, "owner.security.domain_rule_delete", map[string]any{"pattern": pattern})
	return nil
}

func (s *PostgresStore) RecordLogin(ctx context.Context, actorType, email, ip, userAgent string, success bool, reason string) {
	if len(userAgent) > 250 {
		userAgent = userAgent[:250]
	}
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO login_history (actor_type, email, ip, user_agent, success, reason, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, NOW())
	`, actorType, strings.ToLower(strings.TrimSpace(email)), strings.TrimSpace(ip), userAgent, success, reason)
}

func (s *PostgresStore) ListLoginHistory(ctx context.Context, limit int) ([]LoginEvent, error) {
	if limit <= 0 || limit > 300 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, actor_type, email, ip, user_agent, success, reason, created_at
		FROM login_history ORDER BY created_at DESC LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]LoginEvent, 0)
	for rows.Next() {
		var e LoginEvent
		if err := rows.Scan(&e.ID, &e.ActorType, &e.Email, &e.IP, &e.UserAgent, &e.Success, &e.Reason, &e.CreatedAt); err == nil {
			items = append(items, e)
		}
	}
	return items, rows.Err()
}

func (s *PostgresStore) audit(ctx context.Context, actor auth.Identity, action string, detail map[string]any) {
	id := actor.ID
	if id == "" {
		id = actor.Email
	}
	raw, _ := json.Marshal(detail)
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO audit_logs (tenant_id, bot_id, actor_type, actor_id, action, detail, created_at)
		VALUES ('system', '', 'owner', $1, $2, $3::jsonb, NOW())
	`, id, action, string(raw))
}
