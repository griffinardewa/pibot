package billing

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"pibot/shared/core/tenant"
)

var (
	ErrCheckoutInvalid  = errors.New("data pesanan tidak valid")
	ErrVoucherInvalid   = errors.New("voucher tidak tersedia atau telah kedaluwarsa")
	ErrCheckoutConflict = errors.New("kunci pesanan telah digunakan untuk data berbeda")
	ErrWalletBalance    = errors.New("saldo tidak mencukupi")
)

type CheckoutStore struct{ pool *pgxpool.Pool }

func NewCheckoutStore(pool *pgxpool.Pool) *CheckoutStore {
	if pool == nil {
		return nil
	}
	return &CheckoutStore{pool}
}

type PlanItem struct {
	Code            string   `json:"code"`
	Name            string   `json:"name"`
	Price           int64    `json:"price"`
	DurationDays    int      `json:"duration_days"`
	MaxBots         int      `json:"maxBots"`
	MaxGroups       int      `json:"maxGroups"`
	DailyQuota      int      `json:"dailyQuota"`
	AllowedFeatures []string `json:"allowedFeatures"`
}

func (s *CheckoutStore) ListPlans(ctx context.Context) ([]PlanItem, error) {
	rows, err := s.pool.Query(ctx, `SELECT id,name,price_idr,duration_days,max_bots,max_groups,daily_quota,allowed_features FROM plans WHERE is_active ORDER BY sort_order,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []PlanItem{}
	for rows.Next() {
		var plan PlanItem
		var features []byte
		if err = rows.Scan(&plan.Code, &plan.Name, &plan.Price, &plan.DurationDays, &plan.MaxBots, &plan.MaxGroups, &plan.DailyQuota, &features); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(features, &plan.AllowedFeatures); err != nil {
			return nil, err
		}
		items = append(items, plan)
	}
	return items, rows.Err()
}

type OrderInput struct {
	PlanCode       string `json:"planCode"`
	BotID          string `json:"sessionId"`
	Voucher        string `json:"voucher"`
	Note           string `json:"note"`
	IdempotencyKey string `json:"idempotencyKey"`
	PaymentMethod  string `json:"paymentMethod"`
}
type Quote struct {
	PlanCode      string `json:"planCode"`
	PlanName      string `json:"planName"`
	Price         int64  `json:"price"`
	Discount      int64  `json:"discount"`
	Total         int64  `json:"total"`
	DurationDays  int    `json:"durationDays"`
	BonusDays     int    `json:"bonusDays"`
	Voucher       string `json:"voucher,omitempty"`
	WalletBalance int64  `json:"walletBalance"`
}
type Order struct {
	ID            string     `json:"id"`
	PlanCode      string     `json:"plan_code"`
	PlanName      string     `json:"plan_name"`
	BotID         string     `json:"session_id"`
	Price         int64      `json:"price"`
	Discount      int64      `json:"discount"`
	Amount        int64      `json:"amount"`
	Status        string     `json:"status"`
	PaymentMethod string     `json:"payment_method"`
	Voucher       string     `json:"voucher,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	PaidAt        *time.Time `json:"paid_at,omitempty"`
}

func normalizeOrder(input OrderInput) OrderInput {
	input.PlanCode = strings.ToLower(strings.TrimSpace(input.PlanCode))
	input.BotID = strings.TrimSpace(input.BotID)
	input.Voucher = strings.ToUpper(strings.TrimSpace(input.Voucher))
	input.Note = strings.TrimSpace(input.Note)
	input.PaymentMethod = strings.ToLower(strings.TrimSpace(input.PaymentMethod))
	if input.PaymentMethod == "" {
		input.PaymentMethod = "manual"
	}
	return input
}

func (s *CheckoutStore) Quote(ctx context.Context, tenantID string, input OrderInput) (Quote, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Quote{}, err
	}
	defer tx.Rollback(ctx)
	return quoteOrder(ctx, tx, tenantID, normalizeOrder(input), false)
}

func quoteOrder(ctx context.Context, tx pgx.Tx, tenantID string, input OrderInput, lockVoucher bool) (Quote, error) {
	if input.PlanCode == "" || input.PlanCode == "free" || input.BotID == "" || len(input.Note) > 2000 || len(input.IdempotencyKey) > 128 || (input.PaymentMethod != "manual" && input.PaymentMethod != "wallet") {
		return Quote{}, ErrCheckoutInvalid
	}
	var id string
	if err := tx.QueryRow(ctx, `SELECT id FROM bots WHERE tenant_id=$1 AND id=$2`, tenantID, input.BotID).Scan(&id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Quote{}, tenant.ErrNotFound
		}
		return Quote{}, err
	}
	var q Quote
	q.PlanCode = input.PlanCode
	if err := tx.QueryRow(ctx, `SELECT name,price_idr,duration_days FROM plans WHERE id=$1 AND is_active FOR SHARE`, input.PlanCode).Scan(&q.PlanName, &q.Price, &q.DurationDays); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Quote{}, ErrCheckoutInvalid
		}
		return Quote{}, err
	}
	if input.Voucher != "" {
		var kind string
		var value int64
		query := `SELECT discount_type,discount_value FROM promo_codes WHERE code=$1 AND is_active AND (expires_at IS NULL OR expires_at>NOW()) AND (max_uses=0 OR used_count<max_uses)`
		if lockVoucher {
			query += " FOR UPDATE"
		}
		if err := tx.QueryRow(ctx, query, input.Voucher).Scan(&kind, &value); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return Quote{}, ErrVoucherInvalid
			}
			return Quote{}, err
		}
		if value < 0 {
			return Quote{}, ErrVoucherInvalid
		}
		switch kind {
		case "percent":
			q.Discount = (q.Price * min(value, 100)) / 100
		case "fixed":
			q.Discount = min(q.Price, value)
		case "days":
			q.BonusDays = int(min(value, 365))
		default:
			return Quote{}, ErrVoucherInvalid
		}
		q.Voucher = input.Voucher
	}
	q.Total = q.Price - q.Discount
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT balance_idr FROM user_wallets WHERE tenant_id=$1),0)`, tenantID).Scan(&q.WalletBalance); err != nil {
		return Quote{}, err
	}
	return q, nil
}

const orderColumns = `i.id,i.plan_id,COALESCE(p.name,i.plan_id),COALESCE(i.bot_id,''),i.amount_idr,i.discount_idr,i.status,i.payment_method,i.promo_code,i.created_at,i.expires_at,i.paid_at`

func scanOrder(row pgx.Row) (Order, error) {
	var o Order
	err := row.Scan(&o.ID, &o.PlanCode, &o.PlanName, &o.BotID, &o.Price, &o.Discount, &o.Status, &o.PaymentMethod, &o.Voucher, &o.CreatedAt, &o.ExpiresAt, &o.PaidAt)
	o.Amount = o.Price - o.Discount
	if errors.Is(err, pgx.ErrNoRows) {
		err = tenant.ErrNotFound
	}
	return o, err
}

func (s *CheckoutStore) CreateOrder(ctx context.Context, tenantID string, input OrderInput) (Order, error) {
	input = normalizeOrder(input)
	if input.IdempotencyKey == "" {
		input.IdempotencyKey = newInvoiceKey()
	}
	fingerprint := sha256.Sum256([]byte(strings.Join([]string{input.PlanCode, input.BotID, input.Voucher, input.Note, input.PaymentMethod}, "\x00")))
	hash := hex.EncodeToString(fingerprint[:])
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Order{}, err
	}
	defer tx.Rollback(ctx)
	var account string
	if err = tx.QueryRow(ctx, `SELECT id FROM tenants WHERE id=$1 FOR UPDATE`, tenantID).Scan(&account); err != nil {
		return Order{}, err
	}
	var existingID, requestHash string
	err = tx.QueryRow(ctx, `SELECT id,request_hash FROM invoices WHERE tenant_id=$1 AND idempotency_key=$2`, tenantID, input.IdempotencyKey).Scan(&existingID, &requestHash)
	if err == nil {
		if requestHash != hash {
			return Order{}, ErrCheckoutConflict
		}
		return scanOrder(tx.QueryRow(ctx, `SELECT `+orderColumns+` FROM invoices i LEFT JOIN plans p ON p.id=i.plan_id WHERE i.id=$1`, existingID))
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Order{}, err
	}
	q, err := quoteOrder(ctx, tx, tenantID, input, true)
	if err != nil {
		return Order{}, err
	}
	id := "INV-" + strings.ToUpper(newInvoiceKey())
	status := "pending"
	var paidAt *time.Time
	if input.PaymentMethod == "wallet" && q.Total > 0 {
		var balance int64
		err = tx.QueryRow(ctx, `UPDATE user_wallets SET balance_idr=balance_idr-$2,updated_at=NOW() WHERE tenant_id=$1 AND balance_idr>=$2 RETURNING balance_idr`, tenantID, q.Total).Scan(&balance)
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, ErrWalletBalance
		}
		if err != nil {
			return Order{}, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO wallet_ledger(tenant_id,delta_idr,balance_after,reason) VALUES($1,$2,$3,$4)`, tenantID, -q.Total, balance, id); err != nil {
			return Order{}, err
		}
	}
	if q.Total == 0 || input.PaymentMethod == "wallet" {
		status = "paid"
		now := time.Now().UTC()
		paidAt = &now
	}
	if _, err = tx.Exec(ctx, `INSERT INTO invoices(id,tenant_id,plan_id,bot_id,amount_idr,discount_idr,promo_code,status,payment_method,note,paid_at,idempotency_key,request_hash,duration_snapshot_days,bonus_days,promo_reserved,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$16,$9,$10,$11,$12,$13,$14,$15,NOW()+INTERVAL '24 hours')`, id, tenantID, input.PlanCode, input.BotID, q.Price, q.Discount, q.Voucher, status, input.Note, paidAt, input.IdempotencyKey, hash, q.DurationDays, q.BonusDays, q.Voucher != "" && status == "pending", input.PaymentMethod); err != nil {
		return Order{}, err
	}
	if q.Voucher != "" {
		if _, err = tx.Exec(ctx, `UPDATE promo_codes SET used_count=used_count+1 WHERE code=$1`, q.Voucher); err != nil {
			return Order{}, err
		}
	}
	if status == "paid" {
		if err = ApplyInvoiceEntitlement(ctx, tx, id); err != nil {
			return Order{}, err
		}
	}
	if _, err = tx.Exec(ctx, `INSERT INTO audit_logs (tenant_id,bot_id,actor_type,actor_id,action,detail) VALUES ($1,$2,'website',$1,'invoice.create',jsonb_build_object('invoice_id',$3::text,'plan_id',$4::text))`, tenantID, input.BotID, id, input.PlanCode); err != nil {
		return Order{}, err
	}
	item, err := scanOrder(tx.QueryRow(ctx, `SELECT `+orderColumns+` FROM invoices i LEFT JOIN plans p ON p.id=i.plan_id WHERE i.id=$1`, id))
	if err != nil {
		return Order{}, err
	}
	return item, tx.Commit(ctx)
}

func newInvoiceKey() string {
	var bytes [12]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(bytes[:])
}

func (s *CheckoutStore) ListOrders(ctx context.Context, tenantID string) ([]Order, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+orderColumns+` FROM invoices i LEFT JOIN plans p ON p.id=i.plan_id WHERE i.tenant_id=$1 ORDER BY i.created_at DESC LIMIT 100`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Order{}
	for rows.Next() {
		item, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *CheckoutStore) GetOrder(ctx context.Context, tenantID, id string) (Order, error) {
	return scanOrder(s.pool.QueryRow(ctx, `SELECT `+orderColumns+` FROM invoices i LEFT JOIN plans p ON p.id=i.plan_id WHERE i.tenant_id=$1 AND i.id=$2`, tenantID, id))
}

type Subscription struct {
	Status      string     `json:"status"`
	ActiveUntil *time.Time `json:"active_until"`
}

func (s *CheckoutStore) ListSubscriptions(ctx context.Context, tenantID string) (map[string]Subscription, error) {
	rows, err := s.pool.Query(ctx, `SELECT b.id,COALESCE(s.status,'active'),CASE WHEN s.bot_id IS NULL AND t.plan_scope='legacy' THEN t.expires_at ELSE s.active_until END
 FROM bots b JOIN tenants t ON t.id=b.tenant_id LEFT JOIN bot_subscriptions s ON s.bot_id=b.id WHERE b.tenant_id=$1`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := map[string]Subscription{}
	for rows.Next() {
		var id string
		var item Subscription
		if err = rows.Scan(&id, &item.Status, &item.ActiveUntil); err != nil {
			return nil, err
		}
		items[id] = item
	}
	return items, rows.Err()
}
