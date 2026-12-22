package bot

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRegistryLookupAndIsKnownCommand(t *testing.T) {
	var svc Service
	specs := svc.commandSpecs()

	for _, cmd := range []string{".sticker", "/stiker", ".qr", ".bratvid", ".hidetag", ".menu", ".help", ".bot"} {
		if !isKnownCommand(cmd) {
			t.Fatalf("isKnownCommand(%q) = false, want true", cmd)
		}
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
