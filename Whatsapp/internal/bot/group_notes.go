package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"go.mau.fi/whatsmeow/types/events"
	"pibot/shared/core/messaging"
	"pibot/shared/core/tenant"
	"strings"
	"time"
)

func (s *Service) sendGroupNote(ctx context.Context, evt *events.Message, item tenant.GroupAutoReply) bool {
	sender := s.resolveSenderJID(ctx, evt)
	if item.MinRole == "owner" {
		guard := s.currentGuard()
		if guard == nil || !tenant.IsOwnerWA(guard.Policy, sender) {
			return false
		}
	} else if item.MinRole == "admin" && s.allowSensitiveSender(evt, sender) != nil {
		participants, err := s.getCachedGroupParticipants(ctx, evt.Info.Chat)
		if err != nil || !isSenderGroupAdmin(participants, evt) {
			return false
		}
	}
	if item.CooldownSec > 0 {
		if allowed, _ := s.getCooldownLimiter().Allow(evt.Info.Chat.String()+"|"+sender, fmt.Sprintf("note:%d", item.ID), time.Duration(item.CooldownSec)*time.Second, time.Now()); !allowed {
			return true
		}
	}
	if s.messageStore == nil {
		if item.MediaID != "" {
			return false
		}
		s.groupReply(ctx, evt, item.ReplyText)
		return true
	}
	body := applyPrefix(item.ReplyText, s.cfg.ReplyPrefix)
	kind := "text"
	payload := messaging.Payload{Feature: "autoreply", Category: "automation", ActorJID: sender}
	if item.MediaID != "" {
		kind = "media"
		payload.AssetID = item.MediaID
		payload.MediaType = item.MediaType
		payload.Caption = item.ReplyText
		body = item.ReplyText
	}
	data, _ := json.Marshal(payload)
	_, err := s.messageStore.Enqueue(ctx, messaging.Request{TenantID: s.tenantID, BotID: s.botID, Target: evt.Info.Chat.String(), Type: kind, Body: body, Payload: data, Source: "group_note", IdempotencyKey: fmt.Sprintf("note:%d:%s", item.ID, evt.Info.ID)})
	if err != nil {
		s.groupReply(ctx, evt, "Balasan note tidak dapat diantrekan.")
	}
	return true
}
func (s *Service) handleGroupNotes(ctx context.Context, evt *events.Message, arg, operation string) {
	store, ok := s.groupRepo.(tenant.GroupAutomationStore)
	if !ok || !isGroupChat(evt) {
		s.groupReply(ctx, evt, "Notes hanya tersedia pada grup terkelola.")
		return
	}
	groupID := evt.Info.Chat.String()
	key := strings.ToLower(strings.TrimSpace(arg))
	switch operation {
	case "add":
		mediaStore, ok := s.groupRepo.(tenant.GroupMediaAutomationStore)
		if !ok {
			s.groupReply(ctx, evt, "Penyimpanan note belum tersedia.")
			return
		}
		keyword, body, ok := strings.Cut(arg, "|")
		if !ok {
			s.groupReply(ctx, evt, "Format: .noteadd kata kunci | isi balasan")
			return
		}
		_, err := mediaStore.UpsertGroupNote(ctx, s.tenantID, s.botID, groupID, tenant.GroupNoteInput{Keyword: keyword, ReplyText: body, MatchType: "trigger", MinRole: "all"})
		if err != nil {
			s.groupReply(ctx, evt, "Gagal menyimpan note.")
			return
		}
		s.groupReply(ctx, evt, "Note tersimpan.")
	case "delete":
		if key == "" {
			s.groupReply(ctx, evt, "Kata kunci wajib diisi.")
			return
		}
		if err := store.DeleteGroupAutoReply(ctx, s.botID, groupID, key); err != nil {
			s.groupReply(ctx, evt, "Gagal menghapus note.")
			return
		}
		s.groupReply(ctx, evt, "Note dihapus.")
	case "list", "get":
		items, err := store.ListGroupAutoReplies(ctx, s.botID, groupID)
		if err != nil {
			s.groupReply(ctx, evt, "Gagal memuat note.")
			return
		}
		if operation == "get" {
			for _, item := range items {
				if item.Keyword == key && s.runtimeFeatureAllowed("autoreply", "automation") && s.sendGroupNote(ctx, evt, item) {
					return
				}
			}
			s.groupReply(ctx, evt, "Note tidak ditemukan atau akses dibatasi.")
			return
		}
		var out strings.Builder
		out.WriteString("*Daftar note*\n")
		for _, item := range items[:min(40, len(items))] {
			fmt.Fprintf(&out, "#%s · %s\n", item.Keyword, item.MatchType)
		}
		s.groupReply(ctx, evt, out.String())
	}
}
