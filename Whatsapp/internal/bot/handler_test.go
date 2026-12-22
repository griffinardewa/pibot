package bot

import (
	"context"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"pibot/shared/core/tenant"
)

func newTestClientWithStore(id *types.JID, lid types.JID) *whatsmeow.Client {
	dev := &store.Device{
		ID:  id,
		LID: lid,
	}
	return &whatsmeow.Client{Store: dev}
}

func tenantBotForTest() tenant.Bot {
	return tenant.Bot{
		ID:       "bot_test",
		TenantID: "ten_test",
		WAJID:    "6285181425194@s.whatsapp.net",
		Pool:     "free",
	}
}

func tenantPolicyForTest() tenant.AccessPolicy {
	return tenant.AccessPolicy{
		BotID:          "bot_test",
		TenantID:       "ten_test",
		PublicFeatures: false,
		GroupEnabled:   true,
		OwnerWAJIDs:    []string{"6285231758646@s.whatsapp.net"},
	}
}

func TestExtractText(t *testing.T) {
	tests := []struct {
		name string
		msg  *waE2E.Message
		want string
	}{
		{
			name: "nil message",
			msg:  nil,
			want: "",
		},
		{
			name: "conversation",
			msg:  &waE2E.Message{Conversation: proto.String("  halo bot  ")},
			want: "halo bot",
		},
		{
			name: "extended text",
			msg: &waE2E.Message{
				ExtendedTextMessage: &waE2E.ExtendedTextMessage{
					Text: proto.String("ping"),
				},
			},
			want: "ping",
		},
		{
			name: "image caption",
			msg: &waE2E.Message{
				ImageMessage: &waE2E.ImageMessage{
					Caption: proto.String("  .scanqr  "),
				},
			},
			want: ".scanqr",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractText(tc.msg); got != tc.want {
				t.Fatalf("extractText() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestExtractImageMessage(t *testing.T) {
	directImg := &waE2E.ImageMessage{Caption: proto.String(".scanqr")}
	quotedImg := &waE2E.ImageMessage{Caption: proto.String("qr image")}

	tests := []struct {
		name string
		msg  *waE2E.Message
		want *waE2E.ImageMessage
	}{
		{
			name: "nil message",
			msg:  nil,
			want: nil,
		},
		{
			name: "direct image",
			msg:  &waE2E.Message{ImageMessage: directImg},
			want: directImg,
		},
		{
			name: "quoted image",
			msg: &waE2E.Message{
				ExtendedTextMessage: &waE2E.ExtendedTextMessage{
					Text: proto.String(".scanqr"),
					ContextInfo: &waE2E.ContextInfo{
						QuotedMessage: &waE2E.Message{
							ImageMessage: quotedImg,
						},
					},
				},
			},
			want: quotedImg,
		},
		{
			name: "plain text without image",
			msg:  &waE2E.Message{Conversation: proto.String(".scanqr")},
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractImageMessage(tc.msg); got != tc.want {
				t.Fatalf("extractImageMessage() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestParseCommand(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantCmd string
		wantArg string
	}{
		{
			name:    "qr with url",
			input:   ".qr https://pibot.id",
			wantCmd: ".qr",
			wantArg: "https://pibot.id",
		},
		{
			name:    "uppercase qr with extra spaces",
			input:   "  .QR   https://example.com/a?x=1&y=2  ",
			wantCmd: ".qr",
			wantArg: "https://example.com/a?x=1&y=2",
		},
		{
			name:    "scanqr without arg",
			input:   "scanqr",
			wantCmd: "scanqr",
			wantArg: "",
		},
		{
			name:    "newline separator",
			input:   ".qr\nhttps://pibot.id",
			wantCmd: ".qr",
			wantArg: "https://pibot.id",
		},
		{
			name:    "empty",
			input:   "   ",
			wantCmd: "",
			wantArg: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotCmd, gotArg := parseCommand(tc.input)
			if gotCmd != tc.wantCmd || gotArg != tc.wantArg {
				t.Fatalf("parseCommand(%q) = (%q, %q), want (%q, %q)", tc.input, gotCmd, gotArg, tc.wantCmd, tc.wantArg)
			}
		})
	}
}

func TestBuildReply(t *testing.T) {
	var svc Service
	expectedMenu := buildMenuFromSpecs(svc.commandSpecs())

	tests := []struct {
		name   string
		input  string
		prefix string
		want   string
	}{
		{
			name:  "ping command",
			input: "Ping",
			want:  "pong",
		},
		{
			name:  "greeting halo",
			input: "halo",
			want:  "Halo! Ketik `.menu` untuk melihat daftar perintah.",
		},
		{
			name:  "noisy p ignored",
			input: "p",
			want:  "",
		},
		{
			name:  "noisy hi ignored",
			input: "hi",
			want:  "",
		},
		{
			name:  "dot menu command",
			input: ".menu",
			want:  expectedMenu,
		},
		{
			name:   "unknown message ignored",
			input:  "tes pesan",
			prefix: "[Pibot]",
			want:   "",
		},
		{
			name:   "ping with prefix",
			input:  "ping",
			prefix: "[Pibot]",
			want:   "[Pibot] pong",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := buildReply(tc.input, tc.prefix); got != tc.want {
				t.Fatalf("buildReply() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestExtractTextWrappedAndStaleOffline(t *testing.T) {
	ephemeral := &waE2E.Message{
		EphemeralMessage: &waE2E.FutureProofMessage{
			Message: &waE2E.Message{
				ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String(".ping")},
			},
		},
	}
	if got := extractText(ephemeral); got != ".ping" {
		t.Fatalf("extractText(ephemeral) = %q, want .ping", got)
	}

	now := time.Now()
	svc := &Service{bootAt: now}
	oldEvt := &events.Message{Info: types.MessageInfo{Timestamp: now.Add(-2 * time.Minute)}}
	if !svc.isStaleOfflineMessage(oldEvt) {
		t.Fatal("expected old offline message before boot to be skipped")
	}
	liveEvt := &events.Message{Info: types.MessageInfo{Timestamp: now.Add(-5 * time.Second)}}
	if svc.isStaleOfflineMessage(liveEvt) {
		t.Fatal("expected fresh message near boot to be allowed")
	}
}

func TestIsSelfChatMessageSupportsPNAndLID(t *testing.T) {
	ownPN := types.NewJID("6285181425194", types.DefaultUserServer)
	ownPN.Device = 24
	ownLID := types.NewJID("89117014642909", types.HiddenUserServer)
	ownLID.Device = 24

	svc := &Service{}
	// Simulate client store with both PN ID and LID
	svc.client = newTestClientWithStore(&ownPN, ownLID)

	pnSelf := &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{
				Chat:     types.NewJID("6285181425194", types.DefaultUserServer),
				Sender:   ownPN,
				IsFromMe: true,
			},
		},
	}
	if !svc.isSelfChatMessage(pnSelf) {
		t.Fatal("expected PN self-chat message to be recognized")
	}

	lidSelf := &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{
				Chat:     types.NewJID("89117014642909", types.HiddenUserServer),
				Sender:   ownLID,
				IsFromMe: true,
			},
		},
	}
	if !svc.isSelfChatMessage(lidSelf) {
		t.Fatal("expected LID self-chat message to be recognized")
	}

	lidAltSelf := &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{
				Chat:         types.NewJID("999999999", types.HiddenUserServer),
				RecipientAlt: types.NewJID("6285181425194", types.DefaultUserServer),
				Sender:       ownLID,
				IsFromMe:     true,
			},
		},
	}
	if !svc.isSelfChatMessage(lidAltSelf) {
		t.Fatal("expected RecipientAlt self-chat message to be recognized")
	}

	otherChat := &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{
				Chat:     types.NewJID("6285231758646", types.DefaultUserServer),
				Sender:   ownPN,
				IsFromMe: true,
			},
		},
	}
	if svc.isSelfChatMessage(otherChat) {
		t.Fatal("expected outgoing message to another user NOT to be self-chat")
	}

	// Self-chat via @lid when Store.LID is still empty right after pairing, resolved via LIDMap.
	freshSvc := &Service{
		client: newTestClientWithStore(&ownPN, types.EmptyJID),
	}
	freshSvc.client.Store.LIDs = &stubLIDStore{
		lidToPN: map[types.JID]types.JID{ownLID.ToNonAD(): ownPN.ToNonAD()},
	}
	lidSelfChatNoStoreLID := &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{
				Chat:     ownLID,
				IsFromMe: true,
			},
		},
	}
	if !freshSvc.isSelfChatMessage(lidSelfChatNoStoreLID) {
		t.Fatal("expected LID self-chat to be recognized via LIDMap even when Store.LID is empty")
	}
}

type stubLIDStore struct {
	lidToPN map[types.JID]types.JID
}

func (s *stubLIDStore) GetLIDForPN(_ context.Context, _ types.JID) (types.JID, error) {
	return types.EmptyJID, nil
}

func (s *stubLIDStore) GetPNForLID(_ context.Context, lid types.JID) (types.JID, error) {
	return s.lidToPN[lid.ToNonAD()], nil
}

func (s *stubLIDStore) PutLIDMapping(_ context.Context, _, _ types.JID) error {
	return nil
}

func (s *stubLIDStore) PutManyLIDMappings(_ context.Context, _ []store.LIDMapping) error {
	return nil
}

func (s *stubLIDStore) GetManyLIDsForPNs(_ context.Context, _ []types.JID) (map[types.JID]types.JID, error) {
	return nil, nil
}

func TestAllowSensitiveAndPublicResolveLIDSender(t *testing.T) {
	ownPN := types.NewJID("6285181425194", types.DefaultUserServer)
	ownLID := types.NewJID("89117014642909", types.HiddenUserServer)

	svc := &Service{
		client: newTestClientWithStore(&ownPN, ownLID),
	}
	svc.ReloadPolicy(
		tenantBotForTest(),
		tenantPolicyForTest(),
	)

	// Group message from owner whose Sender is @lid and SenderAlt is @s.whatsapp.net
	lidOwnerEvt := &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{
				Chat:      types.NewJID("120363413946159097", types.GroupServer),
				Sender:    types.NewJID("115255447421110", types.HiddenUserServer),
				SenderAlt: types.NewJID("6285231758646", types.DefaultUserServer),
				IsGroup:   true,
				IsFromMe:  false,
			},
		},
	}
	if err := svc.allowSensitive(lidOwnerEvt); err != nil {
		t.Fatalf("expected owner with LID Sender and PN SenderAlt to pass allowSensitive, got: %v", err)
	}
	if !svc.allowPublic(lidOwnerEvt) {
		t.Fatal("expected owner with LID Sender and PN SenderAlt to pass allowPublic")
	}

	// Mention/quote detection using bot's LID inside an ephemeral wrapper
	mentionEvt := &events.Message{
		Message: &waE2E.Message{
			EphemeralMessage: &waE2E.FutureProofMessage{
				Message: &waE2E.Message{
					ExtendedTextMessage: &waE2E.ExtendedTextMessage{
						Text: proto.String("@bot .ping"),
						ContextInfo: &waE2E.ContextInfo{
							MentionedJID: []string{"89117014642909@lid"},
						},
					},
				},
			},
		},
	}
	if !svc.isBotMentionedOrQuoted(mentionEvt) {
		t.Fatal("expected bot LID mention inside ephemeral message to be detected")
	}
}

func TestIsOwnSenderJID(t *testing.T) {
	ownPN := types.NewJID("6285181425194", types.DefaultUserServer)
	ownLID := types.NewJID("89117014642909", types.HiddenUserServer)

	svc := &Service{
		client: newTestClientWithStore(&ownPN, ownLID),
	}
	svc.ReloadPolicy(tenantBotForTest(), tenantPolicyForTest())

	if !svc.isOwnSenderJID("6285181425194@s.whatsapp.net") {
		t.Fatal("expected bot PN JID to be recognized as own sender")
	}
	if !svc.isOwnSenderJID("89117014642909@lid") {
		t.Fatal("expected bot LID JID to be recognized as own sender")
	}
	if svc.isOwnSenderJID("6285231758646@s.whatsapp.net") {
		t.Fatal("expected member JID not to be recognized as own sender")
	}
	if svc.isOwnSenderJID("") {
		t.Fatal("expected empty JID not to be recognized as own sender")
	}
}
