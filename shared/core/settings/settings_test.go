package settings

import (
	"testing"
)

func TestMaintenanceAndKillSwitch(t *testing.T) {
	mgr := NewManager(nil)
	if active, _ := mgr.IsMaintenance("whatsapp"); active {
		t.Fatal("expected maintenance false by default")
	}
	if mgr.IsFeatureDisabled("downloader") {
		t.Fatal("expected feature enabled by default")
	}

	mgr.SetSnapshot(Snapshot{
		Maintenance: MaintenanceConfig{
			API:      true,
			WhatsApp: true,
			Telegram: false,
			Message:  "Upgrade server",
		},
		FeatureFlags: FeatureFlagsConfig{
			DisabledFeatures: []string{"Downloader", "bratvid"},
		},
	})

	if active, msg := mgr.IsMaintenance("api"); !active || msg != "Upgrade server" {
		t.Fatalf("expected api maintenance active with custom msg, got %v %q", active, msg)
	}
	if active, _ := mgr.IsMaintenance("whatsapp"); !active {
		t.Fatal("expected whatsapp maintenance active")
	}
	if active, _ := mgr.IsMaintenance("telegram"); active {
		t.Fatal("expected telegram maintenance false")
	}
	if !mgr.IsFeatureDisabled("downloader") {
		t.Fatal("expected case-insensitive downloader kill-switch")
	}
	if !mgr.IsFeatureDisabled("bratvid") {
		t.Fatal("expected bratvid kill-switch")
	}
	if mgr.IsFeatureDisabled("menu") {
		t.Fatal("menu must never be disabled")
	}
}

func TestPlatformPolicySnapshot(t *testing.T) {
	m := NewManager(nil)
	m.SetSnapshot(Snapshot{
		Access:      AccessConfig{DisablePairing: true},
		Plans:       map[string]PlanConfig{"paid": {DailyQuota: 100, AllowedFeatures: []string{"sticker"}}},
		ExtraQuota:  map[string]int{"tenant1": 20},
		AutoReplies: []AutoReply{{Keyword: "harga", Text: "Hubungi Owner", MatchType: "exact"}},
		DomainRules: []Rule{{Pattern: "bad.test", Action: "block"}, {Pattern: "trusted.bad.test", Action: "allow"}},
		IPRules:     []Rule{{Pattern: "192.0.2.0/24", Action: "block"}, {Pattern: "192.0.2.5", Action: "allow"}},
	})
	if n, ok := m.PlanQuota("paid", "tenant1"); !ok || n != 120 {
		t.Fatalf("quota = %d, %v", n, ok)
	}
	if !m.PlanFeatureAllowed("paid", "sticker") || m.PlanFeatureAllowed("paid", "brat") {
		t.Fatal("plan features not enforced")
	}
	if m.MatchReply(" HARGA ") != "Hubungi Owner" || m.MatchReply("harga lain") != "" {
		t.Fatal("exact rule mismatch")
	}
	if !m.BlockedDomain("https://sub.bad.test/path") || m.BlockedDomain("https://trusted.bad.test") || m.BlockedDomain("https://notbad.test") {
		t.Fatal("domain boundary or allow exception mismatch")
	}
	if !m.IsIPBlocked("192.0.2.10") || m.IsIPBlocked("192.0.2.5") || m.IsIPBlocked("127.0.0.1") {
		t.Fatal("IP rules mismatch")
	}
}
