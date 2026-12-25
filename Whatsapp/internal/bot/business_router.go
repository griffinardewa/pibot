package bot

import (
	"context"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/types/events"

	"pibot/shared/core/business"
	"pibot/shared/core/tenant"
)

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
	if trimmed == "" {
		return false
	}

	senderJID := evt.Info.Sender.ToNonAD().String()
	phone := evt.Info.Sender.User
	name := strings.TrimSpace(evt.Info.PushName)

	customer, isNew, err := store.UpsertCustomerFromDM(ctx, s.tenantID, s.botID, senderJID, phone, name)
	if err != nil {
		return false
	}

	cid := customer.ID
	go func() {
		_, _ = store.RecordMessage(context.Background(), business.Message{
			BotID: s.botID, TenantID: s.tenantID, CustomerID: &cid, JID: senderJID,
			Direction: "in", SenderType: "customer", Body: trimmed,
		})
	}()
	replyAndLog := func(reply string) {
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(reply, quoteContext(evt)))
		go func() {
			_, _ = store.RecordMessage(context.Background(), business.Message{
				BotID: s.botID, TenantID: s.tenantID, CustomerID: &cid, JID: senderJID,
				Direction: "out", SenderType: "bot", Body: reply,
			})
		}()
	}

	profile, err := store.GetProfile(ctx, s.tenantID, s.botID)
	if err != nil {
		return false
	}

	// If customer explicitly asks for human admin/CS, pause bot for this customer.
	if business.IsHandoffTrigger(trimmed) {
		pauseMin := profile.AutoPauseMinutes
		if pauseMin <= 0 {
			pauseMin = 30
		}
		until := time.Now().UTC().Add(time.Duration(pauseMin) * time.Minute)
		_ = store.SetCustomerHandoff(ctx, s.tenantID, s.botID, senderJID, true, &until)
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
		if err == nil {
			replyAndLog(business.FormatOrderConfirmation(order))
			return true
		}
	}

	// Check FAQ auto-reply rules.
	if faqs, err := store.ListFAQs(ctx, s.tenantID, s.botID); err == nil {
		if rule, ok := business.MatchFAQ(trimmed, faqs); ok {
			go store.IncrementFAQHit(context.Background(), rule.ID)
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
