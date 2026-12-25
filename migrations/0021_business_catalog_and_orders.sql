-- Fase 3: Katalog Produk & Pesanan (Order) UMKM

CREATE TABLE IF NOT EXISTS business_products (
    id          BIGSERIAL PRIMARY KEY,
    bot_id      TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id   TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    sku         TEXT NOT NULL DEFAULT '',
    name        TEXT NOT NULL,
    category    TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    price       BIGINT NOT NULL DEFAULT 0 CHECK (price >= 0),
    stock       INT NOT NULL DEFAULT 0 CHECK (stock >= 0),
    is_preorder BOOLEAN NOT NULL DEFAULT FALSE,
    active      BOOLEAN NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_business_products_bot_active
    ON business_products (bot_id, active, name ASC);
CREATE INDEX IF NOT EXISTS idx_business_products_tenant
    ON business_products (tenant_id);

CREATE TABLE IF NOT EXISTS business_orders (
    id               BIGSERIAL PRIMARY KEY,
    invoice_no       TEXT NOT NULL,
    bot_id           TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id        TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    customer_id      BIGINT REFERENCES business_customers(id) ON DELETE SET NULL,
    customer_name    TEXT NOT NULL DEFAULT '',
    customer_phone   TEXT NOT NULL DEFAULT '',
    status           TEXT NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'awaiting_payment', 'paid', 'shipped', 'completed', 'cancelled')),
    items            JSONB NOT NULL DEFAULT '[]'::jsonb,
    subtotal         BIGINT NOT NULL DEFAULT 0,
    shipping_cost    BIGINT NOT NULL DEFAULT 0,
    discount         BIGINT NOT NULL DEFAULT 0,
    total            BIGINT NOT NULL DEFAULT 0,
    shipping_address TEXT NOT NULL DEFAULT '',
    courier          TEXT NOT NULL DEFAULT '',
    tracking_no      TEXT NOT NULL DEFAULT '',
    notes            TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (bot_id, invoice_no)
);

CREATE INDEX IF NOT EXISTS idx_business_orders_bot_status
    ON business_orders (bot_id, status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_business_orders_tenant
    ON business_orders (tenant_id);
