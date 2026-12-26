package bot

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"pibot/shared/core/tenant"
)

func TestRegistryLookupAndIsKnownCommand(t *testing.T) {
	var svc Service
	specs := svc.commandSpecs()

	for _, cmd := range []string{".sticker", "/stiker", ".qr", ".bratvid", ".hidetag", ".menu", ".info", "/info", ".bot", ".addgrup", "/addgrup", ".delgrup", "/delgrup"} {
		if !isKnownCommand(cmd) {
			t.Fatalf("isKnownCommand(%q) = false, want true", cmd)
		}
	}
	if isKnownCommand(".help") {
		t.Fatal("isKnownCommand(.help) = true, want false after rename to .info")
	}

	if spec, ok := findCommandSpec(".saudio", specs); !ok || spec.Name != ".stickeraudio" {
		t.Fatalf("findCommandSpec(.saudio) = (%+v, %v), want .stickeraudio", spec, ok)
	}
	if spec, ok := findCommandSpec(".hidetag", specs); !ok || spec.Scope != ScopeGroup || !spec.AdminOnly {
		t.Fatalf("findCommandSpec(.hidetag) = (%+v, %v), want ScopeGroup+AdminOnly", spec, ok)
	}
}

func TestSuggestCommandAndHelpText(t *testing.T) {
	var svc Service
	specs := svc.commandSpecs()

	if got := suggestCommand(".stickre", specs); got != ".sticker" {
		t.Fatalf("suggestCommand(.stickre) = %q, want .sticker", got)
	}
	if got := suggestCommand(".brattvid", specs); got != ".bratvid" {
		t.Fatalf("suggestCommand(.brattvid) = %q, want .bratvid", got)
	}
	if got := suggestCommand(".totallyunknowncmd", specs); got != "" {
		t.Fatalf("suggestCommand(.totallyunknowncmd) = %q, want empty", got)
	}

	helpSticker := buildCommandHelpText("sticker", specs)
	if !strings.Contains(helpSticker, "*Bantuan .sticker*") || !strings.Contains(helpSticker, "Cara pakai:") {
		t.Fatalf("unexpected help output: %q", helpSticker)
	}

	helpTypo := buildCommandHelpText("stickre", specs)
	if !strings.Contains(helpTypo, "Maksud kamu `.sticker`?") {
		t.Fatalf("expected typo suggestion in help output, got: %q", helpTypo)
	}
}

func TestCooldownLimiter(t *testing.T) {
	limiter := newCooldownLimiter()
	t0 := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)

	if ok, _ := limiter.Allow("628111@s.whatsapp.net", "bratvid", 5*time.Second, t0); !ok {
		t.Fatal("first call must be allowed")
	}
	if ok, rem := limiter.Allow("628111@s.whatsapp.net", "bratvid", 5*time.Second, t0.Add(2*time.Second)); ok || rem != 3*time.Second {
		t.Fatalf("second call within cooldown = (%v, %v), want (false, 3s)", ok, rem)
	}
	if ok, _ := limiter.Allow("628222@s.whatsapp.net", "bratvid", 5*time.Second, t0.Add(2*time.Second)); !ok {
		t.Fatal("different sender must not be blocked")
	}
	if ok, _ := limiter.Allow("628111@s.whatsapp.net", "bratvid", 5*time.Second, t0.Add(5*time.Second)); !ok {
		t.Fatal("call after cooldown expiry must be allowed")
	}
}

func TestPlanAllows(t *testing.T) {
	if !planAllows("free", "free") || !planAllows("pro30", "free") || !planAllows("max30", "pro") {
		t.Fatal("expected higher or equal plans to be allowed")
	}
	if planAllows("free", "pro") || planAllows("pro30", "max") {
		t.Fatal("expected lower plans to be rejected")
	}
}

func TestMediaWorkerPoolConcurrencyAndSizeLimit(t *testing.T) {
	pool := newMediaWorkerPool(2)
	var active atomic.Int32
	var peak atomic.Int32
	var wg sync.WaitGroup

	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := pool.Acquire(context.Background()); err != nil {
				t.Errorf("Acquire failed: %v", err)
				return
			}
			cur := active.Add(1)
			for {
				p := peak.Load()
				if cur <= p || peak.CompareAndSwap(p, cur) {
					break
				}
			}
			time.Sleep(20 * time.Millisecond)
			active.Add(-1)
			pool.Release()
		}()
	}
	wg.Wait()

	if peak.Load() > 2 {
		t.Fatalf("peak concurrent media workers = %d, want <= 2", peak.Load())
	}

	if err := checkMediaSizeLimit(maxMediaInputBytes); err != nil {
		t.Fatalf("exact max size should pass: %v", err)
	}
	if err := checkMediaSizeLimit(maxMediaInputBytes + 1); err == nil {
		t.Fatal("oversized file must fail size guard")
	}
}

func TestMenuFilteredByChatScope(t *testing.T) {
	var svc Service
	specs := svc.commandSpecs()

	groupMenu := buildMenuFromSpecsForAudience(specs, ".", nil, menuAudience{Scope: ScopeGroup}, "")
	for _, want := range []string{
		"*MENU PIBOT*",
		"_Ketik `.info <perintah>` untuk detail_",
		"*Media*",
		"- `.sticker` — Foto ke stiker",
		"*Downloader*",
		"- `.tt` — TikTok (no WM, slide, audio)",
		"*Utilitas*",
		"- `.resi` — Lacak paket",
		"*Grup*",
		"_Info & Tag_",
		"- `.groupinfo` — Info grup & proteksi",
		"_Catatan_",
		"- `.note` — Lihat note",
		"_Moderasi & Akses_",
		"- `.report` — Laporkan pesan",
		"*Umum*",
		"- `.menu` — Daftar perintah & bantuan",
	} {
		if !strings.Contains(groupMenu, want) {
			t.Fatalf("group menu missing %q:\n%s", want, groupMenu)
		}
	}
	for _, forbidden := range []string{".remind", ".reminders", ".remindcancel", ".subscribe", ".unsubscribe", ".kick", ".ban", ".menu admin", ".menu owner"} {
		if strings.Contains(groupMenu, forbidden) {
			t.Fatalf("group menu must not include %q:\n%s", forbidden, groupMenu)
		}
	}

	// Admin/owner get main menu without admin/owner commands spilled in, plus footer pointers.
	groupAdminMenu := buildMenuFromSpecsForAudience(specs, ".", nil, menuAudience{Scope: ScopeGroup, IsAdmin: true}, "")
	if strings.Contains(groupAdminMenu, ".kick") || strings.Contains(groupAdminMenu, ".remind") || strings.Contains(groupAdminMenu, ".menu owner") {
		t.Fatalf("group admin main menu must not spill admin/private/owner commands:\n%s", groupAdminMenu)
	}
	if !strings.Contains(groupAdminMenu, "Admin grup: ketik `.menu admin`") {
		t.Fatalf("group admin main menu missing admin pointer:\n%s", groupAdminMenu)
	}

	groupOwnerMenu := buildMenuFromSpecsForAudience(specs, ".", nil, menuAudience{Scope: ScopeGroup, IsOwner: true}, "")
	if strings.Contains(groupOwnerMenu, ".kick") || strings.Contains(groupOwnerMenu, ".ban") {
		t.Fatalf("group owner main menu must not spill admin/owner commands:\n%s", groupOwnerMenu)
	}
	if !strings.Contains(groupOwnerMenu, "Admin grup: ketik `.menu admin`") || !strings.Contains(groupOwnerMenu, "Owner bot: ketik `.menu owner`") {
		t.Fatalf("group owner main menu missing pointers:\n%s", groupOwnerMenu)
	}

	privateMenu := buildMenuFromSpecsForAudience(specs, ".", nil, menuAudience{Scope: ScopePrivate}, "")
	for _, want := range []string{"- `.remind` —", "- `.reminders` —", "- `.remindcancel` —", "- `.subscribe` —", "- `.unsubscribe` —", "- `.sticker` — Foto ke stiker"} {
		if !strings.Contains(privateMenu, want) {
			t.Fatalf("private menu missing %q:\n%s", want, privateMenu)
		}
	}
	for _, forbidden := range []string{"*Grup*", ".note", ".notelist", ".report", ".rules", ".groupinfo", ".kick", ".ban"} {
		if strings.Contains(privateMenu, forbidden) {
			t.Fatalf("private menu must not include group/admin/owner item %q:\n%s", forbidden, privateMenu)
		}
	}

	// Empty scope preserves full non-admin/non-owner menu for generic callers.
	allMenu := buildMenuFromSpecs(specs)
	if !strings.Contains(allMenu, ".note") || !strings.Contains(allMenu, ".remind") {
		t.Fatalf("default menu without chat scope should keep both group and private commands:\n%s", allMenu)
	}

	// Admin and owner sections keep the exact same bulleted style.
	adminSection := buildMenuFromSpecsForAudience(specs, ".", nil, menuAudience{Scope: ScopePrivate, IsOwner: true}, "admin")
	for _, want := range []string{"*MENU ADMIN GRUP*", "_Info & Tag_", "_Catatan_", "_Moderasi & Akses_", "- `.kick` — Keluarkan anggota _(admin)_", "- `.open` — Buka chat grup _(admin)_", "- `.noteadd` — Simpan note"} {
		if !strings.Contains(adminSection, want) {
			t.Fatalf("admin section missing %q:\n%s", want, adminSection)
		}
	}

	ownerSection := buildMenuFromSpecsForAudience(specs, ".", nil, menuAudience{Scope: ScopePrivate, IsOwner: true}, "owner")
	for _, want := range []string{"*MENU OWNER BOT*", "- `.ban` — Blokir nomor/grup _(owner)_", "- `.unban` — Buka blokir nomor/grup _(owner)_", "- `.addgrup` — Aktifkan bot di grup", "- `.delgrup` — Nonaktifkan bot di grup", "- `.bot` — Menu kontrol bot lengkap"} {
		if !strings.Contains(ownerSection, want) {
			t.Fatalf("owner section missing %q:\n%s", want, ownerSection)
		}
	}

	// resolveMenuAudience detects group chat via IsGroup or GroupServer, and private otherwise.
	privEvt := &events.Message{Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: types.NewJID("628111", types.DefaultUserServer), IsGroup: false}}}
	if got := svc.resolveMenuAudience(context.Background(), privEvt).Scope; got != ScopePrivate {
		t.Fatalf("resolveMenuAudience(private).Scope = %q, want %q", got, ScopePrivate)
	}
	grpEvt := &events.Message{Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: types.NewJID("12345", types.GroupServer), IsGroup: false}}}
	if got := svc.resolveMenuAudience(context.Background(), grpEvt).Scope; got != ScopeGroup {
		t.Fatalf("resolveMenuAudience(group server).Scope = %q, want %q", got, ScopeGroup)
	}
}

func TestAddGrupCommandAndReply(t *testing.T) {
	var svc Service
	menu := svc.controlMenuText()
	if !strings.Contains(menu, ".addgrup [jid]") || !strings.Contains(menu, ".delgrup [jid]") {
		t.Fatalf("controlMenuText missing .addgrup/.delgrup:\n%s", menu)
	}
	if strings.Contains(menu, "groupadd") || strings.Contains(menu, "groupdel") {
		t.Fatalf("controlMenuText must not mention groupadd/groupdel:\n%s", menu)
	}

	gotNamedSame := formatGroupActivatedReply(tenant.BotGroup{GroupJID: "120363432929675198@g.us", Subject: "Komunitas Pibot"}, true)
	if strings.Contains(gotNamedSame, "slot paket") || strings.Contains(gotNamedSame, "@g.us") || !strings.Contains(gotNamedSame, "Komunitas Pibot") {
		t.Fatalf("unexpected same-group named reply: %q", gotNamedSame)
	}

	gotFallbackOther := formatGroupActivatedReply(tenant.BotGroup{GroupJID: "120363432929675198@g.us", Subject: "120363432929675198@g.us"}, false)
	if strings.Contains(gotFallbackOther, "slot paket") || strings.Contains(gotFallbackOther, "@g.us") {
		t.Fatalf("unexpected fallback reply: %q", gotFallbackOther)
	}

	gotDelNamedSame := formatGroupDeactivatedReply("Komunitas Pibot", "120363432929675198@g.us", true)
	if strings.Contains(gotDelNamedSame, "Slot grup") || strings.Contains(gotDelNamedSame, "@g.us") || !strings.Contains(gotDelNamedSame, "Komunitas Pibot") {
		t.Fatalf("unexpected same-group deactivated named reply: %q", gotDelNamedSame)
	}

	gotDelFallbackOther := formatGroupDeactivatedReply("", "120363432929675198@g.us", false)
	if strings.Contains(gotDelFallbackOther, "Slot grup") || strings.Contains(gotDelFallbackOther, "@g.us") {
		t.Fatalf("unexpected deactivated fallback reply: %q", gotDelFallbackOther)
	}
}
