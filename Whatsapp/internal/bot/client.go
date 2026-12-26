package bot

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mdp/qrterminal/v3"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"

	"pibot/shared/core/business"
	"pibot/shared/core/control"
	coreguard "pibot/shared/core/guard"
	"pibot/shared/core/messaging"
	coresettings "pibot/shared/core/settings"
	"pibot/shared/core/tenant"
	"pibot/whatsapp/internal/config"
	"pibot/whatsapp/internal/pipeline"
)

// Service wraps the whatsmeow client and bot lifecycle for a single isolated bot_id.
type Service struct {
	sessionCtx        context.Context
	work              *WorkLimits
	messageState      messageDispatchState
	ready             chan struct{}
	readyOnce         sync.Once
	metricDeviceJID   string // written before releasing the ready gate
	client            *whatsmeow.Client
	messageSender     messageSender
	messageStore      *messaging.Store
	businessStore     *business.Store
	bizCacheMu        sync.Mutex
	bizProfileCache   business.Profile
	bizProfileAt      time.Time
	bizProfileOK      bool
	bizFAQsCache      []business.FAQRule
	bizFAQsAt         time.Time
	bizFAQsOK         bool
	messageLease      func(context.Context) bool
	messageLeaseToken string
	queueMu           sync.Mutex
	groupActionMu     sync.Mutex
	queueNextSend     time.Time
	queueLimiter      *coreguard.RateLimiter
	queueSettingsMu   sync.Mutex
	queueSettings     messaging.QueueSettings
	queueSettingsAt   time.Time
	queueSettingsOK   bool
	cfg               config.Config
	log               waLog.Logger
	tenantID          string
	botID             string
	guardMu           sync.RWMutex
	guard             *pipeline.Guard
	runtimeRulesMu    sync.Mutex
	runtimeRules      tenant.RuntimeRules
	runtimeRulesAt    time.Time
	runtimeRulesValid bool
	globalSettings    *coresettings.Manager
	controlSvc        *control.Service
	onPaired          func(types.JID)
	onDisconnected    func(reason string)
	onNetworkLost     func()
	pendingAudio      pendingAddAudioStore
	pendingPDFMerge   pendingPDFMergeStore
	pendingPDFDelete  pendingPDFDeleteStore
	albumCache        albumImageCache
	resiCache         resiTrackCache
	mediaPoolMu       sync.Mutex
	mediaPool         *mediaWorkerPool
	downloadGuardMu   sync.Mutex
	downloadGuard     *downloadGuard
	cooldownMu        sync.Mutex
	cooldown          *CooldownLimiter
	commandOnce       sync.Once
	commands          []FeatureSpec
	commandIndex      map[string]int
	groupMu           sync.RWMutex
	groupReloadMu     sync.Mutex
	groupCache        map[string]tenant.BotGroup
	groupCacheAt      time.Time
	groupReloadAt     time.Time
	groupDiscoveryAt  time.Time
	groupRepo         tenant.Repository
	groupInfoMu       sync.RWMutex
	groupInfoCache    map[string]cachedGroupParticipants
	groupInfoInflight map[string]chan struct{}
	autoReplyMu       sync.RWMutex
	autoReplyCache    map[string]cachedGroupAutoReplies
	replyWaitMu       sync.Mutex
	replyWaiters      map[string]chan replyJobResult
	modMu             sync.Mutex
	spamHits          map[string][]time.Time
	spamCleanupAt     time.Time
	warnCounts        map[string]int
	bootAt            time.Time
	syncingOffline    atomic.Bool
	syncingGroups     atomic.Bool
	avatarMu          sync.RWMutex
	avatarFetchMu     sync.Mutex
	avatarCache       *CachedAvatar
	prot              protectionState
	metrics           metricsBuffer
}

// New initializes the SQLite session store and creates a WhatsApp client.
func New(ctx context.Context, cfg config.Config) (*Service, error) {
	if !sqliteDriverEnabled {
		return nil, fmt.Errorf("mode SQLite memerlukan build dengan -tags sqlite (atau isi DATABASE_URL untuk PostgreSQL)")
	}
	dbLog := waLog.Stdout("Database", cfg.LogLevel, true)
	dsn := fmt.Sprintf(
		"file:%s?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)",
		cfg.DBPath,
	)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite db: %w", err)
	}
	// SQLite handles concurrent goroutines best with a single open connection in the pool.
	db.SetMaxOpenConns(1)

	container := sqlstore.NewWithDB(db, "sqlite", dbLog)
	if err := container.Upgrade(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("upgrade session store: %w", err)
	}

	deviceStore, err := container.GetFirstDevice(ctx)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("get device store: %w", err)
	}

	clientLog := waLog.Stdout("Client", cfg.LogLevel, true)
	client := whatsmeow.NewClient(deviceStore, clientLog)

	svc := &Service{
		client:     client,
		sessionCtx: ctx,
		cfg:        cfg,
		log:        waLog.Stdout("Bot", cfg.LogLevel, true),
		bootAt:     time.Now(),
	}
	client.AddEventHandler(svc.handleEvent)
	return svc, nil
}

// NewManaged creates an isolated Service for a specific tenant/bot using a shared device store.
func NewManaged(
	ctx context.Context, work *WorkLimits,
	cfg config.Config,
	deviceStore *store.Device,
	b tenant.Bot,
	policy tenant.AccessPolicy,
	controlSvc *control.Service,
	onPaired func(types.JID),
	onDisconnected func(reason string),
) *Service {
	clientLog := waLog.Stdout("Client-"+b.ID, cfg.LogLevel, true)
	client := whatsmeow.NewClient(deviceStore, clientLog)
	// The manager limits and retries initial dials. Let whatsmeow handle
	// subsequent disconnects after a successful dial.
	client.InitialAutoReconnect = false
	client.EnableAutoReconnect = false
	guard := &pipeline.Guard{Bot: b, Policy: policy}

	svc := &Service{
		client:     client,
		sessionCtx: ctx, work: work,
		ready:          make(chan struct{}),
		cfg:            cfg,
		log:            waLog.Stdout("Bot-"+b.ID, cfg.LogLevel, true),
		tenantID:       b.TenantID,
		botID:          b.ID,
		guard:          guard,
		controlSvc:     controlSvc,
		onPaired:       onPaired,
		onDisconnected: onDisconnected,
		bootAt:         time.Now(),
	}
	client.AddEventHandler(svc.handleEvent)
	return svc
}

// MarkReady authorizes messages only after the session manager has verified its device binding.
func (s *Service) MarkReady(deviceJID string) {
	if s.ready != nil {
		s.readyOnce.Do(func() {
			s.metricDeviceJID = deviceJID
			close(s.ready)
			go s.SyncGroups(s.sessionCtx)
		})
	}
}

func (s *Service) WaitReady(ctx context.Context) bool {
	if s.ready == nil {
		return true
	}
	select {
	case <-ctx.Done():
		return false
	case <-s.ready:
		return true
	}
}

// Installed before dialing; managed reconnects always go through the shared manager limit.
func (s *Service) SetNetworkLostHandler(fn func()) { s.onNetworkLost = fn }

func (s *Service) sessionReady() bool {
	if s.ready == nil {
		return true
	}
	select {
	case <-s.ready:
		return true
	default:
		return false
	}
}

// Client returns the underlying whatsmeow client.
func (s *Service) Client() *whatsmeow.Client {
	return s.client
}

// SetGroupRepository injects the tenant repository used for group discovery and moderation policy cache.
func (s *Service) SetGroupRepository(repo tenant.Repository) {
	s.groupRepo = repo
}

// ReloadPolicy updates the active access policy for this bot without restarting its session.
func (s *Service) ReloadPolicy(b tenant.Bot, policy tenant.AccessPolicy) {
	s.guardMu.Lock()
	s.guard = &pipeline.Guard{Bot: b, Policy: policy}
	s.guardMu.Unlock()
	s.runtimeRulesMu.Lock()
	s.runtimeRulesAt = time.Time{}
	s.runtimeRulesMu.Unlock()
}

func (s *Service) PolicyRevision() time.Time {
	if guard := s.currentGuard(); guard != nil {
		return guard.Policy.UpdatedAt
	}
	return time.Time{}
}

func (s *Service) PolicyNeedsRefresh(b tenant.Bot) bool {
	g := s.currentGuard()
	return g == nil || g.Bot.PowerLevel != b.PowerLevel || g.Bot.Pool != b.Pool || !g.Bot.UpdatedAt.Equal(b.UpdatedAt)
}

func (s *Service) currentGuard() *pipeline.Guard {
	s.guardMu.RLock()
	defer s.guardMu.RUnlock()
	return s.guard
}

// Start connects to WhatsApp, handling QR pairing if no session exists yet.
func (s *Service) Start(ctx context.Context) error {
	if s.client.Store.ID == nil {
		qrChan, err := s.client.GetQRChannel(ctx)
		if err != nil {
			return fmt.Errorf("get QR channel: %w", err)
		}
		if err := s.client.Connect(); err != nil {
			return fmt.Errorf("connect for QR pairing: %w", err)
		}
		for evt := range qrChan {
			if evt.Event == "code" {
				s.log.Infof("Scan QR code with WhatsApp:")
				qrterminal.GenerateHalfBlock(evt.Code, qrterminal.L, os.Stdout)
			} else {
				s.log.Infof("Login event: %s", evt.Event)
			}
		}
		return nil
	}

	if err := s.client.Connect(); err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	return nil
}

// Stop drains active media workers, sets offline presence, and disconnects cleanly.
func (s *Service) Stop(ctx context.Context) {
	// Managed sockets must stop before draining workers and saving device state.
	if s.work != nil && s.client != nil {
		s.client.Disconnect()
	}
	s.stopMessageDispatch(ctx)
	if s.client != nil && (s.client.Store == nil || s.client.Store.ID == nil) {
		// Unpaired sessions have no presence, metrics, or media workers to flush.
		s.client.Disconnect()
		return
	}
	s.flushMetrics(ctx)
	if err := s.getMediaPool().Drain(ctx); err != nil && s.log != nil {
		s.log.Warnf("Media pool drain timed out: %v", err)
	}
	if s.work == nil && s.client != nil && s.client.IsConnected() {
		presCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		_ = s.client.SendPresence(presCtx, types.PresenceUnavailable)
		cancel()
	}
	if s.client != nil {
		s.client.Disconnect()
	}
}

func (s *Service) handleEvent(rawEvt any) {
	switch evt := rawEvt.(type) {
	case *events.PairSuccess:
		s.log.Infof("WhatsApp pairing succeeded")
		if s.onPaired != nil {
			jid := evt.ID
			go s.onPaired(jid)
		}
	case *events.Connected:
		s.syncingOffline.Store(false)
		s.log.Infof("WhatsApp connection established")
		s.onConnected()
	case *events.Disconnected:
		s.syncingOffline.Store(false)
		s.log.Warnf("Disconnected from WhatsApp")
		if s.onNetworkLost != nil {
			s.onNetworkLost()
		}
	case *events.LoggedOut:
		s.syncingOffline.Store(false)
		s.InvalidateAvatar()
		s.log.Warnf("Logged out from WhatsApp: %s", evt.Reason.String())
		if s.onDisconnected != nil {
			s.onDisconnected("logged_out: " + evt.Reason.String())
		}
	case *events.ClientOutdated:
		s.syncingOffline.Store(false)
		s.log.Errorf("WhatsApp client outdated (405); update whatsmeow dependency")
		if s.onDisconnected != nil {
			s.onDisconnected("client_outdated")
		}
	case *events.TemporaryBan:
		s.syncingOffline.Store(false)
		s.log.Errorf("WhatsApp temporary ban: %s", evt.String())
		if s.onDisconnected != nil {
			s.onDisconnected("temporary_ban: " + evt.String())
		}
	case *events.ConnectFailure:
		s.syncingOffline.Store(false)
		s.log.Errorf("WhatsApp connect failure: %s (%s)", evt.Reason.String(), evt.Message)
		if s.onDisconnected != nil {
			s.onDisconnected("connect_failure: " + evt.Reason.String())
		}
	case *events.StreamReplaced:
		s.log.Warnf("WhatsApp stream replaced by another connection")
		if s.onDisconnected != nil {
			s.onDisconnected("stream_replaced")
		}
	case *events.OfflineSyncPreview:
		if evt.Total > 0 {
			s.syncingOffline.Store(true)
			s.log.Infof("Receiving %d offline backlog events (skipping stale messages)", evt.Total)
		}
	case *events.OfflineSyncCompleted:
		s.syncingOffline.Store(false)
		s.log.Infof("Offline sync completed; live response ready")
	case *events.GroupInfo:
		if s.sessionReady() {
			go s.handleGroupInfoEvent(evt)
		}
	case *events.JoinedGroup:
		if s.sessionReady() {
			go s.handleJoinedGroupEvent(evt)
		}
	case *events.Picture:
		if s.sessionReady() && s.client != nil && s.client.Store != nil && s.client.Store.ID != nil {
			if evt.JID.ToNonAD() == s.client.Store.ID.ToNonAD() {
				s.InvalidateAvatar()
			}
		}
	case *events.Message:
		s.log.Debugf("Received WhatsApp message event")
		s.tryDispatchChatMessage(evt.Info.Chat.String(), s.isHeavyMessage(evt), false, func(ctx context.Context) { s.onMessage(ctx, evt) })
	case *events.Receipt:
		if s.messageStore != nil {
			s.tryDispatchChatMessage(evt.Chat.String(), false, true, func(ctx context.Context) { s.handleMessageReceipt(ctx, evt) })
		}
	}
}

func (s *Service) onConnected() {
	if s.onPaired != nil && s.client.Store.ID != nil {
		jid := *s.client.Store.ID
		go s.onPaired(jid)
	}
	go func() {
		ctx, cancel := context.WithTimeout(s.sessionCtx, 3*time.Second)
		defer cancel()
		if s.ready != nil {
			select {
			case <-ctx.Done():
				return
			case <-s.ready:
			}
		}
		if err := s.client.SendPresence(ctx, types.PresenceAvailable); err != nil {
			s.log.Warnf("Failed to set online presence: %v", err)
		}
	}()
	if s.ready == nil {
		go s.SyncGroups(s.sessionCtx)
	}
}

// SetGlobalSettings attaches a cached global settings manager for live maintenance and kill-switch enforcement.
func (s *Service) SetGlobalSettings(m *coresettings.Manager) {
	s.globalSettings = m
}
