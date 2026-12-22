package control

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"pibot/shared/core/bot"
	"pibot/shared/core/tenant"
)

// FeatureCatalogItem defines a toggleable feature shared across WhatsApp, Website, and Telegram.
type FeatureCatalogItem struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Command     string `json:"command"`
	Category    string `json:"category"`
	Description string `json:"description"`
}

// CatalogFeatures returns the canonical list of features implemented in Pibot.
func CatalogFeatures() []FeatureCatalogItem {
	return []FeatureCatalogItem{
		{Key: "reminder", Label: "Pengingat Pribadi", Command: ".remind", Category: "Utilitas", Description: "Buat pengingat terjadwal"},
		{Key: "broadcast_subscription", Label: "Langganan Pengumuman", Command: ".subscribe", Category: "Umum", Description: "Kelola persetujuan menerima pengumuman pribadi"},
		{Key: "sticker", Label: "Sticker Foto", Command: ".sticker", Category: "Media", Description: "Ubah foto menjadi stiker WhatsApp"},
		{Key: "stickeraudio", Label: "Sticker Audio", Command: ".stickeraudio", Category: "Media", Description: "Ubah video menjadi stiker beraudio"},
		{Key: "addaudio", Label: "Tambah Audio Stiker", Command: ".addaudio", Category: "Media", Description: "Tambahkan audio ke stiker yang sudah ada"},
		{Key: "toimg", Label: "Stiker ke Gambar", Command: ".toimg", Category: "Media", Description: "Ubah stiker menjadi gambar PNG"},
		{Key: "tovid", Label: "Stiker ke Video", Command: ".tovid", Category: "Media", Description: "Ubah stiker animasi/audio menjadi video MP4"},
		{Key: "toaudio", Label: "Video ke Audio / VN", Command: ".toaudio", Category: "Media", Description: "Ekstrak MP3 atau Voice Note dari video"},
		{Key: "meme", Label: "Meme Generator", Command: ".meme", Category: "Media", Description: "Tambah teks atas/bawah ke foto"},
		{Key: "smeme", Label: "Sticker Meme", Command: ".smeme", Category: "Media", Description: "Buat stiker meme dari foto atau stiker"},
		{Key: "brat", Label: "Brat Generator", Command: ".brat", Category: "Media", Description: "Buat stiker teks gaya brat"},
		{Key: "bratvid", Label: "Brat Video Animasi", Command: ".bratvid", Category: "Media", Description: "Buat stiker brat animasi kata per kata"},
		{Key: "qc", Label: "Quoted Chat (QC)", Command: ".qc", Category: "Media", Description: "Buat stiker kutipan chat"},
		{Key: "mix", Label: "Mix Emoji", Command: ".mix", Category: "Media", Description: "Gabungkan 2 emoji menjadi stiker Emoji Kitchen"},
		{Key: "twitter", Label: "X / Twitter Downloader", Command: ".x", Category: "Downloader", Description: "Unduh video, GIF, atau foto dari X (Twitter)"},
		{Key: "tiktok", Label: "TikTok Downloader", Command: ".tt", Category: "Downloader", Description: "Unduh video tanpa watermark, slide foto, atau audio TikTok"},
		{Key: "youtube", Label: "YouTube Downloader", Command: ".yt", Category: "Downloader", Description: "Unduh video MP4 atau audio MP3 dari YouTube"},
		{Key: "threads", Label: "Threads Downloader", Command: ".th", Category: "Downloader", Description: "Unduh video atau foto dari Threads"},
		{Key: "facebook", Label: "Facebook Downloader", Command: ".fb", Category: "Downloader", Description: "Unduh video atau Reels publik dari Facebook"},
		{Key: "instagram", Label: "Instagram Downloader", Command: ".ig", Category: "Downloader", Description: "Unduh Reels, video, atau foto publik dari Instagram"},
		{Key: "spotify", Label: "Spotify Downloader", Command: ".spoti", Category: "Downloader", Description: "Unduh audio MP3 dari tautan lagu Spotify"},
		{Key: "mediafire", Label: "MediaFire Downloader", Command: ".mf", Category: "Downloader", Description: "Unduh file dari MediaFire sebagai dokumen (maks 50 MB)"},
		{Key: "qr", Label: "Buat QR Code", Command: ".qr", Category: "Utilitas", Description: "Generate gambar QR Code dari teks atau link"},
		{Key: "scanqr", Label: "Baca QR Code", Command: ".scanqr", Category: "Utilitas", Description: "Baca teks atau link dari gambar QR Code"},
		{Key: "topdf", Label: "Gambar ke PDF", Command: ".topdf", Category: "Utilitas", Description: "Ubah foto atau gambar menjadi file PDF"},
		{Key: "pdftoimg", Label: "PDF ke Gambar", Command: ".pdftoimg", Category: "Utilitas", Description: "Ubah halaman file PDF menjadi gambar PNG"},
		{Key: "pdfmerge", Label: "Gabung File PDF", Command: ".pdfmerge", Category: "Utilitas", Description: "Gabungkan beberapa file PDF menjadi satu dokumen PDF"},
		{Key: "pdfsplit", Label: "Pisah Halaman PDF", Command: ".pdfsplit", Category: "Utilitas", Description: "Ambil atau pisahkan halaman tertentu dari file PDF"},
		{Key: "pdfhapus", Label: "Hapus Halaman PDF", Command: ".pdfhapus", Category: "Utilitas", Description: "Hapus halaman tertentu dari salinan PDF"},
		{Key: "resi", Label: "Cek Resi & Kurir", Command: ".resi", Category: "Utilitas", Description: "Lacak status paket ekspedisi"},
		{Key: "hidetag", Label: "Hidetag Grup", Command: ".hidetag", Category: "Grup", Description: "Tag semua anggota grup secara tersembunyi"},
		{Key: "tagall", Label: "Tag All Grup", Command: ".tagall", Category: "Grup", Description: "Tag semua anggota grup beserta daftar @"},
		{Key: "kick", Label: "Keluarkan Anggota Grup", Command: ".kick", Category: "Grup", Description: "Keluarkan satu anggota dengan reply atau mention"},
		{Key: "open", Label: "Buka Grup", Command: ".open", Category: "Grup", Description: "Buka grup agar semua anggota dapat mengirim pesan"},
		{Key: "close", Label: "Tutup Grup", Command: ".close", Category: "Grup", Description: "Tutup grup agar hanya admin yang dapat mengirim pesan"},
		{Key: "noteadd", Label: "Tambah Note", Command: ".noteadd", Category: "Grup", Description: "Simpan note grup"},
		{Key: "notedel", Label: "Hapus Note", Command: ".notedel", Category: "Grup", Description: "Hapus note grup"},
		{Key: "note", Label: "Tampilkan Note", Command: ".note", Category: "Grup", Description: "Tampilkan note grup termasuk media"},
		{Key: "notelist", Label: "Daftar Note", Command: ".notelist", Category: "Grup", Description: "Daftar notes grup"},
		{Key: "report", Label: "Laporan Anggota", Command: ".report", Category: "Grup", Description: "Laporkan pesan anggota kepada moderator"},
		{Key: "topmember", Label: "Statistik Anggota", Command: ".topmember", Category: "Grup", Description: "Statistik aktivitas anggota grup"},
		{Key: "inactive", Label: "Anggota Tidak Aktif", Command: ".inactive", Category: "Grup", Description: "Cari anggota tanpa aktivitas yang teramati"},
		{Key: "memberinfo", Label: "Info Anggota", Command: ".memberinfo", Category: "Grup", Description: "Informasi anggota grup"},
		{Key: "mute", Label: "Mute Perintah", Command: ".mute", Category: "Grup", Description: "Batasi penggunaan fitur bot pada anggota"},
		{Key: "unmute", Label: "Cabut Mute", Command: ".unmute", Category: "Grup", Description: "Pulihkan akses anggota ke bot"},
		{Key: "linkgroup", Label: "Tautan Grup", Command: ".linkgroup", Category: "Grup", Description: "Lihat tautan undangan aktual"},
		{Key: "resetlink", Label: "Reset Tautan", Command: ".resetlink", Category: "Grup", Description: "Reset tautan undangan grup"},
		{Key: "joinrequests", Label: "Permintaan Masuk", Command: ".joinrequests", Category: "Grup", Description: "Lihat permintaan masuk grup"},
		{Key: "joinapproval", Label: "Persetujuan Masuk", Command: ".joinapproval", Category: "Grup", Description: "Atur persetujuan masuk grup"},
		{Key: "approve", Label: "Setujui Anggota", Command: ".approve", Category: "Grup", Description: "Setujui permintaan masuk grup"},
		{Key: "reject", Label: "Tolak Anggota", Command: ".reject", Category: "Grup", Description: "Tolak permintaan masuk grup"},
		{Key: "members", Label: "Anggota Grup", Command: ".members", Category: "Grup", Description: "Lihat direktori anggota grup"},
		{Key: "groupschedule", Label: "Jadwal Grup", Command: ".groupschedule", Category: "Grup", Description: "Jadwalkan pembukaan atau penutupan grup"},
		{Key: "promote", Label: "Angkat Admin Grup", Command: ".promote", Category: "Grup", Description: "Jadikan anggota sebagai admin grup"},
		{Key: "demote", Label: "Turunkan Admin Grup", Command: ".demote", Category: "Grup", Description: "Cabut status admin anggota grup"},
		{Key: "delete", Label: "Hapus Pesan Grup", Command: ".delete", Category: "Grup", Description: "Hapus pesan anggota melalui reply"},
		{Key: "warn", Label: "Beri Peringatan Anggota", Command: ".warn", Category: "Grup", Description: "Catat peringatan permanen ke anggota grup"},
		{Key: "unwarn", Label: "Cabut Peringatan Anggota", Command: ".unwarn", Category: "Grup", Description: "Cabut peringatan terakhir atau reset seluruh peringatan"},
		{Key: "warnings", Label: "Riwayat Peringatan", Command: ".warnings", Category: "Grup", Description: "Lihat riwayat peringatan anggota grup"},
		{Key: "rules", Label: "Peraturan Grup", Command: ".rules", Category: "Grup", Description: "Tampilkan atau atur peraturan grup (.setrules)"},
		{Key: "tagadmin", Label: "Tag Admin Grup", Command: ".tagadmin", Category: "Grup", Description: "Panggil seluruh admin grup"},
		{Key: "groupinfo", Label: "Info Grup", Command: ".groupinfo", Category: "Grup", Description: "Tampilkan ringkasan informasi dan proteksi aktif grup"},
		{Key: "ping", Label: "Ping / Status Aktif", Command: ".ping", Category: "Umum", Description: "Cek responsivitas bot"},
	}
}

func (s *Service) MaxGroupsForPlan(plan string) int {
	if value, ok := s.settings.PlanMaxGroups(plan); ok {
		return value
	}
	return tenant.MaxGroupsForPlan(plan)
}

// NormalizeFeatureKey validates a feature key against the canonical catalog.
func NormalizeFeatureKey(raw string) (string, bool) {
	k := strings.ToLower(strings.TrimSpace(raw))
	k = strings.TrimLeft(k, "./!")
	for _, item := range CatalogFeatures() {
		if item.Key == k {
			return item.Key, true
		}
	}
	return "", false
}

// SetFeatureEnabled enables or disables a single feature on botID and triggers live reload.
func (s *Service) SetFeatureEnabled(ctx context.Context, actor tenant.Actor, botID, featureKey string, enabled bool) (tenant.AccessPolicy, error) {
	return s.SetFeaturesEnabled(ctx, actor, botID, map[string]bool{featureKey: enabled})
}

func (s *Service) SetFeaturesEnabled(ctx context.Context, actor tenant.Actor, botID string, changes map[string]bool) (tenant.AccessPolicy, error) {
	b, pol, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.AccessPolicy{}, err
	}
	flags := make(map[string]bool, len(changes))
	for key, value := range changes {
		norm, ok := NormalizeFeatureKey(key)
		if _, dup := flags[norm]; !ok || dup {
			return tenant.AccessPolicy{}, fmt.Errorf("fitur tidak valid: %s", key)
		}
		flags[norm] = value
	}
	next := make([]string, 0, len(pol.DisabledFeatures)+len(flags))
	for _, item := range pol.DisabledFeatures {
		key := strings.ToLower(strings.TrimSpace(item))
		if _, changed := flags[key]; !changed {
			next = append(next, key)
		}
	}
	for _, item := range CatalogFeatures() {
		if enabled, changed := flags[item.Key]; changed && !enabled {
			next = append(next, item.Key)
		}
	}
	pol.DisabledFeatures = next
	if err := s.repo.SaveAccessPolicy(ctx, pol); err != nil {
		return tenant.AccessPolicy{}, err
	}
	_ = s.publishCommand(ctx, b, "reload_policy")
	_ = s.publishPolicyUpdated(ctx, b)
	for key, enabled := range flags {
		s.auditAsync(tenant.AuditLog{TenantID: b.TenantID, BotID: b.ID, ActorType: string(actor.Channel), ActorID: actorID(actor), Action: "bot.feature.toggle", Detail: map[string]any{"feature": key, "enabled": enabled}})
	}
	return pol, nil
}

// SetCommandPrefix updates the bot's command prefix (1..5 non-whitespace characters).
func (s *Service) SetCommandPrefix(ctx context.Context, actor tenant.Actor, botID, prefix string) (tenant.AccessPolicy, error) {
	b, pol, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.AccessPolicy{}, err
	}
	pfx := strings.TrimSpace(prefix)
	if pfx == "" {
		pfx = "."
	}
	if utf8.RuneCountInString(pfx) > 5 {
		return tenant.AccessPolicy{}, fmt.Errorf("prefix maksimal 5 karakter")
	}
	if strings.ContainsAny(pfx, " \t\n\r") {
		return tenant.AccessPolicy{}, fmt.Errorf("prefix tidak boleh mengandung spasi")
	}
	pol.CommandPrefix = pfx
	if err := s.repo.SaveAccessPolicy(ctx, pol); err != nil {
		return tenant.AccessPolicy{}, err
	}
	_ = s.publishCommand(ctx, b, "reload_policy")
	_ = s.publishPolicyUpdated(ctx, b)
	s.auditAsync(tenant.AuditLog{
		TenantID:  b.TenantID,
		BotID:     b.ID,
		ActorType: string(actor.Channel),
		ActorID:   actorID(actor),
		Action:    "bot.prefix.update",
		Detail:    map[string]any{"prefix": pfx},
	})
	return pol, nil
}

// SetBotScope updates where the bot responds ("semua", "grup", or "pribadi").
func (s *Service) SetBotScope(ctx context.Context, actor tenant.Actor, botID, rawScope string) (tenant.AccessPolicy, error) {
	b, pol, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.AccessPolicy{}, err
	}
	var normalized string
	switch strings.ToLower(strings.TrimSpace(rawScope)) {
	case "semua", "all":
		normalized = "semua"
		pol.GroupEnabled = true
	case "grup", "group":
		normalized = "grup"
		pol.GroupEnabled = true
	case "pribadi", "private":
		normalized = "pribadi"
		pol.GroupEnabled = false
	default:
		return tenant.AccessPolicy{}, fmt.Errorf("scope tidak valid (pilih: semua, grup, atau pribadi)")
	}
	pol.Scope = normalized
	if err := s.repo.SaveAccessPolicy(ctx, pol); err != nil {
		return tenant.AccessPolicy{}, err
	}
	_ = s.publishCommand(ctx, b, "reload_policy")
	_ = s.publishPolicyUpdated(ctx, b)
	_ = s.repo.AppendAuditLog(ctx, tenant.AuditLog{
		TenantID:  b.TenantID,
		BotID:     b.ID,
		ActorType: string(actor.Channel),
		ActorID:   actorID(actor),
		Action:    "bot.scope.update",
		Detail:    map[string]any{"scope": normalized},
	})
	return pol, nil
}

// SetMaintenance toggles maintenance (suspended) mode for a bot profile.
func (s *Service) SetMaintenance(ctx context.Context, actor tenant.Actor, botID string, enabled bool) (tenant.Bot, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.Bot{}, err
	}
	if enabled {
		if b.Status != bot.StatusSuspended {
			next, err := bot.Transition(b.Status, bot.StatusSuspended)
			if err != nil {
				return tenant.Bot{}, err
			}
			if err := s.repo.UpdateBotStatus(ctx, b.TenantID, b.ID, next, "", ""); err != nil {
				return tenant.Bot{}, err
			}
			b.Status = next
		}
		_ = s.publishCommand(ctx, b, "pause")
	} else if b.Status == bot.StatusSuspended {
		target := bot.StatusDisconnected
		cmd := ""
		if strings.TrimSpace(b.WAJID) != "" {
			target = bot.StatusReconnecting
			cmd = "start"
		}
		next, err := bot.Transition(b.Status, target)
		if err != nil {
			return tenant.Bot{}, err
		}
		if err := s.repo.UpdateBotStatus(ctx, b.TenantID, b.ID, next, "", ""); err != nil {
			return tenant.Bot{}, err
		}
		b.Status = next
		if cmd != "" {
			_ = s.publishCommand(ctx, b, cmd)
		}
	}
	_ = s.repo.AppendAuditLog(ctx, tenant.AuditLog{
		TenantID:  b.TenantID,
		BotID:     b.ID,
		ActorType: string(actor.Channel),
		ActorID:   actorID(actor),
		Action:    "bot.maintenance",
		Detail:    map[string]any{"enabled": enabled},
	})
	return b, nil
}

// SetStickerPack updates the bot's custom WhatsApp sticker pack name and publisher.
func (s *Service) SetStickerPack(ctx context.Context, actor tenant.Actor, botID, packName, publisher string) (tenant.AccessPolicy, error) {
	b, pol, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.AccessPolicy{}, err
	}
	name := strings.TrimSpace(packName)
	pub := strings.TrimSpace(publisher)
	if name == "" {
		name = "sticker by"
	}
	if pub == "" {
		pub = "Pibot.id"
	}
	if utf8.RuneCountInString(name) > 64 || utf8.RuneCountInString(pub) > 64 {
		return tenant.AccessPolicy{}, fmt.Errorf("nama pack dan publisher maksimal 64 karakter")
	}

	pol.StickerPackName = name
	pol.StickerPackPublisher = pub
	if err := s.repo.SaveAccessPolicy(ctx, pol); err != nil {
		return tenant.AccessPolicy{}, err
	}
	_ = s.publishCommand(ctx, b, "reload_policy")
	_ = s.publishPolicyUpdated(ctx, b)
	s.auditAsync(tenant.AuditLog{
		TenantID:  b.TenantID,
		BotID:     b.ID,
		ActorType: string(actor.Channel),
		ActorID:   actorID(actor),
		Action:    "bot.sticker_pack.update",
		Detail:    map[string]any{"pack_name": name, "publisher": pub},
	})
	return pol, nil
}

func (s *Service) auditAsync(entry tenant.AuditLog) {
	if s.repo == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.repo.AppendAuditLog(ctx, entry)
	}()
}
