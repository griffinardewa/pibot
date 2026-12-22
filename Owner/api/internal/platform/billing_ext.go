package platform

import (
	"context"
	"strings"
	"time"

	"pibot/owner/api/internal/auth"
)

// Wallet represents a tenant's prepaid balance.
type Wallet struct {
	TenantID   string    `json:"tenant_id"`
	BalanceIDR int64     `json:"balance_idr"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// WalletLedgerEntry records a single credit/debit mutation on a wallet.
type WalletLedgerEntry struct {
	ID           int64     `json:"id"`
	TenantID     string    `json:"tenant_id"`
	DeltaIDR     int64     `json:"delta_idr"`
	BalanceAfter int64     `json:"balance_after"`
	Reason       string    `json:"reason"`
	CreatedAt    time.Time `json:"created_at"`
}

// ReferralCode tracks an affiliate code owned by a tenant.
type ReferralCode struct {
	Code          string    `json:"code"`
	OwnerTenantID string    `json:"owner_tenant_id"`
	CommissionPct int       `json:"commission_pct"`
	UsesCount     int       `json:"uses_count"`
	EarnedIDR     int64     `json:"earned_idr"`
	IsActive      bool      `json:"is_active"`
	CreatedAt     time.Time `json:"created_at"`
}

// TenantAddon grants extra bot slots or daily quota to a tenant.
type TenantAddon struct {
	ID        int64      `json:"id"`
	TenantID  string     `json:"tenant_id"`
	AddonType string     `json:"addon_type"` // 'extra_bot' | 'extra_quota'
	Qty       int        `json:"qty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

// InvoiceRefund records a refund/dispute against an invoice.
type InvoiceRefund struct {
	ID          int64     `json:"id"`
	InvoiceID   string    `json:"invoice_id"`
	AmountIDR   int64     `json:"amount_idr"`
	Reason      string    `json:"reason"`
	ProcessedBy string    `json:"processed_by"`
	CreatedAt   time.Time `json:"created_at"`
}

// EnsureBillingExtSchema idempotently creates Fase 5 monetization tables.
func (s *PostgresStore) EnsureBillingExtSchema(ctx context.Context) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS user_wallets (
    tenant_id   TEXT PRIMARY KEY,
    balance_idr BIGINT NOT NULL DEFAULT 0,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE TABLE IF NOT EXISTS wallet_ledger (
    id            BIGSERIAL PRIMARY KEY,
    tenant_id     TEXT NOT NULL,
    delta_idr     BIGINT NOT NULL,
    balance_after BIGINT NOT NULL,
    reason        TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_wallet_ledger_tenant ON wallet_ledger (tenant_id, created_at DESC);

CREATE TABLE IF NOT EXISTS referral_codes (
    code            TEXT PRIMARY KEY,
    owner_tenant_id TEXT NOT NULL,
    commission_pct  INT NOT NULL DEFAULT 10,
    uses_count      INT NOT NULL DEFAULT 0,
    earned_idr      BIGINT NOT NULL DEFAULT 0,
    is_active       BOOLEAN NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS tenant_addons (
    id         BIGSERIAL PRIMARY KEY,
    tenant_id  TEXT NOT NULL,
    addon_type TEXT NOT NULL DEFAULT 'extra_bot',
    qty        INT NOT NULL DEFAULT 1,
    expires_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS invoice_refunds (
    id           BIGSERIAL PRIMARY KEY,
    invoice_id   TEXT NOT NULL,
    amount_idr   BIGINT NOT NULL DEFAULT 0,
    reason       TEXT NOT NULL DEFAULT '',
    processed_by TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);`
	_, err := s.pool.Exec(ctx, ddl)
	return err
}

func (s *PostgresStore) ListWallets(ctx context.Context) ([]Wallet, error) {
	rows, err := s.pool.Query(ctx, `SELECT tenant_id, balance_idr, updated_at FROM user_wallets ORDER BY balance_idr DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Wallet, 0)
	for rows.Next() {
		var w Wallet
		if err := rows.Scan(&w.TenantID, &w.BalanceIDR, &w.UpdatedAt); err == nil {
			items = append(items, w)
		}
	}
	return items, rows.Err()
}

func (s *PostgresStore) AdjustWallet(ctx context.Context, actor auth.Identity, tenantID string, deltaIDR int64, reason string) (Wallet, error) {
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == "" || deltaIDR == 0 {
		return Wallet{}, ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Wallet{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var w Wallet
	err = tx.QueryRow(ctx, `
		INSERT INTO user_wallets (tenant_id, balance_idr, updated_at)
		VALUES ($1, GREATEST(0, $2), NOW())
		ON CONFLICT (tenant_id) DO UPDATE
		SET balance_idr = user_wallets.balance_idr + $2, updated_at = NOW()
		RETURNING tenant_id, balance_idr, updated_at
	`, tenantID, deltaIDR).Scan(&w.TenantID, &w.BalanceIDR, &w.UpdatedAt)
	if err != nil {
		return Wallet{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO wallet_ledger (tenant_id, delta_idr, balance_after, reason, created_at)
		VALUES ($1, $2, $3, $4, NOW())
	`, tenantID, deltaIDR, w.BalanceIDR, strings.TrimSpace(reason)); err != nil {
		return Wallet{}, err
	}
	if err := audit(ctx, tx, actor, "owner.wallet.adjust", map[string]any{"tenant_id": tenantID, "delta_idr": deltaIDR, "reason": reason}); err != nil {
		return Wallet{}, err
	}
	return w, tx.Commit(ctx)
}

func (s *PostgresStore) ListReferrals(ctx context.Context) ([]ReferralCode, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT code, owner_tenant_id, commission_pct, uses_count, earned_idr, is_active, created_at
		FROM referral_codes ORDER BY created_at DESC LIMIT 100
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ReferralCode, 0)
	for rows.Next() {
		var r ReferralCode
		if err := rows.Scan(&r.Code, &r.OwnerTenantID, &r.CommissionPct, &r.UsesCount, &r.EarnedIDR, &r.IsActive, &r.CreatedAt); err == nil {
			items = append(items, r)
		}
	}
	return items, rows.Err()
}

func (s *PostgresStore) UpsertReferral(ctx context.Context, actor auth.Identity, r ReferralCode) error {
	r.Code = strings.ToUpper(strings.TrimSpace(r.Code))
	r.OwnerTenantID = strings.TrimSpace(r.OwnerTenantID)
	if r.Code == "" || r.OwnerTenantID == "" {
		return ErrInvalidInput
	}
	if r.CommissionPct < 0 || r.CommissionPct > 100 {
		r.CommissionPct = 10
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
		INSERT INTO referral_codes (code, owner_tenant_id, commission_pct, is_active, created_at)
		VALUES ($1, $2, $3, $4, NOW())
		ON CONFLICT (code) DO UPDATE SET commission_pct = EXCLUDED.commission_pct, is_active = EXCLUDED.is_active
	`, r.Code, r.OwnerTenantID, r.CommissionPct, r.IsActive); err != nil {
		return err
	}
	if err := audit(ctx, tx, actor, "owner.referral.upsert", map[string]any{"code": r.Code}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) ListAddons(ctx context.Context) ([]TenantAddon, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, tenant_id, addon_type, qty, expires_at, created_at
		FROM tenant_addons ORDER BY created_at DESC LIMIT 100
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]TenantAddon, 0)
	for rows.Next() {
		var a TenantAddon
		if err := rows.Scan(&a.ID, &a.TenantID, &a.AddonType, &a.Qty, &a.ExpiresAt, &a.CreatedAt); err == nil {
			items = append(items, a)
		}
	}
	return items, rows.Err()
}

func (s *PostgresStore) GrantAddon(ctx context.Context, actor auth.Identity, tenantID, addonType string, qty int) error {
	tenantID = strings.TrimSpace(tenantID)
	addonType = strings.ToLower(strings.TrimSpace(addonType))
	if tenantID == "" || qty <= 0 || (addonType != "extra_bot" && addonType != "extra_quota") {
		return ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
		INSERT INTO tenant_addons (tenant_id, addon_type, qty, created_at)
		VALUES ($1, $2, $3, NOW())
	`, tenantID, addonType, qty); err != nil {
		return err
	}
	if err := audit(ctx, tx, actor, "owner.addon.grant", map[string]any{"tenant_id": tenantID, "type": addonType, "qty": qty}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) ListRefunds(ctx context.Context) ([]InvoiceRefund, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, invoice_id, amount_idr, reason, processed_by, created_at
		FROM invoice_refunds ORDER BY created_at DESC LIMIT 100
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]InvoiceRefund, 0)
	for rows.Next() {
		var rf InvoiceRefund
		if err := rows.Scan(&rf.ID, &rf.InvoiceID, &rf.AmountIDR, &rf.Reason, &rf.ProcessedBy, &rf.CreatedAt); err == nil {
			items = append(items, rf)
		}
	}
	return items, rows.Err()
}

func (s *PostgresStore) CreateRefund(ctx context.Context, actor auth.Identity, invoiceID string, amountIDR int64, reason string) error {
	invoiceID = strings.TrimSpace(invoiceID)
	if invoiceID == "" || amountIDR <= 0 {
		return ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
		INSERT INTO invoice_refunds (invoice_id, amount_idr, reason, processed_by, created_at)
		VALUES ($1, $2, $3, $4, NOW())
	`, invoiceID, amountIDR, strings.TrimSpace(reason), actorID(actor)); err != nil {
		return err
	}
	if err := audit(ctx, tx, actor, "owner.invoice.refund", map[string]any{"invoice_id": invoiceID, "amount_idr": amountIDR}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
