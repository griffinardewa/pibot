package router

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	coreguard "pibot/shared/core/guard"
	coresettings "pibot/shared/core/settings"
)

// Sender delivers text or photo responses back to Telegram via gateway.
type Sender interface {
	SendMessage(ctx context.Context, chatID int64, text string) error
	SendPhoto(ctx context.Context, chatID int64, pngBytes []byte, caption string) error
}

// CommandHandler executes normalized Telegram control commands.
type CommandHandler interface {
	OnStart(ctx context.Context, chatID, userID int64, username, token string)
	OnBots(ctx context.Context, chatID, userID int64)
	OnPair(ctx context.Context, chatID, userID int64, botID string)
	OnAllow(ctx context.Context, chatID, userID int64, botID, phone string)
	OnUnallow(ctx context.Context, chatID, userID int64, botID, phone string)
	OnSensitiveRequest(ctx context.Context, chatID, userID int64, action, botID string)
	OnConfirm(ctx context.Context, chatID, userID int64, action, botID string)
	OnCommand(ctx context.Context, chatID, userID int64, cmd string, args []string)
	OnRateLimited(ctx context.Context, chatID int64)
	OnUnknown(ctx context.Context, chatID, userID int64)
}

// Router maps incoming Telegram messages to control handlers with per-user rate limiting.
type Router struct {
	handler CommandHandler

	mu             sync.Mutex
	buckets        map[int64][]time.Time
	maxPerMin      int
	bans           *coreguard.BanRegistry
	globalSettings *coresettings.Manager
	lifecycle      sync.Mutex
	wg             sync.WaitGroup
	closed         bool
	nextCleanup    time.Time
}

// New creates a Router with a per-user rate limit (default 20 commands/minute).
func New(handler CommandHandler, maxPerMin int) *Router {
	if maxPerMin <= 0 {
		maxPerMin = 20
	}
	return &Router{
		handler:   handler,
		buckets:   make(map[int64][]time.Time),
		maxPerMin: maxPerMin,
		bans:      coreguard.NewBanRegistry(),
	}
}

// SetBanRegistry attaches a shared BanRegistry to the router.
func (r *Router) SetBanRegistry(b *coreguard.BanRegistry) {
	if b != nil {
		r.bans = b
	}
}

// SetGlobalSettings attaches a cached global settings manager for live maintenance enforcement.
func (r *Router) SetGlobalSettings(m *coresettings.Manager) {
	r.globalSettings = m
}

// Dispatch parses a Telegram command and enforces per-user rate limiting.
func (r *Router) Dispatch(ctx context.Context, chatID, userID int64, username, text string) {
	r.lifecycle.Lock()
	if r.closed || ctx.Err() != nil {
		r.lifecycle.Unlock()
		return
	}
	r.wg.Add(1)
	r.lifecycle.Unlock()
	defer r.wg.Done()

	if r.bans != nil {
		if banned, _, _ := r.bans.IsBanned(strconv.FormatInt(userID, 10)); banned {
			return
		}
	}

	if !r.allow(userID, time.Now()) {
		r.handler.OnRateLimited(ctx, chatID)
		return
	}

	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 {
		return
	}
	cmd, _, _ := strings.Cut(strings.ToLower(fields[0]), "@")
	args := fields[1:]

	if r.globalSettings != nil {
		if active, message := r.globalSettings.IsMaintenance("telegram"); active {
			switch cmd {
			case "/health", "/sys":
				// Allow read-only diagnostics during maintenance.
			default:
				r.notice(ctx, chatID, message)
				return
			}
		}
	}

	if r.globalSettings.BlockedDomain(text) {
		r.notice(ctx, chatID, "⛔ Link tersebut tidak diizinkan.")
		return
	}
	if r.globalSettings.IsFeatureDisabled(strings.TrimPrefix(cmd, "/")) {
		r.notice(ctx, chatID, "⏸️ Perintah ini sedang dinonaktifkan sementara.")
		return
	}
	if !strings.HasPrefix(cmd, "/") {
		if tih, ok := r.handler.(TextInputHandler); ok {
			if tih.HandlePendingInput(ctx, chatID, userID, strings.TrimSpace(text)) {
				return
			}
		}
		if reply := r.globalSettings.MatchReply(text); reply != "" {
			r.notice(ctx, chatID, reply)
			return
		}
	}
	switch cmd {
	case "/start":
		tok := ""
		if len(args) > 0 {
			tok = args[0]
		}
		r.handler.OnStart(ctx, chatID, userID, username, tok)
	case "/help":
		r.handler.OnCommand(ctx, chatID, userID, "/help", args)
	case "/bots":
		r.handler.OnBots(ctx, chatID, userID)
	case "/pair":
		botID := ""
		if len(args) > 0 {
			botID = args[0]
		}
		r.handler.OnPair(ctx, chatID, userID, botID)
	case "/allow":
		if len(args) >= 2 {
			r.handler.OnAllow(ctx, chatID, userID, args[0], args[1])
			return
		}
		r.handler.OnCommand(ctx, chatID, userID, "/allow", args)
	case "/unallow":
		if len(args) >= 2 {
			r.handler.OnUnallow(ctx, chatID, userID, args[0], args[1])
			return
		}
		r.handler.OnCommand(ctx, chatID, userID, "/unallow", args)
	case "/logout":
		botID := ""
		if len(args) > 0 {
			botID = args[0]
		}
		r.handler.OnSensitiveRequest(ctx, chatID, userID, "logout", botID)
	case "/delete":
		botID := ""
		if len(args) > 0 {
			botID = args[0]
		}
		r.handler.OnSensitiveRequest(ctx, chatID, userID, "delete", botID)
	case "/confirm":
		if len(args) >= 2 {
			r.handler.OnConfirm(ctx, chatID, userID, strings.ToLower(args[0]), args[1])
			return
		}
		r.notice(ctx, chatID, "ℹ️ Format: `/confirm <logout|delete> <id_bot>`")
	case "/use", "/newbot", "/status", "/sys", "/health", "/quota", "/ban", "/unban", "/setpack", "/analytics", "/startbot", "/pause", "/restart",
		"/owneradd", "/ownerdel",
		"/groups", "/syncgroups", "/groupadd", "/groupdel", "/groupon", "/groupoff",
		"/groupmode", "/groupguard", "/leavegroup",
		"/features", "/feature", "/setprefix", "/scope", "/public", "/maintenance", "/inbox", "/lapor", "/tiket":
		r.handler.OnCommand(ctx, chatID, userID, cmd, args)
	default:
		r.handler.OnUnknown(ctx, chatID, userID)
	}
}

// TextInputHandler is optionally implemented by handlers that capture plain-text replies
// during a guided wizard step (e.g., typing a bot name after tapping "Buat Bot").
type TextInputHandler interface {
	HandlePendingInput(ctx context.Context, chatID, userID int64, text string) bool
}

// CallbackHandler is optionally implemented by handlers that support inline keyboard button taps.
type CallbackHandler interface {
	OnCallback(ctx context.Context, chatID, userID, messageID int64, callbackID, username, data string)
}

// DispatchCallback routes an inline keyboard button tap with rate limiting.
func (r *Router) DispatchCallback(ctx context.Context, chatID, userID, messageID int64, callbackID, username, data string) {
	r.lifecycle.Lock()
	if r.closed || ctx.Err() != nil {
		r.lifecycle.Unlock()
		return
	}
	r.wg.Add(1)
	r.lifecycle.Unlock()
	defer r.wg.Done()

	if r.bans != nil {
		if banned, _, _ := r.bans.IsBanned(strconv.FormatInt(userID, 10)); banned {
			return
		}
	}
	if !r.allow(userID, time.Now()) {
		r.handler.OnRateLimited(ctx, chatID)
		return
	}
	if cb, ok := r.handler.(CallbackHandler); ok {
		cb.OnCallback(ctx, chatID, userID, messageID, callbackID, username, data)
	}
}

func (r *Router) notice(ctx context.Context, chatID int64, message string) {
	if h, ok := r.handler.(interface {
		OnNotice(context.Context, int64, string)
	}); ok {
		h.OnNotice(ctx, chatID, message)
		return
	}
	r.handler.OnRateLimited(ctx, chatID)
}

func (r *Router) allow(userID int64, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	cutoff := now.Add(-1 * time.Minute)
	if !now.Before(r.nextCleanup) {
		r.nextCleanup = now.Add(time.Minute)
		for id, hits := range r.buckets {
			if len(hits) == 0 || !hits[len(hits)-1].After(cutoff) {
				delete(r.buckets, id)
			}
		}
	}
	hits := r.buckets[userID]
	kept := hits[:0]
	for _, ts := range hits {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	limit := r.maxPerMin
	if configured := r.globalSettings.Snapshot().FeatureFlags.RateLimitPerMin; configured > 0 {
		limit = configured
	}
	if len(kept) >= limit {
		r.buckets[userID] = kept
		return false
	}
	kept = append(kept, now)
	r.buckets[userID] = kept
	return true
}

// Drain stops accepting new commands and waits until in-flight dispatches complete.
func (r *Router) Drain(ctx context.Context) error {
	r.lifecycle.Lock()
	r.closed = true
	r.lifecycle.Unlock()
	done := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
