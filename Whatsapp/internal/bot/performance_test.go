package bot

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pibot/shared/core/tenant"
)

func BenchmarkCommandRouting(b *testing.B) {
	var svc Service
	commands := []string{"halo", ".ping", "/stiker", "selamat", ".groupinfo", ".stikre", "menu", ".ytmp3"}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		svc.lookupCommand(commands[i%len(commands)])
	}
}

func BenchmarkCooldownBusy(b *testing.B) {
	limiter := newCooldownLimiter()
	keys := make([]string, 10000)
	for i := range keys {
		keys[i] = fmt.Sprint(i)
	}
	now := time.Now()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		limiter.Allow(keys[i%len(keys)], "feature", time.Second, now.Add(time.Duration(i)*time.Millisecond))
	}
}

func TestCachedCommandIndexMatchesRegistry(t *testing.T) {
	var svc Service
	specs := svc.commandSpecs()
	for _, spec := range specs {
		for _, name := range append([]string{spec.Name}, spec.Aliases...) {
			want, found := findCommandSpec(name, specs)
			got, ok := svc.lookupCommand(name)
			if !found || !ok || got.Name != want.Name || got.Run == nil {
				t.Fatalf("lookup %q: got %q, want %q", name, got.Name, want.Name)
			}
		}
	}
}

type groupRefreshRepo struct {
	tenant.Repository
	calls atomic.Int64
}

func (r *groupRefreshRepo) ListBotGroups(ctx context.Context, _, _ string) ([]tenant.BotGroup, error) {
	r.calls.Add(1)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(10 * time.Millisecond):
		return []tenant.BotGroup{{GroupJID: "123@g.us", Active: true}}, nil
	}
}

func TestGroupCacheRefreshCoalescesConcurrentMisses(t *testing.T) {
	repo := &groupRefreshRepo{}
	svc := &Service{groupRepo: repo, botID: "bot", tenantID: "tenant"}
	var wg sync.WaitGroup
	for range 64 {
		wg.Go(func() {
			svc.ensureFreshGroupCache(t.Context(), "123@g.us")
			if group, ok := svc.getCachedGroup("123@g.us"); !ok || !group.Active {
				t.Error("group cache should be populated before processing")
			}
		})
	}
	wg.Wait()
	if got := repo.calls.Load(); got != 1 {
		t.Fatalf("database group queries=%d, want 1", got)
	}
}
