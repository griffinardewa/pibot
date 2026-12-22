package analytics

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// FeatureStats summarizes usage and latency for a single feature on a platform.
type FeatureStats struct {
	Platform     string  `json:"platform"`
	Feature      string  `json:"feature"`
	TotalHits    int64   `json:"total_hits"`
	SuccessHits  int64   `json:"success_hits"`
	ErrorHits    int64   `json:"error_hits"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
}

// SummarySnapshot aggregates global and per-feature telemetry across platforms.
type SummarySnapshot struct {
	TotalHits   int64          `json:"total_hits"`
	SuccessHits int64          `json:"success_hits"`
	ErrorHits   int64          `json:"error_hits"`
	Features    []FeatureStats `json:"features"`
}

type bucket struct {
	platform     string
	feature      string
	totalHits    int64
	successHits  int64
	errorHits    int64
	totalLatency time.Duration
}

// Tracker records thread-safe command execution metrics across WhatsApp, Telegram, and Website.
type Tracker struct {
	mu      sync.RWMutex
	buckets map[string]*bucket
	pool    *pgxpool.Pool
	flushMu sync.Mutex
	timer   *time.Timer
}

const flushInterval = time.Second

// NewTracker creates an empty in-memory analytics Tracker.
func NewTracker() *Tracker {
	return &Tracker{
		buckets: make(map[string]*bucket),
	}
}

// NewPostgresTracker creates a PostgreSQL-backed Tracker shared across Website, Telegram, and WhatsApp.
func NewPostgresTracker(pool *pgxpool.Pool) *Tracker {
	return &Tracker{
		buckets: make(map[string]*bucket),
		pool:    pool,
	}
}

// Record logs one command/feature invocation and its outcome.
func (t *Tracker) Record(platform, feature string, ok bool, latency time.Duration) {
	p := strings.ToLower(strings.TrimSpace(platform))
	f := strings.ToLower(strings.TrimSpace(feature))
	if p == "" || f == "" {
		return
	}
	if latency < 0 {
		latency = 0
	}
	key := p + ":" + f

	t.mu.Lock()
	defer t.mu.Unlock()

	b, exists := t.buckets[key]
	if !exists {
		b = &bucket{platform: p, feature: f}
		t.buckets[key] = b
	}
	b.totalHits++
	if ok {
		b.successHits++
	} else {
		b.errorHits++
	}
	b.totalLatency += latency
	if t.pool != nil {
		t.scheduleFlushLocked()
	}
}

func (t *Tracker) scheduleFlushLocked() {
	if t.timer == nil {
		t.timer = time.AfterFunc(flushInterval, func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = t.Flush(ctx)
		})
	}
}

// Flush persists the currently buffered metrics as one batch. Call during graceful shutdown.
func (t *Tracker) Flush(ctx context.Context) error {
	if t.pool == nil {
		return nil
	}
	t.flushMu.Lock()
	defer t.flushMu.Unlock()
	t.mu.Lock()
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
	if len(t.buckets) == 0 {
		t.mu.Unlock()
		return nil
	}
	pending := t.buckets
	t.buckets = make(map[string]*bucket)
	t.mu.Unlock()

	// Consistent row ordering avoids deadlocks with batches from the other services.
	keys := make([]string, 0, len(pending))
	for key := range pending {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	platforms := make([]string, 0, len(keys))
	features := make([]string, 0, len(keys))
	hits := make([]int64, 0, len(keys))
	successes := make([]int64, 0, len(keys))
	errors := make([]int64, 0, len(keys))
	latencies := make([]int64, 0, len(keys))
	for _, key := range keys {
		b := pending[key]
		platforms = append(platforms, b.platform)
		features = append(features, b.feature)
		hits = append(hits, b.totalHits)
		successes = append(successes, b.successHits)
		errors = append(errors, b.errorHits)
		latencies = append(latencies, b.totalLatency.Microseconds())
	}
	_, err := t.pool.Exec(ctx, `
		INSERT INTO shared_analytics (platform, feature, total_hits, success_hits, error_hits, total_latency_us, updated_at)
		SELECT platform, feature, hits, successes, errors, latency, NOW()
		FROM unnest($1::text[], $2::text[], $3::bigint[], $4::bigint[], $5::bigint[], $6::bigint[])
		AS batch(platform, feature, hits, successes, errors, latency)
		ORDER BY platform, feature
		ON CONFLICT (platform, feature) DO UPDATE SET
			total_hits = shared_analytics.total_hits + EXCLUDED.total_hits,
			success_hits = shared_analytics.success_hits + EXCLUDED.success_hits,
			error_hits = shared_analytics.error_hits + EXCLUDED.error_hits,
			total_latency_us = shared_analytics.total_latency_us + EXCLUDED.total_latency_us,
			updated_at = NOW()`, platforms, features, hits, successes, errors, latencies)
	if err != nil {
		// Restore a failed batch alongside any new metrics recorded during the write.
		t.mu.Lock()
		for key, b := range pending {
			if current := t.buckets[key]; current != nil {
				current.totalHits += b.totalHits
				current.successHits += b.successHits
				current.errorHits += b.errorHits
				current.totalLatency += b.totalLatency
			} else {
				t.buckets[key] = b
			}
		}
		t.scheduleFlushLocked()
		t.mu.Unlock()
	}
	return err
}

// Summary returns an ordered snapshot of all recorded feature statistics.
func (t *Tracker) Summary() SummarySnapshot {
	if t.pool != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = t.Flush(ctx)
		rows, err := t.pool.Query(ctx, `
			SELECT platform, feature, total_hits, success_hits, error_hits, total_latency_us
			FROM shared_analytics`)
		if err == nil {
			defer rows.Close()
			out := SummarySnapshot{
				Features: make([]FeatureStats, 0),
			}
			for rows.Next() {
				var fs FeatureStats
				var totalLatUs int64
				if scanErr := rows.Scan(&fs.Platform, &fs.Feature, &fs.TotalHits, &fs.SuccessHits, &fs.ErrorHits, &totalLatUs); scanErr != nil {
					continue
				}
				if fs.TotalHits > 0 {
					fs.AvgLatencyMs = float64(totalLatUs) / 1000.0 / float64(fs.TotalHits)
				}
				out.TotalHits += fs.TotalHits
				out.SuccessHits += fs.SuccessHits
				out.ErrorHits += fs.ErrorHits
				out.Features = append(out.Features, fs)
			}
			sort.Slice(out.Features, func(i, j int) bool {
				if out.Features[i].TotalHits != out.Features[j].TotalHits {
					return out.Features[i].TotalHits > out.Features[j].TotalHits
				}
				return out.Features[i].Feature < out.Features[j].Feature
			})
			if rows.Err() == nil {
				return out
			}
		}
	}

	t.mu.RLock()
	defer t.mu.RUnlock()

	out := SummarySnapshot{
		Features: make([]FeatureStats, 0, len(t.buckets)),
	}
	for _, b := range t.buckets {
		out.TotalHits += b.totalHits
		out.SuccessHits += b.successHits
		out.ErrorHits += b.errorHits
		avgMs := 0.0
		if b.totalHits > 0 {
			avgMs = float64(b.totalLatency.Microseconds()) / 1000.0 / float64(b.totalHits)
		}
		out.Features = append(out.Features, FeatureStats{
			Platform:     b.platform,
			Feature:      b.feature,
			TotalHits:    b.totalHits,
			SuccessHits:  b.successHits,
			ErrorHits:    b.errorHits,
			AvgLatencyMs: avgMs,
		})
	}
	sort.Slice(out.Features, func(i, j int) bool {
		if out.Features[i].TotalHits != out.Features[j].TotalHits {
			return out.Features[i].TotalHits > out.Features[j].TotalHits
		}
		return out.Features[i].Feature < out.Features[j].Feature
	})
	return out
}
