package bot

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	coreruntime "pibot/shared/core/runtime"
)

// CommandScope restricts where a command can be invoked.
type CommandScope string

const (
	ScopeAll     CommandScope = "all"
	ScopeGroup   CommandScope = "group"
	ScopePrivate CommandScope = "private"
)

// FeatureSpec defines the single source of truth for a bot command.
type FeatureSpec struct {
	Name            string
	Aliases         []string
	FeatureKey      string
	Category        string
	Usage           string
	Description     string
	Scope           CommandScope
	MinPlan         string
	Cooldown        time.Duration
	UsesMediaWorker bool
	AdminOnly       bool
	OwnerOnly       bool
	Run             func(ctx context.Context, evt *events.Message, arg string)
}

// CooldownLimiter tracks per-user per-command cooldowns safely across goroutines.
type CooldownLimiter struct {
	mu          sync.Mutex
	lastUsed    map[string]time.Time
	nextCleanup time.Time
}

func newCooldownLimiter() *CooldownLimiter {
	return &CooldownLimiter{
		lastUsed: make(map[string]time.Time),
	}
}

// Allow checks whether senderJID can execute featureKey given cooldown.
func (c *CooldownLimiter) Allow(senderJID, featureKey string, cooldown time.Duration, now time.Time) (bool, time.Duration) {
	if cooldown <= 0 {
		return true, 0
	}
	key := strings.TrimSpace(senderJID) + "|" + featureKey

	c.mu.Lock()
	defer c.mu.Unlock()

	if prev, ok := c.lastUsed[key]; ok {
		elapsed := now.Sub(prev)
		if elapsed < cooldown {
			return false, cooldown - elapsed
		}
	}

	if len(c.lastUsed) > 2000 && !now.Before(c.nextCleanup) {
		c.nextCleanup = now.Add(time.Minute)
		cutoff := now.Add(-10 * time.Minute)
		for k, ts := range c.lastUsed {
			if ts.Before(cutoff) {
				delete(c.lastUsed, k)
			}
		}
	}

	c.lastUsed[key] = now
	return true, 0
}

func (s *Service) getCooldownLimiter() *CooldownLimiter {
	s.cooldownMu.Lock()
	defer s.cooldownMu.Unlock()
	if s.cooldown == nil {
		s.cooldown = newCooldownLimiter()
	}
	return s.cooldown
}

func (s *Service) commandSpecs() []FeatureSpec {
	s.commandOnce.Do(func() {
		s.commands = s.buildCommandSpecs()
		s.commandIndex = make(map[string]int, len(s.commands)*3)
		for i, spec := range s.commands {
			for _, name := range append([]string{spec.Name}, spec.Aliases...) {
				key := strings.ToLower(name)
				if _, exists := s.commandIndex[key]; !exists {
					s.commandIndex[key] = i
				}
			}
		}
	})
	return s.commands
}

func (s *Service) lookupCommand(cmd string) (FeatureSpec, bool) {
	specs := s.commandSpecs()
	if i, ok := s.commandIndex[strings.ToLower(strings.TrimSpace(cmd))]; ok {
		return specs[i], true
	}
	return FeatureSpec{}, false
}

// Bound once per service since command handlers use that service's client and policy.
func (s *Service) buildCommandSpecs() []FeatureSpec {
	return []FeatureSpec{
		{Name: ".noteadd", FeatureKey: "noteadd", Category: "Grup", Usage: ".noteadd <keyword> | <balasan>", Description: "Simpan note grup", Scope: ScopeGroup, MinPlan: "free", AdminOnly: true, Run: func(ctx context.Context, evt *events.Message, arg string) { s.handleGroupNotes(ctx, evt, arg, "add") }},
		{Name: ".notedel", FeatureKey: "notedel", Category: "Grup", Usage: ".notedel <keyword>", Description: "Hapus note grup", Scope: ScopeGroup, MinPlan: "free", AdminOnly: true, Run: func(ctx context.Context, evt *events.Message, arg string) {
			s.handleGroupNotes(ctx, evt, arg, "delete")
		}},
		{Name: ".note", FeatureKey: "note", Category: "Grup", Usage: ".note <keyword>", Description: "Tampilkan note grup", Scope: ScopeGroup, MinPlan: "free", Run: func(ctx context.Context, evt *events.Message, arg string) { s.handleGroupNotes(ctx, evt, arg, "get") }},
		{Name: ".notelist", FeatureKey: "notelist", Category: "Grup", Usage: ".notelist", Description: "Daftar notes grup", Scope: ScopeGroup, MinPlan: "free", Run: func(ctx context.Context, evt *events.Message, arg string) { s.handleGroupNotes(ctx, evt, arg, "list") }},
		{Name: ".report", FeatureKey: "report", Category: "Grup", Usage: ".report <alasan>", Description: "Laporkan pesan anggota", Scope: ScopeGroup, MinPlan: "free", Cooldown: 10 * time.Second, Run: s.handleGroupReport},
		{Name: ".topmember", FeatureKey: "topmember", Category: "Grup", Usage: ".topmember", Description: "Statistik anggota aktif", Scope: ScopeGroup, MinPlan: "free", AdminOnly: true, Run: func(ctx context.Context, evt *events.Message, arg string) {
			s.handleGroupMemberStats(ctx, evt, arg, "topmember")
		}},
		{Name: ".inactive", FeatureKey: "inactive", Category: "Grup", Usage: ".inactive <hari>", Description: "Anggota tanpa aktivitas teramati", Scope: ScopeGroup, MinPlan: "free", AdminOnly: true, Run: func(ctx context.Context, evt *events.Message, arg string) {
			s.handleGroupMemberStats(ctx, evt, arg, "inactive")
		}},
		{Name: ".memberinfo", FeatureKey: "memberinfo", Category: "Grup", Usage: ".memberinfo @anggota", Description: "Informasi anggota", Scope: ScopeGroup, MinPlan: "free", AdminOnly: true, Run: func(ctx context.Context, evt *events.Message, arg string) {
			s.handleGroupMemberStats(ctx, evt, arg, "memberinfo")
		}},
		{Name: ".mute", FeatureKey: "mute", Category: "Grup", Usage: ".mute <durasi>", Description: "Batasi akses anggota ke bot", Scope: ScopeGroup, MinPlan: "free", AdminOnly: true, Run: func(ctx context.Context, evt *events.Message, arg string) { s.handleGroupMute(ctx, evt, arg, true) }},
		{Name: ".unmute", FeatureKey: "unmute", Category: "Grup", Usage: ".unmute", Description: "Cabut mute perintah bot", Scope: ScopeGroup, MinPlan: "free", AdminOnly: true, Run: func(ctx context.Context, evt *events.Message, arg string) { s.handleGroupMute(ctx, evt, arg, false) }},
		{Name: ".linkgroup", FeatureKey: "linkgroup", Category: "Grup", Usage: ".linkgroup", Description: "Lihat tautan undangan", Scope: ScopeGroup, MinPlan: "free", AdminOnly: true, Run: func(ctx context.Context, evt *events.Message, arg string) {
			s.submitGroupActionWA(ctx, evt, "invite", "")
		}},
		{Name: ".resetlink", FeatureKey: "resetlink", Category: "Grup", Usage: ".resetlink", Description: "Reset tautan undangan", Scope: ScopeGroup, MinPlan: "free", AdminOnly: true, Run: func(ctx context.Context, evt *events.Message, arg string) {
			s.submitGroupActionWA(ctx, evt, "reset_invite", "")
		}},
		{Name: ".joinrequests", FeatureKey: "joinrequests", Category: "Grup", Usage: ".joinrequests", Description: "Daftar permintaan masuk", Scope: ScopeGroup, MinPlan: "free", AdminOnly: true, Run: func(ctx context.Context, evt *events.Message, arg string) {
			s.submitGroupActionWA(ctx, evt, "join_requests", "")
		}},
		{Name: ".joinapproval", FeatureKey: "joinapproval", Category: "Grup", Usage: ".joinapproval <on|off>", Description: "Atur persetujuan masuk", Scope: ScopeGroup, MinPlan: "free", AdminOnly: true, Run: func(ctx context.Context, evt *events.Message, arg string) {
			s.submitGroupActionWA(ctx, evt, "approval", arg)
		}},
		{Name: ".approve", FeatureKey: "approve", Category: "Grup", Usage: ".approve <jid>", Description: "Setujui permintaan masuk", Scope: ScopeGroup, MinPlan: "free", AdminOnly: true, Run: func(ctx context.Context, evt *events.Message, arg string) {
			s.submitGroupActionWA(ctx, evt, "approve", arg)
		}},
		{Name: ".reject", FeatureKey: "reject", Category: "Grup", Usage: ".reject <jid>", Description: "Tolak permintaan masuk", Scope: ScopeGroup, MinPlan: "free", AdminOnly: true, Run: func(ctx context.Context, evt *events.Message, arg string) {
			s.submitGroupActionWA(ctx, evt, "reject", arg)
		}},
		{Name: ".members", FeatureKey: "members", Category: "Grup", Usage: ".members", Description: "Daftar anggota grup", Scope: ScopeGroup, MinPlan: "free", AdminOnly: true, Run: func(ctx context.Context, evt *events.Message, arg string) {
			s.submitGroupActionWA(ctx, evt, "members", "")
		}},
		{Name: ".groupschedule", FeatureKey: "groupschedule", Category: "Grup", Usage: ".groupschedule add|list|del", Description: "Jadwal buka/tutup grup", Scope: ScopeGroup, MinPlan: "free", AdminOnly: true, Run: s.handleGroupScheduleCommand},
		{Name: ".remind", Aliases: []string{"/remind"}, FeatureKey: "reminder", Category: "Utilitas", Usage: ".remind <durasi/waktu> <pesan>", Description: "Buat pengingat pribadi", Scope: ScopePrivate, MinPlan: "free", Cooldown: 2 * time.Second, Run: s.handleReminder},
		{Name: ".reminders", Aliases: []string{"/reminders"}, FeatureKey: "reminder", Category: "Utilitas", Usage: ".reminders", Description: "Lihat pengingat pribadi", Scope: ScopePrivate, MinPlan: "free", Run: s.handleReminders},
		{Name: ".remindcancel", Aliases: []string{"/remindcancel"}, FeatureKey: "reminder", Category: "Utilitas", Usage: ".remindcancel <id>", Description: "Batalkan pengingat pribadi", Scope: ScopePrivate, MinPlan: "free", Run: s.handleCancelReminder},
		{Name: ".subscribe", Aliases: []string{"/subscribe"}, FeatureKey: "broadcast_subscription", Category: "Umum", Usage: ".subscribe", Description: "Berlangganan pengumuman pribadi", Scope: ScopePrivate, MinPlan: "free", Run: func(ctx context.Context, evt *events.Message, _ string) {
			s.handleBroadcastSubscription(ctx, evt, true)
		}},
		{Name: ".unsubscribe", Aliases: []string{"/unsubscribe"}, FeatureKey: "broadcast_subscription", Category: "Umum", Usage: ".unsubscribe", Description: "Berhenti menerima pengumuman pribadi", Scope: ScopePrivate, MinPlan: "free", Run: func(ctx context.Context, evt *events.Message, _ string) {
			s.handleBroadcastSubscription(ctx, evt, false)
		}},
		{
			Name:        ".menu",
			Aliases:     []string{"/menu", "menu", ".help", "/help", "help"},
			FeatureKey:  "menu",
			Category:    "Umum",
			Usage:       ".menu atau .help <perintah>",
			Description: "Tampilkan daftar perintah atau detail bantuan perintah tertentu",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Run:         s.handleMenuOrHelp,
		},
		{
			Name:        ".ping",
			Aliases:     []string{"/ping", "ping"},
			FeatureKey:  "ping",
			Category:    "Umum",
			Usage:       ".ping",
			Description: "Cek apakah bot aktif dan merespons",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				msg := applyPrefix("pong", s.cfg.ReplyPrefix)
				if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, quoteContext(evt))); err != nil && s.log != nil {
					s.log.Errorf("Failed to send ping reply: %v", err)
				}
			},
		},
		{
			Name:        ".status",
			Aliases:     []string{"/status", ".stats"},
			FeatureKey:  "ping",
			Category:    "Umum",
			Usage:       ".status",
			Description: "Cek status runtime, memori, uptime, dan antrean media bot",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Cooldown:    5 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				extra := map[string]any{
					"media_active": s.getMediaPool().ActiveCount(),
					"wa_connected": s.client != nil && s.client.IsConnected(),
					"total_hits":   s.getAnalytics().Summary().TotalHits,
				}
				snap := coreruntime.CollectSnapshot("whatsapp-bot", s.bootAt, extra)
				msg := applyPrefix(coreruntime.FormatDiagnostics(snap), s.cfg.ReplyPrefix)
				if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, quoteContext(evt))); err != nil && s.log != nil {
					s.log.Errorf("Failed to send status reply: %v", err)
				}
			},
		},
		{
			Name:        ".quota",
			Aliases:     []string{"/quota", ".kuota"},
			FeatureKey:  "ping",
			Category:    "Umum",
			Usage:       ".quota",
			Description: "Cek sisa kuota perintah harian Anda",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				senderKey := s.resolveSenderJID(ctx, evt)
				if senderKey == "" {
					senderKey = evt.Info.Sender.String()
				}
				usage, err := s.getQuotaLedger().ScopedUsage(ctx, s.tenantID, s.botID, senderKey, s.currentPlanName())
				if err != nil {
					_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply("Data kuota belum tersedia.", quoteContext(evt)))
					return
				}
				used, limit := usage.User.Used, usage.User.Limit
				var text string
				if limit <= 0 {
					text = fmt.Sprintf("*Kuota Harian*\nPaket: `%s`\nTerpakai hari ini: `%d` (Unlimited)", s.currentPlanName(), used)
				} else {
					rem := max(0, limit-used)
					text = fmt.Sprintf("*Kuota Harian*\nPaket: `%s`\nTerpakai: `%d/%d` | Sisa: `%d`", s.currentPlanName(), used, limit, rem)
				}
				if s.botID != "" {
					text += fmt.Sprintf("\nBot: %d/%d\nAkun: %d/%d", usage.Bot.Used, usage.Bot.Limit, usage.Tenant.Used, usage.Tenant.Limit)
				}
				msg := applyPrefix(text, s.cfg.ReplyPrefix)
				_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, quoteContext(evt)))
			},
		},
		{
			Name:        ".ban",
			Aliases:     []string{"/ban"},
			FeatureKey:  "ping",
			Category:    "Umum",
			Usage:       ".ban <nomor/jid> [alasan]",
			Description: "Blokir nomor atau grup dari memakai bot (khusus owner)",
			Scope:       ScopeAll,
			MinPlan:     "free",
			OwnerOnly:   true,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				qctx := quoteContext(evt)
				if err := s.allowSensitive(evt); err != nil {
					_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix("Perintah ini khusus owner bot.", s.cfg.ReplyPrefix), qctx))
					return
				}
				fields := strings.Fields(arg)
				if len(fields) == 0 {
					_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix("Format: .ban <nomor/jid> [alasan]", s.cfg.ReplyPrefix), qctx))
					return
				}
				reason := strings.TrimSpace(strings.TrimPrefix(arg, fields[0]))
				if s.botID != "" {
					s.getBanRegistry().BanForBot(s.botID, fields[0], reason, 0)
				} else {
					s.getBanRegistry().Ban(fields[0], reason, 0)
				}
				_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix(fmt.Sprintf("Subjek `%s` berhasil diblokir.", fields[0]), s.cfg.ReplyPrefix), qctx))
			},
		},
		{
			Name:        ".unban",
			Aliases:     []string{"/unban"},
			FeatureKey:  "ping",
			Category:    "Umum",
			Usage:       ".unban <nomor/jid>",
			Description: "Buka blokir nomor atau grup (khusus owner)",
			Scope:       ScopeAll,
			MinPlan:     "free",
			OwnerOnly:   true,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				qctx := quoteContext(evt)
				if err := s.allowSensitive(evt); err != nil {
					_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix("Perintah ini khusus owner bot.", s.cfg.ReplyPrefix), qctx))
					return
				}
				target := strings.TrimSpace(arg)
				if target == "" {
					_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix("Format: .unban <nomor/jid>", s.cfg.ReplyPrefix), qctx))
					return
				}
				var unbanned bool
				if s.botID != "" {
					unbanned = s.getBanRegistry().UnbanForBot(s.botID, target)
				} else {
					unbanned = s.getBanRegistry().Unban(target)
				}
				if unbanned {
					_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix(fmt.Sprintf("Blokir `%s` telah dibuka.", target), s.cfg.ReplyPrefix), qctx))
					return
				}
				_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix(fmt.Sprintf("`%s` tidak ada di daftar blokir.", target), s.cfg.ReplyPrefix), qctx))
			},
		},
		{
			Name:            ".sticker",
			Aliases:         []string{"/sticker", ".stiker", "/stiker"},
			FeatureKey:      "sticker",
			Category:        "Media",
			Usage:           ".sticker (kirim atau reply gambar)",
			Description:     "Ubah foto menjadi stiker WhatsApp",
			Scope:           ScopeAll,
			MinPlan:         "free",
			Cooldown:        3 * time.Second,
			UsesMediaWorker: true,
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				replyMsg := s.buildStickerMessage(ctx, evt)
				if _, err := s.sendMessage(ctx, evt.Info.Chat, replyMsg); err != nil {
					s.log.Errorf("Failed to send sticker reply: %v", err)
				}
			},
		},
		{
			Name:            ".stickeraudio",
			Aliases:         []string{"/stickeraudio", ".stikeraudio", "/stikeraudio", ".saudio", "/saudio"},
			FeatureKey:      "stickeraudio",
			Category:        "Media",
			Usage:           ".stickeraudio (kirim atau reply video)",
			Description:     "Ubah video (10 detik pertama) menjadi stiker beraudio",
			Scope:           ScopeAll,
			MinPlan:         "free",
			Cooldown:        5 * time.Second,
			UsesMediaWorker: true,
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				s.handleStickerAudio(ctx, evt)
			},
		},
		{
			Name:            ".addaudio",
			Aliases:         []string{"/addaudio"},
			FeatureKey:      "addaudio",
			Category:        "Media",
			Usage:           ".addaudio (reply stiker lalu kirim audio/VN/MP3/video)",
			Description:     "Tambahkan audio ke stiker yang sudah ada",
			Scope:           ScopeAll,
			MinPlan:         "free",
			Cooldown:        4 * time.Second,
			UsesMediaWorker: true,
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				s.handleAddAudio(ctx, evt)
			},
		},
		{
			Name:        ".batal",
			Aliases:     []string{"/batal"},
			FeatureKey:  "addaudio",
			Category:    "Media",
			Usage:       ".batal",
			Description: "Batalkan proses .addaudio yang sedang menunggu audio",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				s.handleCancelAddAudio(ctx, evt)
			},
		},
		{
			Name:            ".toimg",
			Aliases:         []string{"/toimg", "toimg"},
			FeatureKey:      "toimg",
			Category:        "Media",
			Usage:           ".toimg (reply stiker)",
			Description:     "Ubah stiker menjadi gambar PNG",
			Scope:           ScopeAll,
			MinPlan:         "free",
			Cooldown:        3 * time.Second,
			UsesMediaWorker: true,
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				s.handleToImg(ctx, evt)
			},
		},
		{
			Name:            ".tovid",
			Aliases:         []string{"/tovid", "tovid"},
			FeatureKey:      "tovid",
			Category:        "Media",
			Usage:           ".tovid (reply stiker animasi/beraudio)",
			Description:     "Ubah stiker animasi atau beraudio menjadi video MP4",
			Scope:           ScopeAll,
			MinPlan:         "free",
			Cooldown:        5 * time.Second,
			UsesMediaWorker: true,
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				s.handleToVid(ctx, evt)
			},
		},
		{
			Name:            ".toaudio",
			Aliases:         []string{"/toaudio", ".mp3", "/mp3"},
			FeatureKey:      "toaudio",
			Category:        "Media",
			Usage:           ".toaudio (kirim atau reply video)",
			Description:     "Ekstrak audio MP3 dari video",
			Scope:           ScopeAll,
			MinPlan:         "free",
			Cooldown:        5 * time.Second,
			UsesMediaWorker: true,
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				s.handleToAudio(ctx, evt, false)
			},
		},
		{
			Name:            ".vn",
			Aliases:         []string{"/vn"},
			FeatureKey:      "toaudio",
			Category:        "Media",
			Usage:           ".vn (kirim atau reply video)",
			Description:     "Ekstrak audio menjadi Voice Note WhatsApp",
			Scope:           ScopeAll,
			MinPlan:         "free",
			Cooldown:        5 * time.Second,
			UsesMediaWorker: true,
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				s.handleToAudio(ctx, evt, true)
			},
		},
		{
			Name:        ".meme",
			Aliases:     []string{"/meme"},
			FeatureKey:  "meme",
			Category:    "Media",
			Usage:       ".meme <teks atas> : <teks bawah> (kirim/reply foto)",
			Description: "Tambah teks meme ke gambar",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Cooldown:    3 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleMeme(ctx, evt, arg)
			},
		},
		{
			Name:        ".smeme",
			Aliases:     []string{"/smeme"},
			FeatureKey:  "smeme",
			Category:    "Media",
			Usage:       ".smeme <teks atas> : <teks bawah> (kirim/reply foto/stiker)",
			Description: "Buat stiker meme dari foto atau stiker",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Cooldown:    3 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleSMeme(ctx, evt, arg)
			},
		},
		{
			Name:        ".brat",
			Aliases:     []string{"/brat"},
			FeatureKey:  "brat",
			Category:    "Media",
			Usage:       ".brat <teks>",
			Description: "Buat stiker teks gaya brat",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Cooldown:    3 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleBrat(ctx, evt, arg)
			},
		},
		{
			Name:            ".bratvid",
			Aliases:         []string{"/bratvid"},
			FeatureKey:      "bratvid",
			Category:        "Media",
			Usage:           ".bratvid <teks>",
			Description:     "Buat stiker brat animasi kata per kata",
			Scope:           ScopeAll,
			MinPlan:         "free",
			Cooldown:        5 * time.Second,
			UsesMediaWorker: true,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleBratVid(ctx, evt, arg)
			},
		},
		{
			Name:        ".qc",
			Aliases:     []string{"/qc"},
			FeatureKey:  "qc",
			Category:    "Media",
			Usage:       ".qc <teks> (atau reply pesan)",
			Description: "Buat stiker kutipan chat (quote chat)",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Cooldown:    3 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleQC(ctx, evt, arg)
			},
		},
		{
			Name:        ".mix",
			Aliases:     []string{"/mix", ".emix", "/emix", ".emojimix", "/emojimix"},
			FeatureKey:  "mix",
			Category:    "Media",
			Usage:       ".mix <emoji1>+<emoji2>",
			Description: "Gabungkan 2 emoji menjadi stiker",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Cooldown:    3 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleEmojiMix(ctx, evt, arg)
			},
		},
		{
			Name:        ".x",
			Aliases:     []string{"/x", ".twitter", "/twitter", ".tw", "/tw"},
			FeatureKey:  "twitter",
			Category:    "Downloader",
			Usage:       ".x <link postingan X/Twitter>",
			Description: "Unduh video, GIF, atau foto dari X (Twitter)",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Cooldown:    10 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleTwitterDownload(ctx, evt, arg)
			},
		},
		{
			Name:        ".tt",
			Aliases:     []string{"/tt", ".tiktok", "/tiktok", ".ttmp3", "/ttmp3"},
			FeatureKey:  "tiktok",
			Category:    "Downloader",
			Usage:       ".tt <link TikTok> atau .tt mp3 <link TikTok>",
			Description: "Unduh video tanpa watermark, slide foto, atau audio TikTok",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Cooldown:    10 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleTikTokDownload(ctx, evt, arg)
			},
		},
		{
			Name:        ".yt",
			Aliases:     []string{"/yt", ".youtube", "/youtube", ".ytmp4", "/ytmp4", ".ytmp3", "/ytmp3"},
			FeatureKey:  "youtube",
			Category:    "Downloader",
			Usage:       ".yt <link YouTube> atau .yt mp3 <link YouTube>",
			Description: "Unduh video MP4 atau audio MP3 dari YouTube (maks 10 menit)",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Cooldown:    15 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleYouTubeDownload(ctx, evt, arg)
			},
		},
		{
			Name:        ".th",
			Aliases:     []string{"/th", ".threads", "/threads"},
			FeatureKey:  "threads",
			Category:    "Downloader",
			Usage:       ".th <link postingan Threads>",
			Description: "Unduh video atau foto dari Threads",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Cooldown:    10 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleThreadsDownload(ctx, evt, arg)
			},
		},
		{
			Name:        ".fb",
			Aliases:     []string{"/fb", ".facebook", "/facebook"},
			FeatureKey:  "facebook",
			Category:    "Downloader",
			Usage:       ".fb <link video/Reels Facebook>",
			Description: "Unduh video atau Reels publik dari Facebook",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Cooldown:    10 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleFacebookDownload(ctx, evt, arg)
			},
		},
		{
			Name:        ".ig",
			Aliases:     []string{"/ig", ".instagram", "/instagram"},
			FeatureKey:  "instagram",
			Category:    "Downloader",
			Usage:       ".ig <link Reels/Post Instagram>",
			Description: "Unduh Reels, video, atau foto publik dari Instagram",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Cooldown:    10 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleInstagramDownload(ctx, evt, arg)
			},
		},
		{
			Name:        ".spoti",
			Aliases:     []string{"/spoti", ".spotify", "/spotify"},
			FeatureKey:  "spotify",
			Category:    "Downloader",
			Usage:       ".spoti <link lagu Spotify>",
			Description: "Unduh audio MP3 dari tautan lagu (track) Spotify",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Cooldown:    12 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleSpotifyDownload(ctx, evt, arg)
			},
		},
		{
			Name:        ".mf",
			Aliases:     []string{"/mf", ".mediafire", "/mediafire"},
			FeatureKey:  "mediafire",
			Category:    "Downloader",
			Usage:       ".mf <link file MediaFire>",
			Description: "Unduh file dari MediaFire sebagai dokumen (maks 50 MB)",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Cooldown:    15 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleMediaFireDownload(ctx, evt, arg)
			},
		},
		{
			Name:        ".qr",
			Aliases:     []string{"/qr"},
			FeatureKey:  "qr",
			Category:    "Utilitas",
			Usage:       ".qr <link atau teks>",
			Description: "Buat gambar QR Code dari teks atau link",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Cooldown:    2 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleQRGenerate(ctx, evt, arg)
			},
		},
		{
			Name:        ".scanqr",
			Aliases:     []string{"/scanqr", "scanqr"},
			FeatureKey:  "scanqr",
			Category:    "Utilitas",
			Usage:       ".scanqr (kirim atau reply gambar QR)",
			Description: "Baca isi teks atau link dari gambar QR Code",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Cooldown:    2 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				s.handleQRScan(ctx, evt)
			},
		},
		{
			Name:            ".topdf",
			Aliases:         []string{"/topdf", "topdf", ".img2pdf", "/img2pdf"},
			FeatureKey:      "topdf",
			Category:        "Utilitas",
			Usage:           ".topdf [nama_file] (reply foto atau album foto)",
			Description:     "Gabungkan satu foto atau album foto menjadi satu dokumen PDF",
			Scope:           ScopeAll,
			MinPlan:         "free",
			Cooldown:        3 * time.Second,
			UsesMediaWorker: true,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleToPDF(ctx, evt, arg)
			},
		},
		{
			Name:            ".pdftoimg",
			Aliases:         []string{"/pdftoimg", "pdftoimg", ".pdf2img", "/pdf2img"},
			FeatureKey:      "pdftoimg",
			Category:        "Utilitas",
			Usage:           ".pdftoimg [halaman] (kirim/reply PDF, contoh: .pdftoimg 1-3)",
			Description:     "Konversi halaman file PDF menjadi gambar PNG (maks 10 halaman per perintah)",
			Scope:           ScopeAll,
			MinPlan:         "free",
			Cooldown:        4 * time.Second,
			UsesMediaWorker: true,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handlePDFToImg(ctx, evt, arg)
			},
		},
		{
			Name:            ".pdfmerge",
			Aliases:         []string{"/pdfmerge", "pdfmerge", ".mergepdf", "/mergepdf"},
			FeatureKey:      "pdfmerge",
			Category:        "Utilitas",
			Usage:           ".pdfmerge [nama_file] lalu kirim PDF, akhiri .pdfmerge done",
			Description:     "Gabungkan beberapa file PDF menjadi satu dokumen PDF (maks 15 file)",
			Scope:           ScopeAll,
			MinPlan:         "free",
			Cooldown:        4 * time.Second,
			UsesMediaWorker: true,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handlePDFMerge(ctx, evt, arg)
			},
		},
		{
			Name:            ".pdfhapus",
			Aliases:         []string{"/pdfhapus", "pdfhapus", ".deletepages"},
			FeatureKey:      "pdfhapus",
			Category:        "Utilitas",
			Usage:           ".pdfhapus <halaman> (reply PDF, contoh: .pdfhapus 2,4-6)",
			Description:     "Hapus halaman pilihan dari salinan PDF",
			Scope:           ScopeAll,
			MinPlan:         "free",
			UsesMediaWorker: true,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handlePDFDelete(ctx, evt, arg)
			},
		},
		{
			Name:            ".pdfsplit",
			Aliases:         []string{"/pdfsplit", "pdfsplit", ".splitpdf", "/splitpdf"},
			FeatureKey:      "pdfsplit",
			Category:        "Utilitas",
			Usage:           ".pdfsplit <halaman> [nama_file] (reply/kirim PDF, contoh: .pdfsplit 1-3,5)",
			Description:     "Ambil halaman tertentu dari file PDF menjadi dokumen PDF baru",
			Scope:           ScopeAll,
			MinPlan:         "free",
			Cooldown:        3 * time.Second,
			UsesMediaWorker: true,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handlePDFSplit(ctx, evt, arg)
			},
		},
		{
			Name:        ".resi",
			Aliases:     []string{"/resi"},
			FeatureKey:  "resi",
			Category:    "Utilitas",
			Usage:       ".resi <kurir> <no_resi>",
			Description: "Lacak status pengiriman paket (ketik .kurir untuk daftar ekspedisi)",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Cooldown:    3 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleResi(ctx, evt, arg)
			},
		},
		{
			Name:        ".kurir",
			Aliases:     []string{"/kurir"},
			FeatureKey:  "resi",
			Category:    "Utilitas",
			Usage:       ".kurir",
			Description: "Lihat daftar kode kurir yang didukung oleh .resi",
			Scope:       ScopeAll,
			MinPlan:     "free",
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				s.handleCourierList(ctx, evt)
			},
		},
		{
			Name:        ".kick",
			Aliases:     []string{"/kick", "kick"},
			FeatureKey:  "kick",
			Category:    "Grup",
			Usage:       ".kick @anggota atau reply pesan anggota dengan .kick",
			Description: "Keluarkan satu anggota grup (khusus admin)",
			Scope:       ScopeGroup,
			MinPlan:     "free",
			Cooldown:    3 * time.Second,
			AdminOnly:   true,
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				s.handleGroupKick(ctx, evt)
			},
		},
		{
			Name:        ".hidetag",
			Aliases:     []string{"/hidetag"},
			FeatureKey:  "hidetag",
			Category:    "Grup",
			Usage:       ".hidetag <pesan>",
			Description: "Tag semua anggota grup tanpa menampilkan daftar @ (khusus admin)",
			Scope:       ScopeGroup,
			MinPlan:     "free",
			Cooldown:    5 * time.Second,
			AdminOnly:   true,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleGroupTag(ctx, evt, arg, false)
			},
		},
		{
			Name:        ".tagall",
			Aliases:     []string{"/tagall"},
			FeatureKey:  "tagall",
			Category:    "Grup",
			Usage:       ".tagall <pesan>",
			Description: "Tag semua anggota grup beserta daftar @ (khusus admin)",
			Scope:       ScopeGroup,
			MinPlan:     "free",
			Cooldown:    5 * time.Second,
			AdminOnly:   true,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleGroupTag(ctx, evt, arg, true)
			},
		},
		{
			Name:        ".open",
			Aliases:     []string{"/open", ".bukagrup"},
			FeatureKey:  "open",
			Category:    "Grup",
			Usage:       ".open",
			Description: "Buka grup agar semua anggota dapat mengirim pesan (khusus admin)",
			Scope:       ScopeGroup,
			MinPlan:     "free",
			Cooldown:    3 * time.Second,
			AdminOnly:   true,
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				s.handleGroupAnnounce(ctx, evt, false)
			},
		},
		{
			Name:        ".close",
			Aliases:     []string{"/close", ".tutupgrup"},
			FeatureKey:  "close",
			Category:    "Grup",
			Usage:       ".close",
			Description: "Tutup grup agar hanya admin yang dapat mengirim pesan (khusus admin)",
			Scope:       ScopeGroup,
			MinPlan:     "free",
			Cooldown:    3 * time.Second,
			AdminOnly:   true,
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				s.handleGroupAnnounce(ctx, evt, true)
			},
		},
		{
			Name:        ".promote",
			Aliases:     []string{"/promote"},
			FeatureKey:  "promote",
			Category:    "Grup",
			Usage:       ".promote @anggota atau reply pesan anggota",
			Description: "Jadikan anggota sebagai admin grup (khusus admin)",
			Scope:       ScopeGroup,
			MinPlan:     "free",
			Cooldown:    3 * time.Second,
			AdminOnly:   true,
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				s.handleGroupRoleChange(ctx, evt, true)
			},
		},
		{
			Name:        ".demote",
			Aliases:     []string{"/demote"},
			FeatureKey:  "demote",
			Category:    "Grup",
			Usage:       ".demote @anggota atau reply pesan anggota",
			Description: "Cabut status admin anggota grup (khusus admin)",
			Scope:       ScopeGroup,
			MinPlan:     "free",
			Cooldown:    3 * time.Second,
			AdminOnly:   true,
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				s.handleGroupRoleChange(ctx, evt, false)
			},
		},
		{
			Name:        ".delete",
			Aliases:     []string{"/delete", ".del", "/del"},
			FeatureKey:  "delete",
			Category:    "Grup",
			Usage:       "reply pesan lalu ketik .delete",
			Description: "Hapus pesan anggota di grup (khusus admin)",
			Scope:       ScopeGroup,
			MinPlan:     "free",
			Cooldown:    2 * time.Second,
			AdminOnly:   true,
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				s.handleGroupDelete(ctx, evt)
			},
		},
		{
			Name:        ".warn",
			Aliases:     []string{"/warn"},
			FeatureKey:  "warn",
			Category:    "Grup",
			Usage:       ".warn @anggota [alasan] atau reply pesan",
			Description: "Berikan peringatan permanen ke anggota grup (khusus admin)",
			Scope:       ScopeGroup,
			MinPlan:     "free",
			Cooldown:    2 * time.Second,
			AdminOnly:   true,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleGroupWarn(ctx, evt, arg)
			},
		},
		{
			Name:        ".unwarn",
			Aliases:     []string{"/unwarn"},
			FeatureKey:  "unwarn",
			Category:    "Grup",
			Usage:       ".unwarn @anggota [all]",
			Description: "Cabut peringatan terakhir atau reset semua peringatan anggota (khusus admin)",
			Scope:       ScopeGroup,
			MinPlan:     "free",
			Cooldown:    2 * time.Second,
			AdminOnly:   true,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleGroupUnwarn(ctx, evt, arg)
			},
		},
		{
			Name:        ".warnings",
			Aliases:     []string{"/warnings", ".cekwarn"},
			FeatureKey:  "warnings",
			Category:    "Grup",
			Usage:       ".warnings [@anggota]",
			Description: "Lihat riwayat peringatan anggota grup",
			Scope:       ScopeGroup,
			MinPlan:     "free",
			Cooldown:    2 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				s.handleGroupWarnings(ctx, evt)
			},
		},
		{
			Name:        ".rules",
			Aliases:     []string{"/rules", ".aturan"},
			FeatureKey:  "rules",
			Category:    "Grup",
			Usage:       ".rules",
			Description: "Tampilkan peraturan grup",
			Scope:       ScopeGroup,
			MinPlan:     "free",
			Cooldown:    2 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				s.handleGroupRules(ctx, evt)
			},
		},
		{
			Name:        ".setrules",
			Aliases:     []string{"/setrules"},
			FeatureKey:  "rules",
			Category:    "Grup",
			Usage:       ".setrules <isi peraturan>",
			Description: "Atur peraturan grup (khusus admin)",
			Scope:       ScopeGroup,
			MinPlan:     "free",
			Cooldown:    3 * time.Second,
			AdminOnly:   true,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleGroupSetRules(ctx, evt, arg)
			},
		},
		{
			Name:        ".tagadmin",
			Aliases:     []string{"/tagadmin"},
			FeatureKey:  "tagadmin",
			Category:    "Grup",
			Usage:       ".tagadmin [pesan]",
			Description: "Panggil seluruh admin grup",
			Scope:       ScopeGroup,
			MinPlan:     "free",
			Cooldown:    5 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, arg string) {
				s.handleGroupTagAdmin(ctx, evt, arg)
			},
		},
		{
			Name:        ".groupinfo",
			Aliases:     []string{"/groupinfo", ".infogrup"},
			FeatureKey:  "groupinfo",
			Category:    "Grup",
			Usage:       ".groupinfo",
			Description: "Tampilkan informasi ringkas grup dan proteksi aktif",
			Scope:       ScopeGroup,
			MinPlan:     "free",
			Cooldown:    3 * time.Second,
			Run: func(ctx context.Context, evt *events.Message, _ string) {
				s.handleGroupInfo(ctx, evt)
			},
		},
	}
}

func findCommandSpec(cmd string, specs []FeatureSpec) (FeatureSpec, bool) {
	lower := strings.ToLower(strings.TrimSpace(cmd))
	if lower == "" {
		return FeatureSpec{}, false
	}
	for _, spec := range specs {
		if strings.EqualFold(spec.Name, lower) {
			return spec, true
		}
		for _, alias := range spec.Aliases {
			if strings.EqualFold(alias, lower) {
				return spec, true
			}
		}
	}
	return FeatureSpec{}, false
}

func isGroupChat(evt *events.Message) bool {
	return evt != nil && (evt.Info.IsGroup || evt.Info.Chat.Server == types.GroupServer)
}

func planRank(planCode string) int {
	p := strings.ToLower(strings.TrimSpace(planCode))
	switch {
	case strings.HasPrefix(p, "max"):
		return 3
	case strings.HasPrefix(p, "pro"):
		return 2
	default:
		return 1
	}
}

func planAllows(botPlan, minPlan string) bool {
	if strings.TrimSpace(minPlan) == "" {
		return true
	}
	return planRank(botPlan) >= planRank(minPlan)
}

func hasCommandPrefix(cmd, prefix string) bool {
	if prefix == "" || prefix == "." {
		return strings.HasPrefix(cmd, ".") || strings.HasPrefix(cmd, "/")
	}
	return strings.HasPrefix(cmd, prefix)
}

func normalizeCommandWithPrefix(cmd, prefix string) string {
	trimmed := strings.ToLower(strings.TrimSpace(cmd))
	if trimmed == "" {
		return ""
	}
	if prefix == "" || prefix == "." {
		return trimmed
	}
	if strings.HasPrefix(trimmed, strings.ToLower(prefix)) {
		return "." + strings.TrimPrefix(trimmed, strings.ToLower(prefix))
	}
	if strings.HasPrefix(trimmed, ".") || strings.HasPrefix(trimmed, "/") {
		// Prevent old "." commands from triggering when a custom prefix (e.g. "!") is active,
		// except bare aliases like "ping"/"menu"/"help" which don't carry a symbol prefix.
		return "\x00disabled:" + trimmed
	}
	return trimmed
}

func applyCommandPrefix(cmdName, prefix string) string {
	if prefix == "" || prefix == "." {
		return cmdName
	}
	if strings.HasPrefix(cmdName, ".") {
		return prefix + strings.TrimPrefix(cmdName, ".")
	}
	return cmdName
}

type menuAudience struct {
	IsOwner bool
	IsAdmin bool
}

func (s *Service) resolveMenuAudience(ctx context.Context, evt *events.Message) menuAudience {
	if evt == nil {
		return menuAudience{}
	}
	aud := menuAudience{IsOwner: s.allowSensitive(evt) == nil}
	if !aud.IsOwner && evt.Info.IsGroup && s.client != nil {
		if info, err := s.client.GetGroupInfo(ctx, evt.Info.Chat); err == nil && info != nil {
			aud.IsAdmin = isSenderGroupAdmin(info.Participants, evt)
		}
	}
	return aud
}

func (s *Service) handleMenuOrHelp(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	specs := s.commandSpecs()
	prefix := "."
	guard := s.currentGuard()
	if guard != nil {
		prefix = guard.Policy.EffectivePrefix()
	}
	var disabled []string
	if guard != nil {
		disabled = append([]string(nil), guard.Policy.DisabledFeatures...)
	}
	for _, spec := range specs {
		if s.globalSettings.IsFeatureDisabled(spec.FeatureKey) || s.globalSettings.IsFeatureDisabled(spec.Category) {
			disabled = append(disabled, spec.FeatureKey)
		}
	}
	trimmed := strings.TrimSpace(arg)
	aud := s.resolveMenuAudience(ctx, evt)
	var body string
	switch strings.ToLower(trimmed) {
	case "":
		body = buildMenuFromSpecsForAudience(specs, prefix, disabled, aud, "")
	case "admin":
		if !aud.IsAdmin && !aud.IsOwner {
			body = "Menu admin hanya dapat dilihat oleh admin grup atau pemilik bot."
		} else {
			body = buildMenuFromSpecsForAudience(specs, prefix, disabled, aud, "admin")
		}
	case "owner":
		if !aud.IsOwner {
			body = "Menu owner hanya dapat dilihat oleh pemilik bot."
		} else {
			body = buildMenuFromSpecsForAudience(specs, prefix, disabled, aud, "owner")
		}
	default:
		body = buildCommandHelpTextWithPrefix(trimmed, specs, prefix)
	}
	reply := applyPrefix(body, s.cfg.ReplyPrefix)
	if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(reply, qctx)); err != nil {
		s.log.Errorf("Failed to send menu/help reply: %v", err)
	}
}

func buildMenuFromSpecs(specs []FeatureSpec) string {
	return buildMenuFromSpecsWithPrefix(specs, ".", nil)
}

func buildMenuFromSpecsWithPrefix(specs []FeatureSpec, prefix string, disabled []string) string {
	return buildMenuFromSpecsForAudience(specs, prefix, disabled, menuAudience{}, "")
}

func buildMenuFromSpecsForAudience(specs []FeatureSpec, prefix string, disabled []string, aud menuAudience, section string) string {
	categories := []string{"Media", "Downloader", "Utilitas", "Grup", "Umum"}
	disabledSet := make(map[string]bool, len(disabled))
	for _, d := range disabled {
		disabledSet[strings.ToLower(strings.TrimSpace(d))] = true
	}
	grouped := make(map[string][]FeatureSpec, len(categories))
	for _, spec := range specs {
		if spec.Name == ".batal" || disabledSet[strings.ToLower(spec.FeatureKey)] {
			continue
		}
		switch section {
		case "admin":
			if !spec.AdminOnly {
				continue
			}
		case "owner":
			if !spec.OwnerOnly {
				continue
			}
		default:
			if spec.OwnerOnly && !aud.IsOwner {
				continue
			}
			if spec.AdminOnly && !aud.IsAdmin && !aud.IsOwner {
				continue
			}
		}
		grouped[spec.Category] = append(grouped[spec.Category], spec)
	}

	var b strings.Builder
	switch section {
	case "admin":
		b.WriteString("*Menu Admin Grup*\n")
	case "owner":
		b.WriteString("*Menu Pemilik Bot*\n")
	default:
		b.WriteString("*Menu Bot Pibot*\n")
	}
	fmt.Fprintf(&b, "Ketik `%shelp <perintah>` untuk detail penggunaan.\n", prefix)
	for _, cat := range categories {
		items := grouped[cat]
		if len(items) == 0 {
			continue
		}
		b.WriteString("\n*")
		b.WriteString(cat)
		b.WriteString("*\n")
		for _, item := range items {
			b.WriteString("- ")
			b.WriteString(applyCommandPrefix(item.Name, prefix))
			b.WriteString(" : ")
			b.WriteString(item.Description)
			b.WriteByte('\n')
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func buildCommandHelpText(query string, specs []FeatureSpec) string {
	return buildCommandHelpTextWithPrefix(query, specs, ".")
}

func buildCommandHelpTextWithPrefix(query string, specs []FeatureSpec, prefix string) string {
	q := normalizeCommandWithPrefix(query, prefix)
	spec, ok := findCommandSpec(q, specs)
	if !ok && !strings.HasPrefix(q, ".") && !strings.HasPrefix(q, "/") {
		spec, ok = findCommandSpec("."+q, specs)
	}
	if !ok {
		if suggestion := suggestCommand(q, specs); suggestion != "" {
			return fmt.Sprintf("Perintah `%s` tidak ditemukan. Maksud kamu `%s`?\nKetik `%smenu` untuk daftar perintah.", query, applyCommandPrefix(suggestion, prefix), prefix)
		}
		return fmt.Sprintf("Perintah `%s` tidak ditemukan. Ketik `%smenu` untuk melihat daftar perintah.", query, prefix)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "*Bantuan %s*\n", applyCommandPrefix(spec.Name, prefix))
	fmt.Fprintf(&b, "Fungsi: %s\n", spec.Description)
	fmt.Fprintf(&b, "Cara pakai: `%s`\n", strings.ReplaceAll(spec.Usage, ".", prefix))
	if len(spec.Aliases) > 0 {
		fmt.Fprintf(&b, "Alias: %s\n", strings.Join(spec.Aliases, ", "))
	}
	scopeLabel := "Semua chat"
	switch spec.Scope {
	case ScopeGroup:
		scopeLabel = "Khusus grup"
	case ScopePrivate:
		scopeLabel = "Khusus chat pribadi"
	}
	fmt.Fprintf(&b, "Area: %s", scopeLabel)
	if spec.AdminOnly {
		b.WriteString(" (Admin grup)")
	}
	if spec.Cooldown > 0 {
		fmt.Fprintf(&b, "\nJeda: %d detik", int(spec.Cooldown.Seconds()))
	}
	return b.String()
}

func suggestCommand(input string, specs []FeatureSpec) string {
	norm := strings.ToLower(strings.TrimSpace(input))
	if norm == "" {
		return ""
	}
	normBare := strings.TrimLeft(norm, "./")
	if normBare == "" {
		return ""
	}
	// No command is this long, so an edit distance of two is impossible.
	if len([]rune(normBare)) > 64 {
		return ""
	}

	bestName := ""
	bestDist := 3 // only suggest when Levenshtein distance <= 2
	for _, spec := range specs {
		candidates := append([]string{spec.Name}, spec.Aliases...)
		for _, c := range candidates {
			cBare := strings.TrimLeft(strings.ToLower(c), "./")
			if cBare == "" {
				continue
			}
			d := levenshteinDistance(normBare, cBare)
			if d < bestDist {
				bestDist = d
				bestName = spec.Name
			}
		}
	}
	return bestName
}

func levenshteinDistance(a, b string) int {
	ra := []rune(a)
	rb := []rune(b)
	if len(ra) == 0 {
		return len(rb)
	}
	if len(rb) == 0 {
		return len(ra)
	}

	prev := make([]int, len(rb)+1)
	curr := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		curr[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			m := del
			if ins < m {
				m = ins
			}
			if sub < m {
				m = sub
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[len(rb)]
}
