package analytics

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"pibot/shared/core/guard"
)

// Uses connection-local temporary tables even if the configured server also hosts live data.
func TestPostgresAnalyticsAndQuota(t *testing.T) {
	dsn := os.Getenv("PIBOT_TEST_TEMP_POSTGRES")
	if dsn == "" {
		t.Skip("set PIBOT_TEST_TEMP_POSTGRES to a direct PostgreSQL connection")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid PostgreSQL configuration")
	}
	cfg.MinConns, cfg.MaxConns = 0, 1
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, `CREATE TEMP TABLE shared_analytics (
			platform text, feature text, total_hits bigint, success_hits bigint,
			error_hits bigint, total_latency_us bigint, updated_at timestamptz,
			PRIMARY KEY (platform, feature));
			CREATE TEMP TABLE shared_quota_usage (
			day_key text, subject text, used_count int, updated_at timestamptz,
			PRIMARY KEY (day_key, subject));
			SET search_path TO pg_temp`)
		return err
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("could not initialize temporary PostgreSQL pool")
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("temporary PostgreSQL tables unavailable: %v", err)
	}
	tr := NewPostgresTracker(pool)
	tr.Record("whatsapp", "sticker", true, 100*time.Millisecond)
	tr.Record("whatsapp", "sticker", false, 200*time.Millisecond)
	tr.Record("telegram", "status", true, 20*time.Millisecond)
	if err := tr.Flush(ctx); err != nil {
		t.Fatalf("first analytics batch: %v", err)
	}
	tr.Record("whatsapp", "sticker", true, 300*time.Millisecond)
	if err := tr.Flush(ctx); err != nil {
		t.Fatalf("second analytics batch: %v", err)
	}
	var hits, success, failures, us int64
	if err := pool.QueryRow(ctx, `SELECT total_hits, success_hits, error_hits, total_latency_us FROM pg_temp.shared_analytics WHERE platform = 'whatsapp' AND feature = 'sticker'`).Scan(&hits, &success, &failures, &us); err != nil {
		t.Fatal(err)
	}
	if hits != 3 || success != 2 || failures != 1 || us != 600000 {
		t.Fatalf("unexpected analytics values: hits=%d success=%d failures=%d us=%d", hits, success, failures, us)
	}

	q := guard.NewPostgresQuotaLedger(pool, 2, 0)
	for range 2 {
		if _, _, ok := q.ConsumeTracked("user", "tenant", "free"); !ok {
			t.Fatal("expected free usage to be accepted")
		}
	}
	if _, _, ok := q.ConsumeTracked("user", "tenant", "free"); ok {
		t.Fatal("expected free quota to be exhausted")
	}
	if _, _, ok := q.ConsumeTracked("other", "tenant", "free"); !ok {
		t.Fatal("tenant reporting cap must not reject another user")
	}
	q.ConsumeTracked("paid", "paid-tenant", "paid")
	q.ConsumeTracked("paid", "paid-tenant", "paid")
	var total, rows int
	if err := pool.QueryRow(ctx, `SELECT SUM(used_count), COUNT(*) FROM pg_temp.shared_quota_usage`).Scan(&total, &rows); err != nil {
		t.Fatal(err)
	}
	if total != 9 || rows != 5 {
		t.Fatalf("unexpected persisted quota: total=%d rows=%d", total, rows)
	}
	const samples = 5
	var separate, combined time.Duration
	for range samples {
		start := time.Now()
		q.Consume("benchmark-user", "paid")
		q.Consume("benchmark-tenant", "paid")
		separate += time.Since(start)
		start = time.Now()
		q.ConsumeTracked("benchmark-user", "benchmark-tenant", "paid")
		combined += time.Since(start)
	}
	t.Logf("quota tracking, %d samples: separate %.1fms/op, combined %.1fms/op", samples,
		float64(separate.Microseconds())/samples/1000, float64(combined.Microseconds())/samples/1000)
}
