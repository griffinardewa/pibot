package bot

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultMaxMediaWorkers = 3
	maxMediaInputBytes     = 15 << 20 // 15 MB
)

var errMediaPoolClosed = errors.New("server sedang berhenti")

// mediaWorkerPool bounds concurrent ffmpeg/media jobs to prevent RAM and CPU spikes.
type mediaWorkerPool struct {
	sem    chan struct{}
	wg     sync.WaitGroup
	active atomic.Int64
	mu     sync.Mutex
	closed bool
}

func newMediaWorkerPool(maxWorkers int) *mediaWorkerPool {
	if maxWorkers <= 0 {
		maxWorkers = defaultMaxMediaWorkers
	}
	return &mediaWorkerPool{
		sem: make(chan struct{}, maxWorkers),
	}
}

func (p *mediaWorkerPool) Acquire(ctx context.Context) error {
	p.mu.Lock()
	closed := p.closed
	p.mu.Unlock()
	if closed {
		return errMediaPoolClosed
	}
	select {
	case p.sem <- struct{}{}:
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.closed {
			<-p.sem
			return errMediaPoolClosed
		}
		if err := ctx.Err(); err != nil {
			<-p.sem
			return err
		}
		p.wg.Add(1)
		p.active.Add(1)
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *mediaWorkerPool) Release() {
	select {
	case <-p.sem:
		p.active.Add(-1)
		p.wg.Done()
	default:
	}
}

func (p *mediaWorkerPool) ActiveCount() int {
	return int(p.active.Load())
}

// Drain stops accepting new jobs and waits until active workers finish or ctx expires.
func (p *mediaWorkerPool) Drain(ctx context.Context) error {
	// Serialize admission with Drain so Wait never races a first Add.
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	if p.active.Load() == 0 {
		return nil
	}
	done := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) getMediaPool() *mediaWorkerPool {
	s.mediaPoolMu.Lock()
	defer s.mediaPoolMu.Unlock()
	if s.mediaPool == nil {
		s.mediaPool = newMediaWorkerPool(defaultMaxMediaWorkers)
	}
	return s.mediaPool
}

func (s *Service) withMediaSlot(ctx context.Context, fn func(context.Context) error) error {
	pool := s.getMediaPool()
	wait, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Acquire(wait); err != nil {
		return fmt.Errorf("antrean media sibuk: %w", err)
	}
	defer pool.Release()
	if s.work != nil {
		if !takeSlot(wait, s.work.media) {
			return fmt.Errorf("antrean media sibuk: %w", wait.Err())
		}
		defer func() { <-s.work.media }()
	}
	cancel()
	return fn(ctx)
}

func checkMediaSizeLimit(byteLen uint64) error {
	if byteLen > maxMediaInputBytes {
		return fmt.Errorf("ukuran file melebihi batas maksimal %d MB", maxMediaInputBytes>>20)
	}
	return nil
}
