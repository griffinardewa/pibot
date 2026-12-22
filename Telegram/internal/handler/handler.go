package handler

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	coreanalytics "pibot/shared/core/analytics"
	"pibot/shared/core/bot"
	"pibot/shared/core/bus"
	"pibot/shared/core/control"
	coreguard "pibot/shared/core/guard"
	coresettings "pibot/shared/core/settings"
	"pibot/shared/core/tenant"
	"pibot/shared/ui"
	"pibot/telegram/internal/router"
)

type pendingConfirmation struct {
	action    string
	botID     string
	expiresAt time.Time
}

type pendingInput struct {
	kind      string
	botID     string
	groupJID  string
	expiresAt time.Time
}

type cachedTGID struct {
	telegramID int64
	expiresAt  time.Time
}

// Handler delegates Telegram commands to shared/core/control without embedding business logic.
type Handler struct {
	settings  *coresettings.Manager
	repo      tenant.Repository
	ctrl      *control.Service
	bus       bus.EventBus
	sender    router.Sender
	startedAt time.Time
	bans      *coreguard.BanRegistry
	quota     *coreguard.QuotaLedger
	analytics *coreanalytics.Tracker

	mu           sync.Mutex
	pending      map[int64]pendingConfirmation
	pendingInput map[int64]pendingInput
	waiterMu     sync.Mutex
	qrWaiters map[string][]chan bot.Event
	tgCacheMu sync.RWMutex
	tgIDCache map[string]cachedTGID
}

// New creates a thin Telegram command Handler.
func New(repo tenant.Repository, ctrl *control.Service, eventBus bus.EventBus, sender router.Sender) *Handler {
	return &Handler{
		repo:      repo,
		ctrl:      ctrl,
		bus:       eventBus,
		sender:    sender,
		startedAt: time.Now().UTC(),
		bans:      coreguard.NewBanRegistry(),
		quota:     coreguard.NewQuotaLedger(50, 0),
		analytics: coreanalytics.NewTracker(),
		pending:      make(map[int64]pendingConfirmation),
		pendingInput: make(map[int64]pendingInput),
		qrWaiters:    make(map[string][]chan bot.Event),
		tgIDCache: make(map[string]cachedTGID),
	}
}

// BanRegistry returns the handler's BanRegistry so Router can share it.
func (h *Handler) BanRegistry() *coreguard.BanRegistry {
	return h.bans
}

// SetSharedState injects PostgreSQL-backed BanRegistry, QuotaLedger, and Tracker shared with Website and WhatsApp.
func (h *Handler) SetSharedState(bans *coreguard.BanRegistry, quota *coreguard.QuotaLedger, analytics *coreanalytics.Tracker) {
	if bans != nil {
		h.bans = bans
	}
	if quota != nil {
		h.quota = quota
	}
	if analytics != nil {
		h.analytics = analytics
	}
}

func (h *Handler) registerQRWaiter(botID string) (chan bot.Event, func()) {
	ch := make(chan bot.Event, 1)
	h.waiterMu.Lock()
	if h.qrWaiters == nil {
		h.qrWaiters = make(map[string][]chan bot.Event)
	}
	h.qrWaiters[botID] = append(h.qrWaiters[botID], ch)
	h.waiterMu.Unlock()
	cancel := sync.OnceFunc(func() {
		h.waiterMu.Lock()
		list := h.qrWaiters[botID]
		for i, w := range list {
			if w == ch {
				list = append(list[:i], list[i+1:]...)
				break
			}
		}
		if len(list) == 0 {
			delete(h.qrWaiters, botID)
		} else {
			h.qrWaiters[botID] = list
		}
		h.waiterMu.Unlock()
	})
	return ch, cancel
}

func (h *Handler) notifyQRWaiters(evt bot.Event) {
	if evt.Type != bot.EventQRCode || evt.BotID == "" || evt.QRCode == "" {
		return
	}
	h.waiterMu.Lock()
	waiters := h.qrWaiters[evt.BotID]
	if len(waiters) > 0 {
		delete(h.qrWaiters, evt.BotID)
	}
	h.waiterMu.Unlock()
	for _, ch := range waiters {
		select {
		case ch <- evt:
		default:
		}
	}
}

func (h *Handler) lookupTelegramID(ctx context.Context, tenantID string) (int64, bool) {
	now := time.Now()
	h.tgCacheMu.RLock()
	entry, ok := h.tgIDCache[tenantID]
	h.tgCacheMu.RUnlock()
	if ok && now.Before(entry.expiresAt) {
		return entry.telegramID, entry.telegramID != 0
	}
	tCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	t, err := h.repo.GetTenant(tCtx, tenantID)
	if err != nil {
		return 0, false
	}
	var tgID int64
	if t.TelegramID != nil {
		tgID = *t.TelegramID
	}
	h.tgCacheMu.Lock()
	if h.tgIDCache == nil {
		h.tgIDCache = make(map[string]cachedTGID)
	}
	h.tgIDCache[tenantID] = cachedTGID{telegramID: tgID, expiresAt: now.Add(60 * time.Second)}
	h.tgCacheMu.Unlock()
	return tgID, tgID != 0
}

// StartEventNotifier subscribes to cross-platform bot events with automatic reconnect,
// feeds shared /pair QR waiters, and pushes status updates to the linked Telegram user.
func (h *Handler) StartEventNotifier(ctx context.Context) {
	if h.bus == nil || h.sender == nil || h.repo == nil {
		return
	}
	go func() {
		backoff := 500 * time.Millisecond
		for {
			if ctx.Err() != nil {
				return
			}
			ch, cancel, err := h.bus.SubscribeEvents(ctx)
			if err != nil {
				select {
				case <-ctx.Done():
					return
				case <-time.After(backoff):
				}
				backoff = min(backoff*2, 10*time.Second)
				continue
			}
			backoff = 500 * time.Millisecond
			func() {
				defer cancel()
				for {
					select {
					case <-ctx.Done():
						return
					case evt, ok := <-ch:
						if !ok {
							return
						}
						if evt.Type == bot.EventQRCode {
							h.notifyQRWaiters(evt)
							continue
						}
						if evt.Type != bot.EventStatusChange || evt.TenantID == "" {
							continue
						}
						var msg string
						switch evt.Status {
						case bot.StatusConnected:
							msg = fmt.Sprintf("🟢 Bot `%s` sudah terhubung (`%s`).", evt.BotID, evt.Phone)
						case bot.StatusDisconnected:
							msg = fmt.Sprintf("🔴 Bot `%s` terputus dari WhatsApp.\nKetik `/pair %s` untuk hubungkan lagi.", evt.BotID, evt.BotID)
						case bot.StatusSuspended:
							msg = fmt.Sprintf("⏸️ Bot `%s` sedang dijeda.\nKetik `/startbot %s` untuk menyalakan lagi.", evt.BotID, evt.BotID)
						case bot.StatusExpired:
							msg = fmt.Sprintf("⏰ Sesi bot `%s` kedaluwarsa.\nKetik `/pair %s` untuk scan QR ulang.", evt.BotID, evt.BotID)
						default:
							continue
						}
						tgID, ok := h.lookupTelegramID(ctx, evt.TenantID)
						if !ok {
							continue
						}
						sendCtx, sendCancel := context.WithTimeout(ctx, 5*time.Second)
						_ = h.sender.SendMessage(sendCtx, tgID, msg)
						sendCancel()
					}
				}
			}()
			if ctx.Err() != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, 10*time.Second)
		}
	}()
}

func (h *Handler) SetGlobalSettings(m *coresettings.Manager) { h.settings = m }
func (h *Handler) OnNotice(ctx context.Context, chatID int64, message string) {
	_ = h.sender.SendMessage(ctx, chatID, message)
}

func (h *Handler) OnStart(ctx context.Context, chatID, userID int64, username, token string) {
	if token != "" {
		t, err := h.repo.ConsumeTelegramLinkToken(ctx, token, userID, username)
		if err != nil {
			_ = h.sender.SendMessage(ctx, chatID, ui.TelegramLinkFailed())
			return
		}
		_ = h.sender.SendMessage(ctx, chatID, ui.TelegramLinkedSuccess(t.Name))
		h.replyButtons(ctx, chatID, ui.TelegramWelcome(true, t.Name), mainMenuButtons())
		return
	}

	t, err := h.repo.GetTenantByTelegramID(ctx, userID)
	if err != nil {
		if welcome := h.settings.Snapshot().Templates.WelcomeTelegram; welcome != "" {
			h.OnNotice(ctx, chatID, welcome)
			return
		}
		_ = h.sender.SendMessage(ctx, chatID, ui.TelegramWelcome(false, ""))
		return
	}
	if t.ExpiresAt != nil && t.ExpiresAt.Before(time.Now()) {
		if message := h.settings.Snapshot().Templates.ExpiredMessage; message != "" {
			h.OnNotice(ctx, chatID, message)
		}
	}
	h.showMainMenu(ctx, chatID, userID, 0)
}

func (h *Handler) OnBots(ctx context.Context, chatID, userID int64) {
	actor, ok := h.resolveActor(ctx, chatID, userID)
	if !ok {
		return
	}
	h.showBotsView(ctx, chatID, 0, actor)
}

func (h *Handler) OnPair(ctx context.Context, chatID, userID int64, botID string) {
	actor, ok := h.resolveActor(ctx, chatID, userID)
	if !ok {
		return
	}
	botID = h.resolveBotID(ctx, actor, botID)
	if botID == "" {
		_ = h.sender.SendMessage(ctx, chatID, "ℹ️ Pilih bot dulu dengan `/use <ID>` atau ketik `/pair <ID>`.")
		return
	}

	ch, cancel := h.registerQRWaiter(botID)
	if err := h.ctrl.StartPairing(ctx, actor, botID); err != nil {
		cancel()
		_ = h.sender.SendMessage(ctx, chatID, fmt.Sprintf("❌ Gagal memulai pairing.\n%s", ui.TelegramFriendlyError(err)))
		return
	}
	_ = h.sender.SendMessage(ctx, chatID, "⏳ Menyiapkan QR Code, tunggu sebentar...")

	// Wait asynchronously so /pair never stalls getUpdates long-polling for other users.
	go func(targetChat int64, targetBot string, waitCh chan bot.Event, cleanup func()) {
		defer cleanup()
		timer := time.NewTimer(12 * time.Second)
		defer timer.Stop()
		select {
		case <-timer.C:
			sendCtx, sendCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer sendCancel()
			_ = h.sender.SendMessage(sendCtx, targetChat, "⚠️ QR belum muncul.\nKetik `/pair` untuk coba lagi.")
		case evt := <-waitCh:
			sendCtx, sendCancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer sendCancel()
			pngBytes, qrErr := qrcode.Encode(evt.QRCode, qrcode.Medium, 256)
			if qrErr != nil {
				_ = h.sender.SendMessage(sendCtx, targetChat, "❌ Gagal merender gambar QR.")
				return
			}
			_ = h.sender.SendPhoto(sendCtx, targetChat, pngBytes, "Scan QR di WhatsApp untuk bot "+targetBot)
		}
	}(chatID, botID, ch, cancel)
}

func (h *Handler) OnAllow(ctx context.Context, chatID, userID int64, botID, phone string) {
	actor, ok := h.resolveActor(ctx, chatID, userID)
	if !ok {
		return
	}
	if _, err := h.ctrl.AddAllowedWA(ctx, actor, botID, phone, false); err != nil {
		_ = h.sender.SendMessage(ctx, chatID, fmt.Sprintf("❌ Gagal menambah izin.\n%s", ui.TelegramFriendlyError(err)))
		return
	}
	_ = h.sender.SendMessage(ctx, chatID, fmt.Sprintf("✅ Nomor `%s` sekarang boleh mengontrol bot `%s`.", phone, botID))
}

func (h *Handler) OnUnallow(ctx context.Context, chatID, userID int64, botID, phone string) {
	actor, ok := h.resolveActor(ctx, chatID, userID)
	if !ok {
		return
	}
	if _, err := h.ctrl.RemoveAllowedWA(ctx, actor, botID, phone); err != nil {
		_ = h.sender.SendMessage(ctx, chatID, fmt.Sprintf("❌ Gagal mencabut izin.\n%s", ui.TelegramFriendlyError(err)))
		return
	}
	_ = h.sender.SendMessage(ctx, chatID, fmt.Sprintf("✅ Izin nomor `%s` pada bot `%s` sudah dicabut.", phone, botID))
}

func (h *Handler) OnSensitiveRequest(ctx context.Context, chatID, userID int64, action, botID string) {
	actor, ok := h.resolveActor(ctx, chatID, userID)
	if !ok {
		return
	}
	botID = h.resolveBotID(ctx, actor, botID)
	if botID == "" {
		_ = h.sender.SendMessage(ctx, chatID, fmt.Sprintf("ℹ️ Pilih bot dulu dengan `/use <ID>` atau ketik `/%s <ID>`.", action))
		return
	}
	h.mu.Lock()
	h.pending[userID] = pendingConfirmation{
		action:    action,
		botID:     botID,
		expiresAt: time.Now().Add(60 * time.Second),
	}
	h.mu.Unlock()
	h.replyButtons(ctx, chatID, ui.TelegramConfirmPrompt(action, botID), botConfirmButtons(action, botID))
}

func (h *Handler) OnConfirm(ctx context.Context, chatID, userID int64, action, botID string) {
	h.mu.Lock()
	p, ok := h.pending[userID]
	if ok {
		delete(h.pending, userID)
	}
	h.mu.Unlock()

	if !ok || time.Now().After(p.expiresAt) || p.action != action || p.botID != botID {
		_ = h.sender.SendMessage(ctx, chatID, "❌ Konfirmasi tidak valid atau kedaluwarsa.")
		return
	}

	actor, ok := h.resolveActor(ctx, chatID, userID)
	if !ok {
		return
	}

	var err error
	switch action {
	case "logout":
		err = h.ctrl.LogoutBot(ctx, actor, botID)
	case "delete":
		err = h.ctrl.DeleteBot(ctx, actor, botID)
	default:
		_ = h.sender.SendMessage(ctx, chatID, "❌ Aksi tidak dikenal.")
		return
	}

	if err != nil {
		_ = h.sender.SendMessage(ctx, chatID, fmt.Sprintf("❌ Aksi gagal dijalankan.\n%s", ui.TelegramFriendlyError(err)))
		return
	}
	if action == "logout" {
		_ = h.sender.SendMessage(ctx, chatID, "✅ Koneksi WA diputus.\nProfil tetap aman.")
		return
	}
	_ = h.sender.SendMessage(ctx, chatID, "✅ Bot sudah dihapus permanen.")
}

func (h *Handler) OnRateLimited(ctx context.Context, chatID int64) {
	_ = h.sender.SendMessage(ctx, chatID, ui.TelegramRateLimited())
}

func (h *Handler) OnUnknown(ctx context.Context, chatID, userID int64) {
	if _, err := h.repo.GetTenantByTelegramID(ctx, userID); err != nil {
		_ = h.sender.SendMessage(ctx, chatID, ui.TelegramWelcome(false, ""))
		return
	}
	h.showMainMenu(ctx, chatID, userID, 0)
}

func (h *Handler) resolveActor(ctx context.Context, chatID, userID int64) (tenant.Actor, bool) {
	t, err := h.repo.GetTenantByTelegramID(ctx, userID)
	if err != nil {
		_ = h.sender.SendMessage(ctx, chatID, ui.TelegramNotLinked())
		return tenant.Actor{}, false
	}
	if banned, _, _ := h.bans.IsBanned(t.ID); banned {
		msg := h.settings.Snapshot().Templates.BannedMessage
		if msg == "" {
			msg = "⛔ Akun kamu sedang dibatasi."
		}
		h.OnNotice(ctx, chatID, msg)
		return tenant.Actor{}, false
	}
	return tenant.Actor{
		Channel:    tenant.ChannelTelegram,
		TenantID:   t.ID,
		TelegramID: userID,
	}, true
}

func (h *Handler) resolveBotID(ctx context.Context, actor tenant.Actor, explicit string) string {
	if b := strings.TrimSpace(explicit); b != "" {
		return b
	}
	if t, err := h.repo.GetTenant(ctx, actor.TenantID); err == nil && t.ActiveBotID != "" {
		return t.ActiveBotID
	}
	bots, err := h.ctrl.ListBots(ctx, actor, 2, 0)
	if err == nil && len(bots) == 1 {
		return bots[0].ID
	}
	return ""
}
