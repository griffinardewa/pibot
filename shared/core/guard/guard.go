package guard

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deduplicator prevents duplicate processing of replayed or retried messages within a TTL window.
type Deduplicator struct {
	mu      sync.Mutex
	ttl     time.Duration
	maxSize int
	seen    map[string]time.Time
}

// NewDeduplicator creates a bounded message deduplicator.
func NewDeduplicator(ttl time.Duration, maxSize int) *Deduplicator {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	if maxSize <= 0 {
		maxSize = 10000
	}
	return &Deduplicator{
		ttl:     ttl,
		maxSize: maxSize,
		seen:    make(map[string]time.Time),
	}
}

// SeenOrMark returns true if key was already seen within TTL; otherwise marks it and returns false.
func (d *Deduplicator) SeenOrMark(key string) bool {
	k := strings.TrimSpace(key)
	if k == "" {
		return false
	}
	now := time.Now()
	d.mu.Lock()
	defer d.mu.Unlock()

	if exp, ok := d.seen[k]; ok && now.Before(exp) {
		return true
	}

	if len(d.seen) >= d.maxSize {
		for id, exp := range d.seen {
			if !now.Before(exp) {
				delete(d.seen, id)
			}
		}
		if len(d.seen) >= d.maxSize {
			// Evict arbitrary oldest-ish entries if still full.
			evict := d.maxSize / 10
			for id := range d.seen {
				delete(d.seen, id)
				evict--
				if evict <= 0 {
					break
				}
			}
		}
	}

	d.seen[k] = now.Add(d.ttl)
	return false
}

// PruneExpired removes entries whose TTL has elapsed and frees empty backing storage.
func (d *Deduplicator) PruneExpired(now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.seen) == 0 {
		return
	}
	for id, exp := range d.seen {
		if !now.Before(exp) {
			delete(d.seen, id)
		}
	}
	if len(d.seen) == 0 {
		d.seen = make(map[string]time.Time)
	}
}

// RateLimiter enforces per-key sliding-window pacing for outgoing messages to avoid platform bans.
type RateLimiter struct {
	mu          sync.Mutex
	maxHits     int
	window      time.Duration
	buckets     map[string][]time.Time
	nextCleanup time.Time
}

// NewRateLimiter creates a sliding-window rate limiter allowing maxHits per window for each key.
func NewRateLimiter(maxHits int, window time.Duration) *RateLimiter {
	if maxHits <= 0 {
		maxHits = 12
	}
	if window <= 0 {
		window = 10 * time.Second
	}
	return &RateLimiter{
		maxHits: maxHits,
		window:  window,
		buckets: make(map[string][]time.Time),
	}
}

// Allow checks if a key can proceed immediately, or returns the duration to wait before retrying.
func (r *RateLimiter) Allow(key string) (bool, time.Duration) {
	return r.AllowLimit(key, r.maxHits)
}

// AllowLimit applies a live per-window limit while preserving existing usage.
func (r *RateLimiter) AllowLimit(key string, maxHits int) (bool, time.Duration) {
	if maxHits <= 0 {
		maxHits = r.maxHits
	}
	k := strings.TrimSpace(key)
	if k == "" {
		k = "_default"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-r.window)
	if !now.Before(r.nextCleanup) {
		r.nextCleanup = now.Add(r.window)
		for id, hits := range r.buckets {
			if len(hits) == 0 || !hits[len(hits)-1].After(cutoff) {
				delete(r.buckets, id)
			}
		}
	}

	hits := r.buckets[k]
	kept := hits[:0]
	for _, ts := range hits {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= maxHits {
		retryAfter := kept[0].Add(r.window).Sub(now)
		if retryAfter < 0 {
			retryAfter = 10 * time.Millisecond
		}
		r.buckets[k] = kept
		return false, retryAfter
	}
	kept = append(kept, now)
	r.buckets[k] = kept
	return true, 0
}

// Wait blocks until key is allowed or ctx is canceled.
func (r *RateLimiter) Wait(ctx context.Context, key string) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		ok, retryAfter := r.Allow(key)
		if ok {
			return nil
		}
		timer := time.NewTimer(retryAfter)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// BanEntry represents an active permanent or temporary ban.
type BanEntry struct {
	Subject   string    `json:"subject"`
	Reason    string    `json:"reason,omitempty"`
	BannedAt  time.Time `json:"banned_at"`
	ExpiresAt time.Time `json:"expires_at,omitempty"`
}

const defaultBanCacheTTL = 15 * time.Second

// BanRegistry stores banned users, numbers, or group IDs in memory or PostgreSQL (with a short TTL cache).
type BanRegistry struct {
	mu          sync.RWMutex
	writeMu     sync.Mutex
	entries     map[string]BanEntry
	pool        *pgxpool.Pool
	cacheTTL    time.Duration
	lastSync    time.Time
	lastAttempt time.Time
	syncing     bool
}

// NewBanRegistry creates an empty in-memory BanRegistry.
func NewBanRegistry() *BanRegistry {
	return &BanRegistry{
		entries: make(map[string]BanEntry),
	}
}

// NewPostgresBanRegistry creates a PostgreSQL-backed BanRegistry with a local TTL cache
// so incoming message checks do not hit the database on every message.
func NewPostgresBanRegistry(pool *pgxpool.Pool) *BanRegistry {
	return &BanRegistry{
		entries:  make(map[string]BanEntry),
		pool:     pool,
		cacheTTL: defaultBanCacheTTL,
	}
}

func normalizeSubject(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	if idx := strings.Index(s, "@"); idx > 0 {
		// Keep full JID if group (@g.us), normalize user JIDs (@s.whatsapp.net / @lid) to phone/user part if needed.
		if !strings.HasSuffix(s, "@g.us") {
			s = s[:idx]
		}
	}
	return s
}

func scopedBanKey(botID, subject string) string {
	key := normalizeSubject(subject)
	if key == "" {
		return ""
	}
	botID = strings.TrimSpace(strings.ToLower(botID))
	if botID == "" {
		return key
	}
	return "bot:" + botID + "|" + key
}

// refreshCacheIfNeeded syncs active bans from PostgreSQL at most once per cacheTTL.
// Concurrent callers return immediately using the existing cache if a sync is already running.
func (b *BanRegistry) refreshCacheIfNeeded(now time.Time) {
	if b.pool == nil {
		return
	}
	ttl := b.cacheTTL
	if ttl <= 0 {
		ttl = defaultBanCacheTTL
	}
	b.mu.RLock()
	cold := b.lastSync.IsZero()
	fresh := (!cold && now.Sub(b.lastSync) < ttl) || (!b.lastAttempt.IsZero() && now.Sub(b.lastAttempt) < time.Second)
	busy := b.syncing
	b.mu.RUnlock()
	if fresh || busy {
		return
	}

	b.mu.Lock()
	cold = b.lastSync.IsZero()
	if (!cold && now.Sub(b.lastSync) < ttl) || (!b.lastAttempt.IsZero() && now.Sub(b.lastAttempt) < time.Second) || b.syncing {
		b.mu.Unlock()
		return
	}
	b.syncing = true
	b.lastAttempt = now
	b.mu.Unlock()

	if !cold {
		// Stale-while-revalidate: never block hot message paths waiting for DB refresh.
		go b.syncBansFromDB()
		return
	}
	b.syncBansFromDB()
}

func (b *BanRegistry) syncBansFromDB() {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()

	defer func() {
		b.mu.Lock()
		b.syncing = false
		b.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	rows, err := b.pool.Query(ctx, `SELECT subject, reason, banned_at, expires_at FROM shared_bans WHERE expires_at IS NULL OR expires_at > NOW()`)
	if err != nil {
		return
	}
	defer rows.Close()

	next := make(map[string]BanEntry)
	for rows.Next() {
		var e BanEntry
		var exp *time.Time
		if err := rows.Scan(&e.Subject, &e.Reason, &e.BannedAt, &exp); err != nil {
			continue
		}
		if exp != nil {
			e.ExpiresAt = *exp
		}
		next[e.Subject] = e
	}
	if rows.Err() != nil {
		return
	}

	b.mu.Lock()
	b.entries = next
	b.lastSync = time.Now().UTC()
	b.mu.Unlock()
}

// Ban marks a subject as globally banned. If duration <= 0, the ban is permanent until Unban.
func (b *BanRegistry) Ban(subject, reason string, duration time.Duration) {
	b.banKey(normalizeSubject(subject), reason, duration)
}

// BanForBot marks a subject as banned only for a specific bot ID (owner-scoped ban).
func (b *BanRegistry) BanForBot(botID, subject, reason string, duration time.Duration) {
	b.banKey(scopedBanKey(botID, subject), reason, duration)
}

func (b *BanRegistry) banKey(key, reason string, duration time.Duration) {
	if key == "" {
		return
	}
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	now := time.Now().UTC()
	entry := BanEntry{
		Subject:  key,
		Reason:   strings.TrimSpace(reason),
		BannedAt: now,
	}
	if duration > 0 {
		entry.ExpiresAt = now.Add(duration)
	}
	if b.pool != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		var exp *time.Time
		if !entry.ExpiresAt.IsZero() {
			t := entry.ExpiresAt
			exp = &t
		}
		_, _ = b.pool.Exec(ctx, `
			INSERT INTO shared_bans (subject, reason, banned_at, expires_at)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (subject) DO UPDATE SET
				reason = EXCLUDED.reason,
				banned_at = EXCLUDED.banned_at,
				expires_at = EXCLUDED.expires_at`,
			entry.Subject, entry.Reason, entry.BannedAt, exp,
		)
	}
	b.mu.Lock()
	b.entries[key] = entry
	b.mu.Unlock()
}

// Unban removes a subject from the global ban list.
func (b *BanRegistry) Unban(subject string) bool {
	return b.unbanKey(normalizeSubject(subject))
}

// UnbanForBot removes a bot-scoped ban created by BanForBot.
func (b *BanRegistry) UnbanForBot(botID, subject string) bool {
	return b.unbanKey(scopedBanKey(botID, subject))
}

func (b *BanRegistry) unbanKey(key string) bool {
	if key == "" {
		return false
	}
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	b.mu.Lock()
	_, existed := b.entries[key]
	delete(b.entries, key)
	b.mu.Unlock()
	if b.pool != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		tag, err := b.pool.Exec(ctx, `DELETE FROM shared_bans WHERE subject = $1`, key)
		return err == nil && tag.RowsAffected() > 0
	}
	return existed
}

// IsBanned reports whether subject currently has an active global ban.
func (b *BanRegistry) IsBanned(subject string) (bool, string, time.Time) {
	return b.isKeyBanned(normalizeSubject(subject))
}

// IsBannedForBot reports whether subject is banned globally OR specifically for botID.
func (b *BanRegistry) IsBannedForBot(botID, subject string) (bool, string, time.Time) {
	if banned, reason, exp := b.isKeyBanned(normalizeSubject(subject)); banned {
		return true, reason, exp
	}
	if strings.TrimSpace(botID) != "" {
		return b.isKeyBanned(scopedBanKey(botID, subject))
	}
	return false, "", time.Time{}
}

func (b *BanRegistry) isKeyBanned(key string) (bool, string, time.Time) {
	if key == "" {
		return false, "", time.Time{}
	}
	now := time.Now().UTC()
	b.refreshCacheIfNeeded(now)

	b.mu.RLock()
	entry, ok := b.entries[key]
	b.mu.RUnlock()
	if !ok {
		return false, "", time.Time{}
	}
	if !entry.ExpiresAt.IsZero() && !now.Before(entry.ExpiresAt) {
		b.mu.Lock()
		if current, exists := b.entries[key]; exists && !current.ExpiresAt.IsZero() && !now.Before(current.ExpiresAt) {
			delete(b.entries, key)
		} else if exists {
			b.mu.Unlock()
			return true, current.Reason, current.ExpiresAt
		}
		b.mu.Unlock()
		// Expired rows are ignored by refresh and cleaned up by ListActive. An asynchronous
		// delete by subject could otherwise erase a concurrent renewal of the same ban.
		return false, "", time.Time{}
	}
	return true, entry.Reason, entry.ExpiresAt
}

// ListActive returns all non-expired bans sorted by Subject.
func (b *BanRegistry) ListActive() []BanEntry {
	now := time.Now().UTC()
	if b.pool != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, _ = b.pool.Exec(ctx, `DELETE FROM shared_bans WHERE expires_at IS NOT NULL AND expires_at <= NOW()`)
		rows, err := b.pool.Query(ctx, `SELECT subject, reason, banned_at, expires_at FROM shared_bans ORDER BY subject ASC`)
		if err != nil {
			return nil
		}
		defer rows.Close()
		var out []BanEntry
		for rows.Next() {
			var e BanEntry
			var exp *time.Time
			if err := rows.Scan(&e.Subject, &e.Reason, &e.BannedAt, &exp); err != nil {
				continue
			}
			if exp != nil {
				e.ExpiresAt = *exp
			}
			out = append(out, e)
		}
		return out
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	out := make([]BanEntry, 0, len(b.entries))
	for k, e := range b.entries {
		if !e.ExpiresAt.IsZero() && !now.Before(e.ExpiresAt) {
			delete(b.entries, k)
			continue
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Subject < out[j].Subject
	})
	return out
}

// QuotaLedger tracks daily command usage per subject according to subscription plan limits.
type QuotaLedger struct {
	mu           sync.Mutex
	freeLimit    int
	paidLimit    int // <= 0 means unlimited
	planQuota    func(string, string) (int, bool)
	dayKey       string
	counts       map[string]int
	nowFn        func() time.Time
	pool         *pgxpool.Pool
	batchMu      sync.Mutex
	requests     []*quotaRequest
	batchRunning bool
}

// NewQuotaLedger creates a daily quota tracker. paidLimit <= 0 means unlimited for paid plans.
func NewQuotaLedger(freeLimit, paidLimit int) *QuotaLedger {
	if freeLimit <= 0 {
		freeLimit = 50
	}
	return &QuotaLedger{
		freeLimit: freeLimit,
		paidLimit: paidLimit,
		counts:    make(map[string]int),
		nowFn:     func() time.Time { return time.Now().UTC() },
	}
}

// NewPostgresQuotaLedger creates a PostgreSQL-backed QuotaLedger shared across all services.
func NewPostgresQuotaLedger(pool *pgxpool.Pool, freeLimit, paidLimit int) *QuotaLedger {
	q := NewQuotaLedger(freeLimit, paidLimit)
	q.pool = pool
	return q
}

// SetPlanQuotaProvider configures live quotas before the ledger is used by workers.
func (q *QuotaLedger) SetPlanQuotaProvider(fn func(string, string) (int, bool)) { q.planQuota = fn }
func (q *QuotaLedger) limitForTenant(plan, tenantID string) int {
	if q.planQuota != nil {
		if limit, ok := q.planQuota(plan, tenantID); ok {
			return limit
		}
	}
	return q.limitForPlan(plan)
}
func (q *QuotaLedger) limitForPlan(plan string) int {
	p := strings.ToLower(strings.TrimSpace(plan))
	switch {
	case p == "paid" || p == "premium" || strings.HasPrefix(p, "pro") || strings.HasPrefix(p, "max"):
		return q.paidLimit
	default:
		return q.freeLimit
	}
}

func (q *QuotaLedger) rollDayLocked() {
	today := q.nowFn().Format("2006-01-02")
	if q.dayKey != today {
		q.dayKey = today
		q.counts = make(map[string]int)
	}
}

// Consume records 1 usage for subject if within the plan's daily limit.
// Returns (remaining, limit, allowed). When limit <= 0 (unlimited), remaining is -1 and allowed is true.
func (q *QuotaLedger) Consume(subject, plan string) (int, int, bool) {
	return q.ConsumeTracked(subject, "", plan)
}

// ConsumeTracked checks the user's allowance and updates an optional reporting subject
// (the tenant) in the same database statement. Tenant usage retains its own plan cap.
func (q *QuotaLedger) ConsumeTracked(subject, trackedSubject, plan string) (int, int, bool) {
	key := normalizeSubject(subject)
	if key == "" {
		return -1, 0, true
	}
	target := trackedSubject
	if target == "" {
		target = subject
	}
	limit := q.limitForTenant(plan, target)
	trackedKey := normalizeSubject(trackedSubject)
	if trackedKey == key {
		trackedKey = ""
	}

	if q.pool != nil {
		today := q.nowFn().Format("2006-01-02")
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		var used int
		err := q.pool.QueryRow(ctx, quotaConsumeSQL, today, key, limit, trackedKey).Scan(&used)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, limit, false
		}
		if err == nil {
			if limit <= 0 {
				return -1, 0, true
			}
			return limit - used, limit, true
		}
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	q.rollDayLocked()

	used := q.counts[key]
	if limit > 0 && used >= limit {
		return 0, limit, false
	}
	used++
	q.counts[key] = used
	if trackedKey != "" && (limit <= 0 || q.counts[trackedKey] < limit) {
		q.counts[trackedKey]++
	}
	if limit <= 0 {
		return -1, 0, true
	}
	return limit - used, limit, true
}

// Usage returns (used, limit) for subject today without incrementing.
func (q *QuotaLedger) Usage(subject, plan string) (int, int) {
	return q.UsageForTenant(subject, subject, plan)
}
func (q *QuotaLedger) UsageForTenant(subject, tenantID, plan string) (int, int) {
	key := normalizeSubject(subject)
	limit := q.limitForTenant(plan, tenantID)

	if q.pool != nil && key != "" {
		today := q.nowFn().Format("2006-01-02")
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		var used int
		err := q.pool.QueryRow(ctx, `
			SELECT used_count FROM shared_quota_usage WHERE day_key = $1 AND subject = $2`,
			today, key,
		).Scan(&used)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, limit
		}
		if err == nil {
			return used, limit
		}
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	q.rollDayLocked()

	return q.counts[key], limit
}
