package session

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	sharedbot "pibot/shared/core/bot"
	"pibot/shared/core/tenant"
)

// Match bare, device-suffixed and agent-suffixed IDs. Only matching IDs
// are read here. Device data is loaded by sqlstore for the selected ID.
const deviceUserExpr = `split_part(split_part(split_part(jid, '@', 1), ':', 1), '.', 1)`

// Install the cache inside initial Device.Save, before pairing completion becomes
// visible to WhatsApp event handlers. Replacing stores on a live client would race.
type pairingDeviceStore struct {
	inner store.DeviceContainer
	db *sql.DB
	session *managedSession
}

func (p *pairingDeviceStore) PutDevice(ctx context.Context, device *store.Device) error {
	if device.ID==nil { return p.inner.PutDevice(ctx,device) }
	if p.session.ctx.Err()!=nil { return context.Canceled }
	var claimed bool
	if err:=p.db.QueryRowContext(ctx,`SELECT EXISTS(SELECT 1 FROM bots WHERE wa_jid=$1 AND id<>$2)`,device.ID.ToNonAD().String(),p.session.botID).Scan(&claimed);err!=nil{return err}
	if claimed { return tenant.ErrTenantMismatch }
	if err:=p.inner.PutDevice(ctx,device);err!=nil{return err}
	if p.session.ctx.Err()!=nil { return context.Canceled }
	if cache:=attachCachedStore(ctx,p.db,device,false);cache!=nil {
		p.session.cachedStore.Store(cache)
		if p.session.ctx.Err()!=nil { cache.Abandon(); return context.Canceled }
	}
	return nil
}

func (p *pairingDeviceStore) DeleteDevice(ctx context.Context,device *store.Device) error {
	return p.inner.DeleteDevice(ctx,device)
}

func EnsureDeviceIndex(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_pibot_device_user
        ON whatsmeow_device (`+deviceUserExpr+`)`)
	return err
}

// Backfill only unambiguous legacy bindings. Current connections always persist the exact JID.
func BackfillDeviceBindings(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `UPDATE bots b SET wa_device_jid=matches.device_jid
		FROM (SELECT b.id, MIN(d.jid) AS device_jid FROM bots b JOIN whatsmeow_device d
		ON (split_part(split_part(split_part(d.jid,'@',1),':',1),'.',1)||'@'||split_part(d.jid,'@',2))=b.wa_jid
		WHERE b.wa_device_jid='' AND b.wa_jid<>'' GROUP BY b.id HAVING COUNT(*)=1) matches
		WHERE b.id=matches.id AND b.wa_device_jid=''`)
	return err
}

func (m *Manager) deviceIDs(ctx context.Context, target types.JID) ([]types.JID, error) {
	if target.User == "" {
		return nil, nil
	}
	rows, err := m.sqlDB.QueryContext(ctx, `SELECT jid FROM whatsmeow_device WHERE `+deviceUserExpr+` = $1`, target.User)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []types.JID
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		id, err := types.ParseJID(raw)
		if err == nil && id.User == target.User && id.Server == target.Server {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}

var errAmbiguousDevice = errors.New("lebih dari satu device tersimpan untuk nomor ini; tautkan ulang bot")

func legacyDeviceID(ids []types.JID) (types.JID, error) {
	if len(ids) > 1 {
		return types.EmptyJID, errAmbiguousDevice
	}
	if len(ids) == 0 {
		return types.EmptyJID, nil
	}
	return ids[0], nil
}

func (m *Manager) resolveDeviceStore(ctx context.Context, b tenant.Bot) (*store.Device, error) {
	if b.WAJID == "" {
		return nil, nil
	}
	jid, err := types.ParseJID(b.WAJID)
	if err != nil {
		return nil, fmt.Errorf("parse stored device ID: %w", err)
	}
	if b.DeviceJID != "" {
		exact, err := types.ParseJID(b.DeviceJID)
		if err != nil || exact.IsEmpty() || exact.ToNonAD() != jid.ToNonAD() {
			return nil, tenant.ErrTenantMismatch
		}
		return m.container.GetDevice(ctx, exact)
	}
	if jid.Device == 0 {
		ids, err := m.deviceIDs(ctx, jid)
		if err != nil {
			return nil, fmt.Errorf("find device IDs: %w", err)
		}
		jid, err = legacyDeviceID(ids)
		if err != nil || jid.IsEmpty() {
			return nil, err
		}
	}
	return m.container.GetDevice(ctx, jid)
}

// Delete a single detached device under the same account lock used when binding it.
func (m *Manager) deleteUnownedDevice(ctx context.Context, jid types.JID) error {
	if m.sqlDB == nil || jid.IsEmpty() {
		return nil
	}
	bare := jid.ToNonAD().String()
	tx, err := m.sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, bare); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM whatsmeow_device d WHERE d.jid=$1 AND NOT EXISTS (
		SELECT 1 FROM bots b WHERE b.wa_device_jid=$1 OR (b.wa_device_jid='' AND b.wa_jid=$2))`, jid.String(), bare); err != nil {
		return err
	}
	return tx.Commit()
}

func (m *Manager) logoutBot(ctx context.Context, cmd sharedbot.Event) error {
	// A broadcast control command must never delete keys owned by a different engine.
	if ms := m.current(cmd.BotID); ms != nil {
		if ms.tenantID != cmd.TenantID {
			return tenant.ErrTenantMismatch
		}
		client := ms.svc.Client()
		device := client.Store.ID
		if device != nil && cmd.DeviceJID != "" && device.String() != cmd.DeviceJID {
			return ErrSessionBusy // delayed logout for a previously linked device
		}
		if device != nil && cmd.WAJID != "" && device.ToNonAD().String() != tenant.NormalizeWAJID(cmd.WAJID) {
			return ErrSessionBusy
		}
		if client.IsConnected() && device != nil {
			if err := client.Logout(ctx); err != nil {
				log.Printf("session %s: logout failed during cleanup: %v", cmd.BotID, err)
			}
		}
		m.stopBot(ctx, cmd.BotID)
		if device != nil {
			return m.deleteUnownedDevice(ctx, *device)
		}
		return nil
	}
	// For an offline bot, only the holder of a temporary lease can clean its exact old device.
	if cmd.DeviceJID == "" || cmd.TenantID == "" {
		return nil
	}
	jid, err := types.ParseJID(cmd.DeviceJID)
	if err != nil {
		return fmt.Errorf("parse WhatsApp JID for device cleanup: %w", err)
	}
	if jid.ToNonAD().String() != tenant.NormalizeWAJID(cmd.WAJID) {
		return tenant.ErrTenantMismatch
	}
	token, ok, err := m.lease.Acquire(ctx, cmd.BotID, m.cfg.InstanceID, m.leaseTTL)
	if err != nil || !ok {
		return err
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = m.lease.Release(releaseCtx, cmd.BotID, token)
	}()
	return m.deleteUnownedDevice(ctx, jid)
}
