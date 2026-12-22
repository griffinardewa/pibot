package bot

import (
	"context"
	"fmt"
	"strings"
	"time"

	"pibot/shared/core/tenant"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

const defaultMaxWarnings = 3

func (s *Service) isOwnerOrGroupAdmin(participants []types.GroupParticipant, evt *events.Message) bool {
	if isSenderGroupAdmin(participants, evt) {
		return true
	}
	return s.allowSensitive(evt) == nil
}

func (s *Service) isSelfParticipant(target types.GroupParticipant) bool {
	if s.client == nil || s.client.Store == nil {
		return false
	}
	selfID := types.EmptyJID
	if s.client.Store.ID != nil {
		selfID = *s.client.Store.ID
	}
	for _, id := range []types.JID{target.JID, target.PhoneNumber, target.LID} {
		if sameNonADJID(id, selfID) || sameNonADJID(id, s.client.Store.LID) {
			return true
		}
	}
	return false
}

func participantKey(p types.GroupParticipant) string {
	if !p.PhoneNumber.IsEmpty() && p.PhoneNumber.User != "" {
		return p.PhoneNumber.ToNonAD().String()
	}
	return p.JID.ToNonAD().String()
}

func participantDisplay(p types.GroupParticipant) string {
	if !p.PhoneNumber.IsEmpty() && p.PhoneNumber.User != "" {
		return "@" + p.PhoneNumber.User
	}
	return "@" + p.JID.ToNonAD().User
}

func (s *Service) handleGroupAnnounce(ctx context.Context, evt *events.Message, closeGroup bool) {
	if s.messageStore != nil {
		action := "open"
		if closeGroup {
			action = "close"
		}
		s.submitGroupActionWA(ctx, evt, action, "")
		return
	}
	qctx := quoteContext(evt)
	reply := func(text string) {
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix(text, s.cfg.ReplyPrefix), qctx))
	}
	if !isGroupChat(evt) {
		reply("Perintah ini hanya bisa digunakan di dalam grup.")
		return
	}
	group, err := s.client.GetGroupInfo(ctx, evt.Info.Chat)
	if err != nil {
		reply("Gagal membaca data grup. Coba lagi.")
		return
	}
	if !s.isOwnerOrGroupAdmin(group.Participants, evt) {
		reply("Perintah ini hanya untuk admin grup.")
		return
	}
	if err := s.client.SetGroupAnnounce(ctx, evt.Info.Chat, closeGroup); err != nil {
		reply("Gagal mengubah status grup. Pastikan bot adalah admin grup.")
		return
	}
	if closeGroup {
		reply("Grup ditutup. Hanya admin yang dapat mengirim pesan.")
	} else {
		reply("Grup dibuka. Semua anggota dapat mengirim pesan.")
	}
}

func (s *Service) handleGroupRoleChange(ctx context.Context, evt *events.Message, promote bool) {
	qctx := quoteContext(evt)
	reply := func(text string) {
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix(text, s.cfg.ReplyPrefix), qctx))
	}
	if !isGroupChat(evt) {
		reply("Perintah ini hanya bisa digunakan di dalam grup.")
		return
	}
	group, err := s.client.GetGroupInfo(ctx, evt.Info.Chat)
	if err != nil {
		reply("Gagal membaca data grup. Coba lagi.")
		return
	}
	if !s.isOwnerOrGroupAdmin(group.Participants, evt) {
		reply("Perintah ini hanya untuk admin grup.")
		return
	}
	target, err := s.resolveMemberTarget(evt, group.Participants)
	if err != nil {
		if promote {
			reply("Gunakan `.promote @anggota` atau reply pesan anggota dengan `.promote`.")
		} else {
			reply("Gunakan `.demote @anggota` atau reply pesan anggota dengan `.demote`.")
		}
		return
	}
	if target.IsSuperAdmin {
		reply("Status superadmin grup tidak dapat diubah.")
		return
	}
	if s.isSelfParticipant(target) {
		reply("Bot tidak dapat mengubah status admin dirinya sendiri.")
		return
	}
	action := whatsmeow.ParticipantChangeDemote
	if promote {
		action = whatsmeow.ParticipantChangePromote
	}
	result, err := s.client.UpdateGroupParticipants(ctx, evt.Info.Chat, []types.JID{target.JID.ToNonAD()}, action)
	if err != nil || len(result) != 1 || result[0].Error != 0 {
		reply("Gagal mengubah status admin. Pastikan bot adalah admin grup.")
		return
	}
	if promote {
		reply(fmt.Sprintf("Anggota %s sekarang menjadi admin grup.", participantDisplay(target)))
	} else {
		reply(fmt.Sprintf("Status admin %s telah dicabut.", participantDisplay(target)))
	}
}

func (s *Service) handleGroupDelete(ctx context.Context, evt *events.Message) {
	qctx := quoteContext(evt)
	reply := func(text string) {
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix(text, s.cfg.ReplyPrefix), qctx))
	}
	if !isGroupChat(evt) {
		reply("Perintah ini hanya bisa digunakan di dalam grup.")
		return
	}
	group, err := s.client.GetGroupInfo(ctx, evt.Info.Chat)
	if err != nil {
		reply("Gagal membaca data grup. Coba lagi.")
		return
	}
	if !s.isOwnerOrGroupAdmin(group.Participants, evt) {
		reply("Perintah ini hanya untuk admin grup.")
		return
	}
	msg := unwrapMessage(evt.Message)
	var info *waE2E.ContextInfo
	if msg != nil && msg.GetExtendedTextMessage() != nil {
		info = msg.GetExtendedTextMessage().GetContextInfo()
	}
	if info == nil || info.GetStanzaID() == "" {
		reply("Reply pesan yang ingin dihapus dengan `.delete`.")
		return
	}
	sender, err := types.ParseJID(info.GetParticipant())
	if err != nil || sender.IsEmpty() {
		reply("Pengirim pesan yang di-reply tidak ditemukan.")
		return
	}
	revokeMsg := s.client.BuildRevoke(evt.Info.Chat, sender.ToNonAD(), info.GetStanzaID())
	if _, err := s.sendMessage(ctx, evt.Info.Chat, revokeMsg); err != nil {
		reply("Gagal menghapus pesan. Pastikan bot adalah admin grup.")
		return
	}
}

func (s *Service) warnReasonFromArg(arg string) string {
	fields := strings.Fields(strings.TrimSpace(arg))
	var out []string
	for _, f := range fields {
		if strings.HasPrefix(f, "@") {
			continue
		}
		out = append(out, f)
	}
	return strings.TrimSpace(strings.Join(out, " "))
}

func (s *Service) handleGroupWarn(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	reply := func(text string, mentions ...string) {
		body := applyPrefix(text, s.cfg.ReplyPrefix)
		if len(mentions) == 0 {
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(body, qctx))
			return
		}
		msg := &waE2E.Message{
			ExtendedTextMessage: &waE2E.ExtendedTextMessage{
				Text: proto.String(body),
				ContextInfo: &waE2E.ContextInfo{
					StanzaID:      proto.String(evt.Info.ID),
					Participant:   proto.String(evt.Info.Sender.ToNonAD().String()),
					QuotedMessage: evt.Message,
					MentionedJID:  mentions,
				},
			},
		}
		_, _ = s.sendMessage(ctx, evt.Info.Chat, msg)
	}
	if !isGroupChat(evt) {
		reply("Perintah ini hanya bisa digunakan di dalam grup.")
		return
	}
	group, err := s.client.GetGroupInfo(ctx, evt.Info.Chat)
	if err != nil {
		reply("Gagal membaca data grup. Coba lagi.")
		return
	}
	if !s.isOwnerOrGroupAdmin(group.Participants, evt) {
		reply("Perintah ini hanya untuk admin grup.")
		return
	}
	target, err := s.resolveMemberTarget(evt, group.Participants)
	if err != nil {
		reply("Gunakan `.warn @anggota [alasan]` atau reply pesan anggota dengan `.warn [alasan]`.")
		return
	}
	if target.IsSuperAdmin {
		reply("Superadmin grup tidak dapat diberi peringatan.")
		return
	}
	if s.isSelfParticipant(target) {
		reply("Bot tidak dapat memberi peringatan kepada dirinya sendiri.")
		return
	}

	groupJID := evt.Info.Chat.String()
	targetKey := participantKey(target)
	issuedBy := s.resolveSenderJID(ctx, evt)
	reason := s.warnReasonFromArg(arg)

	maxWarn := defaultMaxWarnings
	var count int
	if store, ok := s.groupRepo.(tenant.GroupModerationStore); ok && s.botID != "" {
		dbCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		if _, m, rErr := store.GetGroupRules(dbCtx, s.botID, groupJID); rErr == nil && m > 0 {
			maxWarn = m
		}
		c, wErr := store.AddGroupWarning(dbCtx, s.botID, groupJID, targetKey, reason, issuedBy)
		if wErr == nil {
			count = c
		} else {
			count = s.incrementGroupWarn(groupJID, targetKey)
		}
	} else {
		count = s.incrementGroupWarn(groupJID, targetKey)
	}

	display := participantDisplay(target)
	reasonLine := ""
	if reason != "" {
		reasonLine = "\nAlasan: " + reason
	}

	autoKick := false
	if grp, ok := s.getCachedGroup(groupJID); ok && grp.AutoKick {
		autoKick = true
	}
	if autoKick && count >= maxWarn {
		result, kErr := s.client.UpdateGroupParticipants(ctx, evt.Info.Chat, []types.JID{target.JID.ToNonAD()}, whatsmeow.ParticipantChangeRemove)
		if kErr == nil && len(result) == 1 && result[0].Error == 0 {
			s.resetGroupWarnPersistent(ctx, groupJID, targetKey)
			reply(fmt.Sprintf("Peringatan %d/%d untuk %s tercapai.%s\nAnggota telah dikeluarkan otomatis.", count, maxWarn, display, reasonLine), target.JID.ToNonAD().String())
			return
		}
	}
	reply(fmt.Sprintf("Peringatan diberikan ke %s (%d/%d).%s", display, count, maxWarn, reasonLine), target.JID.ToNonAD().String())
}

func (s *Service) handleGroupUnwarn(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	reply := func(text string, mentions ...string) {
		body := applyPrefix(text, s.cfg.ReplyPrefix)
		if len(mentions) == 0 {
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(body, qctx))
			return
		}
		msg := &waE2E.Message{
			ExtendedTextMessage: &waE2E.ExtendedTextMessage{
				Text: proto.String(body),
				ContextInfo: &waE2E.ContextInfo{
					StanzaID:      proto.String(evt.Info.ID),
					Participant:   proto.String(evt.Info.Sender.ToNonAD().String()),
					QuotedMessage: evt.Message,
					MentionedJID:  mentions,
				},
			},
		}
		_, _ = s.sendMessage(ctx, evt.Info.Chat, msg)
	}
	if !isGroupChat(evt) {
		reply("Perintah ini hanya bisa digunakan di dalam grup.")
		return
	}
	group, err := s.client.GetGroupInfo(ctx, evt.Info.Chat)
	if err != nil {
		reply("Gagal membaca data grup. Coba lagi.")
		return
	}
	if !s.isOwnerOrGroupAdmin(group.Participants, evt) {
		reply("Perintah ini hanya untuk admin grup.")
		return
	}
	target, err := s.resolveMemberTarget(evt, group.Participants)
	if err != nil {
		reply("Gunakan `.unwarn @anggota [all]` atau reply pesan anggota dengan `.unwarn`.")
		return
	}
	groupJID := evt.Info.Chat.String()
	targetKey := participantKey(target)
	clearAll := strings.Contains(strings.ToLower(arg), "all") || strings.Contains(strings.ToLower(arg), "reset")

	display := participantDisplay(target)
	if store, ok := s.groupRepo.(tenant.GroupModerationStore); ok && s.botID != "" {
		dbCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		if clearAll {
			_ = store.ClearGroupWarnings(dbCtx, s.botID, groupJID, targetKey)
			s.resetGroupWarn(groupJID, targetKey)
			reply(fmt.Sprintf("Seluruh peringatan %s telah dihapus (0).", display), target.JID.ToNonAD().String())
			return
		}
		rem, removed, rErr := store.RemoveLatestGroupWarning(dbCtx, s.botID, groupJID, targetKey)
		if rErr == nil {
			if !removed {
				reply(fmt.Sprintf("%s tidak memiliki peringatan aktif.", display), target.JID.ToNonAD().String())
				return
			}
			reply(fmt.Sprintf("Satu peringatan %s dicabut. Sisa peringatan: %d.", display, rem), target.JID.ToNonAD().String())
			return
		}
	}
	s.resetGroupWarn(groupJID, targetKey)
	reply(fmt.Sprintf("Peringatan %s telah direset.", display), target.JID.ToNonAD().String())
}

func (s *Service) handleGroupWarnings(ctx context.Context, evt *events.Message) {
	qctx := quoteContext(evt)
	reply := func(text string, mentions ...string) {
		body := applyPrefix(text, s.cfg.ReplyPrefix)
		if len(mentions) == 0 {
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(body, qctx))
			return
		}
		msg := &waE2E.Message{
			ExtendedTextMessage: &waE2E.ExtendedTextMessage{
				Text: proto.String(body),
				ContextInfo: &waE2E.ContextInfo{
					StanzaID:      proto.String(evt.Info.ID),
					Participant:   proto.String(evt.Info.Sender.ToNonAD().String()),
					QuotedMessage: evt.Message,
					MentionedJID:  mentions,
				},
			},
		}
		_, _ = s.sendMessage(ctx, evt.Info.Chat, msg)
	}
	if !isGroupChat(evt) {
		reply("Perintah ini hanya bisa digunakan di dalam grup.")
		return
	}
	group, err := s.client.GetGroupInfo(ctx, evt.Info.Chat)
	if err != nil {
		reply("Gagal membaca data grup. Coba lagi.")
		return
	}
	target, err := s.resolveMemberTarget(evt, group.Participants)
	if err != nil {
		sender := evt.Info.Sender.ToNonAD()
		for _, p := range group.Participants {
			if sameNonADJID(sender, p.JID) || sameNonADJID(sender, p.PhoneNumber) || sameNonADJID(sender, p.LID) {
				target = p
				break
			}
		}
		if target.JID.IsEmpty() {
			reply("Gunakan `.warnings @anggota` atau reply pesan anggota.")
			return
		}
	}
	groupJID := evt.Info.Chat.String()
	targetKey := participantKey(target)
	display := participantDisplay(target)

	if store, ok := s.groupRepo.(tenant.GroupModerationStore); ok && s.botID != "" {
		dbCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		_, maxWarn, _ := store.GetGroupRules(dbCtx, s.botID, groupJID)
		if maxWarn <= 0 {
			maxWarn = defaultMaxWarnings
		}
		list, lErr := store.ListGroupWarnings(dbCtx, s.botID, groupJID, targetKey)
		if lErr == nil {
			if len(list) == 0 {
				reply(fmt.Sprintf("%s tidak memiliki peringatan aktif (0/%d).", display, maxWarn), target.JID.ToNonAD().String())
				return
			}
			var b strings.Builder
			active := 0
			for _, w := range list {
				if w.ExpiresAt == nil || w.ExpiresAt.After(time.Now()) {
					active++
				}
			}
			fmt.Fprintf(&b, "Riwayat peringatan %s (%d/%d aktif):", display, active, maxWarn)
			for i, w := range list {
				if i >= 10 {
					break
				}
				reason := w.Reason
				if reason == "" {
					reason = "-"
				}
				fmt.Fprintf(&b, "\n%d. %s (%s)", i+1, reason, w.CreatedAt.Format("02/01 15:04"))
				if w.ExpiresAt != nil && !w.ExpiresAt.After(time.Now()) {
					b.WriteString(" · kedaluwarsa")
				}
			}
			reply(b.String(), target.JID.ToNonAD().String())
			return
		}
	}
	s.modMu.Lock()
	cnt := s.warnCounts[groupJID+"|"+targetKey]
	s.modMu.Unlock()
	reply(fmt.Sprintf("Peringatan %s: %d/%d.", display, cnt, defaultMaxWarnings), target.JID.ToNonAD().String())
}

func (s *Service) handleGroupRules(ctx context.Context, evt *events.Message) {
	qctx := quoteContext(evt)
	reply := func(text string) {
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix(text, s.cfg.ReplyPrefix), qctx))
	}
	if !isGroupChat(evt) {
		reply("Perintah ini hanya bisa digunakan di dalam grup.")
		return
	}
	if store, ok := s.groupRepo.(tenant.GroupModerationStore); ok && s.botID != "" {
		dbCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		rules, _, err := store.GetGroupRules(dbCtx, s.botID, evt.Info.Chat.String())
		if err == nil && strings.TrimSpace(rules) != "" {
			reply("*Peraturan Grup*\n\n" + rules)
			return
		}
	}
	reply("Belum ada peraturan grup yang diatur.\nAdmin dapat mengatur dengan `.setrules <isi peraturan>`.")
}

func (s *Service) handleGroupSetRules(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	reply := func(text string) {
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix(text, s.cfg.ReplyPrefix), qctx))
	}
	if !isGroupChat(evt) {
		reply("Perintah ini hanya bisa digunakan di dalam grup.")
		return
	}
	group, err := s.client.GetGroupInfo(ctx, evt.Info.Chat)
	if err != nil {
		reply("Gagal membaca data grup. Coba lagi.")
		return
	}
	if !s.isOwnerOrGroupAdmin(group.Participants, evt) {
		reply("Perintah ini hanya untuk admin grup.")
		return
	}
	rules := strings.TrimSpace(arg)
	if rules == "" {
		if quoted := extractQuotedMessage(evt.Message); quoted != nil {
			rules = strings.TrimSpace(extractText(quoted))
		}
	}
	if rules == "" {
		reply("Format: `.setrules <isi peraturan>` atau reply pesan dengan `.setrules`.")
		return
	}
	store, ok := s.groupRepo.(tenant.GroupModerationStore)
	if !ok || s.botID == "" {
		reply("Penyimpanan peraturan grup membutuhkan database aktif.")
		return
	}
	dbCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if err := store.SetGroupRules(dbCtx, s.botID, evt.Info.Chat.String(), rules); err != nil {
		reply("Gagal menyimpan peraturan grup. Pastikan grup sudah aktif di dashboard.")
		return
	}
	reply("Peraturan grup berhasil disimpan. Ketik `.rules` untuk melihat.")
}

func (s *Service) handleGroupTagAdmin(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	if !isGroupChat(evt) {
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix("Perintah ini hanya bisa digunakan di dalam grup.", s.cfg.ReplyPrefix), qctx))
		return
	}
	group, err := s.client.GetGroupInfo(ctx, evt.Info.Chat)
	if err != nil {
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix("Gagal mengambil data admin grup.", s.cfg.ReplyPrefix), qctx))
		return
	}
	var mentions []string
	var labels []string
	for _, p := range group.Participants {
		if !p.IsAdmin && !p.IsSuperAdmin {
			continue
		}
		if s.isSelfParticipant(p) {
			continue
		}
		mentions = append(mentions, p.JID.ToNonAD().String())
		labels = append(labels, participantDisplay(p))
	}
	if len(mentions) == 0 {
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix("Tidak ada admin lain di grup ini.", s.cfg.ReplyPrefix), qctx))
		return
	}
	var b strings.Builder
	if strings.TrimSpace(arg) != "" {
		b.WriteString(strings.TrimSpace(arg))
		b.WriteString("\n\n")
	} else {
		b.WriteString("Memanggil admin grup:\n")
	}
	b.WriteString(strings.Join(labels, " "))
	msg := &waE2E.Message{
		ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text: proto.String(b.String()),
			ContextInfo: &waE2E.ContextInfo{
				StanzaID:      proto.String(evt.Info.ID),
				Participant:   proto.String(evt.Info.Sender.ToNonAD().String()),
				QuotedMessage: evt.Message,
				MentionedJID:  mentions,
			},
		},
	}
	_, _ = s.sendMessage(ctx, evt.Info.Chat, msg)
}

func (s *Service) handleGroupInfo(ctx context.Context, evt *events.Message) {
	qctx := quoteContext(evt)
	reply := func(text string) {
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix(text, s.cfg.ReplyPrefix), qctx))
	}
	if !isGroupChat(evt) {
		reply("Perintah ini hanya bisa digunakan di dalam grup.")
		return
	}
	group, err := s.client.GetGroupInfo(ctx, evt.Info.Chat)
	if err != nil {
		reply("Gagal membaca informasi grup.")
		return
	}
	admins := 0
	for _, p := range group.Participants {
		if p.IsAdmin || p.IsSuperAdmin {
			admins++
		}
	}
	status := "Standby"
	mode := "aktif"
	var guards []string
	if grp, ok := s.getCachedGroup(evt.Info.Chat.String()); ok {
		if grp.Active {
			status = "Aktif"
		}
		if grp.Mode != "" {
			mode = grp.Mode
		}
		if grp.Welcome {
			guards = append(guards, "welcome")
		}
		if grp.Goodbye {
			guards = append(guards, "goodbye")
		}
		if grp.AntiLink {
			guards = append(guards, "antilink")
		}
		if grp.AntiSpam {
			guards = append(guards, "antispam")
		}
		if grp.AntiToxic {
			guards = append(guards, "antitoxic")
		}
		if grp.AntiVirtex {
			guards = append(guards, "antivirtex")
		}
		if grp.AntiStickerSpam {
			guards = append(guards, "antisticker")
		}
		if grp.AutoKick {
			guards = append(guards, "autokick")
		}
	}
	guardText := "-"
	if len(guards) > 0 {
		guardText = strings.Join(guards, ", ")
	}
	text := fmt.Sprintf("*Info Grup*\nNama: %s\nAnggota: %d (%d admin)\nStatus Bot: %s\nMode: %s\nProteksi Aktif: %s",
		group.Name, len(group.Participants), admins, status, mode, guardText)
	reply(text)
}

func (s *Service) resetGroupWarnPersistent(ctx context.Context, groupJID, senderKey string) {
	s.resetGroupWarn(groupJID, senderKey)
	if store, ok := s.groupRepo.(tenant.GroupModerationStore); ok && s.botID != "" {
		dbCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		_ = store.ClearGroupWarnings(dbCtx, s.botID, groupJID, senderKey)
	}
}
