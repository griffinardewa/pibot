package session

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	sharedbot "pibot/shared/core/bot"
)

type pairingClient interface {
	GetQRChannel(context.Context) (<-chan whatsmeow.QRChannelItem, error)
	ConnectContext(context.Context) error
	PairPhone(context.Context, string, bool, whatsmeow.PairClientType, string) (string, error)
}

type pairRequest struct {
	phone   string
	direct  chan<- pairDirectResult
	release func()
}

// PairDirect waits only for the first usable code. The session then outlives
// the HTTP request so the user can scan the code and confirm the link.
func (m *Manager) PairDirect(ctx context.Context, tenantID, botID, phone string) (string, error) {
	if tenantID == "" || botID == "" {
		return "", errors.New("tenant_id and bot_id are required")
	}
	result := make(chan pairDirectResult, 1)
	ms, err := m.start(ctx, tenantID, botID, true, phone, false, result)
	if err != nil {
		return "", err
	}
	select {
	case res := <-result:
		return res.text, res.err
	case <-ms.ctx.Done():
		return "", context.Canceled
	case <-ctx.Done():
		// No caller remains to use this code. Never cancel a replacement
		// session or a link that completed in the meantime.
		go m.abortPending(ms, "request_cancelled")
		return "", ctx.Err()
	}
}

func (m *Manager) abortPending(ms *managedSession, reason string) {
	unlock, err := m.lockBot(ms.ctx, ms.botID)
	if err != nil {
		return
	}
	defer unlock()
	if m.current(ms.botID) == ms && ms.ctx.Err() == nil && ms.pairing.Load() {
		m.failLocked(ms, reason)
	}
}

func (m *Manager) runPairing(ms *managedSession, req *pairRequest) {
	defer req.release()
	client := m.pairingClient(ms.svc)
	// ConnectContext owns the lifetime of a successful socket. Disarm the
	// setup deadline after the first code instead of cancelling the socket.
	ctx, cancel := context.WithCancel(ms.ctx)
	setup := time.AfterFunc(25*time.Second, cancel)
	defer setup.Stop()
	defer func() {
		if ms.ctx.Err() != nil {
			cancel()
		}
	}()
	var once sync.Once
	respond := func(text string, err error) {
		once.Do(func() {
			setup.Stop()
			req.release()
			if req.direct != nil {
				req.direct <- pairDirectResult{text: text, err: err}
			}
		})
	}
	fail := func(reason string, err error) {
		if err == nil {
			err = errors.New(reason)
		}
		respond("", err)
		if ms.ctx.Err() == nil {
			log.Printf("session %s: pairing failed (%s)", ms.botID, reason)
			m.abortPending(ms, reason)
		}
	}
	qr, err := client.GetQRChannel(ctx)
	if err != nil {
		fail("qr_unavailable", err)
		return
	}
	if err = client.ConnectContext(ctx); err != nil {
		fail("connect_failed", err)
		return
	}

	maxWait := time.NewTimer(4 * time.Minute)
	defer maxWait.Stop()
	requested := false
	for {
		select {
		case <-ctx.Done():
			fail("pairing_cancelled", ctx.Err())
			return
		case <-maxWait.C:
			fail("timeout", context.DeadlineExceeded)
			return
		case item, ok := <-qr:
			if !ok {
				fail("qr_closed", nil)
				return
			}
			switch item.Event {
			case whatsmeow.QRChannelSuccess.Event:
				// An immediate success can precede a new code on some clients.
				respond("", ErrSessionBusy)
				return
			case whatsmeow.QRChannelEventCode:
				if ms.ctx.Err() != nil {
					return
				}
				evt := sharedbot.Event{
					Version: 1, TenantID: ms.tenantID, BotID: ms.botID,
					Status: sharedbot.StatusPairing, Timestamp: time.Now().UTC(),
				}
				if req.phone != "" {
					if requested {
						continue
					}
					requested = true
					code, err := client.PairPhone(ctx, req.phone, true, whatsmeow.PairClientChrome, "Chrome (Linux)")
					if err != nil {
						fail("pair_phone_failed", err)
						return
					}
					evt.Type, evt.Phone, evt.PairingCode = sharedbot.EventPairingCode, req.phone, code
					respond(code, nil)
				} else {
					evt.Type, evt.QRCode = sharedbot.EventQRCode, item.Code
					respond(item.Code, nil)
				}
				publishCtx, stop := context.WithTimeout(ms.ctx, 5*time.Second)
				err = m.bus.PublishEvent(publishCtx, evt)
				stop()
				if err != nil {
					log.Printf("session %s: publish pairing event failed: %v", ms.botID, err)
				}
			case whatsmeow.QRChannelScannedWithoutMultidevice.Event, whatsmeow.QRChannelEventPasskeyRequest, whatsmeow.QRChannelEventPasskeyResponse:
				continue // non-terminal notifications
			default:
				fail(item.Event, fmt.Errorf("pairing: %s", item.Event))
				return
			}
		}
	}
}
