package bus

import (
	"context"
	cryptorand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"pibot/shared/core/bot"
	"pibot/shared/core/db"
)

type pgDirectEvent struct {
	id  int64
	evt bot.Event
}

type pgSub struct {
	mu     sync.RWMutex
	ch     chan bot.Event
	done   chan struct{}
	closed bool
}

func (s *pgSub) trySend(evt bot.Event) {
	s.mu.RLock()
	if !s.closed {
		select {
		case s.ch <- evt:
		default:
		}
	}
	s.mu.RUnlock()
}

func (s *pgSub) blockingSend(ctx context.Context, evt bot.Event) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return false
	}
	select {
	case s.ch <- evt:
		return true
	case <-s.done:
		return false
	case <-ctx.Done():
		return false
	}
}

func (s *pgSub) close() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.done)
		close(s.ch)
	}
	s.mu.Unlock()
}

type pgChannelHub struct {
	mu        sync.Mutex
	subs      map[int]*pgSub
	nextID    int
	cancel    context.CancelFunc
	wakeCh    chan struct{}
	directCh  chan pgDirectEvent
	running   bool
	listenOn  atomic.Bool
}

func (h *pgChannelHub) wake() {
	if h.wakeCh == nil {
		return
	}
	select {
	case h.wakeCh <- struct{}{}:
	default:
	}
}

// PostgresBus implements EventBus using PostgreSQL with a single shared poller per channel
// (fanning out in-memory to all local subscribers) so PostgreSQL is never spammed by multiple SSE tabs.
// When listenDSN is provided, it uses PostgreSQL LISTEN/NOTIFY for near-instant cross-process wakeup.
type PostgresBus struct {
	pool      *pgxpool.Pool
	listenDSN string

	hubMu           sync.Mutex
	hubs            map[string]*pgChannelHub
	activeListeners atomic.Int32
}

// ListenConnected reports whether at least one PostgreSQL LISTEN connection is currently healthy.
// Returns true when listenDSN is empty (pure polling mode).
func (p *PostgresBus) ListenConnected() bool {
	if p.listenDSN == "" {
		return true
	}
	return p.activeListeners.Load() > 0
}

// NewPostgresBus creates a PostgreSQL-backed EventBus using polling.
func NewPostgresBus(pool *pgxpool.Pool) *PostgresBus {
	return &PostgresBus{
		pool: pool,
		hubs: make(map[string]*pgChannelHub),
	}
}

// NewPostgresBusWithNotify creates a PostgreSQL-backed EventBus that uses LISTEN/NOTIFY
// on listenDSN (an unpooled PostgreSQL connection) for instant cross-process wakeup, with
// polling as a fallback.
func NewPostgresBusWithNotify(pool *pgxpool.Pool, listenDSN string) *PostgresBus {
	return &PostgresBus{
		pool:      pool,
		listenDSN: listenDSN,
		hubs:      make(map[string]*pgChannelHub),
	}
}

func (p *PostgresBus) PublishEvent(ctx context.Context, evt bot.Event) error {
	return p.publish(ctx, ChannelBotEvents, evt)
}

func (p *PostgresBus) SubscribeEvents(ctx context.Context) (<-chan bot.Event, func(), error) {
	return p.subscribe(ctx, ChannelBotEvents)
}

func (p *PostgresBus) PublishCommand(ctx context.Context, cmd bot.Event) error {
	return p.publish(ctx, ChannelBotCommands, cmd)
}

func (p *PostgresBus) SubscribeCommands(ctx context.Context) (<-chan bot.Event, func(), error) {
	return p.subscribe(ctx, ChannelBotCommands)
}

func (p *PostgresBus) publish(ctx context.Context, channel string, evt bot.Event) error {
	if evt.Version == 0 {
		evt.Version = 1
	}
	if evt.Timestamp.IsZero() {
		evt.Timestamp = time.Now().UTC()
	}
	payload, err := json.Marshal(evt)
	if err != nil {
		return fmt.Errorf("marshal event: %w", err)
	}
	if len(payload) <= 7500 {
		const query = `
			WITH ins AS (
				INSERT INTO bot_bus_messages (channel, payload) VALUES ($1, $2) RETURNING id
			)
			SELECT pg_notify($1, id::text || ':' || $2::text) FROM ins`
		if _, err := p.pool.Exec(ctx, query, channel, payload); err != nil {
			return fmt.Errorf("postgres publish %s: %w", channel, err)
		}
		return nil
	}
	const query = `
		WITH ins AS (
			INSERT INTO bot_bus_messages (channel, payload) VALUES ($1, $2) RETURNING id
		)
		SELECT pg_notify($1, id::text) FROM ins`
	if _, err := p.pool.Exec(ctx, query, channel, payload); err != nil {
		return fmt.Errorf("postgres publish %s: %w", channel, err)
	}
	return nil
}

func (p *PostgresBus) getHub(channel string) *pgChannelHub {
	p.hubMu.Lock()
	defer p.hubMu.Unlock()
	h, ok := p.hubs[channel]
	if !ok {
		h = &pgChannelHub{subs: make(map[int]*pgSub)}
		p.hubs[channel] = h
	}
	return h
}

func (p *PostgresBus) subscribe(ctx context.Context, channel string) (<-chan bot.Event, func(), error) {
	hub := p.getHub(channel)

	hub.mu.Lock()
	needStart := !hub.running
	hub.mu.Unlock()

	var initLastID int64
	if needStart {
		qCtx, qCancel := context.WithTimeout(ctx, 5*time.Second)
		err := p.pool.QueryRow(qCtx, `SELECT COALESCE(MAX(id), 0) FROM bot_bus_messages WHERE channel = $1`, channel).Scan(&initLastID)
		qCancel()
		if err != nil {
			return nil, nil, fmt.Errorf("postgres subscribe init %s: %w", channel, err)
		}
	}

	sub := &pgSub{
		ch:   make(chan bot.Event, 64),
		done: make(chan struct{}),
	}

	hub.mu.Lock()
	hub.nextID++
	id := hub.nextID
	hub.subs[id] = sub

	if !hub.running {
		hub.running = true
		hub.wakeCh = make(chan struct{}, 1)
		hub.directCh = make(chan pgDirectEvent, 64)
		pollCtx, cancelPoll := context.WithCancel(context.Background())
		hub.cancel = cancelPoll
		go p.pollLoop(pollCtx, channel, hub, initLastID)
		if p.listenDSN != "" {
			go p.listenLoop(pollCtx, channel, hub)
		}
	}
	hub.mu.Unlock()

	cancel := sync.OnceFunc(func() {
		hub.mu.Lock()
		existing, ok := hub.subs[id]
		if ok {
			delete(hub.subs, id)
		}
		stopHub := len(hub.subs) == 0 && hub.running
		var cancelPoll context.CancelFunc
		if stopHub {
			hub.running = false
			cancelPoll = hub.cancel
			hub.cancel = nil
		}
		hub.mu.Unlock()
		if ok {
			existing.close()
		}
		if cancelPoll != nil {
			cancelPoll()
		}
	})
	return sub.ch, cancel, nil
}

func (p *PostgresBus) listenLoop(ctx context.Context, channel string, hub *pgChannelHub) {
	listenSQL := "LISTEN " + pgx.Identifier{channel}.Sanitize()
	const (
		waitTimeout = 25 * time.Second
		pingTimeout = 5 * time.Second
	)
	setConnected := func(on bool) {
		if on {
			if hub.listenOn.CompareAndSwap(false, true) {
				p.activeListeners.Add(1)
			}
			return
		}
		if hub.listenOn.CompareAndSwap(true, false) {
			p.activeListeners.Add(-1)
		}
	}
	defer setConnected(false)

	for {
		if ctx.Err() != nil {
			return
		}
		conn, err := db.Connect(ctx, p.listenDSN)
		if err != nil {
			setConnected(false)
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
				continue
			}
		}
		if _, err := conn.Exec(ctx, listenSQL); err != nil {
			_ = conn.Close(context.Background())
			setConnected(false)
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
				continue
			}
		}
		setConnected(true)
		hub.wake()
		for {
			waitCtx, cancelWait := context.WithTimeout(ctx, waitTimeout)
			notif, err := conn.WaitForNotification(waitCtx)
			cancelWait()
			if err != nil {
				if ctx.Err() != nil {
					_ = conn.Close(context.Background())
					return
				}
				if waitCtx.Err() == context.DeadlineExceeded {
					pingCtx, cancelPing := context.WithTimeout(ctx, pingTimeout)
					pingErr := conn.Ping(pingCtx)
					cancelPing()
					if pingErr == nil {
						continue
					}
				}
				_ = conn.Close(context.Background())
				setConnected(false)
				break
			}
			// Always fetch commands in batches. A later notification must not
			// advance the cursor past commands waiting in a full channel.
			if channel == ChannelBotCommands {
				hub.wake()
				continue
			}
			if idStr, jsonStr, ok := strings.Cut(notif.Payload, ":"); ok && hub.directCh != nil {
				if id, parseErr := strconv.ParseInt(idStr, 10, 64); parseErr == nil {
					var evt bot.Event
					if jsonErr := json.Unmarshal([]byte(jsonStr), &evt); jsonErr == nil {
						select {
						case hub.directCh <- pgDirectEvent{id: id, evt: evt}:
							continue
						default:
						}
					}
				}
			}
			hub.wake()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (p *PostgresBus) pollLoop(ctx context.Context, channel string, hub *pgChannelHub, lastID int64) {
	pollInterval := func() time.Duration {
		if p.listenDSN == "" {
			return 200 * time.Millisecond
		}
		if hub.listenOn.Load() {
			return 15 * time.Second
		}
		return 1500 * time.Millisecond
	}
	timer := time.NewTimer(pollInterval())
	defer timer.Stop()

	resetTimer := func() {
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(pollInterval())
	}

	seenDirect := make(map[int64]struct{})

	snapshotSubs := func() []*pgSub {
		hub.mu.Lock()
		subs := make([]*pgSub, 0, len(hub.subs))
		for _, sub := range hub.subs {
			subs = append(subs, sub)
		}
		hub.mu.Unlock()
		return subs
	}

	dispatchBatch := func(batch []bot.Event) {
		if len(batch) == 0 {
			return
		}
		subs := snapshotSubs()
		for _, evt := range batch {
			for _, sub := range subs {
				if channel == ChannelBotCommands {
					if !sub.blockingSend(ctx, evt) && ctx.Err() != nil {
						return
					}
					continue
				}
				sub.trySend(evt)
			}
		}
	}

	fetchAndDispatch := func() {
		for {
			qCtx, qCancel := context.WithTimeout(ctx, 8*time.Second)
			rows, err := p.pool.Query(qCtx,
				`SELECT id, payload FROM bot_bus_messages WHERE channel = $1 AND id > $2 ORDER BY id ASC LIMIT 50`,
				channel, lastID,
			)
			if err != nil {
				qCancel()
				return
			}
			var batch []bot.Event
			count := 0
			nextLastID := lastID
			scanFailed := false
			for rows.Next() {
				count++
				var id int64
				var raw []byte
				if err := rows.Scan(&id, &raw); err != nil {
					scanFailed = true
					break
				}
				if id > nextLastID {
					nextLastID = id
				}
				if _, dup := seenDirect[id]; dup {
					delete(seenDirect, id)
					continue
				}
				var evt bot.Event
				if err := json.Unmarshal(raw, &evt); err != nil {
					continue
				}
				batch = append(batch, evt)
			}
			rowsErr := rows.Err()
			rows.Close()
			qCancel()

			if scanFailed || rowsErr != nil {
				return
			}
			lastID = nextLastID
			for id := range seenDirect {
				if id <= lastID {
					delete(seenDirect, id)
				}
			}
			dispatchBatch(batch)
			if count < 50 {
				return
			}
		}
	}

	for {
		select {
		case <-ctx.Done():
			return
		case direct := <-hub.directCh:
			if direct.id <= lastID {
				continue
			}
			if _, dup := seenDirect[direct.id]; dup {
				continue
			}
			// Deliver immediately without advancing lastID past potential uncommitted gaps.
			dispatchBatch([]bot.Event{direct.evt})
			if direct.id == lastID+1 {
				lastID = direct.id
				for {
					if _, ok := seenDirect[lastID+1]; !ok {
						break
					}
					lastID++
					delete(seenDirect, lastID)
				}
			} else {
				if len(seenDirect) < 4096 {
					seenDirect[direct.id] = struct{}{}
				}
				hub.wake()
			}
		case <-hub.wakeCh:
			fetchAndDispatch()
			resetTimer()
		case <-timer.C:
			fetchAndDispatch()
			resetTimer()
		}
	}
}

func (p *PostgresBus) Acquire(ctx context.Context, botID, instanceID string, ttl time.Duration) (string, bool, error) {
	if strings.TrimSpace(botID) == "" || ttl <= 0 {
		return "", false, fmt.Errorf("bot ID and positive lease TTL are required")
	}
	var nonce [16]byte
	if _, err := cryptorand.Read(nonce[:]); err != nil {
		return "", false, fmt.Errorf("generate lease token: %w", err)
	}
	token := instanceID + "-" + hex.EncodeToString(nonce[:])
	const query = `
		INSERT INTO bot_instance_leases (bot_id, instance_id, token, expires_at)
		VALUES ($1, $2, $3, NOW() + ($4::bigint * INTERVAL '1 millisecond'))
		ON CONFLICT (bot_id) DO UPDATE
		SET instance_id = EXCLUDED.instance_id,
		    token = EXCLUDED.token,
		    expires_at = EXCLUDED.expires_at
		WHERE bot_instance_leases.expires_at <= NOW()
		RETURNING token`
	var acquiredToken string
	if err := p.pool.QueryRow(ctx, query, botID, instanceID, token, ttl.Milliseconds()).Scan(&acquiredToken); err != nil {
		if err == pgx.ErrNoRows {
			return "", false, nil
		}
		return "", false, fmt.Errorf("acquire Postgres bot lease: %w", err)
	}
	return acquiredToken, true, nil
}

func (p *PostgresBus) Renew(ctx context.Context, botID, token string, ttl time.Duration) (bool, error) {
	if strings.TrimSpace(botID) == "" || strings.TrimSpace(token) == "" || ttl <= 0 {
		return false, fmt.Errorf("bot ID, lease token, and positive lease TTL are required")
	}
	tag, err := p.pool.Exec(ctx, `
		UPDATE bot_instance_leases
		SET expires_at = NOW() + ($3::bigint * INTERVAL '1 millisecond')
		WHERE bot_id = $1 AND token = $2 AND expires_at > NOW()`,
		botID, token, ttl.Milliseconds())
	if err != nil {
		return false, fmt.Errorf("renew Postgres bot lease: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

func (p *PostgresBus) Release(ctx context.Context, botID, token string) error {
	if strings.TrimSpace(botID) == "" || strings.TrimSpace(token) == "" {
		return fmt.Errorf("bot ID and lease token are required")
	}
	if _, err := p.pool.Exec(ctx, `DELETE FROM bot_instance_leases WHERE bot_id = $1 AND token = $2`, botID, token); err != nil {
		return fmt.Errorf("release Postgres bot lease: %w", err)
	}
	return nil
}
