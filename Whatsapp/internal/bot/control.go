package bot

import (
	"context"
	"fmt"
	"strings"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"pibot/shared/core/communication"
	"pibot/shared/core/tenant"
)

func (s *Service) resolveSenderJID(ctx context.Context, evt *events.Message) string {
	if evt == nil {
		return ""
	}
	sender := evt.Info.Sender.ToNonAD()
	if sender.Server == types.DefaultUserServer && sender.User != "" {
		return sender.String()
	}
	if alt := evt.Info.SenderAlt.ToNonAD(); alt.Server == types.DefaultUserServer && alt.User != "" {
		return alt.String()
	}
	if sender.Server == types.HiddenUserServer && s.client != nil && s.client.Store != nil && s.client.Store.LIDs != nil {
		if pn, err := s.client.Store.LIDs.GetPNForLID(ctx, sender); err == nil && !pn.IsEmpty() {
			return pn.ToNonAD().String()
		}
	}
	if sender.IsEmpty() {
		return ""
	}
	return sender.String()
}

func (s *Service) allowPublic(evt *events.Message) bool {
	return s.allowPublicSender(evt, s.resolveSenderJID(context.Background(), evt))
}

func (s *Service) allowPublicSender(evt *events.Message, sender string) bool {
	g := s.currentGuard()
	if g == nil {
		return true
	}
	isGroup := isGroupChat(evt)
	isFromMe := evt.Info.IsFromMe && !s.isSelfChatMessage(evt)
	return g.AllowPublic(sender, isGroup, isFromMe)
}

func (s *Service) allowSensitive(evt *events.Message) error {
	return s.allowSensitiveSender(evt, s.resolveSenderJID(context.Background(), evt))
}

func (s *Service) allowSensitiveSender(evt *events.Message, sender string) error {
	g := s.currentGuard()
	if g == nil {
		return tenant.ErrForbidden
	}
	isFromMe := evt.Info.IsFromMe && !s.isSelfChatMessage(evt)
	return g.AllowSensitive(sender, isFromMe)
}

func (s *Service) handleBotControl(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	if err := s.allowSensitive(evt); err != nil {
		msg := applyPrefix("Akses ditolak: perintah kontrol bot hanya untuk pemilik atau pengguna yang diberi izin.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil && s.log != nil {
			s.log.Errorf("Failed to send forbidden control reply: %v", sendErr)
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

	parts := strings.Fields(strings.TrimSpace(arg))
	if len(parts) == 0 {
		s.sendControlText(ctx, evt, s.controlMenuText())
		return
	}

	sub := strings.ToLower(parts[0])
	switch sub {
	case "inbox", "lapor", "tiket":
		g := s.currentGuard()
		if g == nil || isGroupChat(evt) || !tenant.IsOwnerWA(g.Policy, actor.WAJID) {
			s.sendControlText(ctx, evt, "Akses inbox dan tiket khusus pemilik WA di chat pribadi.")
			return
		}
		store := s.controlSvc.Communication()
		switch sub {
		case "inbox":
			items, err := store.Inbox(ctx, actor.TenantID, "whatsapp")
			if err != nil {
				s.sendControlText(ctx, evt, "Inbox belum tersedia.")
				return
			}
			s.sendControlText(ctx, evt, communication.FormatInbox(items))
		case "tiket":
			items, err := store.Tickets(ctx, actor.TenantID)
			if err != nil {
				s.sendControlText(ctx, evt, "Tiket belum tersedia.")
				return
			}
			s.sendControlText(ctx, evt, communication.FormatTickets(items))
		case "lapor":
			id, err := store.CreateTicket(ctx, actor.TenantID, "Laporan WhatsApp", strings.Join(parts[1:], " "))
			if err != nil {
				s.sendControlText(ctx, evt, "Gagal membuat tiket: "+err.Error())
				return
			}
			s.sendControlText(ctx, evt, fmt.Sprintf("Tiket #%d dibuat. Lihat balasan Owner dengan .bot tiket.", id))
		}
	case "status":
		b, pol, err := s.controlSvc.GetBotWithPolicy(ctx, actor, s.botID)
		if err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal membaca status: %v", err))
			return
		}
		_, groups, maxGroups, _, _ := s.controlSvc.ListGroups(ctx, actor, s.botID)
		activeGroups := 0
		for _, g := range groups {
			if g.Active {
				activeGroups++
			}
		}
		plan := strings.ToUpper(strings.TrimSpace(b.Pool))
		if plan == "" {
			plan = "FREE"
		}
		reply := fmt.Sprintf("Status Bot (%s) [%s]:\n- Status: %s\n- Nomor: %s\n- Prefix: %s | Scope: %s\n- Fitur publik: %v\n- Grup aktif: %d/%d\n- Pemilik WA: %d\n- Diizinkan WA: %d",
			b.Label, plan, b.Status, b.PhoneNumber, pol.EffectivePrefix(), pol.EffectiveScope(),
			pol.PublicFeatures, activeGroups, maxGroups, len(pol.OwnerWAJIDs), len(pol.AllowedWAJIDs))
		s.sendControlText(ctx, evt, reply)

	case "allow":
		if len(parts) < 2 {
			s.sendControlText(ctx, evt, "Format: .bot allow <nomor_wa>")
			return
		}
		if _, err := s.controlSvc.AddAllowedWA(ctx, actor, s.botID, parts[1], false); err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal menambah izin: %v", err))
			return
		}
		s.sendControlText(ctx, evt, "Nomor berhasil ditambahkan ke daftar izin bot ini.")

	case "unallow":
		if len(parts) < 2 {
			s.sendControlText(ctx, evt, "Format: .bot unallow <nomor_wa>")
			return
		}
		if _, err := s.controlSvc.RemoveAllowedWA(ctx, actor, s.botID, parts[1]); err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal menghapus izin: %v", err))
			return
		}
		s.sendControlText(ctx, evt, "Nomor berhasil dihapus dari daftar izin bot ini.")

	case "public":
		if len(parts) < 2 {
			s.sendControlText(ctx, evt, "Format: .bot public <on|off>")
			return
		}
		on := strings.EqualFold(parts[1], "on")
		_, pol, err := s.controlSvc.GetBotWithPolicy(ctx, actor, s.botID)
		if err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal memuat policy: %v", err))
			return
		}
		if _, err := s.controlSvc.UpdatePolicyFlags(ctx, actor, s.botID, on, pol.GroupEnabled); err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal mengubah mode publik: %v", err))
			return
		}
		s.sendControlText(ctx, evt, fmt.Sprintf("Mode fitur publik diubah menjadi: %v", on))

	case "logout":
		if err := s.controlSvc.LogoutBot(ctx, actor, s.botID); err != nil {
			s.sendControlText(ctx, evt, fmt.Sprintf("Gagal hapus sesi: %v", err))
			return
		}
		s.sendControlText(ctx, evt, "Sesi login WhatsApp diputus & dihapus. Profil bot tetap tersimpan.")

	default:
		if s.handleExtendedControl(ctx, evt, actor, sub, parts[1:]) {
			return
		}
		s.sendControlText(ctx, evt, "Subperintah tidak dikenal. Ketik .bot untuk daftar perintah.")
	}
}

func (s *Service) sendControlText(ctx context.Context, evt *events.Message, body string) {
	msg := applyPrefix(body, s.cfg.ReplyPrefix)
	if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, quoteContext(evt))); err != nil && s.log != nil {
		s.log.Errorf("Failed to send control reply: %v", err)
	}
}
