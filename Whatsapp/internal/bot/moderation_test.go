package bot

import (
	"testing"
	"time"
)

func TestModerationLinkToxicAndSpam(t *testing.T) {
	if !containsSuspiciousLink("join grup kami https://chat.whatsapp.com/AbCdEf") {
		t.Fatal("expected whatsapp invite link to be detected")
	}
	if !containsSuspiciousLink("cek http://example.com sekarang") {
		t.Fatal("expected http link to be detected")
	}
	if containsSuspiciousLink("halo semua selamat pagi") {
		t.Fatal("plain text must not trigger link detection")
	}

	if !containsToxicWord("dasar tolol banget") {
		t.Fatal("expected toxic word to be detected")
	}
	if containsToxicWord("terima kasih sudah membantu") {
		t.Fatal("polite text must not trigger toxic detection")
	}

	var svc Service
	t0 := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 4; i++ {
		if svc.recordAndCheckSpam("123@g.us", "628111@s.whatsapp.net", t0.Add(time.Duration(i)*time.Second)) {
			t.Fatalf("message %d should not trigger spam yet", i+1)
		}
	}
	if !svc.recordAndCheckSpam("123@g.us", "628111@s.whatsapp.net", t0.Add(4*time.Second)) {
		t.Fatal("5th message within 6s window must trigger antispam")
	}
	if svc.recordAndCheckSpam("123@g.us", "628222@s.whatsapp.net", t0.Add(4*time.Second)) {
		t.Fatal("different sender must not trigger antispam")
	}
}
