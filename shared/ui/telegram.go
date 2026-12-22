package ui

import (
	"fmt"
	"strings"

	"pibot/shared/core/tenant"
)

// InlineButton represents a tappable Telegram inline keyboard button.
type InlineButton struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data,omitempty"`
	URL          string `json:"url,omitempty"`
}

// TelegramEscape escapes special characters for Telegram legacy Markdown v1
// outside code spans so dynamic names or errors never break message formatting.
func TelegramEscape(s string) string {
	r := strings.NewReplacer(
		"_", `\_`,
		"*", `\*`,
		"`", `\'`,
		"[", `\[`,
	)
	return r.Replace(s)
}

// TelegramStatusIcon returns a compact status indicator dot for a bot status.
func TelegramStatusIcon(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "connected", "active":
		return "🟢"
	case "pairing", "reconnecting", "pending":
		return "🟡"
	case "suspended", "paused", "maintenance":
		return "⏸️"
	case "expired":
		return "⏰"
	case "disconnected", "error":
		return "🔴"
	default:
		return "⚪"
	}
}

// TelegramStatusLabel returns a plain Indonesian label for a bot status.
func TelegramStatusLabel(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "connected", "active":
		return "Terhubung"
	case "pairing":
		return "Menunggu scan QR"
	case "reconnecting":
		return "Menyambungkan ulang"
	case "pending":
		return "Menunggu"
	case "suspended", "paused":
		return "Dijeda"
	case "maintenance":
		return "Mode perbaikan"
	case "expired":
		return "Kedaluwarsa"
	case "disconnected":
		return "Terputus"
	case "error":
		return "Bermasalah"
	default:
		if strings.TrimSpace(status) == "" {
			return "Tidak diketahui"
		}
		return TelegramEscape(status)
	}
}

// TelegramPlanLabel returns a user-friendly plan name in Indonesian.
func TelegramPlanLabel(pool string) string {
	switch strings.ToLower(strings.TrimSpace(pool)) {
	case "", "free":
		return "Gratis"
	case "plus":
		return "Plus"
	case "pro":
		return "Pro"
	case "business", "enterprise":
		return "Bisnis"
	default:
		return TelegramEscape(strings.ToUpper(strings.TrimSpace(pool)))
	}
}

// TelegramScopeLabel returns a plain Indonesian label for a bot's reply scope.
func TelegramScopeLabel(scope string) string {
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "", "all", "semua":
		return "Semua chat"
	case "group", "grup":
		return "Grup saja"
	case "private", "pribadi":
		return "Chat pribadi"
	default:
		return TelegramEscape(scope)
	}
}

// TelegramFriendlyError maps common internal errors to plain Indonesian guidance
// so lay users are not shown raw database or state-machine error strings.
func TelegramFriendlyError(err error) string {
	if err == nil {
		return "Terjadi kendala. Coba lagi sebentar."
	}
	raw := strings.ToLower(err.Error())
	switch {
	case strings.Contains(raw, "not found"), strings.Contains(raw, "no rows"):
		return "Data tidak ditemukan. Cek daftar bot di `/bots`."
	case strings.Contains(raw, "invalid bot status transition"):
		return "Aksi tidak bisa dilakukan saat status bot sekarang. Cek `/status` dulu."
	case strings.Contains(raw, "quota"), strings.Contains(raw, "limit"), strings.Contains(raw, "kuota"), strings.Contains(raw, "batas"):
		return "Kuota sudah penuh. Nonaktifkan yang tidak dipakai atau upgrade paket."
	case strings.Contains(raw, "forbidden"), strings.Contains(raw, "unauthorized"), strings.Contains(raw, "permission"), strings.Contains(raw, "akses"):
		return "Kamu tidak punya izin untuk aksi ini."
	case strings.Contains(raw, "already exists"), strings.Contains(raw, "duplicate"):
		return "Data tersebut sudah terdaftar."
	case strings.Contains(raw, "invalid"), strings.Contains(raw, "tidak valid"):
		return "Format atau nilai yang dimasukkan belum benar. Cek `/help`."
	case strings.Contains(raw, "timeout"), strings.Contains(raw, "deadline"):
		return "Koneksi sedang lambat. Coba lagi beberapa detik lagi."
	default:
		msg := strings.TrimSpace(err.Error())
		if len([]rune(msg)) > 140 {
			msg = string([]rune(msg)[:140]) + "…"
		}
		return TelegramEscape(msg)
	}
}

// TelegramHelp returns a focused, easy-to-read help menu by topic.
// Commands are written without backticks so Telegram renders them as tappable blue links.
func TelegramHelp(topic, tenantName string) string {
	switch strings.ToLower(strings.TrimSpace(topic)) {
	case "panduan", "help":
		return `*💬 Bantuan & Panduan*

Ketuk perintah biru atau tombol di bawah:

• /lapor — kirim laporan ke tim Pibot
• /tiket — lihat balasan laporan
• /help grup — panduan grup & proteksi
• /help fitur — panduan fitur & pengaturan
• /help izin — panduan admin & izin WA
• /help semua — semua 39 perintah`

	case "grup", "group", "groups":
		return `*👥 Panduan Grup & Proteksi*

Ketuk langsung untuk membuka menu grup:

• /groups — lihat & kelola grup
• /syncgroups — perbarui daftar grup dari WA
• /groupadd — aktifkan slot grup
• /groupdel — lepas slot grup
• /groupon — aktifkan bot di grup
• /groupoff — jeda bot di grup
• /groupmode — atur mode grup
• /groupguard — atur proteksi grup
• /leavegroup — keluarkan bot dari grup`

	case "fitur", "feature", "features", "atur", "setting":
		return `*🧩 Panduan Fitur & Pengaturan*

Ketuk langsung untuk membuka pengaturannya:

• /features — lihat & nyala/matikan fitur
• /feature — ubah status fitur
• /setprefix — ubah awalan perintah
• /scope — atur tempat bot aktif
• /public — izinkan semua orang pakai bot
• /maintenance — mode perbaikan sementara
• /setpack — ubah nama stiker WA`

	case "izin", "akses", "owner":
		return `*🔑 Panduan Admin & Izin WA*

Ketuk langsung untuk mulai mengatur:

• /owneradd — tambah admin WA
• /ownerdel — hapus admin WA
• /allow — beri izin kontrol WA
• /unallow — cabut izin kontrol WA`

	case "semua", "all":
		return `*📋 Semua Perintah Pibot*

*Bot & Sesi*
/bots · /use · /newbot · /status · /pair
/startbot · /pause · /restart · /logout · /delete · /confirm

*Grup*
/groups · /syncgroups · /groupadd · /groupdel
/groupon · /groupoff · /groupmode · /groupguard · /leavegroup

*Fitur & Pengaturan*
/features · /feature · /setprefix · /scope
/public · /maintenance · /setpack

*Akses WA*
/owneradd · /ownerdel · /allow · /unallow

*Info & Bantuan*
/start · /help · /quota · /sys · /analytics
/inbox · /lapor · /tiket`

	default:
		greeting := "Kelola bot WhatsApp kamu dari menu di bawah."
		if strings.TrimSpace(tenantName) != "" {
			greeting = fmt.Sprintf("Halo, *%s*.\nKelola bot WhatsApp kamu dari menu di bawah.", TelegramEscape(tenantName))
		}
		return "*Pibot Control Panel*\n\n" + greeting
	}
}

// TelegramWelcome returns a concise, beginner-friendly welcome text for Pibot Telegram.
func TelegramWelcome(linked bool, tenantName string) string {
	if !linked {
		return "*Selamat datang di Pibot!* 👋\n\n" +
			"Akun Telegram ini belum terhubung.\n" +
			"Buka *Dashboard → Telegram & Langganan → Buat Link Telegram*, lalu klik tautannya."
	}
	return TelegramHelp("", tenantName)
}

// TelegramLinkedSuccess returns confirmation after deep-link pairing succeeds.
func TelegramLinkedSuccess(tenantName string) string {
	return fmt.Sprintf("✅ *Berhasil terhubung!*\nAkun: *%s*\n\nLangkah berikutnya: ketik `/bots` untuk melihat bot kamu.", TelegramEscape(tenantName))
}

// TelegramLinkFailed returns an error when a link token is invalid or expired.
func TelegramLinkFailed() string {
	return "❌ Link sudah tidak berlaku atau kedaluwarsa.\nBuat link baru dari *Dashboard Website*."
}

// TelegramNotLinked returns the prompt when an unlinked user attempts a control command.
func TelegramNotLinked() string {
	return "⚠️ Akun Telegram belum terhubung.\nTautkan dulu lewat *Dashboard Website*."
}

// TelegramBotList formats the tenant's bots as compact scannable entries.
func TelegramBotList(bots []tenant.Bot) string {
	if len(bots) == 0 {
		return "Belum ada bot di akun kamu.\n\nKetik `/newbot <nama>` untuk membuat bot pertama."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "*Bot Kamu* (%d)\n", len(bots))
	for _, item := range bots {
		phone := item.PhoneNumber
		if phone == "" {
			phone = "belum terhubung"
		}
		fmt.Fprintf(&b, "\n%s *%s* · %s\nStatus: %s\nWA: `%s`\nID: `%s`\n",
			TelegramStatusIcon(string(item.Status)),
			TelegramEscape(item.Label),
			TelegramPlanLabel(item.Pool),
			TelegramStatusLabel(string(item.Status)),
			phone,
			item.ID,
		)
	}
	b.WriteString("\n_Pilih bot aktif: `/use <ID>`_")
	return b.String()
}

// TelegramConfirmPrompt asks for two-step confirmation on sensitive actions.
func TelegramConfirmPrompt(action, botID string) string {
	if action == "logout" {
		return fmt.Sprintf("⚠️ *Putus koneksi WhatsApp?*\nBot: `%s`\nProfil & pengaturan tetap aman dan bisa ditautkan ulang.\n\nKirim dalam 60 detik:\n`/confirm logout %s`", botID, botID)
	}
	return fmt.Sprintf("⚠️ *Hapus bot permanen?*\nBot: `%s`\nData & pengaturan bot ini akan hilang selamanya.\n\nKirim dalam 60 detik:\n`/confirm delete %s`", botID, botID)
}

// TelegramRateLimited returns a rate-limit notice.
func TelegramRateLimited() string {
	return "⏳ Terlalu cepat. Tunggu sebentar lalu coba lagi."
}
