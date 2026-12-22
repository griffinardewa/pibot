package bot

import (
	"context"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"

	"go.mau.fi/whatsmeow/types/events"

	"pibot/whatsapp/internal/config"
)

// WorkLimits is shared by all sessions on a manager. A per-bot media
// limit alone would allow thousands of simultaneous converters.
type WorkLimits struct {
	messages, media, groups, downloads chan struct{}
	heavy, pending, pendingHeavy       chan struct{}
	sessionQueue, sessionHeavyQueue    int
	backpressure, completed, panics    atomic.Uint64
	metrics                            fleetMetrics
}

func NewWorkLimits(cfg config.Config) *WorkLimits {
	positive := func(n, fallback int) int {
		if n <= 0 {
			return fallback
		}
		return n
	}
	slots := func(n, fallback int) chan struct{} {
		if n <= 0 {
			n = fallback
		}
		return make(chan struct{}, n)
	}
	return &WorkLimits{
		messages:          slots(cfg.MessageWorkers, config.DefaultMessageWorkers),
		media:             slots(cfg.MediaWorkers, config.DefaultMediaWorkers),
		groups:            slots(cfg.GroupWorkers, config.DefaultGroupWorkers),
		downloads:         slots(cfg.DownloadWorkers, config.DefaultDownloadWorkers),
		heavy:             slots(cfg.HeavyWorkers, config.DefaultHeavyWorkers),
		pending:           slots(cfg.MessageQueue, config.DefaultMessageQueue),
		pendingHeavy:      slots(cfg.HeavyQueue, config.DefaultHeavyQueue),
		sessionQueue:      positive(cfg.SessionQueue, config.DefaultSessionQueue),
		sessionHeavyQueue: positive(cfg.SessionHeavyQueue, config.DefaultSessionHeavyQueue),
	}
}

type WorkStatus struct {
	HeavyActive  int    `json:"activeHeavyMessages"`
	Downloads    int    `json:"activeDownloads"`
	Pending      int    `json:"pendingMessages"`
	PendingHeavy int    `json:"pendingHeavyMessages"`
	QueueLimit   int    `json:"messageQueueLimit"`
	HeavyLimit   int    `json:"heavyQueueLimit"`
	Backpressure uint64 `json:"backpressureWaits"`
	Completed    uint64 `json:"completedMessages"`
	Panics       uint64 `json:"messagePanics"`
}

func (w *WorkLimits) Status() WorkStatus {
	return WorkStatus{HeavyActive: len(w.heavy), Downloads: len(w.downloads), Pending: len(w.pending),
		PendingHeavy: len(w.pendingHeavy), QueueLimit: cap(w.pending), HeavyLimit: cap(w.pendingHeavy),
		Backpressure: w.backpressure.Load(), Completed: w.completed.Load(), Panics: w.panics.Load()}
}

type messageDispatchState struct {
	init         sync.Once
	ctx          context.Context
	cancel       context.CancelFunc
	fast, heavy  chan struct{}
	mu           sync.Mutex
	closed       bool
	wg           sync.WaitGroup
	tails        map[string]chan struct{}
	heavyTails   map[string]chan struct{}
	receiptTails map[string]chan struct{}
}

func (s *Service) initMessageDispatch() *messageDispatchState {
	state := &s.messageState
	state.init.Do(func() {
		ctx := s.sessionCtx
		if ctx == nil {
			ctx = context.Background()
		}
		state.ctx, state.cancel = context.WithCancel(ctx)
		state.tails = make(map[string]chan struct{})
		state.heavyTails = make(map[string]chan struct{})
		state.receiptTails = make(map[string]chan struct{})
		if s.work != nil {
			state.fast = make(chan struct{}, s.work.sessionQueue)
			state.heavy = make(chan struct{}, s.work.sessionHeavyQueue)
		}
	})
	return state
}

func (s *Service) isHeavyMessage(evt *events.Message) bool {
	text := extractText(evt.Message)
	if text == "" {
		return (hasAudioSource(evt.Message) && s.pendingAudio.has(pendingAudioKey(evt))) ||
			(isPDFDocument(unwrapMessage(evt.Message).GetDocumentMessage()) && s.pendingPDFMerge.has(pendingPDFMergeKey(evt)))
	}
	cmd, arg := parseCommand(text)
	if strings.HasPrefix(cmd, "@") && arg != "" && s.isBotMentionedOrQuoted(evt) {
		cmd, _ = parseCommand(arg)
	}
	prefix := "."
	if guard := s.currentGuard(); guard != nil {
		prefix = guard.Policy.EffectivePrefix()
	}
	spec, ok := s.lookupCommand(normalizeCommandWithPrefix(cmd, prefix))
	return ok && (spec.UsesMediaWorker || spec.Category == "Downloader" || spec.Category == "Media")
}

func (w *WorkLimits) Active() (int, int, int) {
	return len(w.messages), len(w.media), len(w.groups)
}

func takeSlot(ctx context.Context, slots chan struct{}) bool {
	select {
	case <-ctx.Done():
		return false
	case slots <- struct{}{}:
		if ctx.Err() != nil {
			<-slots
			return false
		}
		return true
	}
}

func tryTakeSlot(slots chan struct{}) bool {
	select {
	case slots <- struct{}{}:
		return true
	default:
		return false
	}
}

// The compatibility entry point handles non-chat work in tests and standalone callers.
func (s *Service) dispatchMessage(run func(context.Context)) {
	s.dispatchChatMessageLane("", false, false, true, run)
}

// tryDispatchChatMessage admits a message without blocking the whatsmeow event loop.
// Fast commands, heavy downloads, and receipts use independent per-chat ordering lanes.
func (s *Service) tryDispatchChatMessage(chat string, heavy, receipt bool, run func(context.Context)) bool {
	return s.dispatchChatMessageLane(chat, heavy, receipt, false, run)
}

// Bound work before spawning, then queue each conversation in arrival order. A busy bot
// can fill only its own small quota; heavy work cannot consume the normal-message workers.
func (s *Service) dispatchChatMessage(chat string, heavy bool, run func(context.Context)) {
	s.dispatchChatMessageLane(chat, heavy, false, true, run)
}

func (s *Service) dispatchChatMessageLane(chat string, heavy, receipt, block bool, run func(context.Context)) bool {
	state := s.initMessageDispatch()
	ctx := state.ctx
	var local, pending, active chan struct{}
	if s.work != nil {
		local, pending, active = state.fast, s.work.pending, s.work.messages
		if heavy {
			local, pending, active = state.heavy, s.work.pendingHeavy, s.work.heavy
		}
		if len(local) == cap(local) || len(pending) == cap(pending) {
			s.work.backpressure.Add(1)
		}
		if block {
			if !takeSlot(ctx, local) {
				return false
			}
			if !takeSlot(ctx, pending) {
				<-local
				return false
			}
		} else {
			if !tryTakeSlot(local) {
				if s.log != nil {
					s.log.Warnf("Dropping event for chat %s: session queue full (heavy=%v receipt=%v)", chat, heavy, receipt)
				}
				return false
			}
			if !tryTakeSlot(pending) {
				<-local
				if s.log != nil {
					s.log.Warnf("Dropping event for chat %s: global pending queue full (heavy=%v receipt=%v)", chat, heavy, receipt)
				}
				return false
			}
		}
	}
	release := func() {
		if local != nil {
			<-pending
			<-local
		}
	}
	state.mu.Lock()
	if state.closed || ctx.Err() != nil {
		state.mu.Unlock()
		release()
		return false
	}
	var tailMap map[string]chan struct{}
	switch {
	case receipt:
		tailMap = state.receiptTails
	case heavy:
		tailMap = state.heavyTails
	default:
		tailMap = state.tails
	}
	var previous, done chan struct{}
	if chat != "" {
		previous = tailMap[chat]
		done = make(chan struct{})
		tailMap[chat] = done
	}
	state.wg.Add(1)
	state.mu.Unlock()
	go func() {
		defer state.wg.Done()
		defer release()
		if done != nil {
			defer func() {
				state.mu.Lock()
				close(done)
				if tailMap[chat] == done {
					delete(tailMap, chat)
				}
				state.mu.Unlock()
			}()
		}
		if previous != nil {
			select {
			case <-ctx.Done():
				return
			case <-previous:
			}
		}
		if s.ready != nil {
			select {
			case <-ctx.Done():
				return
			case <-s.ready:
			}
		}
		if ctx.Err() != nil {
			return
		}
		if active != nil {
			if !takeSlot(ctx, active) {
				return
			}
			defer func() { <-active }()
		}
		defer func() {
			if recovered := recover(); recovered != nil {
				if s.work != nil {
					s.work.panics.Add(1)
				}
				if s.log != nil {
					s.log.Errorf("Message worker recovered panic: %v\n%s", recovered, debug.Stack())
				}
			} else if s.work != nil {
				s.work.completed.Add(1)
			}
		}()
		run(ctx)
	}()
	return true
}

func (s *Service) stopMessageDispatch(ctx context.Context) {
	state := s.initMessageDispatch()
	state.mu.Lock()
	state.closed = true
	state.cancel()
	state.mu.Unlock()
	done := make(chan struct{})
	go func() { state.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
}
