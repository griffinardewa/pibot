package guard

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

const quotaConsumeSQL = `WITH consumed AS (
	INSERT INTO shared_quota_usage (day_key,subject,used_count,updated_at) VALUES ($1,$2,1,NOW())
	ON CONFLICT (day_key,subject) DO UPDATE SET used_count=shared_quota_usage.used_count+1,updated_at=NOW()
	WHERE $3<=0 OR shared_quota_usage.used_count<$3 RETURNING used_count
), tracked AS (
	INSERT INTO shared_quota_usage (day_key,subject,used_count,updated_at)
	SELECT $1,$4::text,1,NOW() FROM consumed WHERE $4::text<>''
	ON CONFLICT (day_key,subject) DO UPDATE SET used_count=shared_quota_usage.used_count+1,updated_at=NOW()
	WHERE $3<=0 OR shared_quota_usage.used_count<$3
) SELECT used_count FROM consumed`

const quotaBatchSize = 128
const quotaBatchWait = 5 * time.Millisecond

type quotaResult struct {
	remaining int
	allowed   bool
	err       error
}
type quotaRequest struct {
	ctx               context.Context
	day, key, tracked string
	limit             int
	result            chan quotaResult
}

// ConsumeTrackedContext groups concurrent command checks in one PostgreSQL pipeline.
// The database remains authoritative across engines; a failed transaction never falls back
// to an independent local counter that could grant additional usage.
func (q *QuotaLedger) ConsumeTrackedContext(ctx context.Context, subject, trackedSubject, plan string) (int, int, bool, error) {
	if err := ctx.Err(); err != nil {
		return 0, 0, false, err
	}
	if q.pool == nil {
		remaining, limit, allowed := q.ConsumeTracked(subject, trackedSubject, plan)
		return remaining, limit, allowed, nil
	}
	key := normalizeSubject(subject)
	if key == "" {
		return -1, 0, true, nil
	}
	tracked := normalizeSubject(trackedSubject)
	if tracked == key {
		tracked = ""
	}
	r := &quotaRequest{ctx: ctx, day: q.nowFn().Format("2006-01-02"), key: key, tracked: tracked, limit: q.limitForTenant(plan, trackedSubject), result: make(chan quotaResult, 1)}
	q.batchMu.Lock()
	if len(q.requests) >= 8192 {
		q.batchMu.Unlock()
		return 0, r.limit, false, errors.New("quota queue full")
	}
	q.requests = append(q.requests, r)
	if !q.batchRunning {
		q.batchRunning = true
		time.AfterFunc(quotaBatchWait, q.flushQuota)
	}
	q.batchMu.Unlock()
	select {
	case <-ctx.Done():
		return 0, r.limit, false, ctx.Err()
	case outcome := <-r.result:
		return outcome.remaining, r.limit, outcome.allowed, outcome.err
	}
}

func (q *QuotaLedger) flushQuota() {
	for {
		q.batchMu.Lock()
		if len(q.requests) == 0 {
			q.batchRunning = false
			q.requests = nil
			q.batchMu.Unlock()
			return
		}
		n := min(quotaBatchSize, len(q.requests))
		chunk := append([]*quotaRequest(nil), q.requests[:n]...)
		clear(q.requests[:n])
		q.requests = q.requests[n:]
		q.batchMu.Unlock()
		q.runQuotaBatch(chunk)
	}
}

func (q *QuotaLedger) runQuotaBatch(requests []*quotaRequest) {
	live := requests[:0]
	keys := make([]string, 0, len(requests)*2)
	for _, r := range requests {
		if r.ctx.Err() != nil {
			continue
		}
		live = append(live, r)
		keys = append(keys, r.day+"/"+r.key)
		if r.tracked != "" {
			keys = append(keys, r.day+"/"+r.tracked)
		}
	}
	if len(live) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var batch pgx.Batch
	// Acquire shared quota locks in a global order before holding any row locks.
	// This avoids cross-instance deadlocks when a batch updates multiple tenants.
	batch.Queue(`SELECT pg_advisory_xact_lock(key) FROM (SELECT DISTINCT hashtextextended(value,7391) AS key FROM unnest($1::text[]) value ORDER BY key) ordered`, keys)
	for _, r := range live {
		batch.Queue(quotaConsumeSQL, r.day, r.key, r.limit, r.tracked)
	}
	results := q.pool.SendBatch(ctx, &batch)
	_, batchErr := results.Exec()
	outcomes := make([]quotaResult, len(live))
	for i, r := range live {
		var used int
		err := results.QueryRow().Scan(&used)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			if batchErr == nil {
				batchErr = err
			}
		case r.limit <= 0:
			outcomes[i] = quotaResult{remaining: -1, allowed: true}
		default:
			outcomes[i] = quotaResult{remaining: r.limit - used, allowed: true}
		}
	}
	if err := results.Close(); batchErr == nil {
		batchErr = err
	}
	for i, r := range live {
		if batchErr != nil {
			r.result <- quotaResult{err: batchErr}
		} else {
			r.result <- outcomes[i]
		}
	}
}
