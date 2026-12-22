package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"pibot/shared/core/control"
	"pibot/shared/core/messaging"
	"pibot/shared/core/tenant"
)

func (s *Service) ProcessGroupActions(ctx context.Context, limit int) error {
	if !s.CanProcessMessages() || !s.groupActionMu.TryLock() {
		return nil
	}
	defer s.groupActionMu.Unlock()
	for range limit {
		if s.messageLease == nil || !s.messageLease(ctx) {
			return nil
		}
		item, err := s.messageStore.ClaimGroupAction(ctx, s.tenantID, s.botID, s.messageLeaseToken)
		if errors.Is(err, tenant.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		opCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		status, result, reason := s.executeGroupAction(opCtx, item)
		cancel()
		finishCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		_, err = s.messageStore.FinishGroupAction(finishCtx, item, status, result, reason)
		stop()
		if err != nil {
			return err
		}
	}
	return nil
}

func groupActionFeature(action string) string {
	switch action {
	case "invite":
		return "linkgroup"
	case "reset_invite":
		return "resetlink"
	case "join_requests":
		return "joinrequests"
	case "approval":
		return "joinapproval"
	default:
		return action
	}
}

func (s *Service) executeGroupAction(ctx context.Context, a messaging.GroupAction) (string, any, string) {
	failure := func(reason string) (string, any, string) { return messaging.Failed, nil, reason }
	if s.client == nil || !s.CanProcessMessages() || s.groupRepo == nil {
		return failure("Sesi WhatsApp tidak tersedia")
	}
	b, err := s.groupRepo.GetBot(ctx, a.TenantID, a.BotID)
	if err != nil || !control.RuntimeActivityAllowed(b) {
		return failure("Bot tidak aktif")
	}
	policy, err := s.groupRepo.GetAccessPolicy(ctx, a.TenantID, a.BotID)
	if err != nil || !control.RuntimeScopeAllowed(policy, true) {
		return failure("Akses grup dinonaktifkan")
	}
	feature := groupActionFeature(a.Action)
	if control.RuntimeFeatureRestriction(b, policy, s.globalSettings, feature, "Grup") != "" {
		return failure("Fitur grup dinonaktifkan")
	}
	rules, err := s.currentRuntimeRules(ctx)
	if err != nil || !rules.AllowsFeature(a.GroupJID, a.ActorJID, feature) {
		return failure("Kebijakan grup menolak operasi")
	}
	if rule := rules.Commands["."+feature]; rule.Enabled != nil && !*rule.Enabled {
		return failure("Perintah dinonaktifkan")
	}
	g, err := s.groupRepo.GetBotGroup(ctx, a.TenantID, a.BotID, a.GroupJID)
	if err != nil || !activeGroup(g, time.Now()) {
		return failure("Grup tidak aktif")
	}
	jid, err := types.ParseJID(a.GroupJID)
	if err != nil || jid.Server != types.GroupServer {
		return failure("Identitas grup tidak valid")
	}
	info, err := s.client.GetGroupInfo(ctx, jid)
	if err != nil {
		return failure("Tidak dapat membaca grup WhatsApp")
	}
	botAdmin := false
	for _, p := range info.Participants {
		if s.isSelfParticipant(p) && (p.IsAdmin || p.IsSuperAdmin) {
			botAdmin = true
			break
		}
	}
	if !botAdmin && a.Action != "members" {
		return failure("Bot harus menjadi admin grup")
	}
	if a.Source == "wa" {
		sender, parseErr := types.ParseJID(a.ActorJID)
		authorized := tenant.IsAuthorizedWA(policy, a.ActorJID)
		admin := parseErr == nil && isParticipantAdmin(info.Participants, sender)
		if !authorized && !admin {
			return failure("Peminta bukan admin grup atau pengelola bot")
		}
		rule := rules.Commands["."+feature]
		if rule.MinRole == "owner" && !tenant.IsOwnerWA(policy, a.ActorJID) {
			return failure("Operasi hanya untuk pemilik bot")
		}
	}
	var result any
	switch a.Action {
	case "open", "close":
		closed := a.Action == "close"
		err = s.client.SetGroupAnnounce(ctx, jid, closed)
		result = map[string]any{"closed": closed}
	case "invite", "reset_invite":
		var link string
		link, err = s.client.GetGroupInviteLink(ctx, jid, a.Action == "reset_invite")
		result = map[string]any{"link": link}
	case "join_requests":
		var requested []types.GroupParticipantRequest
		requested, err = s.client.GetGroupRequestParticipants(ctx, jid)
		items := make([]map[string]any, 0, len(requested))
		for _, p := range requested {
			items = append(items, map[string]any{"jid": p.JID.String(), "requestedAt": p.RequestedAt})
		}
		result = map[string]any{"requests": items, "approvalRequired": info.IsJoinApprovalRequired}
	case "approval":
		required := a.Argument == "on"
		err = s.client.SetGroupJoinApprovalMode(ctx, jid, required)
		result = map[string]any{"approvalRequired": required}
	case "approve", "reject":
		target, parseErr := types.ParseJID(a.Argument)
		if parseErr != nil {
			return failure("Identitas pemohon tidak valid")
		}
		change := whatsmeow.ParticipantChangeApprove
		if a.Action == "reject" {
			change = whatsmeow.ParticipantChangeReject
		}
		var changed []types.GroupParticipant
		changed, err = s.client.UpdateGroupRequestParticipants(ctx, jid, []types.JID{target}, change)
		if err == nil && (len(changed) != 1 || changed[0].Error != 0) {
			return failure("WhatsApp menolak perubahan permintaan")
		}
		result = map[string]any{"jid": target.String(), "action": a.Action}
	case "members":
		items := s.groupMemberSnapshotForSync(info.Participants)
		if store, ok := s.groupRepo.(tenant.GroupMemberStore); ok {
			if err = store.SyncGroupMembers(ctx, s.tenantID, s.botID, a.GroupJID, items); err != nil {
				return failure("Gagal menyimpan direktori anggota")
			}
		}
		result = map[string]any{"members": items, "closed": info.IsAnnounce, "approvalRequired": info.IsJoinApprovalRequired}
	default:
		return failure("Aksi tidak dikenal")
	}
	if err != nil {
		// Mutation results can be ambiguous after a network failure. Never retry a link reset or approval blindly.
		if a.Action == "invite" || a.Action == "members" || a.Action == "join_requests" {
			return failure("WhatsApp tidak dapat memuat data")
		}
		return messaging.Unknown, nil, "WhatsApp tidak mengonfirmasi hasil. Periksa kondisi grup sebelum mengulang."
	}
	return messaging.Sent, result, ""
}

func (s *Service) groupMemberSnapshotForSync(participants []types.GroupParticipant) []tenant.GroupMember {
	selfID, selfLID := s.selfIDs()
	items := make([]tenant.GroupMember, 0, len(participants))
	for _, p := range participants {
		if isParticipantSelf(p, selfID, selfLID) {
			continue
		}
		role := "member"
		if p.IsSuperAdmin {
			role = "owner"
		} else if p.IsAdmin {
			role = "admin"
		}
		items = append(items, tenant.GroupMember{JID: participantKey(p), NativeJID: p.JID.ToNonAD().String(), Role: role, Name: p.DisplayName, Active: true})
	}
	return items
}

func groupMemberSnapshot(participants []types.GroupParticipant) []tenant.GroupMember {
	items := make([]tenant.GroupMember, 0, len(participants))
	for _, p := range participants {
		role := "member"
		if p.IsSuperAdmin {
			role = "owner"
		} else if p.IsAdmin {
			role = "admin"
		}
		items = append(items, tenant.GroupMember{JID: participantKey(p), NativeJID: p.JID.ToNonAD().String(), Role: role, Name: p.DisplayName, Active: true})
	}
	return items
}

func (s *Service) submitGroupActionWA(ctx context.Context, evt *events.Message, action, arg string) {
	reply := func(text string) {
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix(text, s.cfg.ReplyPrefix), quoteContext(evt)))
	}
	if s.messageStore == nil || !isGroupChat(evt) || evt.Info.IsFromMe {
		reply("Operasi memerlukan bot terkelola dan grup aktif.")
		return
	}
	sender := s.resolveSenderJID(ctx, evt)
	item, err := s.messageStore.CreateGroupAction(ctx, s.tenantID, s.botID, evt.Info.Chat.String(), "wa", sender, messaging.GroupActionInput{Action: action, Argument: arg, IdempotencyKey: "wa-group:" + evt.Info.ID + ":" + action})
	if err != nil {
		reply("Gagal mengantrekan operasi grup.")
		return
	}
	waitCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	for {
		_ = s.ProcessGroupActions(waitCtx, 1)
		item, err = s.messageStore.GetGroupAction(waitCtx, s.tenantID, s.botID, item.ID)
		if err != nil || waitCtx.Err() != nil {
			reply("Operasi masih diproses. ID: " + item.ID)
			return
		}
		if item.Status == messaging.Sent {
			reply(formatGroupActionResult(item))
			return
		}
		if item.Status != messaging.Queued && item.Status != messaging.Sending {
			reply("Operasi " + item.Status + ": " + item.Error)
			return
		}
		if waitContext(waitCtx, 300*time.Millisecond) != nil {
			reply("Operasi masih diproses. ID: " + item.ID)
			return
		}
	}
}

func formatGroupActionResult(item messaging.GroupAction) string {
	var result struct {
		Link    string `json:"link"`
		Members []struct {
			JID  string `json:"jid"`
			Role string `json:"role"`
		} `json:"members"`
		Requests []struct {
			JID string `json:"jid"`
		} `json:"requests"`
	}
	_ = json.Unmarshal(item.Result, &result)
	switch item.Action {
	case "open":
		return "Grup dibuka. Semua anggota dapat mengirim pesan."
	case "close":
		return "Grup ditutup. Hanya admin dapat mengirim pesan."
	case "invite", "reset_invite":
		return "Tautan undangan grup:\n" + result.Link
	case "members":
		var text strings.Builder
		fmt.Fprintf(&text, "*Anggota grup (%d)*\n", len(result.Members))
		for _, m := range result.Members[:min(30, len(result.Members))] {
			fmt.Fprintf(&text, "%s · %s\n", m.JID, m.Role)
		}
		if len(result.Members) > 30 {
			text.WriteString("Daftar lengkap tersedia di dashboard.")
		}
		return text.String()
	case "join_requests":
		var text strings.Builder
		fmt.Fprintf(&text, "*Permintaan masuk (%d)*\n", len(result.Requests))
		for _, r := range result.Requests[:min(30, len(result.Requests))] {
			fmt.Fprintln(&text, r.JID)
		}
		return text.String()
	default:
		return "Operasi grup berhasil diterapkan."
	}
}

func (s *Service) handleGroupScheduleCommand(ctx context.Context, evt *events.Message, arg string) {
	reply := func(text string) { _, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(text, quoteContext(evt))) }
	if s.messageStore == nil || !isGroupChat(evt) || evt.Info.IsFromMe {
		reply("Jadwal memerlukan grup aktif.")
		return
	}
	parts := strings.Fields(arg)
	if len(parts) == 0 {
		reply(".groupschedule add <open|close> <HH:MM> [once|daily|weekly]\n.groupschedule list\n.groupschedule del <id>")
		return
	}
	group := evt.Info.Chat.String()
	sender := s.resolveSenderJID(ctx, evt)
	switch parts[0] {
	case "add":
		if len(parts) < 3 {
			reply("Format: .groupschedule add open 07:00 daily")
			return
		}
		frequency := "once"
		if len(parts) > 3 {
			frequency = parts[3]
		}
		item, err := s.messageStore.CreateGroupSchedule(ctx, s.tenantID, s.botID, group, "wa", sender, messaging.GroupScheduleInput{Action: parts[1], Time: parts[2], Frequency: frequency})
		if err != nil {
			reply("Gagal menyimpan jadwal.")
			return
		}
		reply(fmt.Sprintf("Jadwal %s tersimpan. ID: %s", item.Action, item.ID))
	case "list":
		items, err := s.messageStore.ListGroupSchedules(ctx, s.tenantID, s.botID, group)
		if err != nil {
			reply("Gagal memuat jadwal.")
			return
		}
		var text strings.Builder
		text.WriteString("*Jadwal grup*\n")
		for _, item := range items[:min(20, len(items))] {
			fmt.Fprintf(&text, "%s · %s · %s · %s\n", item.Action, item.NextRunAt.Format(time.RFC3339), item.State, item.ID)
		}
		reply(text.String())
	case "del":
		if len(parts) != 2 {
			reply("ID jadwal wajib diisi.")
			return
		}
		if err := s.messageStore.CancelGroupSchedule(ctx, s.tenantID, s.botID, group, parts[1], sender); err != nil {
			reply("Jadwal tidak ditemukan atau bukan milik Anda.")
			return
		}
		reply("Jadwal dibatalkan.")
	default:
		reply("Format tidak valid.")
	}
}
