package bot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"pibot/shared/core/business"
	"pibot/shared/core/tenant"
)

const businessCacheTTL = 30 * time.Second

func (s *Service) getCachedBusinessProfile(ctx context.Context, store *business.Store) (business.Profile, error) {
	s.bizCacheMu.Lock()
	if s.bizProfileOK && time.Since(s.bizProfileAt) < businessCacheTTL {
		p := s.bizProfileCache
		s.bizCacheMu.Unlock()
		return p, nil
	}
	s.bizCacheMu.Unlock()
	p, err := store.GetProfile(ctx, s.tenantID, s.botID)
	if err != nil {
		return business.Profile{}, err
	}
	s.bizCacheMu.Lock()
	s.bizProfileCache = p
	s.bizProfileAt = time.Now()
	s.bizProfileOK = true
	s.bizCacheMu.Unlock()
	return p, nil
}

func (s *Service) getCachedBusinessFAQs(ctx context.Context, store *business.Store) ([]business.FAQRule, error) {
	s.bizCacheMu.Lock()
	if s.bizFAQsOK && time.Since(s.bizFAQsAt) < businessCacheTTL {
		list := s.bizFAQsCache
		s.bizCacheMu.Unlock()
		return list, nil
	}
	s.bizCacheMu.Unlock()
	list, err := store.ListFAQs(ctx, s.tenantID, s.botID)
	if err != nil {
		return nil, err
	}
	s.bizCacheMu.Lock()
	s.bizFAQsCache = list
	s.bizFAQsAt = time.Now()
	s.bizFAQsOK = true
	s.bizCacheMu.Unlock()
	return list, nil
}

// SetBusinessStore attaches the PostgreSQL business-mode store to this bot service.
func (s *Service) SetBusinessStore(store *business.Store) {
	s.businessStore = store
}

// handleBusinessDM processes non-command private messages when the bot runs in "business" mode.
// Returns true if a business reply was sent so the caller skips further default handling.
func (s *Service) handleBusinessDM(ctx context.Context, evt *events.Message, text string) bool {
	if evt == nil || isGroupChat(evt) || evt.Info.IsFromMe {
		return false
	}
	guard := s.currentGuard()
	if guard == nil || tenant.NormalizeBotMode(guard.Bot.BotMode) != tenant.BotModeBusiness {
		return false
	}
	store := s.businessStore
	if store == nil {
		return false
	}
	trimmed := strings.TrimSpace(text)
	hasMedia := evt.Message != nil && (extractImageMessage(evt.Message) != nil || unwrapMessage(evt.Message).GetDocumentMessage() != nil)
	if trimmed == "" && !hasMedia {
		return false
	}
	loggedBody := trimmed
	if loggedBody == "" {
		loggedBody = "[Media/Bukti transfer]"
	}

	senderJID := evt.Info.Sender.ToNonAD().String()
	phone := evt.Info.Sender.User
	name := strings.TrimSpace(evt.Info.PushName)

	customer, isNew, err := store.UpsertCustomerFromDM(ctx, s.tenantID, s.botID, senderJID, phone, name)
	if err != nil {
		return false
	}

	cid := customer.ID
	// Record incoming message synchronously (short timeout) so it always precedes bot reply timestamps.
	inLogCtx, inCancel := context.WithTimeout(ctx, 3*time.Second)
	_, _ = store.RecordMessage(inLogCtx, business.Message{
		BotID: s.botID, TenantID: s.tenantID, CustomerID: &cid, JID: senderJID,
		Direction: "in", SenderType: "customer", Body: loggedBody,
	})
	inCancel()
	replyAndLog := func(reply string) {
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(reply, quoteContext(evt)))
		go func() {
			logCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _ = store.RecordMessage(logCtx, business.Message{
				BotID: s.botID, TenantID: s.tenantID, CustomerID: &cid, JID: senderJID,
				Direction: "out", SenderType: "bot", Body: reply,
			})
		}()
	}

	profile, err := s.getCachedBusinessProfile(ctx, store)
	if err != nil {
		return false
	}

	notifyGroup := func(note string) {
		gjidStr := strings.TrimSpace(profile.OrderNotifyGroupJID)
		if gjidStr == "" {
			return
		}
		gjid, parseErr := types.ParseJID(gjidStr)
		if parseErr != nil || gjid.IsEmpty() {
			return
		}
		go func() {
			nCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_, _ = s.sendMessage(nCtx, gjid, buildTextReply(note, nil))
		}()
	}

	if trimmed == "" && hasMedia {
		notifyGroup(fmt.Sprintf("*Bukti/Media Baru*\nPelanggan: %s (%s)\nSilakan cek Inbox CS untuk verifikasi.", customer.Name, phone))
		if !customer.HandoffActive {
			replyAndLog("Terima kasih kak, gambar/dokumen sudah kami terima. Jika ini bukti transfer, mohon tunggu verifikasi dari admin ya 🙏")
		}
		return true
	}

	// If customer explicitly asks for human admin/CS, pause bot for this customer.
	if business.IsHandoffTrigger(trimmed) {
		pauseMin := profile.AutoPauseMinutes
		if pauseMin <= 0 {
			pauseMin = 30
		}
		until := time.Now().UTC().Add(time.Duration(pauseMin) * time.Minute)
		_ = store.SetCustomerHandoff(ctx, s.tenantID, s.botID, senderJID, true, &until)
		notifyGroup(fmt.Sprintf("*Permintaan CS*\nPelanggan: %s (%s)\nPesan: %s", customer.Name, phone, trimmed))
		replyAndLog("Baik kak, pesan sudah kami teruskan ke admin/CS. Mohon tunggu sebentar ya 🙏")
		return true
	}

	// Respect active handoff window.
	if customer.HandoffActive {
		if customer.HandoffUntil == nil || time.Now().UTC().Before(*customer.HandoffUntil) {
			return true
		}
		_ = store.SetCustomerHandoff(ctx, s.tenantID, s.botID, senderJID, false, nil)
	}

	// Check operating hours.
	if !business.IsWithinOperatingHours(profile.OperatingHours, profile.Timezone, time.Now()) {
		if strings.TrimSpace(profile.AwayMessage) != "" || len(profile.OperatingHours) > 0 {
			replyAndLog(business.FormatAwayMessage(profile.AwayMessage, profile.BusinessName))
			return true
		}
	}

	// Check natural catalog/search/order commands before FAQ matching.
	lower := strings.ToLower(trimmed)
	if lower == "katalog" || lower == "produk" || lower == "list produk" || lower == "daftar produk" {
		if items, err := store.ListProducts(ctx, s.tenantID, s.botID, "", true); err == nil {
			replyAndLog(business.FormatCatalogText(profile.BusinessName, items))
			return true
		}
	}
	if strings.HasPrefix(lower, "cari ") {
		q := strings.TrimSpace(trimmed[5:])
		if q != "" {
			if items, err := store.ListProducts(ctx, s.tenantID, s.botID, q, true); err == nil {
				replyAndLog(business.FormatCatalogText(profile.BusinessName+" ("+q+")", items))
				return true
			}
		}
	}
	if sku, qty, ok := business.ParseOrderCommand(trimmed); ok {
		prod, err := store.FindProductBySKU(ctx, s.tenantID, s.botID, sku)
		if err != nil {
			replyAndLog("Kode produk `" + sku + "` tidak ditemukan atau sedang nonaktif. Ketik `katalog` untuk melihat daftar produk.")
			return true
		}
		order, err := store.CreateOrder(ctx, business.Order{
			BotID:         s.botID,
			TenantID:      s.tenantID,
			CustomerID:    &cid,
			CustomerName:  customer.Name,
			CustomerPhone: phone,
			Status:        "awaiting_payment",
			Items: []business.OrderItem{
				{ProductID: prod.ID, SKU: prod.SKU, Name: prod.Name, Qty: qty, Price: prod.Price},
			},
		})
		if errors.Is(err, business.ErrOutOfStock) {
			replyAndLog(fmt.Sprintf("Maaf kak, stok *%s* (`%s`) tidak mencukupi (sisa: %d). Ketik `katalog` untuk melihat stok terbaru.", prod.Name, prod.SKU, prod.Stock))
			return true
		}
		if err == nil {
			notifyGroup(fmt.Sprintf("*Pesanan Baru (%s)*\nPelanggan: %s (%s)\nItem: %s x%d\nTotal: %s", order.InvoiceNo, customer.Name, phone, prod.Name, qty, business.FormatRupiah(order.Total)))
			replyAndLog(business.FormatOrderConfirmationWithPayment(order, profile.PaymentInfo))
			return true
		}
	}

	// Check FAQ auto-reply rules.
	if faqs, err := s.getCachedBusinessFAQs(ctx, store); err == nil {
		if rule, ok := business.MatchFAQ(trimmed, faqs); ok {
			go func(id int64) {
				hCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				store.IncrementFAQHit(hCtx, id)
			}(rule.ID)
			replyAndLog(rule.ReplyText)
			return true
		}
	}

	// Send greeting on first-ever DM when configured.
	if isNew && strings.TrimSpace(profile.GreetingMessage) != "" {
		replyAndLog(profile.GreetingMessage)
		return true
	}
	return false
}
