package pipeline

import (
	"errors"
	"testing"

	"pibot/shared/core/bot"
	"pibot/shared/core/tenant"
)

func TestGuardIsolation(t *testing.T) {
	t.Parallel()

	guardA := Guard{
		Bot: tenant.Bot{ID: "bot-a", TenantID: "tenant-a", Status: bot.StatusConnected},
		Policy: tenant.AccessPolicy{
			BotID:          "bot-a",
			TenantID:       "tenant-a",
			PublicFeatures: true,
			GroupEnabled:   true,
			OwnerWAJIDs:    []string{"628111@s.whatsapp.net"},
			AllowedWAJIDs:  []string{"628222@s.whatsapp.net"},
		},
	}

	guardB := Guard{
		Bot: tenant.Bot{ID: "bot-b", TenantID: "tenant-b", Status: bot.StatusConnected},
		Policy: tenant.AccessPolicy{
			BotID:          "bot-b",
			TenantID:       "tenant-b",
			PublicFeatures: true,
			GroupEnabled:   false,
			OwnerWAJIDs:    []string{"628333@s.whatsapp.net"},
		},
	}

	// Normal user can use public features on bot-a, but not sensitive controls.
	if !guardA.AllowPublic("628999@s.whatsapp.net", false, false) {
		t.Fatal("expected public user allowed on bot-a")
	}
	if err := guardA.AllowSensitive("628999@s.whatsapp.net", false); !errors.Is(err, tenant.ErrForbidden) {
		t.Fatalf("expected stranger denied sensitive on bot-a, got %v", err)
	}

	// Owner of bot-a can control bot-a, but CANNOT control bot-b.
	if err := guardA.AllowSensitive("628111:4@s.whatsapp.net", false); err != nil {
		t.Fatalf("expected owner-a allowed on bot-a, got %v", err)
	}
	if err := guardB.AllowSensitive("628111:4@s.whatsapp.net", false); !errors.Is(err, tenant.ErrForbidden) {
		t.Fatalf("expected owner-a denied on bot-b, got %v", err)
	}

	// Allowed user of bot-a can control bot-a.
	if err := guardA.AllowSensitive("628222@s.whatsapp.net", false); err != nil {
		t.Fatalf("expected allowed user on bot-a, got %v", err)
	}
}
