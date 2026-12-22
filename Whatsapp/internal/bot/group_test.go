package bot

import (
	"reflect"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

func TestKickTarget(t *testing.T) {
	lid := types.NewJID("999001", types.HiddenUserServer)
	phone := types.NewJID("628222", types.DefaultUserServer)
	participants := []types.GroupParticipant{{JID: lid, LID: lid, PhoneNumber: phone}}
	message := func(info *waE2E.ContextInfo) *waE2E.Message {
		return &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{ContextInfo: info}}
	}
	for _, info := range []*waE2E.ContextInfo{
		{MentionedJID: []string{phone.String()}},
		{StanzaID: proto.String("message-id"), Participant: proto.String(lid.String())},
	} {
		got, err := kickTarget(message(info), participants)
		if err != nil || got.JID != lid {
			t.Fatalf("target=%v err=%v", got.JID, err)
		}
	}
	for _, info := range []*waE2E.ContextInfo{
		{},
		{MentionedJID: []string{phone.String(), lid.String()}},
		{MentionedJID: []string{"628999@s.whatsapp.net"}},
	} {
		if _, err := kickTarget(message(info), participants); err == nil {
			t.Fatal("expected invalid target to be rejected")
		}
	}
}

func TestResolveMemberTargetTagMode(t *testing.T) {
	botPN := types.NewJID("628000", types.DefaultUserServer)
	botLID := types.NewJID("888000", types.HiddenUserServer)
	target1 := types.NewJID("628111", types.DefaultUserServer)
	target1LID := types.NewJID("999111", types.HiddenUserServer)
	target2 := types.NewJID("628222", types.DefaultUserServer)

	participants := []types.GroupParticipant{
		{JID: botLID, LID: botLID, PhoneNumber: botPN},
		{JID: target1LID, LID: target1LID, PhoneNumber: target1},
		{JID: target2, PhoneNumber: target2},
	}
	message := func(info *waE2E.ContextInfo) *waE2E.Message {
		return &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{ContextInfo: info}}
	}

	// "@bot .promote @target1" (both PN and LID forms for bot)
	for _, botMention := range []string{botPN.String(), botLID.String()} {
		got, err := resolveMemberTargetFromMessage(
			message(&waE2E.ContextInfo{MentionedJID: []string{botMention, target1.String()}}),
			participants, botPN, botLID, true,
		)
		if err != nil || got.JID != target1LID {
			t.Fatalf("tag mode with botMention=%s: got=%v err=%v", botMention, got.JID, err)
		}
	}

	// Reply to target1 while tagging "@bot .promote"
	got, err := resolveMemberTargetFromMessage(
		message(&waE2E.ContextInfo{
			MentionedJID: []string{botLID.String()},
			StanzaID:     proto.String("msg-1"),
			Participant:  proto.String(target1.String()),
		}),
		participants, botPN, botLID, true,
	)
	if err != nil || got.JID != target1LID {
		t.Fatalf("reply + tag bot: got=%v err=%v", got.JID, err)
	}

	// Duplicate mention of the same member alongside @bot resolves cleanly to that one member
	got, err = resolveMemberTargetFromMessage(
		message(&waE2E.ContextInfo{MentionedJID: []string{botPN.String(), target1.String(), target1LID.String()}}),
		participants, botPN, botLID, true,
	)
	if err != nil || got.JID != target1LID {
		t.Fatalf("duplicate same target with bot: got=%v err=%v", got.JID, err)
	}

	// Two distinct non-bot targets must still be rejected
	if _, err := resolveMemberTargetFromMessage(
		message(&waE2E.ContextInfo{MentionedJID: []string{botPN.String(), target1.String(), target2.String()}}),
		participants, botPN, botLID, true,
	); err == nil {
		t.Fatal("expected multiple distinct targets to be rejected in tag mode")
	}

	// Tagging only @bot with no reply returns error (no accidental self-target)
	if _, err := resolveMemberTargetFromMessage(
		message(&waE2E.ContextInfo{MentionedJID: []string{botPN.String()}}),
		participants, botPN, botLID, true,
	); err == nil {
		t.Fatal("expected bot-only mention in tag mode to require another target or reply")
	}

	// Non-tag mode explicit ".promote @bot" still resolves bot so caller can emit explicit self-guard message
	got, err = resolveMemberTargetFromMessage(
		message(&waE2E.ContextInfo{MentionedJID: []string{botPN.String()}}),
		participants, botPN, botLID, false,
	)
	if err != nil || got.JID != botLID {
		t.Fatalf("non-tag explicit bot target: got=%v err=%v", got.JID, err)
	}
}

func TestIsParticipantAdmin(t *testing.T) {
	adminJID := types.NewJID("628111", types.DefaultUserServer)
	superAdminLID := types.NewJID("999001", types.HiddenUserServer)
	superAdminPhone := types.NewJID("628222", types.DefaultUserServer)
	memberJID := types.NewJID("628333", types.DefaultUserServer)

	participants := []types.GroupParticipant{
		{JID: adminJID, IsAdmin: true},
		{JID: superAdminLID, PhoneNumber: superAdminPhone, LID: superAdminLID, IsSuperAdmin: true},
		{JID: memberJID, IsAdmin: false},
	}

	if !isParticipantAdmin(participants, types.JID{User: "628111", Device: 2, Server: types.DefaultUserServer}) {
		t.Fatal("expected admin with device suffix to be recognized as admin")
	}
	if !isParticipantAdmin(participants, superAdminPhone) {
		t.Fatal("expected superadmin matched by PhoneNumber to be recognized as admin")
	}
	if isParticipantAdmin(participants, memberJID) {
		t.Fatal("expected regular member not to be admin")
	}
}

func TestBuildGroupTagPayload(t *testing.T) {
	botJID := types.NewJID("628000", types.DefaultUserServer)
	user1 := types.NewJID("628111", types.DefaultUserServer)
	user2 := types.NewJID("628222", types.DefaultUserServer)

	participants := []types.GroupParticipant{
		{JID: botJID},
		{JID: user1},
		{JID: user2},
	}

	hideBody, hideMentions := buildGroupTagPayload(participants, "Rapat jam 8 malam", false, botJID, types.EmptyJID)
	if hideBody != "Rapat jam 8 malam" {
		t.Fatalf("hidetag body = %q, want %q", hideBody, "Rapat jam 8 malam")
	}
	wantMentions := []string{"628111@s.whatsapp.net", "628222@s.whatsapp.net"}
	if !reflect.DeepEqual(hideMentions, wantMentions) {
		t.Fatalf("hidetag mentions = %v, want %v", hideMentions, wantMentions)
	}

	tagBody, tagMentions := buildGroupTagPayload(participants, "Info penting", true, botJID, types.EmptyJID)
	if !reflect.DeepEqual(tagMentions, wantMentions) {
		t.Fatalf("tagall mentions = %v, want %v", tagMentions, wantMentions)
	}
	for _, sub := range []string{"Info penting", "@628111", "@628222"} {
		if !strings.Contains(tagBody, sub) {
			t.Fatalf("tagall body missing %q:\n%s", sub, tagBody)
		}
	}
}
