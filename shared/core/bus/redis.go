package bus

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	"pibot/shared/core/bot"
)

var (
	renewScript = redis.NewScript(`
		if redis.call("GET", KEYS[1]) == ARGV[1] then
			return redis.call("PEXPIRE", KEYS[1], ARGV[2])
		end
		return 0
	`)
	releaseScript = redis.NewScript(`
		if redis.call("GET", KEYS[1]) == ARGV[1] then
			return redis.call("DEL", KEYS[1])
		end
		return 0
	`)
)

type redisSub struct {
	mu     sync.RWMutex
	ch     chan bot.Event
	done   chan struct{}
	closed bool
}

func (s *redisSub) send(ctx context.Context, evt bot.Event, block bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return
	}
	if !block {
		select {
		case s.ch <- evt:
		default:
		}
		return
	}
	select {
	case s.ch <- evt:
	case <-s.done:
	case <-ctx.Done():
	}
}

func (s *redisSub) close() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.done)
		close(s.ch)
	}
	s.mu.Unlock()
}

type redisChannelHub struct {
	mu      sync.Mutex
	subs    map[int]*redisSub
	nextID  int
	running bool
	cancel  context.CancelFunc
}

// RedisBus implements EventBus and LeaseManager using Redis Pub/Sub and fenced keys.
// Subscriptions are multiplexed per channel with automatic reconnect.
type RedisBus struct {
	client *redis.Client
	seq    atomic.Uint64

	hubMu sync.Mutex
	hubs  map[string]*redisChannelHub
}

// NewRedisBus creates a Redis-backed EventBus and LeaseManager.
func NewRedisBus(client *redis.Client) *RedisBus {
	return &RedisBus{
		client: client,
		hubs:   make(map[string]*redisChannelHub),
	}
}

// NewRedisClient creates a Redis client from REDIS_URL (supporting rediss:// TLS for Upstash)
// or falls back to REDIS_ADDR + REDIS_PASSWORD with explicit timeouts and pooling.
func NewRedisClient(redisURL, addr, password string) (*redis.Client, error) {
	if redisURL != "" {
		opts, err := redis.ParseURL(redisURL)
		if err != nil {
			return nil, fmt.Errorf("parse REDIS_URL: %w", err)
		}
		applyRedisDefaults(opts)
		return redis.NewClient(opts), nil
	}
	opts := &redis.Options{
		Addr:     addr,
		Password: password,
	}
	applyRedisDefaults(opts)
	return redis.NewClient(opts), nil
}

func applyRedisDefaults(opts *redis.Options) {
	opts.ContextTimeoutEnabled = true
	if opts.DialTimeout == 0 {
		opts.DialTimeout = 5 * time.Second
	}
	if opts.ReadTimeout == 0 {
		opts.ReadTimeout = 5 * time.Second
	}
	if opts.WriteTimeout == 0 {
		opts.WriteTimeout = 5 * time.Second
	}
	if opts.PoolTimeout == 0 {
		opts.PoolTimeout = 5 * time.Second
	}
	if opts.MinIdleConns == 0 {
		opts.MinIdleConns = 2
	}
}

func (r *RedisBus) PublishEvent(ctx context.Context, evt bot.Event) error {
	return r.publish(ctx, ChannelBotEvents, evt)
}

func (r *RedisBus) SubscribeEvents(ctx context.Context) (<-chan bot.Event, func(), error) {
	return r.subscribe(ctx, ChannelBotEvents)
}

func (r *RedisBus) PublishCommand(ctx context.Context, cmd bot.Event) error {
	return r.publish(ctx, ChannelBotCommands, cmd)
}

func (r *RedisBus) SubscribeCommands(ctx context.Context) (<-chan bot.Event, func(), error) {
	return r.subscribe(ctx, ChannelBotCommands)
}

func (r *RedisBus) publish(ctx context.Context, channel string, evt bot.Event) error {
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
	if err := r.client.Publish(ctx, channel, payload).Err(); err != nil {
		return fmt.Errorf("redis publish %s: %w", channel, err)
	}
	return nil
}

func (r *RedisBus) getHub(channel string) *redisChannelHub {
	r.hubMu.Lock()
	defer r.hubMu.Unlock()
	if r.hubs == nil {
		r.hubs = make(map[string]*redisChannelHub)
	}
	h, ok := r.hubs[channel]
	if !ok {
		h = &redisChannelHub{subs: make(map[int]*redisSub)}
		r.hubs[channel] = h
	}
	return h
}

func (r *RedisBus) subscribe(ctx context.Context, channel string) (<-chan bot.Event, func(), error) {
	hub := r.getHub(channel)

	hub.mu.Lock()
	needStart := !hub.running
	hub.mu.Unlock()

	var initialSub *redis.PubSub
	if needStart {
		sub := r.client.Subscribe(ctx, channel)
		if _, err := sub.Receive(ctx); err != nil {
			_ = sub.Close()
			return nil, nil, fmt.Errorf("redis subscribe %s: %w", channel, err)
		}
		initialSub = sub
	}

	s := &redisSub{
		ch:   make(chan bot.Event, 64),
		done: make(chan struct{}),
	}

	hub.mu.Lock()
	hub.nextID++
	id := hub.nextID
	hub.subs[id] = s
	if !hub.running {
		hub.running = true
		subCtx, cancelSub := context.WithCancel(context.Background())
		hub.cancel = cancelSub
		go r.subLoop(subCtx, channel, hub, initialSub)
		initialSub = nil
	}
	hub.mu.Unlock()
	if initialSub != nil {
		_ = initialSub.Close()
	}

	cancel := sync.OnceFunc(func() {
		hub.mu.Lock()
		existing, ok := hub.subs[id]
		if ok {
			delete(hub.subs, id)
		}
		var cancelSub context.CancelFunc
		if len(hub.subs) == 0 && hub.running {
			hub.running = false
			cancelSub = hub.cancel
			hub.cancel = nil
		}
		hub.mu.Unlock()
		if ok {
			existing.close()
		}
		if cancelSub != nil {
			cancelSub()
		}
	})
	return s.ch, cancel, nil
}

func (r *RedisBus) subLoop(ctx context.Context, channel string, hub *redisChannelHub, sub *redis.PubSub) {
	backoff := 500 * time.Millisecond
	block := channel == ChannelBotCommands
	for {
		if ctx.Err() != nil {
			if sub != nil {
				_ = sub.Close()
			}
			return
		}
		if sub == nil {
			next := r.client.Subscribe(ctx, channel)
			if _, err := next.Receive(ctx); err != nil {
				_ = next.Close()
				select {
				case <-ctx.Done():
					return
				case <-time.After(backoff):
				}
				backoff = min(backoff*2, 10*time.Second)
				continue
			}
			sub = next
			backoff = 500 * time.Millisecond
		}
		ch := sub.Channel()
		func() {
			defer func() {
				_ = sub.Close()
				sub = nil
			}()
			for {
				select {
				case <-ctx.Done():
					return
				case msg, ok := <-ch:
					if !ok {
						return
					}
					var evt bot.Event
					if err := json.Unmarshal([]byte(msg.Payload), &evt); err != nil {
						continue
					}
					hub.mu.Lock()
					subs := make([]*redisSub, 0, len(hub.subs))
					for _, s := range hub.subs {
						subs = append(subs, s)
					}
					hub.mu.Unlock()
					for _, s := range subs {
						s.send(ctx, evt, block)
					}
				}
			}
		}()
		if ctx.Err() != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 10*time.Second)
	}
}

func (r *RedisBus) Acquire(ctx context.Context, botID, instanceID string, ttl time.Duration) (string, bool, error) {
	token := fmt.Sprintf("%s-%d-%d", instanceID, time.Now().UnixNano(), r.seq.Add(1))
	ok, err := r.client.SetNX(ctx, leaseKey(botID), token, ttl).Result()
	if err != nil {
		return "", false, fmt.Errorf("acquire lease: %w", err)
	}
	if !ok {
		return "", false, nil
	}
	return token, true, nil
}

func (r *RedisBus) Renew(ctx context.Context, botID, token string, ttl time.Duration) (bool, error) {
	res, err := renewScript.Run(ctx, r.client, []string{leaseKey(botID)}, token, ttl.Milliseconds()).Int()
	if err != nil {
		return false, fmt.Errorf("renew lease: %w", err)
	}
	return res == 1, nil
}

func (r *RedisBus) Release(ctx context.Context, botID, token string) error {
	if err := releaseScript.Run(ctx, r.client, []string{leaseKey(botID)}, token).Err(); err != nil {
		return fmt.Errorf("release lease: %w", err)
	}
	return nil
}

func leaseKey(botID string) string {
	return "pibot:lease:bot:" + botID
}
