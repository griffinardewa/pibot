package handler

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"pibot/shared/core/communication"
	"pibot/shared/core/control"
	coreruntime "pibot/shared/core/runtime"
	"pibot/shared/core/tenant"
	"pibot/shared/ui"
)

type buttonSender interface {
	SendMessageWithButtons(ctx context.Context, chatID int64, text string, rows [][]ui.InlineButton) error
	EditMessageWithButtons(ctx context.Context, chatID, messageID int64, text string, rows [][]ui.InlineButton) error
	AnswerCallback(ctx context.Context, callbackID, text string) error
}

var groupModeOptions = []string{"aktif", "moderasi", "hiburan", "tag", "bebas", "senyap", "admin", "off"}

var groupGuardOptions = []struct {
	key   string
	label string
}{
	{key: "welcome", label: "Welcome"},
	{key: "goodbye", label: "Goodbye"},
	{key: "antilink", label: "Anti-Link"},
	{key: "antispam", label: "Anti-Spam"},
	{key: "antitoxic", label: "Anti-Toxic"},
	{key: "antivirtex", label: "Anti-Virtex"},
	{key: "antisticker", label: "Anti-Stiker"},
	{key: "autokick", label: "Auto-Kick"},
}

func guardEnabled(g tenant.BotGroup, key string) bool {
	switch key {
	case "welcome":
		return g.Welcome
	case "goodbye":
		return g.Goodbye
	case "antilink":
		return g.AntiLink
	case "antispam":
		return g.AntiSpam
	case "antitoxic":
		return g.AntiToxic
	case "antivirtex":
		return g.AntiVirtex
	case "antisticker":
		return g.AntiStickerSpam
	case "autokick":
		return g.AutoKick
	default:
		return false
	}
}

func (h *Handler) replyButtons(ctx context.Context, chatID int64, text string, rows [][]ui.InlineButton) {
	if bs, ok := h.sender.(buttonSender); ok {
		_ = bs.SendMessageWithButtons(ctx, chatID, text, rows)
		return
	}
	_ = h.sender.SendMessage(ctx, chatID, text)
}

func (h *Handler) editOrReplyButtons(ctx context.Context, chatID, messageID int64, text string, rows [][]ui.InlineButton) {
	if bs, ok := h.sender.(buttonSender); ok && messageID > 0 {
		if err := bs.EditMessageWithButtons(ctx, chatID, messageID, text, rows); err == nil {
			return
		}
		_ = bs.SendMessageWithButtons(ctx, chatID, text, rows)
		return
	}
	h.replyButtons(ctx, chatID, text, rows)
}

func (h *Handler) ackCallback(ctx context.Context, callbackID, text string) {
	if bs, ok := h.sender.(buttonSender); ok && callbackID != "" {
		_ = bs.AnswerCallback(ctx, callbackID, text)
	}
}

func mainMenuButtons() [][]ui.InlineButton {
	return [][]ui.InlineButton{
		{
			{Text: "🤖 Bot Saya", CallbackData: "m:bots"},
			{Text: "➕ Buat Bot", CallbackData: "m:new"},
		},
		{
			{Text: "📷 Scan QR", CallbackData: "m:pair"},
			{Text: "📊 Status", CallbackData: "m:stat"},
		},
		{
			{Text: "👥 Grup", CallbackData: "m:grp"},
			{Text: "🧩 Fitur", CallbackData: "m:feat"},
		},
		{
			{Text: "⚙️ Pengaturan", CallbackData: "m:set"},
			{Text: "🔑 Akses WA", CallbackData: "m:acc"},
		},
		{
			{Text: "📌 Info & Kuota", CallbackData: "m:inf"},
			{Text: "💬 Bantuan", CallbackData: "m:sup"},
		},
	}
}

func infoMenuButtons() [][]ui.InlineButton {
	return [][]ui.InlineButton{
		{
			{Text: "🎟️ Kuota Harian", CallbackData: "m:quo"},
			{Text: "📣 Pengumuman", CallbackData: "m:inb"},
		},
		{
			{Text: "📈 Statistik", CallbackData: "m:anl"},
			{Text: "🩺 Status Sistem", CallbackData: "m:sys"},
		},
		{
			{Text: "🏠 Menu Utama", CallbackData: "m:home"},
		},
	}
}

func helpTopicButtons() [][]ui.InlineButton {
	return [][]ui.InlineButton{
		{
			{Text: "📝 Kirim Laporan", CallbackData: "m:lpr"},
			{Text: "🎫 Tiket Saya", CallbackData: "m:tkt"},
		},
		{
			{Text: "👥 Panduan Grup", CallbackData: "h:grup"},
			{Text: "🧩 Panduan Fitur", CallbackData: "h:fitur"},
		},
		{
			{Text: "🔑 Panduan Izin", CallbackData: "h:izin"},
			{Text: "📋 Semua Perintah", CallbackData: "h:semua"},
		},
		{
			{Text: "🏠 Menu Utama", CallbackData: "m:home"},
		},
	}
}

func helpTopicActionButtons(topic string) [][]ui.InlineButton {
	switch strings.ToLower(strings.TrimSpace(topic)) {
	case "grup", "group", "groups":
		return [][]ui.InlineButton{
			{{Text: "👥 Buka Grup", CallbackData: "m:grp"}},
			{{Text: "⬅️ Bantuan", CallbackData: "m:sup"}, {Text: "🏠 Menu", CallbackData: "m:home"}},
		}
	case "fitur", "feature", "features", "atur", "setting":
		return [][]ui.InlineButton{
			{{Text: "🧩 Buka Fitur", CallbackData: "m:feat"}, {Text: "⚙️ Pengaturan", CallbackData: "m:set"}},
			{{Text: "⬅️ Bantuan", CallbackData: "m:sup"}, {Text: "🏠 Menu", CallbackData: "m:home"}},
		}
	case "izin", "akses", "owner":
		return [][]ui.InlineButton{
			{{Text: "🔑 Buka Akses WA", CallbackData: "m:acc"}},
			{{Text: "⬅️ Bantuan", CallbackData: "m:sup"}, {Text: "🏠 Menu", CallbackData: "m:home"}},
		}
	case "semua", "all":
		return [][]ui.InlineButton{
			{{Text: "🤖 Bot Saya", CallbackData: "m:bots"}, {Text: "⚙️ Pengaturan", CallbackData: "m:set"}},
			{{Text: "⬅️ Bantuan", CallbackData: "m:sup"}, {Text: "🏠 Menu", CallbackData: "m:home"}},
		}
	default:
		return helpTopicButtons()
	}
}

func botConfirmButtons(action, botID string) [][]ui.InlineButton {
	label := "✅ Ya, Putus WA"
	confirmData := "b:dl:" + botID
	if action == "delete" {
		label = "✅ Ya, Hapus Bot"
		confirmData = "b:dd:" + botID
	}
	return [][]ui.InlineButton{
		{
			{Text: label, CallbackData: confirmData},
			{Text: "❌ Batal", CallbackData: "b:p:" + botID},
		},
	}
}

func botPanelButtons(b tenant.Bot) [][]ui.InlineButton {
	toggle := ui.InlineButton{Text: "⏸️ Jeda", CallbackData: "b:pa:" + b.ID}
	status := strings.ToLower(string(b.Status))
	if status == "suspended" || status == "paused" || status == "disconnected" || status == "expired" || status == "pending" {
		toggle = ui.InlineButton{Text: "▶️ Nyalakan", CallbackData: "b:on:" + b.ID}
	}
	return [][]ui.InlineButton{
		{
			{Text: "📷 Scan QR", CallbackData: "b:q:" + b.ID},
			{Text: "🔄 Segarkan", CallbackData: "b:p:" + b.ID},
		},
		{
			toggle,
			{Text: "🔁 Restart", CallbackData: "b:rs:" + b.ID},
		},
		{
			{Text: "👥 Grup", CallbackData: "g:l:" + b.ID},
			{Text: "🧩 Fitur", CallbackData: "f:l:" + b.ID},
		},
		{
			{Text: "⚙️ Pengaturan", CallbackData: "s:l:" + b.ID},
			{Text: "🔑 Akses WA", CallbackData: "a:l:" + b.ID},
		},
		{
			{Text: "🔌 Putus WA", CallbackData: "b:al:" + b.ID},
			{Text: "🗑️ Hapus", CallbackData: "b:ad:" + b.ID},
		},
		{
			{Text: "⬅️ Daftar Bot", CallbackData: "m:bots"},
		},
	}
}

func botListButtons(bots []tenant.Bot) [][]ui.InlineButton {
	var rows [][]ui.InlineButton
	for _, b := range bots {
		label := fmt.Sprintf("%s %s", ui.TelegramStatusIcon(string(b.Status)), b.Label)
		rows = append(rows, []ui.InlineButton{
			{Text: label, CallbackData: "b:p:" + b.ID},
		})
	}
	rows = append(rows, []ui.InlineButton{
		{Text: "➕ Buat Bot", CallbackData: "m:new"},
		{Text: "🏠 Menu", CallbackData: "m:home"},
	})
	return rows
}

func (h *Handler) setActiveBotSafe(ctx context.Context, tenantID, botID string) {
	if activeRepo, ok := h.repo.(tenant.ActiveBotRepository); ok {
		_ = activeRepo.SetActiveBot(ctx, tenantID, botID)
	}
}

// OnCallback handles inline keyboard button taps across all Pibot menus and wizards.
func (h *Handler) OnCallback(ctx context.Context, chatID, userID, messageID int64, callbackID, _ string, data string) {
	actor, ok := h.resolveActor(ctx, chatID, userID)
	if !ok {
		h.ackCallback(ctx, callbackID, "Akun belum terhubung")
		return
	}

	if strings.HasPrefix(data, "w:c:") {
		h.clearPendingInput(userID)
		h.ackCallback(ctx, callbackID, "Dibatalkan")
		target := strings.TrimPrefix(data, "w:c:")
		if target == "" {
			target = "m:home"
		}
		h.OnCallback(ctx, chatID, userID, messageID, "", "", target)
		return
	}

	h.clearPendingInput(userID)

	switch {
	case data == "m:home":
		h.ackCallback(ctx, callbackID, "")
		h.showMainMenu(ctx, chatID, userID, messageID)

	case data == "m:bots":
		h.ackCallback(ctx, callbackID, "")
		h.showBotsView(ctx, chatID, messageID, actor)

	case data == "m:new":
		h.ackCallback(ctx, callbackID, "")
		h.startWizard(ctx, chatID, userID, messageID, "newbot", "",
			"*➕ Buat Bot Baru*\n\nKetik nama bot yang kamu inginkan:\n_Contoh: Bot Toko Budi_",
			"m:home",
		)

	case data == "m:lpr":
		h.ackCallback(ctx, callbackID, "")
		if chatID != userID {
			h.editOrReplyButtons(ctx, chatID, messageID, "ℹ️ Buka chat pribadi bot untuk kirim laporan.", helpTopicButtons())
			return
		}
		h.startWizard(ctx, chatID, userID, messageID, "lapor", "",
			"*📝 Kirim Laporan*\n\nKetik pesan atau kendala kamu:",
			"m:sup",
		)

	case data == "m:pair":
		botID := h.resolveBotID(ctx, actor, "")
		if botID == "" {
			h.ackCallback(ctx, callbackID, "Pilih bot dulu")
			h.showBotsView(ctx, chatID, messageID, actor)
			return
		}
		h.ackCallback(ctx, callbackID, "Menyiapkan QR...")
		h.OnPair(ctx, chatID, userID, botID)

	case data == "m:stat":
		botID := h.resolveBotID(ctx, actor, "")
		if botID == "" {
			h.ackCallback(ctx, callbackID, "Pilih bot dulu")
			h.showBotsView(ctx, chatID, messageID, actor)
			return
		}
		h.ackCallback(ctx, callbackID, "")
		h.showBotPanel(ctx, chatID, messageID, actor, botID)

	case data == "m:grp":
		botID := h.resolveBotID(ctx, actor, "")
		if botID == "" {
			h.ackCallback(ctx, callbackID, "Pilih bot dulu")
			h.showBotsView(ctx, chatID, messageID, actor)
			return
		}
		h.ackCallback(ctx, callbackID, "")
		h.showGroupsPanel(ctx, chatID, messageID, actor, botID)

	case data == "m:feat":
		botID := h.resolveBotID(ctx, actor, "")
		if botID == "" {
			h.ackCallback(ctx, callbackID, "Pilih bot dulu")
			h.showBotsView(ctx, chatID, messageID, actor)
			return
		}
		h.ackCallback(ctx, callbackID, "")
		h.showFeaturesPanel(ctx, chatID, messageID, actor, botID)

	case data == "m:set":
		botID := h.resolveBotID(ctx, actor, "")
		if botID == "" {
			h.ackCallback(ctx, callbackID, "Pilih bot dulu")
			h.showBotsView(ctx, chatID, messageID, actor)
			return
		}
		h.ackCallback(ctx, callbackID, "")
		h.showSettingsPanel(ctx, chatID, messageID, actor, botID)

	case data == "m:acc":
		botID := h.resolveBotID(ctx, actor, "")
		if botID == "" {
			h.ackCallback(ctx, callbackID, "Pilih bot dulu")
			h.showBotsView(ctx, chatID, messageID, actor)
			return
		}
		h.ackCallback(ctx, callbackID, "")
		h.showWAAccessPanel(ctx, chatID, messageID, actor, botID)

	case data == "m:inf":
		h.ackCallback(ctx, callbackID, "")
		h.editOrReplyButtons(ctx, chatID, messageID,
			"*📌 Info & Kuota*\n\nCek kuota, pengumuman, statistik, dan status sistem:",
			infoMenuButtons(),
		)

	case data == "m:quo":
		h.ackCallback(ctx, callbackID, "")
		plan := "free"
		if t, err := h.repo.GetTenant(ctx, actor.TenantID); err == nil && t.Plan != "" {
			plan = string(t.Plan)
		}
		used, limit := h.quota.Usage(actor.TenantID, plan)
		txt := fmt.Sprintf("🎟️ *Kuota Harian* · %s\nTerpakai: `%d` (tanpa batas)", ui.TelegramPlanLabel(plan), used)
		if limit > 0 {
			txt = fmt.Sprintf("🎟️ *Kuota Harian* · %s\nTerpakai: `%d dari %d`", ui.TelegramPlanLabel(plan), used, limit)
		}
		h.editOrReplyButtons(ctx, chatID, messageID, txt, [][]ui.InlineButton{
			{{Text: "⬅️ Info & Kuota", CallbackData: "m:inf"}, {Text: "🏠 Menu", CallbackData: "m:home"}},
		})

	case data == "m:sup":
		h.ackCallback(ctx, callbackID, "")
		h.editOrReplyButtons(ctx, chatID, messageID,
			"*💬 Bantuan & Panduan*\n\nButuh bantuan atau panduan perintah? Pilih di bawah:",
			helpTopicButtons(),
		)

	case data == "m:inb":
		h.ackCallback(ctx, callbackID, "")
		items, err := h.ctrl.Communication().Inbox(ctx, actor.TenantID, "telegram")
		txt := "❌ Inbox belum tersedia."
		if err == nil {
			txt = communication.FormatInbox(items)
		}
		h.editOrReplyButtons(ctx, chatID, messageID, txt, [][]ui.InlineButton{
			{{Text: "⬅️ Info & Kuota", CallbackData: "m:inf"}, {Text: "🏠 Menu", CallbackData: "m:home"}},
		})

	case data == "m:tkt":
		h.ackCallback(ctx, callbackID, "")
		items, err := h.ctrl.Communication().Tickets(ctx, actor.TenantID)
		txt := "❌ Tiket belum tersedia."
		if err == nil {
			txt = communication.FormatTickets(items)
		}
		h.editOrReplyButtons(ctx, chatID, messageID, txt, [][]ui.InlineButton{
			{{Text: "📝 Kirim Laporan", CallbackData: "m:lpr"}},
			{{Text: "⬅️ Bantuan", CallbackData: "m:sup"}, {Text: "🏠 Menu", CallbackData: "m:home"}},
		})

	case data == "m:anl":
		h.ackCallback(ctx, callbackID, "")
		sum := h.analytics.Summary()
		var b strings.Builder
		fmt.Fprintf(&b, "*Ringkasan Pemakaian*\nTotal: `%d` · Berhasil: `%d`", sum.TotalHits, sum.SuccessHits)
		limit := min(5, len(sum.Features))
		if limit > 0 {
			b.WriteString("\n\n*Paling sering dipakai:*")
		}
		for i := 0; i < limit; i++ {
			f := sum.Features[i]
			fmt.Fprintf(&b, "\n• `%s` — %dx", f.Feature, f.TotalHits)
		}
		h.editOrReplyButtons(ctx, chatID, messageID, b.String(), [][]ui.InlineButton{
			{{Text: "⬅️ Info & Kuota", CallbackData: "m:inf"}, {Text: "🏠 Menu", CallbackData: "m:home"}},
		})

	case data == "m:sys":
		h.ackCallback(ctx, callbackID, "")
		isAdmin := false
		if t, err := h.repo.GetTenant(ctx, actor.TenantID); err == nil && t.Role == "admin" {
			isAdmin = true
		}
		txt := "✅ *Sistem normal*\nBot siap digunakan."
		if isAdmin {
			snap := coreruntime.CollectSnapshot("telegram-bot", h.startedAt, nil)
			txt = coreruntime.FormatDiagnostics(snap)
		}
		h.editOrReplyButtons(ctx, chatID, messageID, txt, [][]ui.InlineButton{
			{{Text: "⬅️ Info & Kuota", CallbackData: "m:inf"}, {Text: "🏠 Menu", CallbackData: "m:home"}},
		})

	case strings.HasPrefix(data, "h:"):
		topic := strings.TrimPrefix(data, "h:")
		h.ackCallback(ctx, callbackID, "")
		h.editOrReplyButtons(ctx, chatID, messageID, ui.TelegramHelp(topic, ""), helpTopicActionButtons(topic))

	// Bot panel & lifecycle
	case strings.HasPrefix(data, "b:p:"):
		botID := strings.TrimPrefix(data, "b:p:")
		h.setActiveBotSafe(ctx, actor.TenantID, botID)
		h.ackCallback(ctx, callbackID, "")
		h.showBotPanel(ctx, chatID, messageID, actor, botID)

	case strings.HasPrefix(data, "b:q:"):
		botID := strings.TrimPrefix(data, "b:q:")
		h.setActiveBotSafe(ctx, actor.TenantID, botID)
		h.ackCallback(ctx, callbackID, "Menyiapkan QR...")
		h.OnPair(ctx, chatID, userID, botID)

	case strings.HasPrefix(data, "b:on:"):
		botID := strings.TrimPrefix(data, "b:on:")
		h.setActiveBotSafe(ctx, actor.TenantID, botID)
		if err := h.ctrl.StartBot(ctx, actor, botID); err != nil {
			h.ackCallback(ctx, callbackID, "Gagal menyalakan")
			h.editOrReplyButtons(ctx, chatID, messageID, "❌ "+ui.TelegramFriendlyError(err), [][]ui.InlineButton{{{Text: "⬅️ Kembali", CallbackData: "b:p:" + botID}}})
			return
		}
		h.ackCallback(ctx, callbackID, "Bot dinyalakan ✅")
		h.showBotPanel(ctx, chatID, messageID, actor, botID)

	case strings.HasPrefix(data, "b:pa:"):
		botID := strings.TrimPrefix(data, "b:pa:")
		h.setActiveBotSafe(ctx, actor.TenantID, botID)
		if err := h.ctrl.PauseBot(ctx, actor, botID); err != nil {
			h.ackCallback(ctx, callbackID, "Gagal menjeda")
			h.editOrReplyButtons(ctx, chatID, messageID, "❌ "+ui.TelegramFriendlyError(err), [][]ui.InlineButton{{{Text: "⬅️ Kembali", CallbackData: "b:p:" + botID}}})
			return
		}
		h.ackCallback(ctx, callbackID, "Bot dijeda ⏸️")
		h.showBotPanel(ctx, chatID, messageID, actor, botID)

	case strings.HasPrefix(data, "b:rs:"):
		botID := strings.TrimPrefix(data, "b:rs:")
		h.setActiveBotSafe(ctx, actor.TenantID, botID)
		if err := h.ctrl.RestartBot(ctx, actor, botID); err != nil {
			h.ackCallback(ctx, callbackID, "Gagal restart")
			h.editOrReplyButtons(ctx, chatID, messageID, "❌ "+ui.TelegramFriendlyError(err), [][]ui.InlineButton{{{Text: "⬅️ Kembali", CallbackData: "b:p:" + botID}}})
			return
		}
		h.ackCallback(ctx, callbackID, "Bot dimulai ulang 🔁")
		h.showBotPanel(ctx, chatID, messageID, actor, botID)

	case strings.HasPrefix(data, "b:al:"):
		botID := strings.TrimPrefix(data, "b:al:")
		h.ackCallback(ctx, callbackID, "")
		h.editOrReplyButtons(ctx, chatID, messageID,
			fmt.Sprintf("⚠️ *Putus koneksi WhatsApp?*\nBot: `%s`\nProfil tetap aman & bisa ditautkan ulang.", botID),
			botConfirmButtons("logout", botID),
		)

	case strings.HasPrefix(data, "b:dl:"):
		botID := strings.TrimPrefix(data, "b:dl:")
		if err := h.ctrl.LogoutBot(ctx, actor, botID); err != nil {
			h.ackCallback(ctx, callbackID, "Gagal memutus WA")
			h.editOrReplyButtons(ctx, chatID, messageID, "❌ "+ui.TelegramFriendlyError(err), [][]ui.InlineButton{{{Text: "⬅️ Kembali", CallbackData: "b:p:" + botID}}})
			return
		}
		h.ackCallback(ctx, callbackID, "Koneksi WA diputus")
		h.editOrReplyButtons(ctx, chatID, messageID,
			"✅ Koneksi WhatsApp diputus.\nProfil tetap aman.",
			[][]ui.InlineButton{
				{{Text: "📷 Scan QR Lagi", CallbackData: "b:q:" + botID}},
				{{Text: "⬅️ Daftar Bot", CallbackData: "m:bots"}},
			},
		)

	case strings.HasPrefix(data, "b:ad:"):
		botID := strings.TrimPrefix(data, "b:ad:")
		h.ackCallback(ctx, callbackID, "")
		h.editOrReplyButtons(ctx, chatID, messageID,
			fmt.Sprintf("⚠️ *Hapus bot permanen?*\nBot: `%s`\nData & pengaturan akan hilang selamanya.", botID),
			botConfirmButtons("delete", botID),
		)

	case strings.HasPrefix(data, "b:dd:"):
		botID := strings.TrimPrefix(data, "b:dd:")
		if err := h.ctrl.DeleteBot(ctx, actor, botID); err != nil {
			h.ackCallback(ctx, callbackID, "Gagal menghapus bot")
			h.editOrReplyButtons(ctx, chatID, messageID, "❌ "+ui.TelegramFriendlyError(err), [][]ui.InlineButton{{{Text: "⬅️ Kembali", CallbackData: "b:p:" + botID}}})
			return
		}
		h.ackCallback(ctx, callbackID, "Bot dihapus")
		h.showBotsView(ctx, chatID, messageID, actor)

	// Settings panel
	case strings.HasPrefix(data, "s:l:"):
		botID := strings.TrimPrefix(data, "s:l:")
		h.setActiveBotSafe(ctx, actor.TenantID, botID)
		h.ackCallback(ctx, callbackID, "")
		h.showSettingsPanel(ctx, chatID, messageID, actor, botID)

	case strings.HasPrefix(data, "s:px:"):
		botID := strings.TrimPrefix(data, "s:px:")
		h.ackCallback(ctx, callbackID, "")
		h.startWizard(ctx, chatID, userID, messageID, "setprefix", botID,
			"*✏️ Ubah Awalan Perintah*\n\nKetik simbol awalan baru (mis. `.`, `!`, atau `#`):",
			"s:l:"+botID,
		)

	case strings.HasPrefix(data, "s:pk:"):
		botID := strings.TrimPrefix(data, "s:pk:")
		h.ackCallback(ctx, callbackID, "")
		h.startWizard(ctx, chatID, userID, messageID, "setpack", botID,
			"*🏷️ Ubah Nama Stiker*\n\nKetik dengan format:\n`Nama Pack | Nama Pembuat`\n_Contoh: Stiker Keren | Budi_",
			"s:l:"+botID,
		)

	case strings.HasPrefix(data, "s:qp:"):
		prefix := strings.TrimPrefix(data, "s:qp:")
		botID := h.resolveBotID(ctx, actor, "")
		if botID == "" {
			h.ackCallback(ctx, callbackID, "Pilih bot dulu")
			return
		}
		if _, err := h.ctrl.SetCommandPrefix(ctx, actor, botID, prefix); err != nil {
			h.ackCallback(ctx, callbackID, "Gagal ubah awalan")
			return
		}
		h.ackCallback(ctx, callbackID, "Awalan: "+prefix)
		h.showSettingsPanel(ctx, chatID, messageID, actor, botID)

	case strings.HasPrefix(data, "s:sc:"):
		scope := strings.TrimPrefix(data, "s:sc:")
		botID := h.resolveBotID(ctx, actor, "")
		if botID == "" {
			h.ackCallback(ctx, callbackID, "Pilih bot dulu")
			return
		}
		if _, err := h.ctrl.SetBotScope(ctx, actor, botID, scope); err != nil {
			h.ackCallback(ctx, callbackID, "Gagal ubah lokasi")
			return
		}
		h.ackCallback(ctx, callbackID, "Lokasi: "+ui.TelegramScopeLabel(scope))
		h.showSettingsPanel(ctx, chatID, messageID, actor, botID)

	case strings.HasPrefix(data, "s:pb:"):
		botID := strings.TrimPrefix(data, "s:pb:")
		_, pol, err := h.ctrl.GetBotWithPolicy(ctx, actor, botID)
		if err != nil {
			h.ackCallback(ctx, callbackID, "Gagal memuat pengaturan")
			return
		}
		next := !pol.PublicFeatures
		if _, err := h.ctrl.UpdatePolicyFlags(ctx, actor, botID, next, pol.GroupEnabled); err != nil {
			h.ackCallback(ctx, callbackID, "Gagal ubah mode umum")
			return
		}
		h.ackCallback(ctx, callbackID, map[bool]string{true: "Umum: Aktif 🟢", false: "Umum: Mati ⚪"}[next])
		h.showSettingsPanel(ctx, chatID, messageID, actor, botID)

	case strings.HasPrefix(data, "s:mt:"):
		botID := strings.TrimPrefix(data, "s:mt:")
		b, _, err := h.ctrl.GetBotWithPolicy(ctx, actor, botID)
		if err != nil {
			h.ackCallback(ctx, callbackID, "Gagal memuat status")
			return
		}
		next := strings.ToLower(string(b.Status)) != "maintenance" && strings.ToLower(string(b.Status)) != "suspended"
		if _, err := h.ctrl.SetMaintenance(ctx, actor, botID, next); err != nil {
			h.ackCallback(ctx, callbackID, "Gagal ubah mode perbaikan")
			return
		}
		h.ackCallback(ctx, callbackID, map[bool]string{true: "Mode perbaikan aktif", false: "Mode perbaikan mati"}[next])
		h.showSettingsPanel(ctx, chatID, messageID, actor, botID)

	// WA Access panel
	case strings.HasPrefix(data, "a:l:"):
		botID := strings.TrimPrefix(data, "a:l:")
		h.setActiveBotSafe(ctx, actor.TenantID, botID)
		h.ackCallback(ctx, callbackID, "")
		h.showWAAccessPanel(ctx, chatID, messageID, actor, botID)

	case strings.HasPrefix(data, "a:oa:"):
		botID := strings.TrimPrefix(data, "a:oa:")
		h.ackCallback(ctx, callbackID, "")
		h.startWizard(ctx, chatID, userID, messageID, "owneradd", botID,
			"*➕ Tambah Admin WA*\n\nKetik nomor WhatsApp (contoh: `6281234567890`):",
			"a:l:"+botID,
		)

	case strings.HasPrefix(data, "a:od:"):
		botID := strings.TrimPrefix(data, "a:od:")
		h.ackCallback(ctx, callbackID, "")
		h.startWizard(ctx, chatID, userID, messageID, "ownerdel", botID,
			"*➖ Hapus Admin WA*\n\nKetik nomor WhatsApp yang ingin dihapus:",
			"a:l:"+botID,
		)

	case strings.HasPrefix(data, "a:al:"):
		botID := strings.TrimPrefix(data, "a:al:")
		h.ackCallback(ctx, callbackID, "")
		h.startWizard(ctx, chatID, userID, messageID, "allow", botID,
			"*➕ Beri Izin Kontrol WA*\n\nKetik nomor WhatsApp yang diizinkan:",
			"a:l:"+botID,
		)

	case strings.HasPrefix(data, "a:ua:"):
		botID := strings.TrimPrefix(data, "a:ua:")
		h.ackCallback(ctx, callbackID, "")
		h.startWizard(ctx, chatID, userID, messageID, "unallow", botID,
			"*➖ Cabut Izin Kontrol WA*\n\nKetik nomor WhatsApp yang ingin dicabut:",
			"a:l:"+botID,
		)

	// Group panels
	case strings.HasPrefix(data, "g:l:"):
		botID := strings.TrimPrefix(data, "g:l:")
		h.setActiveBotSafe(ctx, actor.TenantID, botID)
		h.ackCallback(ctx, callbackID, "")
		h.showGroupsPanel(ctx, chatID, messageID, actor, botID)

	case strings.HasPrefix(data, "g:s:"):
		botID := strings.TrimPrefix(data, "g:s:")
		h.setActiveBotSafe(ctx, actor.TenantID, botID)
		if err := h.ctrl.RequestSyncGroups(ctx, actor, botID); err != nil {
			h.ackCallback(ctx, callbackID, "Gagal sinkron")
			return
		}
		h.ackCallback(ctx, callbackID, "Sinkronisasi diminta ⏳")
		h.showGroupsPanel(ctx, chatID, messageID, actor, botID)

	case strings.HasPrefix(data, "g:p:"):
		idx, okIdx := parseCallbackIdx(data, "g:p:")
		botID := h.resolveBotID(ctx, actor, "")
		if !okIdx || botID == "" {
			h.ackCallback(ctx, callbackID, "Grup tidak ditemukan")
			return
		}
		h.ackCallback(ctx, callbackID, "")
		h.showGroupControlPanel(ctx, chatID, messageID, actor, botID, idx)

	case strings.HasPrefix(data, "g:t:"):
		idx, okIdx := parseCallbackIdx(data, "g:t:")
		botID := h.resolveBotID(ctx, actor, "")
		if !okIdx || botID == "" {
			h.ackCallback(ctx, callbackID, "Grup tidak ditemukan")
			return
		}
		_, groups, _, _, err := h.ctrl.ListGroups(ctx, actor, botID)
		if err != nil || idx < 0 || idx >= len(groups) {
			h.ackCallback(ctx, callbackID, "Daftar berubah, segarkan")
			h.showGroupsPanel(ctx, chatID, messageID, actor, botID)
			return
		}
		g := groups[idx]
		next := !g.Active
		if _, err := h.ctrl.SetGroupActive(ctx, actor, botID, g.GroupJID, next); err != nil {
			h.ackCallback(ctx, callbackID, ui.TelegramFriendlyError(err))
			return
		}
		h.ackCallback(ctx, callbackID, map[bool]string{true: "Grup aktif 🟢", false: "Grup dijeda ⚪"}[next])
		h.showGroupControlPanel(ctx, chatID, messageID, actor, botID, idx)

	case strings.HasPrefix(data, "g:a:"):
		idx, okIdx := parseCallbackIdx(data, "g:a:")
		botID := h.resolveBotID(ctx, actor, "")
		_, groups, _, _, err := h.ctrl.ListGroups(ctx, actor, botID)
		if !okIdx || err != nil || idx < 0 || idx >= len(groups) {
			h.ackCallback(ctx, callbackID, "Grup tidak ditemukan")
			return
		}
		if _, err := h.ctrl.ActivateGroup(ctx, actor, botID, groups[idx].GroupJID, groups[idx].Subject, 0); err != nil {
			h.ackCallback(ctx, callbackID, ui.TelegramFriendlyError(err))
			return
		}
		h.ackCallback(ctx, callbackID, "Slot diaktifkan ✅")
		h.showGroupControlPanel(ctx, chatID, messageID, actor, botID, idx)

	case strings.HasPrefix(data, "g:d:"):
		idx, okIdx := parseCallbackIdx(data, "g:d:")
		botID := h.resolveBotID(ctx, actor, "")
		_, groups, _, _, err := h.ctrl.ListGroups(ctx, actor, botID)
		if !okIdx || err != nil || idx < 0 || idx >= len(groups) {
			h.ackCallback(ctx, callbackID, "Grup tidak ditemukan")
			return
		}
		if err := h.ctrl.DeactivateGroup(ctx, actor, botID, groups[idx].GroupJID); err != nil {
			h.ackCallback(ctx, callbackID, ui.TelegramFriendlyError(err))
			return
		}
		h.ackCallback(ctx, callbackID, "Slot dilepas")
		h.showGroupControlPanel(ctx, chatID, messageID, actor, botID, idx)

	case strings.HasPrefix(data, "g:m:"):
		idx, okIdx := parseCallbackIdx(data, "g:m:")
		botID := h.resolveBotID(ctx, actor, "")
		if !okIdx || botID == "" {
			h.ackCallback(ctx, callbackID, "Grup tidak ditemukan")
			return
		}
		h.ackCallback(ctx, callbackID, "")
		h.showGroupModePanel(ctx, chatID, messageID, actor, botID, idx)

	case strings.HasPrefix(data, "gm:"):
		parts := strings.SplitN(strings.TrimPrefix(data, "gm:"), ":", 2)
		if len(parts) != 2 {
			h.ackCallback(ctx, callbackID, "")
			return
		}
		idx, err := strconv.Atoi(parts[0])
		mode := parts[1]
		botID := h.resolveBotID(ctx, actor, "")
		_, groups, _, _, listErr := h.ctrl.ListGroups(ctx, actor, botID)
		if err != nil || listErr != nil || idx < 0 || idx >= len(groups) {
			h.ackCallback(ctx, callbackID, "Grup tidak ditemukan")
			return
		}
		if _, err := h.ctrl.SetGroupMode(ctx, actor, botID, groups[idx].GroupJID, mode); err != nil {
			h.ackCallback(ctx, callbackID, ui.TelegramFriendlyError(err))
			return
		}
		h.ackCallback(ctx, callbackID, "Mode: "+mode)
		h.showGroupControlPanel(ctx, chatID, messageID, actor, botID, idx)

	case strings.HasPrefix(data, "g:g:"):
		idx, okIdx := parseCallbackIdx(data, "g:g:")
		botID := h.resolveBotID(ctx, actor, "")
		if !okIdx || botID == "" {
			h.ackCallback(ctx, callbackID, "Grup tidak ditemukan")
			return
		}
		h.ackCallback(ctx, callbackID, "")
		h.showGroupGuardPanel(ctx, chatID, messageID, actor, botID, idx)

	case strings.HasPrefix(data, "gg:"):
		parts := strings.SplitN(strings.TrimPrefix(data, "gg:"), ":", 2)
		if len(parts) != 2 {
			h.ackCallback(ctx, callbackID, "")
			return
		}
		idx, err := strconv.Atoi(parts[0])
		guardKey := parts[1]
		botID := h.resolveBotID(ctx, actor, "")
		_, groups, _, _, listErr := h.ctrl.ListGroups(ctx, actor, botID)
		if err != nil || listErr != nil || idx < 0 || idx >= len(groups) {
			h.ackCallback(ctx, callbackID, "Grup tidak ditemukan")
			return
		}
		next := !guardEnabled(groups[idx], guardKey)
		if _, err := h.ctrl.SetGroupGuard(ctx, actor, botID, groups[idx].GroupJID, guardKey, next); err != nil {
			h.ackCallback(ctx, callbackID, ui.TelegramFriendlyError(err))
			return
		}
		h.ackCallback(ctx, callbackID, guardKey+": "+map[bool]string{true: "Aktif 🟢", false: "Mati ⚪"}[next])
		h.showGroupGuardPanel(ctx, chatID, messageID, actor, botID, idx)

	case strings.HasPrefix(data, "g:xl:"):
		idx, okIdx := parseCallbackIdx(data, "g:xl:")
		botID := h.resolveBotID(ctx, actor, "")
		_, groups, _, _, err := h.ctrl.ListGroups(ctx, actor, botID)
		if !okIdx || err != nil || idx < 0 || idx >= len(groups) {
			h.ackCallback(ctx, callbackID, "Grup tidak ditemukan")
			return
		}
		name := groups[idx].Subject
		if name == "" {
			name = groups[idx].GroupJID
		}
		h.ackCallback(ctx, callbackID, "")
		h.editOrReplyButtons(ctx, chatID, messageID,
			fmt.Sprintf("⚠️ *Keluar dari grup?*\n*%s*", ui.TelegramEscape(name)),
			[][]ui.InlineButton{
				{
					{Text: "✅ Ya, Keluar", CallbackData: fmt.Sprintf("g:dl:%d", idx)},
					{Text: "❌ Batal", CallbackData: fmt.Sprintf("g:p:%d", idx)},
				},
			},
		)

	case strings.HasPrefix(data, "g:dl:"):
		idx, okIdx := parseCallbackIdx(data, "g:dl:")
		botID := h.resolveBotID(ctx, actor, "")
		_, groups, _, _, err := h.ctrl.ListGroups(ctx, actor, botID)
		if !okIdx || err != nil || idx < 0 || idx >= len(groups) {
			h.ackCallback(ctx, callbackID, "Grup tidak ditemukan")
			return
		}
		if err := h.ctrl.LeaveGroup(ctx, actor, botID, groups[idx].GroupJID); err != nil {
			h.ackCallback(ctx, callbackID, ui.TelegramFriendlyError(err))
			return
		}
		h.ackCallback(ctx, callbackID, "Bot keluar dari grup")
		h.showGroupsPanel(ctx, chatID, messageID, actor, botID)

	// Features panel
	case strings.HasPrefix(data, "f:l:"):
		botID := strings.TrimPrefix(data, "f:l:")
		h.setActiveBotSafe(ctx, actor.TenantID, botID)
		h.ackCallback(ctx, callbackID, "")
		h.showFeaturesPanel(ctx, chatID, messageID, actor, botID)

	case strings.HasPrefix(data, "f:t:"):
		key := strings.TrimPrefix(data, "f:t:")
		botID := h.resolveBotID(ctx, actor, "")
		if botID == "" {
			h.ackCallback(ctx, callbackID, "Pilih bot dulu")
			return
		}
		_, pol, err := h.ctrl.GetBotWithPolicy(ctx, actor, botID)
		if err != nil {
			h.ackCallback(ctx, callbackID, "Gagal memuat fitur")
			return
		}
		next := !pol.IsFeatureEnabled(key)
		if _, err := h.ctrl.SetFeatureEnabled(ctx, actor, botID, key, next); err != nil {
			h.ackCallback(ctx, callbackID, "Gagal ubah fitur")
			return
		}
		h.ackCallback(ctx, callbackID, key+": "+map[bool]string{true: "Aktif 🟢", false: "Mati ⚪"}[next])
		h.showFeaturesPanel(ctx, chatID, messageID, actor, botID)

	default:
		h.ackCallback(ctx, callbackID, "")
	}
}

func parseCallbackIdx(data, prefix string) (int, bool) {
	idx, err := strconv.Atoi(strings.TrimPrefix(data, prefix))
	return idx, err == nil && idx >= 0
}

func (h *Handler) showMainMenu(ctx context.Context, chatID, userID, messageID int64) {
	name := ""
	if t, err := h.repo.GetTenantByTelegramID(ctx, userID); err == nil {
		name = t.Name
	}
	text := ui.TelegramWelcome(true, name)
	if welcome := strings.TrimSpace(h.settings.Snapshot().Templates.WelcomeTelegram); welcome != "" {
		text = welcome + "\n\n" + text
	}
	h.editOrReplyButtons(ctx, chatID, messageID, text, mainMenuButtons())
}

func (h *Handler) showBotsView(ctx context.Context, chatID, messageID int64, actor tenant.Actor) {
	bots, err := h.ctrl.ListBots(ctx, actor, 50, 0)
	if err != nil {
		h.editOrReplyButtons(ctx, chatID, messageID, "❌ "+ui.TelegramFriendlyError(err), mainMenuButtons())
		return
	}
	if len(bots) == 0 {
		h.editOrReplyButtons(ctx, chatID, messageID, ui.TelegramBotList(bots), [][]ui.InlineButton{
			{{Text: "➕ Buat Bot", CallbackData: "m:new"}},
			{{Text: "🏠 Menu Utama", CallbackData: "m:home"}},
		})
		return
	}
	h.editOrReplyButtons(ctx, chatID, messageID,
		fmt.Sprintf("*Bot Kamu* (%d)\n\nKetuk salah satu bot untuk mengatur:", len(bots)),
		botListButtons(bots),
	)
}

func (h *Handler) showBotPanel(ctx context.Context, chatID, messageID int64, actor tenant.Actor, botID string) {
	b, pol, err := h.ctrl.GetBotWithPolicy(ctx, actor, botID)
	if err != nil {
		h.editOrReplyButtons(ctx, chatID, messageID, "❌ "+ui.TelegramFriendlyError(err), [][]ui.InlineButton{{{Text: "⬅️ Daftar Bot", CallbackData: "m:bots"}}})
		return
	}
	_, groups, maxGroups, _, _ := h.ctrl.ListGroups(ctx, actor, botID)
	activeGroups := 0
	for _, g := range groups {
		if g.Active {
			activeGroups++
		}
	}
	phone := b.PhoneNumber
	if phone == "" {
		phone = "belum terhubung"
	}
	pub := "Mati"
	if pol.PublicFeatures {
		pub = "Aktif"
	}
	text := fmt.Sprintf(
		"%s *%s* · %s\n%s · `%s`\n\nGrup: `%d/%d` · Awalan: `%s` · Umum: %s\nID: `%s`",
		ui.TelegramStatusIcon(string(b.Status)),
		ui.TelegramEscape(b.Label),
		ui.TelegramPlanLabel(b.Pool),
		ui.TelegramStatusLabel(string(b.Status)),
		phone,
		activeGroups,
		maxGroups,
		pol.EffectivePrefix(),
		pub,
		b.ID,
	)
	h.editOrReplyButtons(ctx, chatID, messageID, text, botPanelButtons(b))
}

func (h *Handler) showSettingsPanel(ctx context.Context, chatID, messageID int64, actor tenant.Actor, botID string) {
	b, pol, err := h.ctrl.GetBotWithPolicy(ctx, actor, botID)
	if err != nil {
		h.editOrReplyButtons(ctx, chatID, messageID, "❌ "+ui.TelegramFriendlyError(err), [][]ui.InlineButton{{{Text: "⬅️ Kembali", CallbackData: "b:p:" + botID}}})
		return
	}
	pubIcon, pubText := "⚪", "Mati"
	if pol.PublicFeatures {
		pubIcon, pubText = "🟢", "Aktif"
	}
	mtIcon, mtText := "⚪", "Mati"
	if strings.ToLower(string(b.Status)) == "maintenance" || strings.ToLower(string(b.Status)) == "suspended" {
		mtIcon, mtText = "🟢", "Aktif"
	}
	packName, packPub := pol.EffectiveStickerPack()
	text := fmt.Sprintf(
		"*⚙️ Pengaturan %s*\n\n• Awalan: `%s`\n• Lokasi: *%s*\n• Mode umum: %s\n• Perbaikan: %s\n• Stiker: %s • %s",
		ui.TelegramEscape(b.Label),
		pol.EffectivePrefix(),
		ui.TelegramScopeLabel(pol.EffectiveScope()),
		pubText,
		mtText,
		ui.TelegramEscape(packName),
		ui.TelegramEscape(packPub),
	)
	rows := [][]ui.InlineButton{
		{
			{Text: "Awalan .", CallbackData: "s:qp:."},
			{Text: "Awalan !", CallbackData: "s:qp:!"},
			{Text: "✏️ Lain", CallbackData: "s:px:" + botID},
		},
		{
			{Text: "Semua", CallbackData: "s:sc:all"},
			{Text: "Grup", CallbackData: "s:sc:group"},
			{Text: "Pribadi", CallbackData: "s:sc:private"},
		},
		{
			{Text: pubIcon + " Umum", CallbackData: "s:pb:" + botID},
			{Text: mtIcon + " Perbaikan", CallbackData: "s:mt:" + botID},
		},
		{
			{Text: "🏷️ Ubah Nama Stiker", CallbackData: "s:pk:" + botID},
		},
		{
			{Text: "⬅️ Panel Bot", CallbackData: "b:p:" + botID},
		},
	}
	h.editOrReplyButtons(ctx, chatID, messageID, text, rows)
}

func (h *Handler) showWAAccessPanel(ctx context.Context, chatID, messageID int64, actor tenant.Actor, botID string) {
	b, pol, err := h.ctrl.GetBotWithPolicy(ctx, actor, botID)
	if err != nil {
		h.editOrReplyButtons(ctx, chatID, messageID, "❌ "+ui.TelegramFriendlyError(err), [][]ui.InlineButton{{{Text: "⬅️ Kembali", CallbackData: "b:p:" + botID}}})
		return
	}
	text := fmt.Sprintf(
		"*🔑 Akses WA — %s*\n\n• Admin WA: `%d` nomor\n• Izin kontrol: `%d` nomor\n\nKetuk tombol di bawah untuk mengatur:",
		ui.TelegramEscape(b.Label),
		len(pol.OwnerWAJIDs),
		len(pol.AllowedWAJIDs),
	)
	rows := [][]ui.InlineButton{
		{
			{Text: "➕ Admin WA", CallbackData: "a:oa:" + botID},
			{Text: "➖ Admin WA", CallbackData: "a:od:" + botID},
		},
		{
			{Text: "➕ Izin Kontrol", CallbackData: "a:al:" + botID},
			{Text: "➖ Cabut Izin", CallbackData: "a:ua:" + botID},
		},
		{
			{Text: "⬅️ Panel Bot", CallbackData: "b:p:" + botID},
		},
	}
	h.editOrReplyButtons(ctx, chatID, messageID, text, rows)
}

func (h *Handler) showGroupsPanel(ctx context.Context, chatID, messageID int64, actor tenant.Actor, botID string) {
	b, groups, maxGroups, _, err := h.ctrl.ListGroups(ctx, actor, botID)
	if err != nil {
		h.editOrReplyButtons(ctx, chatID, messageID, "❌ "+ui.TelegramFriendlyError(err), [][]ui.InlineButton{{{Text: "⬅️ Kembali", CallbackData: "b:p:" + botID}}})
		return
	}
	var rows [][]ui.InlineButton
	activeCount := 0
	for i, g := range groups {
		if g.Active {
			activeCount++
		}
		if i >= 12 {
			continue
		}
		dot := "⚪"
		if g.Active {
			dot = "🟢"
		}
		name := g.Subject
		if name == "" {
			name = g.GroupJID
		}
		if len([]rune(name)) > 26 {
			name = string([]rune(name)[:26]) + "…"
		}
		rows = append(rows, []ui.InlineButton{
			{Text: fmt.Sprintf("%s %s", dot, name), CallbackData: fmt.Sprintf("g:p:%d", i)},
		})
	}
	rows = append(rows, []ui.InlineButton{
		{Text: "🔄 Sinkron Grup", CallbackData: "g:s:" + botID},
		{Text: "⬅️ Panel Bot", CallbackData: "b:p:" + botID},
	})
	if len(groups) == 0 {
		h.editOrReplyButtons(ctx, chatID, messageID,
			fmt.Sprintf("*Grup %s* (kuota `%d`)\n\nBelum ada grup tercatat.\nMasukkan bot ke grup WA lalu tekan *Sinkron Grup*.", ui.TelegramEscape(b.Label), maxGroups),
			rows,
		)
		return
	}
	h.editOrReplyButtons(ctx, chatID, messageID,
		fmt.Sprintf("*Grup %s* (`%d/%d` aktif)\n\nKetuk nama grup untuk mengatur:", ui.TelegramEscape(b.Label), activeCount, maxGroups),
		rows,
	)
}

func (h *Handler) showGroupControlPanel(ctx context.Context, chatID, messageID int64, actor tenant.Actor, botID string, idx int) {
	_, groups, _, _, err := h.ctrl.ListGroups(ctx, actor, botID)
	if err != nil || idx < 0 || idx >= len(groups) {
		h.showGroupsPanel(ctx, chatID, messageID, actor, botID)
		return
	}
	g := groups[idx]
	name := g.Subject
	if name == "" {
		name = g.GroupJID
	}
	dot, stateText, toggleText := "⚪", "Dijeda", "▶️ Aktifkan"
	if g.Active {
		dot, stateText, toggleText = "🟢", "Aktif", "⏸️ Jeda"
	}
	slotText, slotData := "➕ Aktifkan Slot", fmt.Sprintf("g:a:%d", idx)
	if g.Registered {
		slotText, slotData = "➖ Lepas Slot", fmt.Sprintf("g:d:%d", idx)
	}
	text := fmt.Sprintf(
		"%s *%s*\nStatus: %s · Mode: `%s`\nID: `%s`",
		dot, ui.TelegramEscape(name), stateText, g.Mode, g.GroupJID,
	)
	rows := [][]ui.InlineButton{
		{
			{Text: toggleText, CallbackData: fmt.Sprintf("g:t:%d", idx)},
			{Text: slotText, CallbackData: slotData},
		},
		{
			{Text: "🎯 Mode", CallbackData: fmt.Sprintf("g:m:%d", idx)},
			{Text: "🛡️ Proteksi", CallbackData: fmt.Sprintf("g:g:%d", idx)},
		},
		{
			{Text: "🚪 Keluar Grup", CallbackData: fmt.Sprintf("g:xl:%d", idx)},
			{Text: "⬅️ Daftar Grup", CallbackData: "g:l:" + botID},
		},
	}
	h.editOrReplyButtons(ctx, chatID, messageID, text, rows)
}

func (h *Handler) showGroupModePanel(ctx context.Context, chatID, messageID int64, actor tenant.Actor, botID string, idx int) {
	_, groups, _, _, err := h.ctrl.ListGroups(ctx, actor, botID)
	if err != nil || idx < 0 || idx >= len(groups) {
		h.showGroupsPanel(ctx, chatID, messageID, actor, botID)
		return
	}
	g := groups[idx]
	var rows [][]ui.InlineButton
	var cur []ui.InlineButton
	for _, m := range groupModeOptions {
		label := m
		if strings.EqualFold(g.Mode, m) {
			label = "✅ " + m
		}
		cur = append(cur, ui.InlineButton{Text: label, CallbackData: fmt.Sprintf("gm:%d:%s", idx, m)})
		if len(cur) == 2 {
			rows = append(rows, cur)
			cur = nil
		}
	}
	if len(cur) > 0 {
		rows = append(rows, cur)
	}
	rows = append(rows, []ui.InlineButton{{Text: "⬅️ Kembali", CallbackData: fmt.Sprintf("g:p:%d", idx)}})
	h.editOrReplyButtons(ctx, chatID, messageID, fmt.Sprintf("*🎯 Pilih Mode Grup*\nMode saat ini: `%s`", g.Mode), rows)
}

func (h *Handler) showGroupGuardPanel(ctx context.Context, chatID, messageID int64, actor tenant.Actor, botID string, idx int) {
	_, groups, _, _, err := h.ctrl.ListGroups(ctx, actor, botID)
	if err != nil || idx < 0 || idx >= len(groups) {
		h.showGroupsPanel(ctx, chatID, messageID, actor, botID)
		return
	}
	g := groups[idx]
	var rows [][]ui.InlineButton
	var cur []ui.InlineButton
	for _, opt := range groupGuardOptions {
		dot := "⚪"
		if guardEnabled(g, opt.key) {
			dot = "🟢"
		}
		cur = append(cur, ui.InlineButton{
			Text:         fmt.Sprintf("%s %s", dot, opt.label),
			CallbackData: fmt.Sprintf("gg:%d:%s", idx, opt.key),
		})
		if len(cur) == 2 {
			rows = append(rows, cur)
			cur = nil
		}
	}
	if len(cur) > 0 {
		rows = append(rows, cur)
	}
	rows = append(rows, []ui.InlineButton{{Text: "⬅️ Kembali", CallbackData: fmt.Sprintf("g:p:%d", idx)}})
	h.editOrReplyButtons(ctx, chatID, messageID, "*🛡️ Proteksi Grup*\n\nKetuk untuk nyala/matikan:", rows)
}

func (h *Handler) showFeaturesPanel(ctx context.Context, chatID, messageID int64, actor tenant.Actor, botID string) {
	b, pol, err := h.ctrl.GetBotWithPolicy(ctx, actor, botID)
	if err != nil {
		h.editOrReplyButtons(ctx, chatID, messageID, "❌ "+ui.TelegramFriendlyError(err), [][]ui.InlineButton{{{Text: "⬅️ Kembali", CallbackData: "b:p:" + botID}}})
		return
	}
	features := control.CatalogFeatures()
	var rows [][]ui.InlineButton
	var current []ui.InlineButton
	for _, f := range features {
		dot := "🟢"
		if !pol.IsFeatureEnabled(f.Key) {
			dot = "⚪"
		}
		current = append(current, ui.InlineButton{
			Text:         fmt.Sprintf("%s %s", dot, f.Label),
			CallbackData: "f:t:" + f.Key,
		})
		if len(current) == 2 {
			rows = append(rows, current)
			current = nil
		}
	}
	if len(current) > 0 {
		rows = append(rows, current)
	}
	rows = append(rows, []ui.InlineButton{
		{Text: "⬅️ Panel Bot", CallbackData: "b:p:" + botID},
	})
	h.editOrReplyButtons(ctx, chatID, messageID,
		fmt.Sprintf("*🧩 Fitur %s*\n\nKetuk tombol untuk nyala/matikan:", ui.TelegramEscape(b.Label)),
		rows,
	)
}
