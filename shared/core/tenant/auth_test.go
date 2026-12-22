package tenant

import (
	"errors"
	"testing"

	"pibot/shared/core/bot"
)

func TestNormalizeWAJID(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in   string
		want string
	}{
		{"628123456789@s.whatsapp.net", "628123456789@s.whatsapp.net"},
		{"628123456789:15@s.whatsapp.net", "628123456789@s.whatsapp.net"},
		{"+62 812-3456-789", "628123456789@s.whatsapp.net"},
		{"08123456789", "628123456789@s.whatsapp.net"},
		{"", ""},
	}

	for _, tc := range cases {
		if got := NormalizeWAJID(tc.in); got != tc.want {
			t.Errorf("NormalizeWAJID(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCanRunPublicFeatureAndSensitiveCommand(t *testing.T) {
	t.Parallel()

	b := Bot{
		ID:       "bot-1",
		TenantID: "tenant-a",
		Status:   bot.StatusConnected,
	}
	policy := AccessPolicy{
		BotID:            "bot-1",
		TenantID:         "tenant-a",
		PublicFeatures:   true,
		GroupEnabled:     true,
		OwnerWAJIDs:      []string{"628111111111@s.whatsapp.net"},
		AllowedWAJIDs:    []string{"628222222222@s.whatsapp.net"},
		OwnerTelegramIDs: []int64{10001},
	}

	stranger := Actor{Channel: ChannelWhatsApp, WAJID: "628999999999@s.whatsapp.net"}
	ownerWA := Actor{Channel: ChannelWhatsApp, WAJID: "628111111111:2@s.whatsapp.net"}
	allowedWA := Actor{Channel: ChannelWhatsApp, WAJID: "628222222222@s.whatsapp.net"}
	ownerFromBotItself := Actor{Channel: ChannelWhatsApp, WAJID: "628111111111@s.whatsapp.net", IsFromMe: true}
	otherTenantWeb := Actor{Channel: ChannelWebsite, TenantID: "tenant-b"}
	sameTenantWeb := Actor{Channel: ChannelWebsite, TenantID: "tenant-a"}
	ownerTG := Actor{Channel: ChannelTelegram, TelegramID: 10001}
	strangerTG := Actor{Channel: ChannelTelegram, TelegramID: 99999}

	if !CanRunPublicFeature(policy, stranger, false) {
		t.Fatal("expected normal user to be allowed to run public features")
	}
	if err := CanRunSensitiveCommand(b, policy, stranger); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected stranger to be forbidden from sensitive command, got %v", err)
	}
	if err := CanRunSensitiveCommand(b, policy, ownerFromBotItself); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected IsFromMe=true to be forbidden for sensitive command, got %v", err)
	}
	if err := CanRunSensitiveCommand(b, policy, ownerWA); err != nil {
		t.Fatalf("expected registered owner WA to run sensitive command, got %v", err)
	}
	if err := CanRunSensitiveCommand(b, policy, allowedWA); err != nil {
		t.Fatalf("expected allowed WA user to run sensitive command, got %v", err)
	}
	if err := CanRunSensitiveCommand(b, policy, otherTenantWeb); !errors.Is(err, ErrTenantMismatch) {
		t.Fatalf("expected cross-tenant web actor to fail with ErrTenantMismatch, got %v", err)
	}
	if err := CanRunSensitiveCommand(b, policy, sameTenantWeb); err != nil {
		t.Fatalf("expected same-tenant web actor to succeed, got %v", err)
	}
	if err := CanRunSensitiveCommand(b, policy, ownerTG); err != nil {
		t.Fatalf("expected owner telegram actor to succeed, got %v", err)
	}
	if err := CanRunSensitiveCommand(b, policy, strangerTG); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected stranger telegram actor to be forbidden, got %v", err)
	}
}
