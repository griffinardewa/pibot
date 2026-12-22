-- A bot owns a specific linked WhatsApp device, not an arbitrary device for its phone.
ALTER TABLE bots ADD COLUMN IF NOT EXISTS wa_device_jid TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_bots_wa_device_jid_unique
    ON bots (wa_device_jid) WHERE wa_device_jid <> '';
CREATE INDEX IF NOT EXISTS idx_bots_active_restore ON bots (id)
    WHERE status IN ('pairing', 'connected', 'reconnecting');
