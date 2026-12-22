package bot

import (
	"context"
	"errors"
	"pibot/whatsapp/internal/config"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDownloadSlotsAreSharedAcrossSessions(t *testing.T) {
	work := NewWorkLimits(config.Config{DownloadWorkers: 1})
	first := (&Service{work: work}).getDownloadGuard()
	second := (&Service{work: work}).getDownloadGuard()
	release, _, err := first.acquire(t.Context(), "user-1", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, _, err := second.acquire(ctx, "user-2", time.Now()); !errors.Is(err, errDownloadQueueFull) {
		t.Fatalf("second session unexpectedly admitted: %v", err)
	}
	release()
	if ret, _, err := second.acquire(t.Context(), "user-2", time.Now()); err != nil {
		t.Fatal(err)
	} else {
		ret()
	}
	if len(work.downloads) != 0 {
		t.Fatal("download semaphore leaked a slot")
	}
}

func TestSharedWorkLimits(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	work := NewWorkLimits(config.Config{MessageWorkers: 16, MediaWorkers: 4})
	var completed, peakMessages, peakMedia atomic.Int64
	peak := func(p *atomic.Int64, n int) {
		for {
			old := p.Load()
			if old >= int64(n) || p.CompareAndSwap(old, int64(n)) {
				return
			}
		}
	}
	var wg sync.WaitGroup
	const count = 2000
	wg.Add(count)
	for range count {
		s := &Service{sessionCtx: ctx, work: work}
		s.dispatchMessage(func(ctx context.Context) {
			defer wg.Done()
			err := s.withMediaSlot(ctx, func(context.Context) error {
				messages, media, _ := work.Active()
				peak(&peakMessages, messages)
				peak(&peakMedia, media)
				time.Sleep(time.Millisecond)
				completed.Add(1)
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		})
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
	}
	wg.Wait()
	if completed.Load() != count || peakMessages.Load() > 16 || peakMedia.Load() > 4 {
		t.Fatalf("jobs=%d messages=%d media=%d", completed.Load(), peakMessages.Load(), peakMedia.Load())
	}
	t.Logf("jobs=%d peak messages=%d peak media=%d", completed.Load(), peakMessages.Load(), peakMedia.Load())
}

func TestDrainDuringMediaAdmission(t *testing.T) {
	for range 100 {
		pool := newMediaWorkerPool(2)
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				if pool.Acquire(t.Context()) == nil {
					pool.Release()
				}
			})
		}
		if err := pool.Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		if pool.ActiveCount() != 0 || pool.Acquire(t.Context()) == nil {
			t.Fatal("worker admitted after drain")
		}
	}
}
