package bot

import (
	"context"
	"fmt"
	"strings"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

// kickTarget resolves a single mention or quoted sender to a current group participant.
func kickTarget(msg *waE2E.Message, participants []types.GroupParticipant) (types.GroupParticipant, error) {
	return resolveMemberTargetFromMessage(msg, participants, types.EmptyJID, types.EmptyJID, false)
}

func (s *Service) hasLeadingBotMention(evt *events.Message) bool {
	if evt == nil {
		return false
	}
	cmd, arg := parseCommand(extractText(evt.Message))
	return strings.HasPrefix(cmd, "@") && arg != "" && s.isBotMentionedOrQuoted(evt)
}

func (s *Service) selfIDs() (selfID, selfLID types.JID) {
	if s.client == nil || s.client.Store == nil {
		return types.EmptyJID, types.EmptyJID
	}
	if s.client.Store.ID != nil {
		selfID = *s.client.Store.ID
	}
	selfLID = s.client.Store.LID
	return selfID, selfLID
}

// resolveMemberTarget resolves the target participant while ignoring the bot's own mention
// when the command is invoked in tag mode (e.g. "@bot .promote @anggota" or reply + "@bot .promote").
func (s *Service) resolveMemberTarget(evt *events.Message, participants []types.GroupParticipant) (types.GroupParticipant, error) {
	if evt == nil {
		return types.GroupParticipant{}, fmt.Errorf("reply pesan anggota atau mention satu anggota")
	}
	selfID, selfLID := s.selfIDs()
	return resolveMemberTargetFromMessage(evt.Message, participants, selfID, selfLID, s.hasLeadingBotMention(evt))
}

func findParticipant(target types.JID, participants []types.GroupParticipant) (types.GroupParticipant, bool) {
	for _, p := range participants {
		if sameNonADJID(target, p.JID) || sameNonADJID(target, p.PhoneNumber) || sameNonADJID(target, p.LID) {
			return p, true
		}
	}
	return types.GroupParticipant{}, false
}

func isParticipantSelf(p types.GroupParticipant, selfID, selfLID types.JID) bool {
	for _, id := range []types.JID{p.JID, p.PhoneNumber, p.LID} {
		if sameNonADJID(id, selfID) || sameNonADJID(id, selfLID) {
			return true
		}
	}
	return false
}

func resolveMemberTargetFromMessage(msg *waE2E.Message, participants []types.GroupParticipant, selfID, selfLID types.JID, ignoreSelf bool) (types.GroupParticipant, error) {
	msg = unwrapMessage(msg)
	if msg == nil || msg.GetExtendedTextMessage() == nil {
		return types.GroupParticipant{}, fmt.Errorf("reply pesan anggota atau mention satu anggota")
	}
	info := msg.GetExtendedTextMessage().GetContextInfo()
	if info == nil {
		return types.GroupParticipant{}, fmt.Errorf("reply pesan anggota atau mention satu anggota")
	}
	if !ignoreSelf && len(info.GetMentionedJID()) > 1 {
		return types.GroupParticipant{}, fmt.Errorf("pilih satu anggota saja")
	}

	var matched []types.GroupParticipant
	seen := make(map[string]struct{})
	hasNonSelfMention := false
	for _, raw := range info.GetMentionedJID() {
		target, err := types.ParseJID(raw)
		if err != nil || target.IsEmpty() {
			continue
		}
		if ignoreSelf && (sameNonADJID(target, selfID) || sameNonADJID(target, selfLID)) {
			continue
		}
		if p, ok := findParticipant(target, participants); ok {
			if ignoreSelf && isParticipantSelf(p, selfID, selfLID) {
				continue
			}
			hasNonSelfMention = true
			key := p.JID.ToNonAD().String()
			if _, exists := seen[key]; !exists {
				seen[key] = struct{}{}
				matched = append(matched, p)
			}
			continue
		}
		hasNonSelfMention = true
	}

	if len(matched) > 1 {
		return types.GroupParticipant{}, fmt.Errorf("pilih satu anggota saja")
	}
	if len(matched) == 1 {
		return matched[0], nil
	}
	if hasNonSelfMention {
		return types.GroupParticipant{}, fmt.Errorf("anggota tidak ditemukan di grup")
	}

	if info.GetStanzaID() == "" {
		return types.GroupParticipant{}, fmt.Errorf("reply pesan anggota atau mention satu anggota")
	}
	target, err := types.ParseJID(info.GetParticipant())
	if err != nil || target.IsEmpty() {
		return types.GroupParticipant{}, fmt.Errorf("reply pesan anggota atau mention satu anggota")
	}
	if p, ok := findParticipant(target, participants); ok {
		return p, nil
	}
	return types.GroupParticipant{}, fmt.Errorf("anggota tidak ditemukan di grup")
}

func (s *Service) handleGroupKick(ctx context.Context, evt *events.Message) {
	qctx := quoteContext(evt)
	reply := func(text string) {
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix(text, s.cfg.ReplyPrefix), qctx))
	}
	if !isGroupChat(evt) {
		reply("Perintah ini hanya bisa digunakan di grup.")
		return
	}
	group, err := s.client.GetGroupInfo(ctx, evt.Info.Chat)
	if err != nil {
		reply("Gagal membaca data grup. Coba lagi.")
		return
	}
	if !isSenderGroupAdmin(group.Participants, evt) {
		reply("Perintah ini hanya untuk admin grup.")
		return
	}
	target, err := s.resolveMemberTarget(evt, group.Participants)
	if err != nil {
		reply("Gunakan `.kick @anggota` atau reply pesan anggota dengan `.kick`.")
		return
	}
	if target.IsSuperAdmin {
		reply("Superadmin grup tidak dapat dikeluarkan.")
		return
	}
	if s.client.Store != nil {
		selfID := types.EmptyJID
		if s.client.Store.ID != nil {
			selfID = *s.client.Store.ID
		}
		for _, id := range []types.JID{target.JID, target.PhoneNumber, target.LID} {
			if sameNonADJID(id, selfID) || sameNonADJID(id, s.client.Store.LID) {
				reply("Bot tidak dapat mengeluarkan dirinya sendiri.")
				return
			}
		}
	}
	result, err := s.client.UpdateGroupParticipants(ctx, evt.Info.Chat, []types.JID{target.JID.ToNonAD()}, whatsmeow.ParticipantChangeRemove)
	if err != nil || len(result) != 1 || result[0].Error != 0 {
		reply("Gagal mengeluarkan anggota. Pastikan bot adalah admin grup.")
		return
	}
	reply("Anggota berhasil dikeluarkan dari grup.")
}

func (s *Service) handleGroupTag(ctx context.Context, evt *events.Message, arg string, visibleTags bool) {
	qctx := quoteContext(evt)
	if !evt.Info.IsGroup && evt.Info.Chat.Server != types.GroupServer {
		msg := applyPrefix("Perintah ini hanya bisa digunakan di dalam grup.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	groupInfo, err := s.client.GetGroupInfo(ctx, evt.Info.Chat)
	if err != nil {
		s.log.Errorf("Failed to get group info for %s: %v", evt.Info.Chat.String(), err)
		msg := applyPrefix("Gagal mengambil data anggota grup.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	if !isSenderGroupAdmin(groupInfo.Participants, evt) {
		msg := applyPrefix("Perintah ini hanya dapat digunakan oleh admin grup.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	announceText := strings.TrimSpace(arg)
	if announceText == "" {
		if quoted := extractQuotedMessage(evt.Message); quoted != nil {
			announceText = strings.TrimSpace(extractText(quoted))
		}
	}

	var selfJID, selfLID types.JID
	if s.client.Store != nil {
		if s.client.Store.ID != nil {
			selfJID = s.client.Store.ID.ToNonAD()
		}
		selfLID = s.client.Store.LID.ToNonAD()
	}

	body, mentionedJID := buildGroupTagPayload(groupInfo.Participants, announceText, visibleTags, selfJID, selfLID)
	if len(mentionedJID) == 0 {
		msg := applyPrefix("Tidak ada anggota lain untuk di-tag di grup ini.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	replyMsg := &waE2E.Message{
		ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text: proto.String(body),
			ContextInfo: &waE2E.ContextInfo{
				StanzaID:      proto.String(evt.Info.ID),
				Participant:   proto.String(evt.Info.Sender.ToNonAD().String()),
				QuotedMessage: evt.Message,
				MentionedJID:  mentionedJID,
			},
		},
	}

	if _, err := s.sendMessage(ctx, evt.Info.Chat, replyMsg); err != nil {
		s.log.Errorf("Failed to send group tag message: %v", err)
		return
	}
	s.log.Infof("Sent group tag (visible=%v, count=%d) to %s", visibleTags, len(mentionedJID), evt.Info.Chat.String())
}

func isSenderGroupAdmin(participants []types.GroupParticipant, evt *events.Message) bool {
	if evt == nil {
		return false
	}
	if isParticipantAdmin(participants, evt.Info.Sender) {
		return true
	}
	if !evt.Info.SenderAlt.IsEmpty() && isParticipantAdmin(participants, evt.Info.SenderAlt) {
		return true
	}
	return false
}

func isParticipantAdmin(participants []types.GroupParticipant, sender types.JID) bool {
	sNonAD := sender.ToNonAD()
	if sNonAD.IsEmpty() {
		return false
	}
	for _, p := range participants {
		if !p.IsAdmin && !p.IsSuperAdmin {
			continue
		}
		if sameNonADJID(p.JID, sNonAD) || sameNonADJID(p.PhoneNumber, sNonAD) || sameNonADJID(p.LID, sNonAD) {
			return true
		}
	}
	return false
}

func sameNonADJID(a, b types.JID) bool {
	if a.IsEmpty() || b.IsEmpty() {
		return false
	}
	return a.ToNonAD().String() == b.ToNonAD().String()
}

func buildGroupTagPayload(participants []types.GroupParticipant, announceText string, visibleTags bool, selfJID, selfLID types.JID) (string, []string) {
	mentions := make([]string, 0, len(participants))
	seen := make(map[string]struct{}, len(participants))
	var tagLines []string

	for _, p := range participants {
		target := p.JID.ToNonAD()
		if target.IsEmpty() {
			continue
		}
		if sameNonADJID(target, selfJID) || sameNonADJID(target, selfLID) ||
			sameNonADJID(p.PhoneNumber, selfJID) || sameNonADJID(p.LID, selfLID) {
			continue
		}
		jidStr := target.String()
		if _, exists := seen[jidStr]; exists {
			continue
		}
		seen[jidStr] = struct{}{}
		mentions = append(mentions, jidStr)

		if visibleTags {
			displayUser := target.User
			if !p.PhoneNumber.IsEmpty() && p.PhoneNumber.User != "" {
				displayUser = p.PhoneNumber.User
			}
			tagLines = append(tagLines, "@"+displayUser)
		}
	}

	if !visibleTags {
		if announceText == "" {
			announceText = "Pengumuman untuk semua anggota grup."
		}
		return announceText, mentions
	}

	var b strings.Builder
	if announceText != "" {
		b.WriteString(announceText)
		b.WriteString("\n\n")
	} else {
		b.WriteString("Tag semua anggota:\n")
	}
	b.WriteString(strings.Join(tagLines, " "))
	return b.String(), mentions
}
