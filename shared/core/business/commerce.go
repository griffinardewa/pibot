package business

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Product represents a catalog item for a business-mode bot.
type Product struct {
	ID          int64     `json:"id"`
	BotID       string    `json:"bot_id"`
	TenantID    string    `json:"tenant_id"`
	SKU         string    `json:"sku"`
	Name        string    `json:"name"`
	Category    string    `json:"category"`
	Description string    `json:"description"`
	Price       int64     `json:"price"`
	Stock       int       `json:"stock"`
	IsPreorder  bool      `json:"is_preorder"`
	Active      bool      `json:"active"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// OrderItem is a line item snapshot stored inside an order.
type OrderItem struct {
	ProductID int64  `json:"product_id,omitempty"`
	SKU       string `json:"sku,omitempty"`
	Name      string `json:"name"`
	Qty       int    `json:"qty"`
	Price     int64  `json:"price"`
	Subtotal  int64  `json:"subtotal"`
}

// Order represents a customer transaction/invoice.
type Order struct {
	ID              int64       `json:"id"`
	InvoiceNo       string      `json:"invoice_no"`
	BotID           string      `json:"bot_id"`
	TenantID        string      `json:"tenant_id"`
	CustomerID      *int64      `json:"customer_id,omitempty"`
	CustomerName    string      `json:"customer_name"`
	CustomerPhone   string      `json:"customer_phone"`
	Status          string      `json:"status"`
	Items           []OrderItem `json:"items"`
	Subtotal        int64       `json:"subtotal"`
	ShippingCost    int64       `json:"shipping_cost"`
	Discount        int64       `json:"discount"`
	Total           int64       `json:"total"`
	ShippingAddress string      `json:"shipping_address"`
	Courier         string      `json:"courier"`
	TrackingNo      string      `json:"tracking_no"`
	Notes           string      `json:"notes"`
	CreatedAt       time.Time   `json:"created_at"`
	UpdatedAt       time.Time   `json:"updated_at"`
}

// NormalizeOrderStatus returns a valid order status string.
func NormalizeOrderStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "awaiting_payment", "paid", "shipped", "completed", "cancelled":
		return strings.ToLower(strings.TrimSpace(s))
	default:
		return "new"
	}
}

// FormatRupiah formats an integer rupiah amount as "Rp 85.000".
func FormatRupiah(amount int64) string {
	neg := amount < 0
	if neg {
		amount = -amount
	}
	s := strconv.FormatInt(amount, 10)
	var b strings.Builder
	for i, ch := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(ch)
	}
	if neg {
		return "-Rp " + b.String()
	}
	return "Rp " + b.String()
}

// FormatCatalogText formats active products as a clean WhatsApp message.
func FormatCatalogText(businessName string, products []Product) string {
	title := strings.TrimSpace(businessName)
	if title == "" {
		title = "Toko Kami"
	}
	if len(products) == 0 {
		return fmt.Sprintf("*Katalog %s*\nBelum ada produk yang tersedia saat ini.", title)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "*Katalog %s*\n", title)
	limit := len(products)
	if limit > 15 {
		limit = 15
	}
	for i := 0; i < limit; i++ {
		p := products[i]
		status := fmt.Sprintf("Stok: %d", p.Stock)
		if p.IsPreorder {
			status = "Pre-Order"
		} else if p.Stock <= 0 {
			status = "Habis"
		}
		skuPart := ""
		if strings.TrimSpace(p.SKU) != "" {
			skuPart = fmt.Sprintf("[%s] ", strings.ToUpper(strings.TrimSpace(p.SKU)))
		}
		fmt.Fprintf(&b, "\n%d. %s*%s*\n   %s · %s", i+1, skuPart, p.Name, FormatRupiah(p.Price), status)
	}
	if len(products) > limit {
		fmt.Fprintf(&b, "\n\n...dan %d produk lainnya.", len(products)-limit)
	}
	b.WriteString("\n\nKetik `order <KODE> <jumlah>` untuk memesan, atau `cari <nama>` untuk mencari produk.")
	return b.String()
}

// ParseOrderCommand parses "order <SKU> [qty]" and returns sku, qty, ok.
func ParseOrderCommand(text string) (sku string, qty int, ok bool) {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) < 2 {
		return "", 0, false
	}
	cmd := strings.ToLower(fields[0])
	if cmd != "order" && cmd != "pesan" && cmd != "beli" {
		return "", 0, false
	}
	sku = strings.ToUpper(strings.TrimSpace(fields[1]))
	if sku == "" {
		return "", 0, false
	}
	qty = 1
	if len(fields) >= 3 {
		if n, err := strconv.Atoi(fields[2]); err == nil && n > 0 && n <= 999 {
			qty = n
		}
	}
	return sku, qty, true
}

// ErrOutOfStock is returned when an order quantity exceeds available non-preorder stock.
var ErrOutOfStock = errors.New("stok produk tidak mencukupi")

func isPaidOrderStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "paid", "shipped", "completed":
		return true
	default:
		return false
	}
}

// FormatOrderConfirmation builds a WhatsApp invoice confirmation reply.
func FormatOrderConfirmation(o Order) string {
	return FormatOrderConfirmationWithPayment(o, nil)
}

// FormatOrderConfirmationWithPayment builds a WhatsApp invoice confirmation including optional payment info.
func FormatOrderConfirmationWithPayment(o Order, paymentInfo map[string]any) string {
	var b strings.Builder
	fmt.Fprintf(&b, "*Pesanan Diterima (%s)*\n", o.InvoiceNo)
	for _, it := range o.Items {
		fmt.Fprintf(&b, "- %s x%d = %s\n", it.Name, it.Qty, FormatRupiah(it.Subtotal))
	}
	fmt.Fprintf(&b, "\n*Total: %s*", FormatRupiah(o.Total))
	if payText := formatPaymentInfo(paymentInfo); payText != "" {
		b.WriteString("\n\n*Informasi Pembayaran*\n")
		b.WriteString(payText)
	}
	b.WriteString("\n\nSilakan lanjutkan pembayaran dan kirim bukti transfer di chat ini, atau ketik `admin` untuk bantuan CS.")
	return b.String()
}

func formatPaymentInfo(info map[string]any) string {
	if len(info) == 0 {
		return ""
	}
	var lines []string
	for _, key := range []string{"bank", "account_number", "account_name", "qris", "notes", "instructions"} {
		if raw, ok := info[key]; ok {
			val := strings.TrimSpace(fmt.Sprint(raw))
			if val == "" || val == "<nil>" {
				continue
			}
			switch key {
			case "bank":
				lines = append(lines, "Bank/E-Wallet: "+val)
			case "account_number":
				lines = append(lines, "No. Rekening: "+val)
			case "account_name":
				lines = append(lines, "Atas Nama: "+val)
			case "qris":
				lines = append(lines, "QRIS: "+val)
			default:
				lines = append(lines, val)
			}
		}
	}
	if len(lines) == 0 {
		for k, raw := range info {
			val := strings.TrimSpace(fmt.Sprint(raw))
			if val != "" && val != "<nil>" {
				lines = append(lines, fmt.Sprintf("%s: %s", k, val))
			}
		}
	}
	return strings.Join(lines, "\n")
}

func generateInvoiceNo(now time.Time) string {
	var buf [2]byte
	_, _ = rand.Read(buf[:])
	return fmt.Sprintf("INV-%s-%s", now.UTC().Format("20060102"), strings.ToUpper(hex.EncodeToString(buf[:])))
}

// ListProducts returns products for one bot, optionally filtered by query and activeOnly.
func (s *Store) ListProducts(ctx context.Context, tenantID, botID, query string, activeOnly bool) ([]Product, error) {
	if s == nil {
		return []Product{}, nil
	}
	qLike := "%" + strings.ToLower(strings.TrimSpace(query)) + "%"
	rows, err := s.pool.Query(ctx, `
		SELECT id, bot_id, tenant_id, sku, name, category, description, price, stock, is_preorder, active, created_at, updated_at
		FROM business_products
		WHERE tenant_id = $1 AND bot_id = $2
		  AND ($3 = FALSE OR active = TRUE)
		  AND ($4 = '%%' OR LOWER(name) LIKE $4 OR LOWER(sku) LIKE $4 OR LOWER(category) LIKE $4)
		ORDER BY active DESC, name ASC`, tenantID, botID, activeOnly, qLike)
	if err != nil {
		return nil, fmt.Errorf("list products: %w", err)
	}
	defer rows.Close()
	out := make([]Product, 0)
	for rows.Next() {
		var p Product
		if err := rows.Scan(&p.ID, &p.BotID, &p.TenantID, &p.SKU, &p.Name, &p.Category, &p.Description, &p.Price, &p.Stock, &p.IsPreorder, &p.Active, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan product: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) FindProductBySKU(ctx context.Context, tenantID, botID, sku string) (Product, error) {
	if s == nil {
		return Product{}, ErrNotFound
	}
	var p Product
	err := s.pool.QueryRow(ctx, `
		SELECT id, bot_id, tenant_id, sku, name, category, description, price, stock, is_preorder, active, created_at, updated_at
		FROM business_products
		WHERE tenant_id = $1 AND bot_id = $2 AND active = TRUE AND UPPER(sku) = UPPER($3)
		LIMIT 1`, tenantID, botID, strings.TrimSpace(sku),
	).Scan(&p.ID, &p.BotID, &p.TenantID, &p.SKU, &p.Name, &p.Category, &p.Description, &p.Price, &p.Stock, &p.IsPreorder, &p.Active, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Product{}, ErrNotFound
	}
	return p, err
}

func (s *Store) CreateProduct(ctx context.Context, p Product) (Product, error) {
	if s == nil {
		return Product{}, ErrNotFound
	}
	if p.Price < 0 {
		p.Price = 0
	}
	if p.Stock < 0 {
		p.Stock = 0
	}
	now := time.Now().UTC()
	err := s.pool.QueryRow(ctx, `
		INSERT INTO business_products (bot_id, tenant_id, sku, name, category, description, price, stock, is_preorder, active, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$11)
		RETURNING id, created_at, updated_at`,
		p.BotID, p.TenantID, strings.ToUpper(strings.TrimSpace(p.SKU)), strings.TrimSpace(p.Name),
		strings.TrimSpace(p.Category), strings.TrimSpace(p.Description), p.Price, p.Stock, p.IsPreorder, p.Active, now,
	).Scan(&p.ID, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return Product{}, fmt.Errorf("create product: %w", err)
	}
	p.SKU = strings.ToUpper(strings.TrimSpace(p.SKU))
	return p, nil
}

func (s *Store) UpdateProduct(ctx context.Context, p Product) (Product, error) {
	if s == nil {
		return Product{}, ErrNotFound
	}
	if p.Price < 0 {
		p.Price = 0
	}
	if p.Stock < 0 {
		p.Stock = 0
	}
	now := time.Now().UTC()
	p.SKU = strings.ToUpper(strings.TrimSpace(p.SKU))
	err := s.pool.QueryRow(ctx, `
		UPDATE business_products
		SET sku = $4, name = $5, category = $6, description = $7, price = $8, stock = $9, is_preorder = $10, active = $11, updated_at = $12
		WHERE id = $1 AND tenant_id = $2 AND bot_id = $3
		RETURNING created_at, updated_at`,
		p.ID, p.TenantID, p.BotID, p.SKU, strings.TrimSpace(p.Name),
		strings.TrimSpace(p.Category), strings.TrimSpace(p.Description), p.Price, p.Stock, p.IsPreorder, p.Active, now,
	).Scan(&p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Product{}, ErrNotFound
	}
	if err != nil {
		return Product{}, fmt.Errorf("update product: %w", err)
	}
	return p, nil
}

func (s *Store) DeleteProduct(ctx context.Context, tenantID, botID string, id int64) error {
	if s == nil {
		return ErrNotFound
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM business_products WHERE id = $1 AND tenant_id = $2 AND bot_id = $3`, id, tenantID, botID)
	if err != nil {
		return fmt.Errorf("delete product: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListOrders(ctx context.Context, tenantID, botID, status string, limit int) ([]Order, error) {
	if s == nil {
		return []Order{}, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	status = strings.ToLower(strings.TrimSpace(status))
	rows, err := s.pool.Query(ctx, `
		SELECT id, invoice_no, bot_id, tenant_id, customer_id, customer_name, customer_phone,
		       status, items, subtotal, shipping_cost, discount, total, shipping_address,
		       courier, tracking_no, notes, created_at, updated_at
		FROM business_orders
		WHERE tenant_id = $1 AND bot_id = $2
		  AND ($3 = '' OR $3 = 'all' OR status = $3)
		ORDER BY created_at DESC
		LIMIT $4`, tenantID, botID, status, limit)
	if err != nil {
		return nil, fmt.Errorf("list orders: %w", err)
	}
	defer rows.Close()
	out := make([]Order, 0)
	for rows.Next() {
		var o Order
		var itemsRaw []byte
		if err := rows.Scan(
			&o.ID, &o.InvoiceNo, &o.BotID, &o.TenantID, &o.CustomerID, &o.CustomerName, &o.CustomerPhone,
			&o.Status, &itemsRaw, &o.Subtotal, &o.ShippingCost, &o.Discount, &o.Total, &o.ShippingAddress,
			&o.Courier, &o.TrackingNo, &o.Notes, &o.CreatedAt, &o.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan order: %w", err)
		}
		o.Items = []OrderItem{}
		if len(itemsRaw) > 0 {
			_ = json.Unmarshal(itemsRaw, &o.Items)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Store) CreateOrder(ctx context.Context, o Order) (Order, error) {
	if s == nil {
		return Order{}, ErrNotFound
	}
	now := time.Now().UTC()
	if strings.TrimSpace(o.InvoiceNo) == "" {
		o.InvoiceNo = generateInvoiceNo(now)
	}
	o.Status = NormalizeOrderStatus(o.Status)
	var subtotal int64
	for i := range o.Items {
		if o.Items[i].Qty <= 0 {
			o.Items[i].Qty = 1
		}
		if o.Items[i].Price < 0 {
			o.Items[i].Price = 0
		}
		o.Items[i].Subtotal = o.Items[i].Price * int64(o.Items[i].Qty)
		subtotal += o.Items[i].Subtotal
	}
	o.Subtotal = subtotal
	o.Total = max(0, subtotal+o.ShippingCost-o.Discount)
	itemsJSON, _ := json.Marshal(o.Items)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Order{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Validate and atomically decrement stock for non-preorder catalog items.
	for _, it := range o.Items {
		if it.ProductID <= 0 {
			continue
		}
		tag, err := tx.Exec(ctx, `
			UPDATE business_products
			SET stock = CASE WHEN is_preorder THEN stock ELSE stock - $2 END,
			    updated_at = NOW()
			WHERE id = $1 AND tenant_id = $3 AND bot_id = $4 AND active = TRUE
			  AND (is_preorder = TRUE OR stock >= $2)`,
			it.ProductID, it.Qty, o.TenantID, o.BotID,
		)
		if err != nil {
			return Order{}, fmt.Errorf("reserve stock: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return Order{}, ErrOutOfStock
		}
	}

	err = tx.QueryRow(ctx, `
		INSERT INTO business_orders (
			invoice_no, bot_id, tenant_id, customer_id, customer_name, customer_phone,
			status, items, subtotal, shipping_cost, discount, total, shipping_address,
			courier, tracking_no, notes, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$17)
		RETURNING id, created_at, updated_at`,
		o.InvoiceNo, o.BotID, o.TenantID, o.CustomerID, strings.TrimSpace(o.CustomerName), strings.TrimSpace(o.CustomerPhone),
		o.Status, itemsJSON, o.Subtotal, o.ShippingCost, o.Discount, o.Total, strings.TrimSpace(o.ShippingAddress),
		strings.TrimSpace(o.Courier), strings.TrimSpace(o.TrackingNo), strings.TrimSpace(o.Notes), now,
	).Scan(&o.ID, &o.CreatedAt, &o.UpdatedAt)
	if err != nil {
		return Order{}, fmt.Errorf("create order: %w", err)
	}
	if isPaidOrderStatus(o.Status) && o.CustomerID != nil && *o.CustomerID > 0 {
		if _, err := tx.Exec(ctx, `
			UPDATE business_customers
			SET total_orders = total_orders + 1, total_spent = total_spent + $2, updated_at = NOW()
			WHERE id = $1 AND tenant_id = $3 AND bot_id = $4`, *o.CustomerID, o.Total, o.TenantID, o.BotID); err != nil {
			return Order{}, fmt.Errorf("update customer stats: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Order{}, err
	}
	return o, nil
}

func (s *Store) UpdateOrder(ctx context.Context, tenantID, botID string, id int64, status, courier, trackingNo, notes string) (Order, error) {
	if s == nil {
		return Order{}, ErrNotFound
	}
	status = NormalizeOrderStatus(status)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Order{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prevStatus string
	var prevCustomerID *int64
	var prevTotal int64
	var prevItemsRaw []byte
	err = tx.QueryRow(ctx, `
		SELECT status, customer_id, total, items
		FROM business_orders
		WHERE id = $1 AND tenant_id = $2 AND bot_id = $3
		FOR UPDATE`, id, tenantID, botID,
	).Scan(&prevStatus, &prevCustomerID, &prevTotal, &prevItemsRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, fmt.Errorf("lock order: %w", err)
	}

	var o Order
	var itemsRaw []byte
	err = tx.QueryRow(ctx, `
		UPDATE business_orders
		SET status = $4, courier = $5, tracking_no = $6, notes = $7, updated_at = NOW()
		WHERE id = $1 AND tenant_id = $2 AND bot_id = $3
		RETURNING id, invoice_no, bot_id, tenant_id, customer_id, customer_name, customer_phone,
		          status, items, subtotal, shipping_cost, discount, total, shipping_address,
		          courier, tracking_no, notes, created_at, updated_at`,
		id, tenantID, botID, status, strings.TrimSpace(courier), strings.TrimSpace(trackingNo), strings.TrimSpace(notes),
	).Scan(
		&o.ID, &o.InvoiceNo, &o.BotID, &o.TenantID, &o.CustomerID, &o.CustomerName, &o.CustomerPhone,
		&o.Status, &itemsRaw, &o.Subtotal, &o.ShippingCost, &o.Discount, &o.Total, &o.ShippingAddress,
		&o.Courier, &o.TrackingNo, &o.Notes, &o.CreatedAt, &o.UpdatedAt,
	)
	if err != nil {
		return Order{}, fmt.Errorf("update order: %w", err)
	}
	o.Items = []OrderItem{}
	if len(itemsRaw) > 0 {
		_ = json.Unmarshal(itemsRaw, &o.Items)
	}

	wasPaid := isPaidOrderStatus(prevStatus)
	nowPaid := isPaidOrderStatus(status)
	if prevCustomerID != nil && *prevCustomerID > 0 {
		if !wasPaid && nowPaid {
			if _, err := tx.Exec(ctx, `
				UPDATE business_customers
				SET total_orders = total_orders + 1, total_spent = total_spent + $2, updated_at = NOW()
				WHERE id = $1 AND tenant_id = $3 AND bot_id = $4`, *prevCustomerID, prevTotal, tenantID, botID); err != nil {
				return Order{}, fmt.Errorf("increment customer stats: %w", err)
			}
		} else if wasPaid && status == "cancelled" {
			if _, err := tx.Exec(ctx, `
				UPDATE business_customers
				SET total_orders = GREATEST(0, total_orders - 1), total_spent = GREATEST(0, total_spent - $2), updated_at = NOW()
				WHERE id = $1 AND tenant_id = $3 AND bot_id = $4`, *prevCustomerID, prevTotal, tenantID, botID); err != nil {
				return Order{}, fmt.Errorf("decrement customer stats: %w", err)
			}
		}
	}
	// Restore non-preorder stock once when transitioning to cancelled.
	if prevStatus != "cancelled" && status == "cancelled" {
		for _, it := range o.Items {
			if it.ProductID <= 0 || it.Qty <= 0 {
				continue
			}
			if _, err := tx.Exec(ctx, `
				UPDATE business_products
				SET stock = CASE WHEN is_preorder THEN stock ELSE stock + $2 END,
				    updated_at = NOW()
				WHERE id = $1 AND tenant_id = $3 AND bot_id = $4`,
				it.ProductID, it.Qty, tenantID, botID,
			); err != nil {
				return Order{}, fmt.Errorf("restore stock: %w", err)
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return Order{}, err
	}
	return o, nil
}
