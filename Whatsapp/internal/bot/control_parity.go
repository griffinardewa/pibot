package bot

import (
	"context"
	"fmt"
	"strings"

	"go.mau.fi/whatsmeow/types/events"

	"pibot/shared/core/control"
	"pibot/shared/core/tenant"
)

func (s *Service) controlMenuText() string {
	return `Perintah kontrol bot:
- .bot status
- .bot inbox
- .bot lapor <pesan>
- .bot tiket
- .bot pause / .bot restart / .bot logout
- .bot owneradd <nomor> / .bot ownerdel <nomor>
- .bot allow <nomor> / .bot unallow <nomor>
- .bot groups / .bot syncgroups
- .addgrup [jid] / .delgrup [jid]
- .bot on / .bot off (atau .bot groupon / .bot groupoff)
- .bot groupmode [jid] <aktif|tag|sibuk|admin|diam>
- .bot groupguard [jid] <guard> <on|off>
- .bot leavegroup [jid]
- .bot features / .bot feature <key> <on|off>
- .bot setprefix <prefix> / .bot scope <semua|grup|pribadi>
- .bot setpack <nama> | <publisher>
- .bot public <on|off> / .bot maintenance <on|off>`
}

func resolveTargetGroupJID(evt *events.Message, args []string, explicitIndex int) string {
	if len(args) > explicitIndex && strings.Contains(args[explicitIndex], "@") {
		return strings.TrimSpace(args[explicitIndex])
	}
	if isGroupChat(evt) {
		return evt.Info.Chat.String()
	}
	return ""
}

func parseBoolToken(raw string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "on", "true", "1", "aktif", "ya":
		return true, true
	case "off", "false", "0", "nonaktif", "mati":
		return false, true
	default:
		return false, false
	}
}

func (s *Service) handleExtendedControl(ctx context.Context, evt *events.Message, actor tenant.Actor, sub string, args []string) bool {
	switch sub {
	case "setpack":
		raw := strings.TrimSpace(strings.Join(args, " "))
		if raw == "" {
			s.sendControlText(ctx, evt, "Format: .bot setpack <nama pack> | <publisher>")
			return true
		}
		packName, pub, _ := strings.Cut(raw, "|")
		pol, err := s.controlSvc.SetStickerPack(ctx, actor, s.botID, packName, pub)
		if err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal ubah sticker pack: %v", err))
			return true
		}
		effName, effPub := pol.EffectiveStickerPack()
		s.sendControlText(ctx, evt, fmt.Sprintf("Footer stiker diubah menjadi: %s • %s", effName, effPub))
		return true
	case "pause":
		if err := s.controlSvc.PauseBot(ctx, actor, s.botID); err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal menjeda bot: %v", err))
			return true
		}
		s.sendControlText(ctx, evt, "Perintah jeda dikirim.")
		return true

	case "restart":
		if err := s.controlSvc.RestartBot(ctx, actor, s.botID); err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal restart bot: %v", err))
			return true
		}
		s.sendControlText(ctx, evt, "Perintah restart sesi dikirim.")
		return true

	case "owneradd":
		if len(args) < 1 {
			s.sendControlText(ctx, evt, "Format: .bot owneradd <nomor_wa>")
			return true
		}
		if _, err := s.controlSvc.AddAllowedWA(ctx, actor, s.botID, args[0], true); err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal menambah pengelola: %v", err))
			return true
		}
		s.sendControlText(ctx, evt, fmt.Sprintf("Nomor %s ditambahkan sebagai pengelola.", args[0]))
		return true

	case "ownerdel":
		if len(args) < 1 {
			s.sendControlText(ctx, evt, "Format: .bot ownerdel <nomor_wa>")
			return true
		}
		if _, err := s.controlSvc.RemoveAllowedWA(ctx, actor, s.botID, args[0]); err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal menghapus pengelola: %v", err))
			return true
		}
		s.sendControlText(ctx, evt, fmt.Sprintf("Nomor %s dihapus dari daftar pengelola.", args[0]))
		return true

	case "groups":
		b, groups, maxGroups, _, err := s.controlSvc.ListGroups(ctx, actor, s.botID)
		if err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal memuat grup: %v", err))
			return true
		}
		if len(groups) == 0 {
			s.sendControlText(ctx, evt, fmt.Sprintf("Belum ada grup tercatat untuk %s (kuota %d). Jalankan .bot syncgroups", b.Label, maxGroups))
			return true
		}
		activeCount := 0
		for _, g := range groups {
			if g.Active {
				activeCount++
			}
		}
		var out strings.Builder
		fmt.Fprintf(&out, "*Daftar Grup %s* (%d/%d aktif):\n", b.Label, activeCount, maxGroups)
		for _, g := range groups {
			st := "Standby"
			if g.Active {
				st = "Aktif"
			}
			name := g.Subject
			if name == "" {
				name = g.GroupJID
			}
			fmt.Fprintf(&out, "\n- %s [%s | mode: %s]\n  JID: %s\n", name, st, g.Mode, g.GroupJID)
		}
		s.sendControlText(ctx, evt, out.String())
		return true

	case "syncgroups":
		if err := s.controlSvc.RequestSyncGroups(ctx, actor, s.botID); err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal sinkronisasi grup: %v", err))
			return true
		}
		s.sendControlText(ctx, evt, "Sinkronisasi grup dimulai. Ketik .bot groups beberapa detik lagi.")
		return true

	case "on", "groupon", "off", "groupoff":
		gjid := resolveTargetGroupJID(evt, args, 0)
		if gjid == "" {
			s.sendControlText(ctx, evt, fmt.Sprintf("Jalankan di grup atau ketik: .bot %s <group_jid>", sub))
			return true
		}
		active := sub == "on" || sub == "groupon"
		if _, err := s.controlSvc.SetGroupActive(ctx, actor, s.botID, gjid, active); err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal mengubah status grup: %v", err))
			return true
		}
		s.sendControlText(ctx, evt, fmt.Sprintf("Bot di grup %s sekarang %s.", gjid, map[bool]string{true: "AKTIF", false: "NONAKTIF"}[active]))
		return true

	case "groupmode":
		var gjid, mode string
		if len(args) >= 2 && strings.Contains(args[0], "@") {
			gjid, mode = args[0], args[1]
		} else if len(args) >= 1 && isGroupChat(evt) {
			gjid, mode = evt.Info.Chat.String(), args[0]
		} else {
			s.sendControlText(ctx, evt, "Format: .bot groupmode [group_jid] <aktif|tag|sibuk|admin|diam>")
			return true
		}
		g, err := s.controlSvc.SetGroupMode(ctx, actor, s.botID, gjid, mode)
		if err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal mengubah mode grup: %v", err))
			return true
		}
		s.sendControlText(ctx, evt, fmt.Sprintf("Mode grup %s diubah ke %s.", g.GroupJID, g.Mode))
		return true

	case "groupguard":
		var gjid, guardKey, rawVal string
		if len(args) >= 3 && strings.Contains(args[0], "@") {
			gjid, guardKey, rawVal = args[0], args[1], args[2]
		} else if len(args) >= 2 && isGroupChat(evt) {
			gjid, guardKey, rawVal = evt.Info.Chat.String(), args[0], args[1]
		} else {
			s.sendControlText(ctx, evt, "Format: .bot groupguard [group_jid] <welcome|goodbye|antilink|antispam|antitoxic|antivirtex|antisticker|autokick> <on|off>")
			return true
		}
		on, valid := parseBoolToken(rawVal)
		if !valid {
			s.sendControlText(ctx, evt, "Nilai guard harus on atau off.")
			return true
		}
		if _, err := s.controlSvc.SetGroupGuard(ctx, actor, s.botID, gjid, guardKey, on); err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal mengubah moderasi: %v", err))
			return true
		}
		s.sendControlText(ctx, evt, fmt.Sprintf("Moderasi %s pada grup %s sekarang %s.", guardKey, gjid, map[bool]string{true: "ON", false: "OFF"}[on]))
		return true

	case "leavegroup":
		gjid := resolveTargetGroupJID(evt, args, 0)
		if gjid == "" {
			s.sendControlText(ctx, evt, "Jalankan di grup atau ketik: .bot leavegroup <group_jid>")
			return true
		}
		if err := s.controlSvc.LeaveGroup(ctx, actor, s.botID, gjid); err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal keluar grup: %v", err))
			return true
		}
		s.sendControlText(ctx, evt, fmt.Sprintf("Perintah keluar dari grup %s dikirim.", gjid))
		return true

	case "features":
		b, pol, err := s.controlSvc.GetBotWithPolicy(ctx, actor, s.botID)
		if err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal memuat fitur: %v", err))
			return true
		}
		var out strings.Builder
		fmt.Fprintf(&out, "*Fitur %s* (Prefix: %s | Scope: %s)\n", b.Label, pol.EffectivePrefix(), pol.EffectiveScope())
		for _, f := range control.CatalogFeatures() {
			st := "ON"
			if !pol.IsFeatureEnabled(f.Key) {
				st = "OFF"
			}
			fmt.Fprintf(&out, "- %s (%s): %s\n", f.Key, f.Label, st)
		}
		out.WriteString("\nUbah: .bot feature <key> <on|off>")
		s.sendControlText(ctx, evt, out.String())
		return true

	case "feature":
		if len(args) < 2 {
			s.sendControlText(ctx, evt, "Format: .bot feature <key> <on|off>")
			return true
		}
		on, valid := parseBoolToken(args[1])
		if !valid {
			s.sendControlText(ctx, evt, "Status fitur harus on atau off.")
			return true
		}
		if _, err := s.controlSvc.SetFeatureEnabled(ctx, actor, s.botID, args[0], on); err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal mengubah fitur: %v", err))
			return true
		}
		s.sendControlText(ctx, evt, fmt.Sprintf("Fitur %s sekarang %s.", args[0], map[bool]string{true: "ON", false: "OFF"}[on]))
		return true

	case "setprefix":
		if len(args) < 1 {
			s.sendControlText(ctx, evt, "Format: .bot setprefix <prefix>")
			return true
		}
		pol, err := s.controlSvc.SetCommandPrefix(ctx, actor, s.botID, args[0])
		if err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal mengubah prefix: %v", err))
			return true
		}
		s.sendControlText(ctx, evt, fmt.Sprintf("Prefix perintah diubah menjadi %s", pol.EffectivePrefix()))
		return true

	case "scope":
		if len(args) < 1 {
			s.sendControlText(ctx, evt, "Format: .bot scope <semua|grup|pribadi>")
			return true
		}
		pol, err := s.controlSvc.SetBotScope(ctx, actor, s.botID, args[0])
		if err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal mengubah scope: %v", err))
			return true
		}
		s.sendControlText(ctx, evt, fmt.Sprintf("Scope respon diubah menjadi %s.", pol.EffectiveScope()))
		return true

	case "maintenance":
		if len(args) < 1 {
			s.sendControlText(ctx, evt, "Format: .bot maintenance <on|off>")
			return true
		}
		on, valid := parseBoolToken(args[0])
		if !valid {
			s.sendControlText(ctx, evt, "Format: .bot maintenance <on|off>")
			return true
		}
		b, err := s.controlSvc.SetMaintenance(ctx, actor, s.botID, on)
		if err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal mengubah maintenance: %v", err))
			return true
		}
		s.sendControlText(ctx, evt, fmt.Sprintf("Maintenance diubah (status: %s).", b.Status))
		return true

	default:
		return false
	}
}

func (s *Service) handleAddGroupCommand(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	if err := s.allowSensitive(evt); err != nil {
		msg := applyPrefix("Akses ditolak: perintah .addgrup hanya untuk pemilik atau pengguna yang diberi izin.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil && s.log != nil {
			s.log.Errorf("Failed to send forbidden .addgrup reply: %v", sendErr)
		}
		return
	}
	if s.controlSvc == nil || s.botID == "" {
		return
	}
	actor := tenant.Actor{
		Channel:  tenant.ChannelWhatsApp,
		TenantID: s.tenantID,
		WAJID:    s.resolveSenderJID(ctx, evt),
		IsFromMe: evt.Info.IsFromMe && !s.isSelfChatMessage(evt),
	}
	args := strings.Fields(strings.TrimSpace(arg))
	s.activateGroupFromCommand(ctx, evt, actor, args)
}

func (s *Service) activateGroupFromCommand(ctx context.Context, evt *events.Message, actor tenant.Actor, args []string) {
	gjid := resolveTargetGroupJID(evt, args, 0)
	if gjid == "" {
		s.sendControlText(ctx, evt, "Jalankan di dalam grup atau ketik: .addgrup <group_jid>")
		return
	}
	sameGroup := isGroupChat(evt) && evt.Info.Chat.String() == gjid
	subject := ""
	if sameGroup && s.client != nil {
		if info, err := s.client.GetGroupInfo(ctx, evt.Info.Chat); err == nil && info != nil {
			subject = strings.TrimSpace(info.Name)
		}
	}
	g, err := s.controlSvc.ActivateGroup(ctx, actor, s.botID, gjid, subject, 30)
	if err != nil {
		s.sendControlText(ctx, evt, fmt.Sprintf("Gagal mengaktifkan grup: %v", err))
		return
	}
	s.sendControlText(ctx, evt, formatGroupActivatedReply(g, sameGroup))
}

func formatGroupActivatedReply(g tenant.BotGroup, sameGroup bool) string {
	name := strings.TrimSpace(g.Subject)
	if name != "" && name != g.GroupJID {
		if sameGroup {
			return fmt.Sprintf("Bot berhasil diaktifkan di grup *%s*. Sekarang bot siap merespons di sini.", name)
		}
		return fmt.Sprintf("Bot berhasil diaktifkan di grup *%s*. Bot sekarang siap merespons di grup tersebut.", name)
	}
	if sameGroup {
		return "Grup berhasil diaktifkan. Bot sekarang siap merespons di sini."
	}
	return "Grup berhasil diaktifkan. Bot sekarang siap merespons di grup tersebut."
}

func (s *Service) handleDelGroupCommand(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	if err := s.allowSensitive(evt); err != nil {
		msg := applyPrefix("Akses ditolak: perintah .delgrup hanya untuk pemilik atau pengguna yang diberi izin.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil && s.log != nil {
			s.log.Errorf("Failed to send forbidden .delgrup reply: %v", sendErr)
		}
		return
	}
	if s.controlSvc == nil || s.botID == "" {
		return
	}
	actor := tenant.Actor{
		Channel:  tenant.ChannelWhatsApp,
		TenantID: s.tenantID,
		WAJID:    s.resolveSenderJID(ctx, evt),
		IsFromMe: evt.Info.IsFromMe && !s.isSelfChatMessage(evt),
	}
	args := strings.Fields(strings.TrimSpace(arg))
	s.deactivateGroupFromCommand(ctx, evt, actor, args)
}

func (s *Service) deactivateGroupFromCommand(ctx context.Context, evt *events.Message, actor tenant.Actor, args []string) {
	gjid := resolveTargetGroupJID(evt, args, 0)
	if gjid == "" {
		s.sendControlText(ctx, evt, "Jalankan di dalam grup atau ketik: .delgrup <group_jid>")
		return
	}
	sameGroup := isGroupChat(evt) && evt.Info.Chat.String() == gjid
	subject := ""
	if sameGroup && s.client != nil {
		if info, err := s.client.GetGroupInfo(ctx, evt.Info.Chat); err == nil && info != nil {
			subject = strings.TrimSpace(info.Name)
		}
	}
	if err := s.controlSvc.DeactivateGroup(ctx, actor, s.botID, gjid); err != nil {
		s.sendControlText(ctx, evt, fmt.Sprintf("Gagal menonaktifkan grup: %v", err))
		return
	}
	s.sendControlText(ctx, evt, formatGroupDeactivatedReply(subject, gjid, sameGroup))
}

func formatGroupDeactivatedReply(subject, gjid string, sameGroup bool) string {
	name := strings.TrimSpace(subject)
	if name != "" && name != gjid {
		if sameGroup {
			return fmt.Sprintf("Bot berhasil dinonaktifkan di grup *%s*. Bot tidak lagi merespons di sini.", name)
		}
		return fmt.Sprintf("Bot berhasil dinonaktifkan di grup *%s*. Bot tidak lagi merespons di grup tersebut.", name)
	}
	if sameGroup {
		return "Grup berhasil dinonaktifkan. Bot tidak lagi merespons di sini."
	}
	return "Grup berhasil dinonaktifkan. Bot tidak lagi merespons di grup tersebut."
}
