CREATE TABLE IF NOT EXISTS broadcast_recipients (
    broadcast_id BIGINT NOT NULL REFERENCES broadcasts(id) ON DELETE CASCADE,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    PRIMARY KEY (broadcast_id, tenant_id)
);
CREATE INDEX IF NOT EXISTS idx_broadcast_recipients_tenant ON broadcast_recipients (tenant_id, broadcast_id DESC);

ALTER TABLE invoices ADD COLUMN IF NOT EXISTS entitlement_applied_at TIMESTAMPTZ;
CREATE TABLE IF NOT EXISTS billing_webhook_events (
 event_id TEXT PRIMARY KEY,
 invoice_id TEXT NOT NULL REFERENCES invoices(id),
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
