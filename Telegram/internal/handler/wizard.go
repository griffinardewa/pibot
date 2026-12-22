package handler

import (
	"context"
	"fmt"
	"strings"
	"time"

	"pibot/shared/core/control"
	"pibot/shared/ui"
)

const wizardInputTTL = 5 * time.Minute

func (h *Handler) setPendingInput(userID int64, kind, botID, groupJID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pendingInput == nil {
		h.pendingInput = make(map[int64]pendingInput)
	}
	h.pendingInput[userID] = pendingInput{
		kind:      kind,
		botID:     botID,
		groupJID:  groupJID,
		expiresAt: time.Now().Add(wizardInputTTL),
	}
}

func (h *Handler) clearPendingInput(userID int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.pendingInput, userID)
}

func (h *Handler) popPendingInput(userID int64) (pendingInput, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.pendingInput[userID]
	if !ok {
		return pendingInput{}, false
	}
	delete(h.pendingInput, userID)
	if time.Now().After(p.expiresAt) {
		return pendingInput{}, false
	}
	return p, true
}

func (h *Handler) startWizard(ctx context.Context, chatID, userID, messageID int64, kind, botID, prompt, backData string) {
	h.setPendingInput(userID, kind, botID, "")
	if backData == "" {
		backData = "m:home"
	}
	h.editOrReplyButtons(ctx, chatID, messageID, prompt, [][]ui.InlineButton{
		{{Text: "❌ Batal", CallbackData: "w:c:" + backData}},
	})
}

// HandlePendingInput captures plain-text replies when a user is inside a guided wizard step.
func (h *Handler) HandlePendingInput(ctx context.Context, chatID, userID int64, text string) bool {
	p, ok := h.popPendingInput(userID)
	if !ok {
		return false
	}
	value := strings.TrimSpace(text)
	if value == "" {
		h.replyButtons(ctx, chatID, "⚠️ Teks tidak boleh kosong. Coba ulangi.", [][]ui.InlineButton{
			{{Text: "🏠 Menu Utama", CallbackData: "m:home"}},
		})
		return true
	}

	actor, ok := h.resolveActor(ctx, chatID, userID)
	if !ok {
		return true
	}

	switch p.kind {
	case "newbot":
		b, _, err := h.ctrl.CreateBot(ctx, actor, control.CreateBotRequest{
			TenantID:         actor.TenantID,
			Label:            value,
			OwnerTelegramIDs: []int64{userID},
			PublicFeatures:   true,
			GroupEnabled:     true,
		})
		if err != nil {
			h.replyButtons(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err), mainMenuButtons())
			return true
		}
		h.setActiveBotSafe(ctx, actor.TenantID, b.ID)
		h.replyButtons(ctx, chatID,
			fmt.Sprintf("✅ Bot *%s* siap dipakai! (Gratis)\nKetuk *Scan QR* untuk menghubungkan WhatsApp.", ui.TelegramEscape(b.Label)),
			[][]ui.InlineButton{
				{
					{Text: "📷 Scan QR Sekarang", CallbackData: "b:q:" + b.ID},
					{Text: "📊 Panel Bot", CallbackData: "b:p:" + b.ID},
				},
			},
		)

	case "lapor":
		id, err := h.ctrl.Communication().CreateTicket(ctx, actor.TenantID, "Laporan Telegram", value)
		if err != nil {
			h.replyButtons(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err), [][]ui.InlineButton{
				{{Text: "⬅️ Bantuan", CallbackData: "m:sup"}, {Text: "🏠 Menu", CallbackData: "m:home"}},
			})
			return true
		}
		h.replyButtons(ctx, chatID,
			fmt.Sprintf("✅ Laporan terkirim (Tiket `#%d`).\nKami akan balas segera.", id),
			[][]ui.InlineButton{
				{{Text: "🎫 Lihat Tiket", CallbackData: "m:tkt"}, {Text: "🏠 Menu", CallbackData: "m:home"}},
			},
		)

	case "setprefix":
		if _, err := h.ctrl.SetCommandPrefix(ctx, actor, p.botID, value); err != nil {
			h.replyButtons(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err), [][]ui.InlineButton{
				{{Text: "⚙️ Pengaturan", CallbackData: "s:l:" + p.botID}},
			})
			return true
		}
		h.showSettingsPanel(ctx, chatID, 0, actor, p.botID)

	case "setpack":
		packName, pub, hasSep := strings.Cut(value, "|")
		if !hasSep {
			pub = "Pibot"
		}
		pol, err := h.ctrl.SetStickerPack(ctx, actor, p.botID, packName, pub)
		if err != nil {
			h.replyButtons(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err), [][]ui.InlineButton{
				{{Text: "⚙️ Pengaturan", CallbackData: "s:l:" + p.botID}},
			})
			return true
		}
		effName, effPub := pol.EffectiveStickerPack()
		h.replyButtons(ctx, chatID,
			fmt.Sprintf("✅ Nama stiker diubah:\n*%s* • %s", ui.TelegramEscape(effName), ui.TelegramEscape(effPub)),
			[][]ui.InlineButton{
				{{Text: "⚙️ Pengaturan", CallbackData: "s:l:" + p.botID}, {Text: "📊 Panel Bot", CallbackData: "b:p:" + p.botID}},
			},
		)

	case "owneradd":
		if _, err := h.ctrl.AddAllowedWA(ctx, actor, p.botID, value, true); err != nil {
			h.replyButtons(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err), [][]ui.InlineButton{
				{{Text: "🔑 Akses WA", CallbackData: "a:l:" + p.botID}},
			})
			return true
		}
		h.replyButtons(ctx, chatID, fmt.Sprintf("✅ `%s` jadi admin WA.", value), [][]ui.InlineButton{
			{{Text: "🔑 Akses WA", CallbackData: "a:l:" + p.botID}},
		})

	case "ownerdel":
		if _, err := h.ctrl.RemoveAllowedWA(ctx, actor, p.botID, value); err != nil {
			h.replyButtons(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err), [][]ui.InlineButton{
				{{Text: "🔑 Akses WA", CallbackData: "a:l:" + p.botID}},
			})
			return true
		}
		h.replyButtons(ctx, chatID, fmt.Sprintf("✅ `%s` dihapus dari admin WA.", value), [][]ui.InlineButton{
			{{Text: "🔑 Akses WA", CallbackData: "a:l:" + p.botID}},
		})

	case "allow":
		if _, err := h.ctrl.AddAllowedWA(ctx, actor, p.botID, value, false); err != nil {
			h.replyButtons(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err), [][]ui.InlineButton{
				{{Text: "🔑 Akses WA", CallbackData: "a:l:" + p.botID}},
			})
			return true
		}
		h.replyButtons(ctx, chatID, fmt.Sprintf("✅ `%s` sekarang boleh kontrol bot.", value), [][]ui.InlineButton{
			{{Text: "🔑 Akses WA", CallbackData: "a:l:" + p.botID}},
		})

	case "unallow":
		if _, err := h.ctrl.RemoveAllowedWA(ctx, actor, p.botID, value); err != nil {
			h.replyButtons(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err), [][]ui.InlineButton{
				{{Text: "🔑 Akses WA", CallbackData: "a:l:" + p.botID}},
			})
			return true
		}
		h.replyButtons(ctx, chatID, fmt.Sprintf("✅ Izin `%s` dicabut.", value), [][]ui.InlineButton{
			{{Text: "🔑 Akses WA", CallbackData: "a:l:" + p.botID}},
		})
	}
	return true
}
