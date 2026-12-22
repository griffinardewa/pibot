package handler

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"pibot/shared/core/communication"
	"pibot/shared/core/control"
	coreruntime "pibot/shared/core/runtime"
	"pibot/shared/core/tenant"
	"pibot/shared/ui"
)

// OnCommand dispatches parity control commands for bot lifecycle, owners, groups, and features.
func (h *Handler) OnCommand(ctx context.Context, chatID, userID int64, cmd string, args []string) {
	actor, ok := h.resolveActor(ctx, chatID, userID)
	if !ok {
		return
	}
	h.clearPendingInput(userID)

	start := time.Now()
	defer func() {
		if h.analytics != nil {
			h.analytics.Record("telegram", strings.TrimPrefix(cmd, "/"), true, time.Since(start))
		}
	}()

	switch cmd {
	case "/help":
		topic := ""
		if len(args) > 0 {
			topic = args[0]
		} else {
			topic = "panduan"
		}
		h.replyButtons(ctx, chatID, ui.TelegramHelp(topic, ""), helpTopicActionButtons(topic))
	case "/inbox", "/lapor", "/tiket":
		if chatID != userID {
			h.reply(ctx, chatID, "ℹ️ Buka chat pribadi bot untuk akses inbox & tiket.")
			return
		}
		store := h.ctrl.Communication()
		switch cmd {
		case "/inbox":
			items, err := store.Inbox(ctx, actor.TenantID, "telegram")
			if err != nil {
				h.replyButtons(ctx, chatID, "❌ Inbox belum tersedia.", [][]ui.InlineButton{{{Text: "⬅️ Info & Kuota", CallbackData: "m:inf"}, {Text: "🏠 Menu", CallbackData: "m:home"}}})
				return
			}
			h.replyButtons(ctx, chatID, communication.FormatInbox(items), [][]ui.InlineButton{
				{{Text: "⬅️ Info & Kuota", CallbackData: "m:inf"}, {Text: "🏠 Menu", CallbackData: "m:home"}},
			})
		case "/tiket":
			items, err := store.Tickets(ctx, actor.TenantID)
			if err != nil {
				h.replyButtons(ctx, chatID, "❌ Tiket belum tersedia.", [][]ui.InlineButton{{{Text: "🏠 Menu Utama", CallbackData: "m:home"}}})
				return
			}
			h.replyButtons(ctx, chatID, communication.FormatTickets(items), [][]ui.InlineButton{
				{{Text: "📝 Kirim Laporan", CallbackData: "m:lpr"}},
				{{Text: "⬅️ Bantuan", CallbackData: "m:sup"}, {Text: "🏠 Menu", CallbackData: "m:home"}},
			})
		case "/lapor":
			message := strings.TrimSpace(strings.Join(args, " "))
			if message == "" {
				h.startWizard(ctx, chatID, userID, 0, "lapor", "",
					"*📝 Kirim Laporan*\n\nKetik pesan atau kendala kamu:",
					"m:sup",
				)
				return
			}
			id, err := store.CreateTicket(ctx, actor.TenantID, "Laporan Telegram", message)
			if err != nil {
				h.replyButtons(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err), [][]ui.InlineButton{
					{{Text: "⬅️ Bantuan", CallbackData: "m:sup"}, {Text: "🏠 Menu", CallbackData: "m:home"}},
				})
				return
			}
			h.replyButtons(ctx, chatID, fmt.Sprintf("✅ Laporan terkirim (Tiket `#%d`).", id), [][]ui.InlineButton{
				{{Text: "🎫 Lihat Tiket", CallbackData: "m:tkt"}, {Text: "🏠 Menu", CallbackData: "m:home"}},
			})
		}
	case "/use":
		h.cmdUseBot(ctx, chatID, actor, args)
	case "/newbot":
		h.cmdNewBot(ctx, chatID, userID, actor, args)
	case "/status":
		h.cmdStatus(ctx, chatID, actor, args)
	case "/sys", "/health":
		h.cmdSystemHealth(ctx, chatID, actor)
	case "/quota":
		h.cmdQuota(ctx, chatID, actor)
	case "/ban":
		if h.allowPlatformBan(ctx, chatID, actor) {
			h.cmdBan(ctx, chatID, args)
		}
	case "/unban":
		if h.allowPlatformBan(ctx, chatID, actor) {
			h.cmdUnban(ctx, chatID, args)
		}
	case "/setpack":
		h.cmdSetPack(ctx, chatID, userID, actor, args)
	case "/analytics":
		h.cmdAnalytics(ctx, chatID)
	case "/startbot", "/pause", "/restart":
		h.cmdLifecycle(ctx, chatID, actor, cmd, args)
	case "/owneradd", "/ownerdel", "/allow", "/unallow":
		h.cmdOwner(ctx, chatID, userID, actor, cmd, args)
	case "/groups", "/syncgroups":
		h.cmdGroupsListOrSync(ctx, chatID, actor, cmd, args)
	case "/groupadd", "/groupdel", "/groupon", "/groupoff", "/leavegroup":
		h.cmdGroupAction(ctx, chatID, actor, cmd, args)
	case "/groupmode":
		h.cmdGroupMode(ctx, chatID, actor, args)
	case "/groupguard":
		h.cmdGroupGuard(ctx, chatID, actor, args)
	case "/features":
		h.cmdFeatures(ctx, chatID, actor, args)
	case "/feature":
		h.cmdToggleFeature(ctx, chatID, actor, args)
	case "/setprefix", "/scope", "/public", "/maintenance":
		h.cmdRuntimeSetting(ctx, chatID, actor, cmd, args)
	default:
		h.OnUnknown(ctx, chatID, userID)
	}
}

func parseOnOff(raw string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "on", "true", "1", "aktif", "ya":
		return true, true
	case "off", "false", "0", "nonaktif", "mati":
		return false, true
	default:
		return false, false
	}
}

func (h *Handler) reply(ctx context.Context, chatID int64, text string) {
	_ = h.sender.SendMessage(ctx, chatID, text)
}

func (h *Handler) cmdSystemHealth(ctx context.Context, chatID int64, actor tenant.Actor) {
	isAdmin := false
	if h.repo != nil && actor.TenantID != "" {
		if t, err := h.repo.GetTenant(ctx, actor.TenantID); err == nil && t.Role == "admin" {
			isAdmin = true
		}
	}
	if !isAdmin {
		h.replyButtons(ctx, chatID, "✅ *Sistem normal*\nBot siap digunakan.", [][]ui.InlineButton{
			{{Text: "🏠 Menu Utama", CallbackData: "m:home"}},
		})
		return
	}
	snap := coreruntime.CollectSnapshot("telegram-bot", h.startedAt, nil)
	h.reply(ctx, chatID, coreruntime.FormatDiagnostics(snap))
}

func (h *Handler) cmdQuota(ctx context.Context, chatID int64, actor tenant.Actor) {
	plan := "free"
	if h.repo != nil && actor.TenantID != "" {
		if t, err := h.repo.GetTenant(ctx, actor.TenantID); err == nil && t.Plan != "" {
			plan = string(t.Plan)
		}
	}
	used, limit := h.quota.Usage(actor.TenantID, plan)
	planLabel := ui.TelegramPlanLabel(plan)
	txt := fmt.Sprintf("🎟️ *Kuota Harian* · %s\nTerpakai: `%d` (tanpa batas)", planLabel, used)
	if limit > 0 {
		txt = fmt.Sprintf("🎟️ *Kuota Harian* · %s\nTerpakai: `%d dari %d`", planLabel, used, limit)
	}
	h.replyButtons(ctx, chatID, txt, [][]ui.InlineButton{
		{{Text: "🏠 Menu Utama", CallbackData: "m:home"}},
	})
}

func (h *Handler) cmdBan(ctx context.Context, chatID int64, args []string) {
	if len(args) == 0 {
		h.reply(ctx, chatID, "ℹ️ Format: `/ban <nomor/ID> [alasan]`")
		return
	}
	reason := strings.TrimSpace(strings.Join(args[1:], " "))
	h.bans.Ban(args[0], reason, 0)
	h.reply(ctx, chatID, fmt.Sprintf("✅ `%s` diblokir.", args[0]))
}

func (h *Handler) allowPlatformBan(ctx context.Context, chatID int64, actor tenant.Actor) bool {
	if account, err := h.repo.GetTenant(ctx, actor.TenantID); err == nil && account.Role == "admin" {
		return true
	}
	h.reply(ctx, chatID, "❌ Khusus admin platform.")
	return false
}

func (h *Handler) cmdUnban(ctx context.Context, chatID int64, args []string) {
	if len(args) == 0 {
		h.reply(ctx, chatID, "ℹ️ Format: `/unban <nomor/ID>`")
		return
	}
	if h.bans.Unban(args[0]) {
		h.reply(ctx, chatID, fmt.Sprintf("✅ Blokir `%s` dibuka.", args[0]))
		return
	}
	h.reply(ctx, chatID, fmt.Sprintf("ℹ️ `%s` tidak ada di daftar blokir.", args[0]))
}

func (h *Handler) cmdSetPack(ctx context.Context, chatID, userID int64, actor tenant.Actor, args []string) {
	if len(args) < 2 {
		botID := h.resolveBotID(ctx, actor, "")
		if botID == "" {
			h.showBotsView(ctx, chatID, 0, actor)
			return
		}
		h.startWizard(ctx, chatID, userID, 0, "setpack", botID,
			"*🏷️ Ubah Nama Stiker*\n\nKetik dengan format:\n`Nama Pack | Nama Pembuat`\n_Contoh: Stiker Keren | Budi_",
			"s:l:"+botID,
		)
		return
	}
	botID := args[0]
	raw := strings.TrimSpace(strings.Join(args[1:], " "))
	packName, pub, _ := strings.Cut(raw, "|")
	pol, err := h.ctrl.SetStickerPack(ctx, actor, botID, packName, pub)
	if err != nil {
		h.reply(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err))
		return
	}
	effName, effPub := pol.EffectiveStickerPack()
	h.reply(ctx, chatID, fmt.Sprintf("✅ Nama stiker diubah: *%s* • %s", ui.TelegramEscape(effName), ui.TelegramEscape(effPub)))
}

func (h *Handler) cmdAnalytics(ctx context.Context, chatID int64) {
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
	h.replyButtons(ctx, chatID, b.String(), [][]ui.InlineButton{
		{{Text: "🏠 Menu Utama", CallbackData: "m:home"}},
	})
}

func (h *Handler) cmdUseBot(ctx context.Context, chatID int64, actor tenant.Actor, args []string) {
	if len(args) < 1 {
		h.showBotsView(ctx, chatID, 0, actor)
		return
	}
	botID := strings.TrimSpace(args[0])
	b, _, err := h.ctrl.GetBotWithPolicy(ctx, actor, botID)
	if err != nil {
		h.reply(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err))
		return
	}
	if activeRepo, ok := h.repo.(tenant.ActiveBotRepository); ok {
		if err := activeRepo.SetActiveBot(ctx, actor.TenantID, b.ID); err != nil {
			h.reply(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err))
			return
		}
	}
	h.showBotPanel(ctx, chatID, 0, actor, b.ID)
}

func (h *Handler) cmdNewBot(ctx context.Context, chatID, userID int64, actor tenant.Actor, args []string) {
	label := strings.TrimSpace(strings.Join(args, " "))
	if label == "" {
		h.startWizard(ctx, chatID, userID, 0, "newbot", "",
			"*➕ Buat Bot Baru*\n\nKetik nama bot yang kamu inginkan:\n_Contoh: Bot Toko Budi_",
			"m:home",
		)
		return
	}
	b, _, err := h.ctrl.CreateBot(ctx, actor, control.CreateBotRequest{
		TenantID:         actor.TenantID,
		Label:            label,
		OwnerTelegramIDs: []int64{userID},
		PublicFeatures:   true,
		GroupEnabled:     true,
	})
	if err != nil {
		h.reply(ctx, chatID, fmt.Sprintf("❌ Gagal membuat bot.\n%s", ui.TelegramFriendlyError(err)))
		return
	}
	h.setActiveBotSafe(ctx, actor.TenantID, b.ID)
	h.replyButtons(ctx, chatID,
		fmt.Sprintf("✅ Bot *%s* siap dipakai! (Paket Gratis)\nID: `%s`\n\nKetuk *Scan QR* di bawah untuk menghubungkan WhatsApp.", ui.TelegramEscape(b.Label), b.ID),
		[][]ui.InlineButton{
			{
				{Text: "📷 Scan QR Sekarang", CallbackData: "b:q:" + b.ID},
				{Text: "📊 Panel Bot", CallbackData: "b:p:" + b.ID},
			},
		},
	)
}

func (h *Handler) cmdStatus(ctx context.Context, chatID int64, actor tenant.Actor, args []string) {
	explicit := ""
	if len(args) > 0 {
		explicit = args[0]
	}
	botID := h.resolveBotID(ctx, actor, explicit)
	if botID == "" {
		h.showBotsView(ctx, chatID, 0, actor)
		return
	}
	h.showBotPanel(ctx, chatID, 0, actor, botID)
}

func (h *Handler) cmdLifecycle(ctx context.Context, chatID int64, actor tenant.Actor, cmd string, args []string) {
	explicit := ""
	if len(args) > 0 {
		explicit = args[0]
	}
	botID := h.resolveBotID(ctx, actor, explicit)
	if botID == "" {
		h.showBotsView(ctx, chatID, 0, actor)
		return
	}
	var err error
	var label string
	switch cmd {
	case "/startbot":
		err = h.ctrl.StartBot(ctx, actor, botID)
		label = "dinyalakan"
	case "/pause":
		err = h.ctrl.PauseBot(ctx, actor, botID)
		label = "dijeda"
	case "/restart":
		err = h.ctrl.RestartBot(ctx, actor, botID)
		label = "dimulai ulang"
	}
	if err != nil {
		h.reply(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err))
		return
	}
	h.replyButtons(ctx, chatID, fmt.Sprintf("✅ Bot sudah %s.", label), [][]ui.InlineButton{
		{{Text: "📊 Panel Bot", CallbackData: "b:p:" + botID}},
	})
}

func (h *Handler) cmdOwner(ctx context.Context, chatID, userID int64, actor tenant.Actor, cmd string, args []string) {
	if len(args) < 2 {
		botID := h.resolveBotID(ctx, actor, "")
		if botID == "" {
			h.showBotsView(ctx, chatID, 0, actor)
			return
		}
		switch cmd {
		case "/owneradd":
			h.startWizard(ctx, chatID, userID, 0, "owneradd", botID, "*➕ Tambah Admin WA*\n\nKetik nomor WhatsApp (contoh: `6281234567890`):", "a:l:"+botID)
		case "/ownerdel":
			h.startWizard(ctx, chatID, userID, 0, "ownerdel", botID, "*➖ Hapus Admin WA*\n\nKetik nomor WhatsApp yang ingin dihapus:", "a:l:"+botID)
		case "/allow":
			h.startWizard(ctx, chatID, userID, 0, "allow", botID, "*➕ Beri Izin Kontrol WA*\n\nKetik nomor WhatsApp yang diizinkan:", "a:l:"+botID)
		case "/unallow":
			h.startWizard(ctx, chatID, userID, 0, "unallow", botID, "*➖ Cabut Izin Kontrol WA*\n\nKetik nomor WhatsApp yang ingin dicabut:", "a:l:"+botID)
		}
		return
	}
	botID, phone := args[0], args[1]
	switch cmd {
	case "/owneradd":
		if _, err := h.ctrl.AddAllowedWA(ctx, actor, botID, phone, true); err != nil {
			h.reply(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err))
			return
		}
		h.reply(ctx, chatID, fmt.Sprintf("✅ `%s` ditambahkan sebagai admin WA.", phone))
	case "/allow":
		if _, err := h.ctrl.AddAllowedWA(ctx, actor, botID, phone, false); err != nil {
			h.reply(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err))
			return
		}
		h.reply(ctx, chatID, fmt.Sprintf("✅ `%s` sekarang boleh kontrol bot.", phone))
	default:
		if _, err := h.ctrl.RemoveAllowedWA(ctx, actor, botID, phone); err != nil {
			h.reply(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err))
			return
		}
		h.reply(ctx, chatID, fmt.Sprintf("✅ Izin `%s` dicabut.", phone))
	}
}

func (h *Handler) cmdGroupsListOrSync(ctx context.Context, chatID int64, actor tenant.Actor, cmd string, args []string) {
	explicit := ""
	if len(args) > 0 {
		explicit = args[0]
	}
	botID := h.resolveBotID(ctx, actor, explicit)
	if botID == "" {
		h.showBotsView(ctx, chatID, 0, actor)
		return
	}
	if cmd == "/syncgroups" {
		if err := h.ctrl.RequestSyncGroups(ctx, actor, botID); err != nil {
			h.reply(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err))
			return
		}
		h.replyButtons(ctx, chatID, "⏳ Daftar grup sedang diperbarui.", [][]ui.InlineButton{
			{{Text: "👥 Lihat Grup", CallbackData: "g:l:" + botID}},
		})
		return
	}
	h.showGroupsPanel(ctx, chatID, 0, actor, botID)
}

func (h *Handler) cmdGroupAction(ctx context.Context, chatID int64, actor tenant.Actor, cmd string, args []string) {
	if len(args) < 2 {
		botID := h.resolveBotID(ctx, actor, "")
		if botID == "" {
			h.showBotsView(ctx, chatID, 0, actor)
			return
		}
		h.showGroupsPanel(ctx, chatID, 0, actor, botID)
		return
	}
	botID, groupJID := strings.TrimSpace(args[0]), strings.TrimSpace(args[1])

	switch cmd {
	case "/groupadd":
		days := 0
		if len(args) >= 3 {
			if parsed, err := strconv.Atoi(args[2]); err == nil && parsed > 0 {
				days = parsed
			}
		}
		g, err := h.ctrl.ActivateGroup(ctx, actor, botID, groupJID, "", days)
		if err != nil {
			h.reply(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err))
			return
		}
		expLabel := "selamanya"
		if g.ExpiresAt != nil {
			rem := max(1, int(time.Until(*g.ExpiresAt).Hours()/24))
			expLabel = fmt.Sprintf("%d hari", rem)
		}
		h.reply(ctx, chatID, fmt.Sprintf("✅ Grup diaktifkan (%s).", expLabel))
	case "/groupdel":
		if err := h.ctrl.DeactivateGroup(ctx, actor, botID, groupJID); err != nil {
			h.reply(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err))
			return
		}
		h.reply(ctx, chatID, "✅ Slot grup dilepas.")
	case "/groupon", "/groupoff":
		on := cmd == "/groupon"
		if _, err := h.ctrl.SetGroupActive(ctx, actor, botID, groupJID, on); err != nil {
			h.reply(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err))
			return
		}
		h.reply(ctx, chatID, fmt.Sprintf("✅ Bot di grup: *%s*", map[bool]string{true: "Aktif", false: "Dijeda"}[on]))
	case "/leavegroup":
		if err := h.ctrl.LeaveGroup(ctx, actor, botID, groupJID); err != nil {
			h.reply(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err))
			return
		}
		h.reply(ctx, chatID, "✅ Bot keluar dari grup.")
	}
}

func (h *Handler) cmdGroupMode(ctx context.Context, chatID int64, actor tenant.Actor, args []string) {
	if len(args) < 3 {
		botID := h.resolveBotID(ctx, actor, "")
		if botID == "" {
			h.showBotsView(ctx, chatID, 0, actor)
			return
		}
		h.showGroupsPanel(ctx, chatID, 0, actor, botID)
		return
	}
	g, err := h.ctrl.SetGroupMode(ctx, actor, args[0], args[1], args[2])
	if err != nil {
		h.reply(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err))
		return
	}
	h.reply(ctx, chatID, fmt.Sprintf("✅ Mode grup: *%s*", g.Mode))
}

func (h *Handler) cmdGroupGuard(ctx context.Context, chatID int64, actor tenant.Actor, args []string) {
	if len(args) < 4 {
		botID := h.resolveBotID(ctx, actor, "")
		if botID == "" {
			h.showBotsView(ctx, chatID, 0, actor)
			return
		}
		h.showGroupsPanel(ctx, chatID, 0, actor, botID)
		return
	}
	on, valid := parseOnOff(args[3])
	if !valid {
		h.reply(ctx, chatID, "ℹ️ Pilih `on` atau `off`.")
		return
	}
	if _, err := h.ctrl.SetGroupGuard(ctx, actor, args[0], args[1], args[2], on); err != nil {
		h.reply(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err))
		return
	}
	h.reply(ctx, chatID, fmt.Sprintf("✅ Proteksi `%s`: *%s*", args[2], map[bool]string{true: "Aktif", false: "Mati"}[on]))
}

func (h *Handler) cmdFeatures(ctx context.Context, chatID int64, actor tenant.Actor, args []string) {
	explicit := ""
	if len(args) > 0 {
		explicit = args[0]
	}
	botID := h.resolveBotID(ctx, actor, explicit)
	if botID == "" {
		h.showBotsView(ctx, chatID, 0, actor)
		return
	}
	h.showFeaturesPanel(ctx, chatID, 0, actor, botID)
}

func (h *Handler) cmdToggleFeature(ctx context.Context, chatID int64, actor tenant.Actor, args []string) {
	if len(args) < 3 {
		botID := h.resolveBotID(ctx, actor, "")
		if botID == "" {
			h.showBotsView(ctx, chatID, 0, actor)
			return
		}
		h.showFeaturesPanel(ctx, chatID, 0, actor, botID)
		return
	}
	on, valid := parseOnOff(args[2])
	if !valid {
		h.reply(ctx, chatID, "ℹ️ Pilih `on` (nyala) atau `off` (mati).")
		return
	}
	if _, err := h.ctrl.SetFeatureEnabled(ctx, actor, args[0], args[1], on); err != nil {
		h.reply(ctx, chatID, fmt.Sprintf("❌ Gagal mengubah fitur.\n%s", ui.TelegramFriendlyError(err)))
		return
	}
	h.reply(ctx, chatID, fmt.Sprintf("✅ Fitur `%s`: *%s*", args[1], map[bool]string{true: "Aktif", false: "Mati"}[on]))
}

func (h *Handler) cmdRuntimeSetting(ctx context.Context, chatID int64, actor tenant.Actor, cmd string, args []string) {
	if len(args) < 2 {
		botID := h.resolveBotID(ctx, actor, "")
		if botID == "" {
			h.showBotsView(ctx, chatID, 0, actor)
			return
		}
		h.showSettingsPanel(ctx, chatID, 0, actor, botID)
		return
	}
	botID, val := args[0], args[1]

	switch cmd {
	case "/setprefix":
		pol, err := h.ctrl.SetCommandPrefix(ctx, actor, botID, val)
		if err != nil {
			h.reply(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err))
			return
		}
		h.reply(ctx, chatID, fmt.Sprintf("✅ Awalan perintah: `%s`", pol.EffectivePrefix()))
	case "/scope":
		pol, err := h.ctrl.SetBotScope(ctx, actor, botID, val)
		if err != nil {
			h.reply(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err))
			return
		}
		h.reply(ctx, chatID, fmt.Sprintf("✅ Lokasi aktif: *%s*", ui.TelegramScopeLabel(pol.EffectiveScope())))
	case "/public":
		on, valid := parseOnOff(val)
		if !valid {
			h.reply(ctx, chatID, "ℹ️ Format: `/public <id_bot> <on|off>`")
			return
		}
		_, curPol, err := h.ctrl.GetBotWithPolicy(ctx, actor, botID)
		if err != nil {
			h.reply(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err))
			return
		}
		if _, err := h.ctrl.UpdatePolicyFlags(ctx, actor, botID, on, curPol.GroupEnabled); err != nil {
			h.reply(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err))
			return
		}
		h.reply(ctx, chatID, fmt.Sprintf("✅ Mode umum: *%s*", map[bool]string{true: "Aktif", false: "Mati"}[on]))
	case "/maintenance":
		on, valid := parseOnOff(val)
		if !valid {
			h.reply(ctx, chatID, "ℹ️ Format: `/maintenance <id_bot> <on|off>`")
			return
		}
		b, err := h.ctrl.SetMaintenance(ctx, actor, botID, on)
		if err != nil {
			h.reply(ctx, chatID, "❌ "+ui.TelegramFriendlyError(err))
			return
		}
		h.reply(ctx, chatID, fmt.Sprintf("✅ Status bot: *%s*", ui.TelegramStatusLabel(string(b.Status))))
	}
}
