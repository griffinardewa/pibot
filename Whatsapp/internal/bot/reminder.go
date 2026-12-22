package bot

import (
	"context"
	"fmt"
	"strings"

	"go.mau.fi/whatsmeow/types/events"
	"pibot/shared/core/messaging"
)

func (s *Service) reminderReply(ctx context.Context, evt *events.Message, text string, failed bool) {
	if failed {
		markCommandFailed(ctx)
	}
	_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix(text, s.cfg.ReplyPrefix), quoteContext(evt)))
}

func (s *Service) handleReminder(ctx context.Context, evt *events.Message, arg string) {
	if s.messageStore == nil {
		s.reminderReply(ctx, evt, "Penyimpanan pengingat belum tersedia.", true)
		return
	}
	fields := strings.Fields(arg)
	if len(fields) < 2 {
		s.reminderReply(ctx, evt, "Format: .remind 30m minum obat", true)
		return
	}
	timeArg, index := fields[0], 1
	if strings.EqualFold(fields[0], "besok") && len(fields) >= 3 {
		timeArg = fields[0] + " " + fields[1]
		index = 2
	}
	text := strings.Join(fields[index:], " ")
	sender := s.resolveSenderJID(ctx, evt)
	if sender == "" {
		s.reminderReply(ctx, evt, "Identitas pengguna tidak valid.", true)
		return
	}
	item, err := s.messageStore.CreateSchedule(ctx, s.tenantID, s.botID, "wa", sender, messaging.ScheduleInput{Target: evt.Info.Chat.String(), Text: "Pengingat: " + text, Time: timeArg, Timezone: messaging.DefaultTimezone, IdempotencyKey: "remind:" + sender + ":" + string(evt.Info.ID)})
	if err != nil {
		s.reminderReply(ctx, evt, "Gagal menyimpan pengingat. Gunakan waktu seperti 30m, 21:00 atau besok 08:00.", true)
		return
	}
	s.reminderReply(ctx, evt, fmt.Sprintf("Pengingat tersimpan untuk %s\nID: %s", item.NextRunAtText, item.ID), false)
}

func (s *Service) handleReminders(ctx context.Context, evt *events.Message, _ string) {
	if s.messageStore == nil {
		s.reminderReply(ctx, evt, "Penyimpanan pengingat belum tersedia.", true)
		return
	}
	sender := s.resolveSenderJID(ctx, evt)
	if sender == "" {
		s.reminderReply(ctx, evt, "Identitas pengguna tidak valid.", true)
		return
	}
	items, err := s.messageStore.ListSchedules(ctx, s.tenantID, s.botID, sender)
	if err != nil {
		s.reminderReply(ctx, evt, "Gagal memuat pengingat.", true)
		return
	}
	if len(items) == 0 {
		s.reminderReply(ctx, evt, "Belum ada pengingat aktif.", false)
		return
	}
	var out strings.Builder
	out.WriteString("*Pengingat Saya*\n")
	for _, item := range items[:min(10, len(items))] {
		fmt.Fprintf(&out, "\n%s – %s\nID: %s\n", item.NextRunAtText, item.Text, item.ID)
	}
	s.reminderReply(ctx, evt, out.String(), false)
}

func (s *Service) handleCancelReminder(ctx context.Context, evt *events.Message, arg string) {
	if s.messageStore == nil {
		s.reminderReply(ctx, evt, "Penyimpanan pengingat belum tersedia.", true)
		return
	}
	sender := s.resolveSenderJID(ctx, evt)
	if sender == "" || strings.TrimSpace(arg) == "" {
		s.reminderReply(ctx, evt, "Format: .remindcancel <id>", true)
		return
	}
	if _, err := s.messageStore.ChangeSchedule(ctx, s.tenantID, s.botID, strings.TrimSpace(arg), sender, "cancel"); err != nil {
		s.reminderReply(ctx, evt, "Pengingat tidak ditemukan atau tidak bisa dibatalkan.", true)
		return
	}
	s.reminderReply(ctx, evt, "Pengingat dibatalkan.", false)
}

func (s *Service) handleBroadcastSubscription(ctx context.Context, evt *events.Message, enabled bool) {
	if s.messageStore == nil {
		s.reminderReply(ctx, evt, "Pengaturan pengumuman belum tersedia.", true)
		return
	}
	sender := s.resolveSenderJID(ctx, evt)
	if sender == "" {
		s.reminderReply(ctx, evt, "Identitas pengguna tidak valid.", true)
		return
	}
	if err := s.messageStore.SetBroadcastOptIn(ctx, s.tenantID, s.botID, sender, enabled); err != nil {
		s.reminderReply(ctx, evt, "Gagal menyimpan preferensi pengumuman.", true)
		return
	}
	if enabled {
		s.reminderReply(ctx, evt, "Anda berlangganan pengumuman bot. Ketik .unsubscribe untuk berhenti.", false)
	} else {
		s.reminderReply(ctx, evt, "Anda tidak akan menerima pengumuman pribadi berikutnya.", false)
	}
}
