package business

import (
	"testing"
	"time"
)

func TestMatchFAQ(t *testing.T) {
	rules := []FAQRule{
		{ID: 1, Keywords: []string{"harga"}, MatchType: "contains", ReplyText: "Cek harga umum", Priority: 1, Enabled: true},
		{ID: 2, Keywords: []string{"harga grosir"}, MatchType: "contains", ReplyText: "Harga grosir khusus reseller", Priority: 10, Enabled: true},
		{ID: 3, Keywords: []string{"halo"}, MatchType: "exact", ReplyText: "Halo kak, ada yang bisa dibantu?", Priority: 5, Enabled: true},
		{ID: 4, Keywords: []string{"nonaktif"}, MatchType: "contains", ReplyText: "Tidak boleh muncul", Priority: 99, Enabled: false},
	}

	got, ok := MatchFAQ("Kak tanya HARGA GROSIR dong", rules)
	if !ok || got.ID != 2 {
		t.Fatalf("expected rule 2 (priority), got ok=%v id=%d", ok, got.ID)
	}
	got, ok = MatchFAQ("halo", rules)
	if !ok || got.ID != 3 {
		t.Fatalf("expected exact rule 3, got ok=%v id=%d", ok, got.ID)
	}
	if _, ok := MatchFAQ("halo kak", rules); ok {
		t.Fatalf("expected exact rule not to match partial text")
	}
	if _, ok := MatchFAQ("tes nonaktif", rules); ok {
		t.Fatalf("expected disabled rule not to match")
	}
}

func TestIsWithinOperatingHours(t *testing.T) {
	hours := OperatingHours{
		"mon": {Open: "08:00", Close: "17:00"},
		"sun": {Closed: true},
	}
	loc := time.FixedZone("WIB", 7*3600)

	monOpen := time.Date(2026, 12, 21, 10, 30, 0, 0, loc) // Monday
	if !IsWithinOperatingHours(hours, "Asia/Jakarta", monOpen) {
		t.Fatalf("expected Monday 10:30 WIB to be open")
	}
	monClosed := time.Date(2026, 12, 21, 20, 0, 0, 0, loc)
	if IsWithinOperatingHours(hours, "Asia/Jakarta", monClosed) {
		t.Fatalf("expected Monday 20:00 WIB to be closed")
	}
	sun := time.Date(2026, 12, 20, 10, 0, 0, 0, loc) // Sunday
	if IsWithinOperatingHours(hours, "Asia/Jakarta", sun) {
		t.Fatalf("expected Sunday to be closed")
	}
}

func TestIsHandoffTrigger(t *testing.T) {
	for _, msg := range []string{"admin", "CS", "hubungi admin", "Chat Admin sekarang"} {
		if !IsHandoffTrigger(msg) {
			t.Fatalf("expected %q to trigger handoff", msg)
		}
	}
	if IsHandoffTrigger("harga kopinya berapa?") {
		t.Fatalf("did not expect normal question to trigger handoff")
	}
}
