package bot

import (
	"context"
	"fmt"
	"go.mau.fi/whatsmeow/types/events"
	"pibot/shared/core/tenant"
	"strconv"
	"strings"
	"time"
)

func (s *Service) groupReply(ctx context.Context, evt *events.Message, text string) {
	_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix(text, s.cfg.ReplyPrefix), quoteContext(evt)))
}
func (s *Service) handleGroupReport(ctx context.Context, evt *events.Message, arg string) {
	store, ok := s.groupRepo.(tenant.GroupReportStore)
	if !ok || !isGroupChat(evt) {
		s.groupReply(ctx, evt, "Laporan hanya tersedia pada grup terkelola.")
		return
	}
	quoted := unwrapMessage(evt.Message).GetExtendedTextMessage().GetContextInfo()
	if quoted == nil || quoted.GetStanzaID() == "" || quoted.GetParticipant() == "" || strings.TrimSpace(arg) == "" {
		s.groupReply(ctx, evt, "Balas pesan anggota dengan .report <alasan>.")
		return
	}
	participants, err := s.getCachedGroupParticipants(ctx, evt.Info.Chat)
	if err != nil {
		s.groupReply(ctx, evt, "Data anggota belum tersedia.")
		return
	}
	target, err := s.resolveMemberTarget(evt, participants)
	if err != nil || s.isSelfParticipant(target) {
		s.groupReply(ctx, evt, "Anggota yang dilaporkan tidak ditemukan.")
		return
	}
	item, err := store.CreateGroupReport(ctx, s.tenantID, s.botID, evt.Info.Chat.String(), s.resolveSenderJID(ctx, evt), participantKey(target), quoted.GetStanzaID(), arg)
	if err != nil {
		s.groupReply(ctx, evt, "Laporan gagal: "+err.Error())
		return
	}
	s.groupReply(ctx, evt, fmt.Sprintf("Laporan #%d tercatat untuk ditinjau pengelola.", item.ID))
	s.publishGroupsUpdated(ctx)
}

func (s *Service) handleGroupMemberStats(ctx context.Context, evt *events.Message, arg, operation string) {
	store, ok := s.groupRepo.(tenant.GroupMemberStore)
	if !ok || !isGroupChat(evt) {
		s.groupReply(ctx, evt, "Direktori grup belum tersedia.")
		return
	}
	_, _ = s.getCachedGroupParticipants(ctx, evt.Info.Chat)
	days := 30
	if operation == "inactive" && arg != "" {
		v, err := strconv.Atoi(strings.TrimSpace(arg))
		if err != nil || v < 1 || v > 365 {
			s.groupReply(ctx, evt, "Gunakan .inactive <1-365 hari>.")
			return
		}
		days = v
	}
	query := ""
	if operation == "memberinfo" {
		participants, err := s.getCachedGroupParticipants(ctx, evt.Info.Chat)
		if err != nil {
			s.groupReply(ctx, evt, "Data anggota belum tersedia.")
			return
		}
		target, err := s.resolveMemberTarget(evt, participants)
		if err == nil {
			query = participantKey(target)
		} else {
			query = tenant.NormalizeWAJID(arg)
		}
		if query == "" {
			s.groupReply(ctx, evt, "Gunakan .memberinfo @anggota atau balas pesan.")
			return
		}
	}
	items, err := store.ListGroupMembers(ctx, s.tenantID, s.botID, evt.Info.Chat.String(), query, days, 500, 0)
	if err != nil {
		s.groupReply(ctx, evt, "Statistik grup tidak tersedia.")
		return
	}
	var out strings.Builder
	if operation == "inactive" {
		fmt.Fprintf(&out, "*Aktivitas tidak terlihat >%d hari*\n", days)
	} else {
		fmt.Fprintf(&out, "*Aktivitas anggota (%d hari)*\n", days)
	}
	shown := 0
	for _, m := range items {
		if !m.Active {
			continue
		}
		if operation == "inactive" && m.LastSeen != nil && time.Since(*m.LastSeen) < time.Duration(days)*24*time.Hour {
			continue
		}
		last := "belum diamati"
		if m.LastSeen != nil {
			last = m.LastSeen.Format("02 Jan 2006")
		}
		fmt.Fprintf(&out, "%s · %s · %d pesan · %d perintah · %s\n", m.JID, m.Role, m.Messages, m.Commands, last)
		shown++
		if shown >= 20 {
			break
		}
	}
	if shown == 0 {
		out.WriteString("Belum ada data anggota yang sesuai.")
	}
	s.groupReply(ctx, evt, out.String())
}

func (s *Service) handleGroupMute(ctx context.Context, evt *events.Message, arg string, mute bool) {
	store, ok := s.groupRepo.(interface {
		SetGroupMute(context.Context, string, string, string, string, string, *time.Time) error
	})
	if !ok || !isGroupChat(evt) {
		s.groupReply(ctx, evt, "Mute perintah grup belum tersedia.")
		return
	}
	participants, err := s.getCachedGroupParticipants(ctx, evt.Info.Chat)
	if err != nil {
		s.groupReply(ctx, evt, "Data anggota belum tersedia.")
		return
	}
	target, err := s.resolveMemberTarget(evt, participants)
	if err != nil || target.IsAdmin || target.IsSuperAdmin || s.isSelfParticipant(target) {
		s.groupReply(ctx, evt, "Balas pesan anggota biasa yang akan dimute.")
		return
	}
	if guard := s.currentGuard(); guard != nil && tenant.IsAuthorizedWA(guard.Policy, participantKey(target)) {
		s.groupReply(ctx, evt, "Pengelola bot tidak dapat dimute.")
		return
	}
	var expiry *time.Time
	if mute {
		parts := strings.Fields(arg)
		if len(parts) == 0 {
			s.groupReply(ctx, evt, "Balas pesan dengan .mute 1h (maksimal 30 hari).")
			return
		}
		duration, err := time.ParseDuration(parts[len(parts)-1])
		if err != nil || duration <= 0 || duration > 30*24*time.Hour {
			s.groupReply(ctx, evt, "Durasi mute tidak valid.")
			return
		}
		until := time.Now().Add(duration)
		expiry = &until
	}
	if err = store.SetGroupMute(ctx, s.tenantID, s.botID, evt.Info.Chat.String(), participantKey(target), "Perintah admin WA", expiry); err != nil {
		s.groupReply(ctx, evt, "Gagal mengubah mute.")
		return
	}
	_, _ = s.RefreshRuntimeRules(ctx)
	if mute {
		s.groupReply(ctx, evt, "Anggota tidak dapat menggunakan perintah atau balasan otomatis bot sampai "+expiry.Format(time.RFC3339))
	} else {
		s.groupReply(ctx, evt, "Mute perintah anggota dicabut.")
	}
}
