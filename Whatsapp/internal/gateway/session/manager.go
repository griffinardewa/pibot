package session

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	signalLogger "go.mau.fi/libsignal/logger"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"

	coreanalytics "pibot/shared/core/analytics"
	sharedbot "pibot/shared/core/bot"
	"pibot/shared/core/bus"
	"pibot/shared/core/business"
	"pibot/shared/core/control"
	coreguard "pibot/shared/core/guard"
	"pibot/shared/core/messaging"
	coresettings "pibot/shared/core/settings"
	"pibot/shared/core/tenant"
	wabot "pibot/whatsapp/internal/bot"
	"pibot/whatsapp/internal/config"
)

// Keep leases alive through short database or network interruptions while
// still expiring abandoned sessions promptly enough for another instance.
const defaultLeaseTTL = 90 * time.Second

func init() {
	// libsignal v0.2.3 lazily initializes its global logger without a lock.
	// Do the first access before any pairing or resume workers can run.
	signalLogger.Debug("initializing WhatsApp session manager")
}

type managedSession struct {
	ctx                context.Context
	pairing            atomic.Bool
	connected          bool         // guarded by lockBot
	deviceJID          atomic.Value // string, set before connecting or after pairing
	reconnectWake      chan struct{}
	socketReady        chan struct{}
	renewAt, expiresAt time.Time // owned by renewLoop after registration
	botID              string
	tenantID           string
	leaseToken         string
	svc                *wabot.Service
	cachedStore        atomic.Pointer[CachedStore]
	cancel             context.CancelFunc
	processingMessages atomic.Bool
}

func (ms *managedSession) deviceID() string {
	id, _ := ms.deviceJID.Load().(string)
	return id
}

// Manager coordinates multiple isolated WhatsApp sessions on this instance,
// enforcing one-active-session-per-bot via LeaseManager.
type Manager struct {
	messageStore   *messaging.Store
	businessStore  *business.Store
	lostLeases     atomic.Uint64
	failedRenewals atomic.Uint64
	recheck        chan struct{}
	work           *wabot.WorkLimits
	cfg            config.Config
	repo           tenant.Repository
	bus            bus.EventBus
	lease          bus.LeaseManager
	controlSvc     *control.Service
	container      *sqlstore.Container
	sqlDB          *sql.DB
	leaseTTL       time.Duration
	sharedBans     *coreguard.BanRegistry
	sharedQuota    *coreguard.QuotaLedger
	sharedStats    *coreanalytics.Tracker
	globalSettings *coresettings.Manager

	mu       sync.RWMutex
	sessions map[string]*managedSession

	baseCtx                          context.Context
	cancel                           context.CancelFunc
	stopped                          bool
	wg                               sync.WaitGroup
	botMu                            sync.Mutex
	botLocks                         map[string]*botLock
	waiting, pairSlots, connectSlots chan struct{}
	rejected                         atomic.Uint64
	resuming                         atomic.Bool
	pairingClient                    func(*wabot.Service) pairingClient
	dial                             func(context.Context, *managedSession) error
}

type pairDirectResult struct {
	text string
	err  error
}

// SetSQLDB injects the underlying sql.DB used by CachedStore for preloading and batched session flushes.
func (m *Manager) SetSQLDB(db *sql.DB) {
	m.sqlDB = db
}

// SetSharedProtection injects shared PostgreSQL-backed BanRegistry, QuotaLedger, and Tracker into all managed sessions.
func (m *Manager) SetSharedProtection(bans *coreguard.BanRegistry, quota *coreguard.QuotaLedger, analytics *coreanalytics.Tracker) {
	m.sharedBans = bans
	m.sharedQuota = quota
	m.sharedStats = analytics
}

// SetGlobalSettings installs platform settings before sessions start.
func (m *Manager) SetGlobalSettings(settings *coresettings.Manager) { m.globalSettings = settings }

func (m *Manager) SetMessaging(store *messaging.Store) { m.messageStore = store }
func (m *Manager) SetBusinessStore(store *business.Store) { m.businessStore = store }

// NewManager creates a multi-session Manager.
func NewManager(
	cfg config.Config,
	repo tenant.Repository,
	eventBus bus.EventBus,
	leaseMgr bus.LeaseManager,
	controlSvc *control.Service,
	container *sqlstore.Container,
) *Manager {
	if cfg.MaxSessions <= 0 {
		cfg.MaxSessions = config.DefaultMaxSessions
	}
	if cfg.PairWorkers <= 0 {
		cfg.PairWorkers = config.DefaultPairWorkers
	}
	if cfg.PairQueue <= 0 {
		cfg.PairQueue = config.DefaultPairQueue
	}
	if cfg.ResumeWorkers <= 0 {
		cfg.ResumeWorkers = config.DefaultResumeWorkers
	}
	root, cancel := context.WithCancel(context.Background())
	return &Manager{
		recheck: make(chan struct{}, 1),
		work:    wabot.NewWorkLimits(cfg),
		cfg:     cfg, repo: repo, bus: eventBus, lease: leaseMgr, controlSvc: controlSvc,
		container: container, leaseTTL: defaultLeaseTTL,
		sessions: make(map[string]*managedSession), botLocks: make(map[string]*botLock),
		baseCtx: root, cancel: cancel,
		waiting:       make(chan struct{}, cfg.PairQueue),
		pairSlots:     make(chan struct{}, cfg.PairWorkers),
		connectSlots:  make(chan struct{}, cfg.ResumeWorkers),
		pairingClient: func(svc *wabot.Service) pairingClient { return svc.Client() },
		dial:          func(ctx context.Context, ms *managedSession) error { return ms.svc.Client().ConnectContext(ctx) },
	}
}

// Start makes the bridge available while existing sessions resume in the background.
func (m *Manager) Start(ctx context.Context) error {
	context.AfterFunc(ctx, m.cancel)
	cmds, cancelSub, err := m.bus.SubscribeCommands(m.baseCtx)
	if err != nil {
		m.cancel()
		return fmt.Errorf("subscribe commands: %w", err)
	}
	m.wg.Go(func() { <-m.baseCtx.Done(); cancelSub() })
	for range m.cfg.ResumeWorkers {
		m.wg.Go(func() {
			for {
				select {
				case <-m.baseCtx.Done():
					return
				case cmd, ok := <-cmds:
					if !ok {
						return
					}
					m.handleCommand(m.baseCtx, cmd)
				}
			}
		})
	}
	m.wg.Go(func() { m.renewLoop(m.baseCtx) })
	m.wg.Go(func() { m.resumeLoop(m.baseCtx) })
	m.wg.Go(func() { m.reconcileLoop(m.baseCtx) })
	if m.messageStore != nil {
		m.wg.Go(func() { m.pollMessageJobs(m.baseCtx) })
		m.wg.Go(func() { m.messageStore.RunScheduler(m.baseCtx) })
	}
	return nil
}

func (m *Manager) Stop(ctx context.Context) {
	m.cancel()
	m.mu.Lock()
	m.stopped = true
	sessions := m.sessions
	m.sessions = make(map[string]*managedSession)
	m.mu.Unlock()

	// Cancel every socket before waiting for slow I/O from any one session.
	jobs := make(chan *managedSession, len(sessions))
	drained := make(chan bus.Lease, len(sessions))
	for _, ms := range sessions {
		ms.cancel()
		jobs <- ms
	}
	close(jobs)
	for range min(len(sessions), max(m.cfg.ResumeWorkers, 32)) {
		m.wg.Go(func() {
			for ms := range jobs {
				if m.cleanupSession(ctx, ms) && ctx.Err() == nil {
					drained <- bus.Lease{BotID: ms.botID, Token: ms.leaseToken}
				}
			}
		})
	}
	done := make(chan struct{})
	go func() { m.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
		log.Printf("session manager: shutdown deadline reached")
	}
	leases := make([]bus.Lease, 0, len(drained))
	for len(drained) > 0 {
		leases = append(leases, <-drained)
	}
	for chunk := range slices.Chunk(leases, leaseBatchSize) {
		if ctx.Err() != nil {
			break
		}
		if batch, ok := m.lease.(bus.BatchLeaseReleaser); ok {
			if err := batch.ReleaseBatch(ctx, chunk); err != nil {
				log.Printf("session manager: release batch failed: %v", err)
			}
		} else {
			for _, l := range chunk {
				_ = m.lease.Release(ctx, l.BotID, l.Token)
			}
		}
	}
	m.work.FlushMetrics(ctx)
}

func (m *Manager) current(botID string) *managedSession {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.sessions[botID]
}

// deviceInUseLocked guards against two bots in the same process claiming the same WA number.
func (m *Manager) deviceInUseLocked(bareJID, excludeBotID string) bool {
	if bareJID == "" {
		return false
	}
	for id, other := range m.sessions {
		if id == excludeBotID || other == nil {
			continue
		}
		raw := other.deviceID()
		if raw == "" {
			continue
		}
		if tenant.NormalizeWAJID(raw) == bareJID {
			return true
		}
	}
	return false
}

func (m *Manager) ActiveCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.sessions)
}

func (m *Manager) handleCommand(ctx context.Context, cmd sharedbot.Event) {
	if cmd.BotID == "" || cmd.TenantID == "" || ctx.Err() != nil {
		return
	}
	if cmd.Command == "pair" || cmd.Command == "start" {
		_, err := m.start(ctx, cmd.TenantID, cmd.BotID, cmd.Command == "pair", cmd.Phone, false, nil)
		if err != nil && !errors.Is(err, ErrSessionBusy) {
			log.Printf("session manager: %s %s failed: %v", cmd.Command, cmd.BotID, err)
		}
		return
	}
	unlock, err := m.lockBot(ctx, cmd.BotID)
	if err != nil {
		return
	}
	defer unlock()
	ms := m.current(cmd.BotID)
	if ms != nil && cmd.TenantID != "" && ms.tenantID != cmd.TenantID {
		return
	}
	switch cmd.Command {
	case "pause":
		if ms == nil {
			return
		}
		if b, err := m.repo.GetBot(ctx, cmd.TenantID, cmd.BotID); err != nil || b.Status != sharedbot.StatusSuspended {
			return
		}
		m.stopBot(ctx, cmd.BotID)
		_ = m.bus.PublishEvent(ctx, sharedbot.Event{
			Version: 1, Type: sharedbot.EventStatusChange, TenantID: cmd.TenantID,
			BotID: cmd.BotID, Status: sharedbot.StatusSuspended, Timestamp: time.Now().UTC(),
		})
	case "restart":
		if ms == nil {
			return
		} // reconciliation starts sessions with no live owner
		if b, err := m.repo.GetBot(ctx, cmd.TenantID, cmd.BotID); err != nil || b.Status != sharedbot.StatusReconnecting {
			return
		}
		m.stopBot(ctx, cmd.BotID)
		if _, err := m.startLocked(ctx, cmd.TenantID, cmd.BotID, false, false, nil); err != nil && !errors.Is(err, ErrSessionBusy) {
			log.Printf("session manager: restart %s failed: %v", cmd.BotID, err)
		}
	case "logout", "delete":
		// Ignore stale commands after the profile has been linked again.
		b, err := m.repo.GetBotByID(ctx, cmd.BotID)
		if err == nil && (b.TenantID != cmd.TenantID || b.WAJID != "" || b.Status != sharedbot.StatusDisconnected) {
			return
		}
		if err != nil && !errors.Is(err, tenant.ErrNotFound) {
			return
		}
		if err := m.logoutBot(ctx, cmd); err != nil {
			log.Printf("session manager: %s %s cleanup failed: %v", cmd.Command, cmd.BotID, err)
		}
	case "reload_policy":
		m.reloadPolicy(ctx, cmd.BotID)
	case "sync_groups", "reload_groups", "leave_group", "group_open", "group_close":
		if ms == nil {
			return
		}
		// Network work must not block lifecycle changes for this bot.
		unlock()
		switch cmd.Command {
		case "sync_groups":
			ms.svc.SyncGroups(ms.ctx)
		case "reload_groups":
			ms.svc.ReloadGroups(ms.ctx)
		case "leave_group":
			if cmd.WAJID != "" {
				ms.svc.LeaveGroup(ms.ctx, cmd.WAJID)
			}
		case "group_open":
			if cmd.WAJID != "" {
				ms.svc.SetGroupAnnounce(ms.ctx, cmd.WAJID, false)
			}
		case "group_close":
			if cmd.WAJID != "" {
				ms.svc.SetGroupAnnounce(ms.ctx, cmd.WAJID, true)
			}
		}
	}
}

// StartBot acquires a lease for botID and starts its WhatsApp client.
func (m *Manager) StartBot(ctx context.Context, botID string, allowPairing bool) error {
	_, err := m.start(ctx, "", botID, allowPairing, "", false, nil)
	if errors.Is(err, ErrSessionBusy) {
		return nil
	}
	return err
}

func (m *Manager) start(ctx context.Context, tenantID, botID string, pair bool, phone string, restore bool, direct chan<- pairDirectResult) (*managedSession, error) {
	var req *pairRequest
	if pair {
		if m.globalSettings.Snapshot().Access.DisablePairing {
			return nil, control.ErrPairingDisabled
		}
		release, err := m.acquirePairSlot(ctx)
		if err != nil {
			return nil, err
		}
		req = &pairRequest{phone: phone, direct: direct, release: release}
	}
	unlock, err := m.lockBot(ctx, botID)
	if err == nil {
		defer unlock()
		var ms *managedSession
		ms, err = m.startLocked(ctx, tenantID, botID, pair, restore, req)
		if err == nil {
			return ms, nil
		}
	}
	if req != nil {
		req.release()
	}
	return nil, err
}

func (m *Manager) startLocked(ctx context.Context, tenantID, botID string, pair, restore bool, req *pairRequest) (*managedSession, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := m.baseCtx.Err(); err != nil {
		return nil, err
	}
	old := m.current(botID)
	if old != nil && (!pair || restore || !old.pairing.Load()) {
		return nil, ErrSessionBusy
	}
	if old == nil && m.ActiveCount() >= m.cfg.MaxSessions {
		return nil, m.reject()
	}

	var b tenant.Bot
	var err error
	if tenantID != "" {
		b, err = m.repo.GetBot(ctx, tenantID, botID)
	} else {
		b, err = m.repo.GetBotByID(ctx, botID)
	}
	if err != nil {
		return nil, err
	}
	if b.ID != botID || (tenantID != "" && b.TenantID != tenantID) {
		return nil, tenant.ErrTenantMismatch
	}
	if pair && !sharedbot.CanTransition(b.Status, sharedbot.StatusPairing) {
		return nil, ErrSessionBusy
	}
	if pair && req.direct == nil && b.Status != sharedbot.StatusPairing {
		return nil, ErrSessionBusy
	}
	if !pair && b.Status != sharedbot.StatusConnected && b.Status != sharedbot.StatusReconnecting {
		return nil, ErrSessionBusy
	}
	if restore && ((pair && b.Status != sharedbot.StatusPairing) || (!pair && b.Status != sharedbot.StatusConnected && b.Status != sharedbot.StatusReconnecting)) {
		return nil, ErrSessionBusy
	}
	policy, err := m.repo.GetAccessPolicy(ctx, b.TenantID, botID)
	if err != nil {
		return nil, err
	}
	if old != nil {
		if !old.pairing.Load() || old.tenantID != b.TenantID {
			return nil, ErrSessionBusy
		}
		m.stopBot(ctx, botID)
	}

	acquiredAt := time.Now()
	token, ok, err := m.lease.Acquire(ctx, botID, m.cfg.InstanceID, m.leaseTTL)
	if err != nil {
		return nil, fmt.Errorf("acquire lease: %w", err)
	}
	if !ok {
		return nil, ErrSessionBusy
	}
	installed := false
	defer func() {
		if !installed {
			releaseCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = m.lease.Release(releaseCtx, botID, token)
		}
	}()

	var dev *store.Device
	if pair {
		dev = m.container.NewDevice()
	} else {
		dev, err = m.resolveDeviceStore(ctx, b)
		if err != nil {
			if errors.Is(err, errAmbiguousDevice) || errors.Is(err, tenant.ErrTenantMismatch) {
				_ = m.repo.UpdateBotStatus(ctx, b.TenantID, b.ID, sharedbot.StatusDisconnected, "", "")
			}
			return nil, err
		}
		if dev == nil {
			_ = m.repo.UpdateBotStatus(ctx, b.TenantID, b.ID, sharedbot.StatusDisconnected, "", "")
			_ = m.bus.PublishEvent(ctx, sharedbot.Event{Version: 1, Type: sharedbot.EventStatusChange, TenantID: b.TenantID, BotID: b.ID, Status: sharedbot.StatusDisconnected, Reason: "session_not_found", Timestamp: time.Now().UTC()})
			return nil, errors.New("stored WhatsApp device not found")
		}
	}
	sessCtx, cancel := context.WithCancel(m.baseCtx)
	ms := &managedSession{botID: b.ID, tenantID: b.TenantID, leaseToken: token, ctx: sessCtx, cancel: cancel,
		reconnectWake: make(chan struct{}, 1), socketReady: make(chan struct{}, 1),
		expiresAt: acquiredAt.Add(m.leaseTTL), renewAt: acquiredAt.Add(m.leaseTTL / 3)}
	ms.pairing.Store(pair)
	if dev.ID != nil {
		ms.deviceJID.Store(dev.ID.String())
	}
	defer func() {
		if !installed {
			cancel()
			if cache := ms.cachedStore.Load(); cache != nil {
				cache.Stop(ctx, true)
			}
		}
	}()
	if !pair {
		// Wrap only before starting the client. Never replace its stores while
		// whatsmeow is already handling live events.
		ms.cachedStore.Store(attachCachedStore(ctx, m.sqlDB, dev, false))
	} else if m.sqlDB != nil {
		dev.Container = &pairingDeviceStore{inner: dev.Container, db: m.sqlDB, session: ms}
	}
	ms.svc = wabot.NewManaged(sessCtx, m.work, m.cfg, dev, b, policy, m.controlSvc, func(jid types.JID) {
		m.connected(ms, b, jid)
	}, func(reason string) {
		go m.disconnected(ms, reason)
	})
	ms.svc.SetGroupRepository(m.repo)
	ms.svc.SetGlobalSettings(m.globalSettings)
	ms.svc.SetSharedProtection(m.sharedBans, m.sharedQuota, m.sharedStats)
	ms.svc.SetBusinessStore(m.businessStore)
	ms.svc.SetMessaging(m.messageStore, ms.leaseToken, func(ctx context.Context) bool {
		if ms.ctx.Err() != nil {
			return false
		}
		ok, err := m.lease.Renew(ctx, ms.botID, ms.leaseToken, m.leaseTTL)
		return err == nil && ok
	})
	ms.svc.SetNetworkLostHandler(func() {
		select {
		case ms.reconnectWake <- struct{}{}:
		default:
		}
	})

	m.mu.Lock()
	if m.stopped || m.baseCtx.Err() != nil || ctx.Err() != nil {
		m.mu.Unlock()
		return nil, context.Canceled
	}
	if len(m.sessions) >= m.cfg.MaxSessions {
		m.mu.Unlock()
		return nil, m.reject()
	}
	if dev.ID != nil {
		if m.deviceInUseLocked(dev.ID.ToNonAD().String(), botID) {
			m.mu.Unlock()
			return nil, ErrSessionBusy
		}
	}
	m.sessions[botID] = ms
	installed = true
	m.wg.Add(1)
	m.mu.Unlock()
	if pair && req.direct != nil && b.Status != sharedbot.StatusPairing {
		if err := m.repo.UpdateBotStatus(ctx, b.TenantID, b.ID, sharedbot.StatusPairing, "", ""); err != nil {
			cleanupCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
			m.stopBot(cleanupCtx, botID)
			stop()
			m.wg.Done()
			return nil, err
		}
	}
	go func() {
		defer m.wg.Done()
		if pair {
			m.runPairing(ms, req)
			if ms.svc.WaitReady(sessCtx) {
				m.runConnected(sessCtx, ms, false)
			}
		} else {
			m.runConnected(sessCtx, ms, true)
		}
	}()
	return ms, nil
}

func (m *Manager) connected(ms *managedSession, b tenant.Bot, jid types.JID) {
	unlock, err := m.lockBot(ms.ctx, ms.botID)
	if err != nil {
		return
	}
	defer unlock()
	// PairSuccess and Connected can both fire for the very same login.
	if ms.ctx.Err() != nil || m.current(ms.botID) != ms || ms.connected {
		return
	}
	ctx, cancel := context.WithTimeout(ms.ctx, 10*time.Second)
	defer cancel()
	bare := jid.ToNonAD().String()
	if jid.IsEmpty() || (ms.deviceID() != "" && ms.deviceID() != jid.String()) {
		m.stopBot(ctx, ms.botID)
		return
	}
	m.mu.RLock()
	collision := m.deviceInUseLocked(bare, ms.botID)
	m.mu.RUnlock()
	if collision {
		log.Printf("session %s: blocked duplicate WA device %s already active on another bot", b.ID, bare)
		m.stopBot(ctx, ms.botID)
		return
	}
	if binder, ok := m.repo.(interface {
		BindBotDevice(context.Context, string, string, string, string, string, bool) error
	}); ok {
		err = binder.BindBotDevice(ctx, b.TenantID, b.ID, bare, jid.String(), jid.User, ms.pairing.Load())
	} else {
		err = m.repo.UpdateBotStatus(ctx, b.TenantID, b.ID, sharedbot.StatusConnected, bare, jid.User)
	}
	if err != nil {
		log.Printf("session %s: persist connection failed: %v", b.ID, err)
		// Never clean up another device or announce success on a failed
		// ownership write (including the unique account constraint).
		if ms.pairing.Load() {
			m.failLocked(ms, "pairing_not_saved")
			cleanupCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
			if err := m.deleteUnownedDevice(cleanupCtx, jid); err != nil {
				log.Printf("session %s: orphan device cleanup failed: %v", b.ID, err)
			}
			stop()
		} else {
			m.stopBot(ctx, ms.botID)
		}
		return
	}
	ms.pairing.Store(false)
	ms.connected = true
	ms.deviceJID.Store(jid.String())
	b.Status, b.WAJID, b.PhoneNumber = sharedbot.StatusConnected, bare, jid.User
	if pol, err := m.repo.GetAccessPolicy(ctx, b.TenantID, b.ID); err == nil {
		ms.svc.ReloadPolicy(b, pol)
	}
	ms.svc.MarkReady(jid.String())
	select {
	case ms.socketReady <- struct{}{}:
	default:
	}
	_ = m.bus.PublishEvent(ctx, sharedbot.Event{
		Version: 1, Type: sharedbot.EventStatusChange, TenantID: b.TenantID, BotID: b.ID,
		Status: sharedbot.StatusConnected, WAJID: bare, Phone: jid.User, Timestamp: time.Now().UTC(),
	})
	_ = m.repo.AppendAuditLog(ctx, tenant.AuditLog{
		TenantID: b.TenantID, BotID: b.ID, ActorType: "whatsapp", ActorID: jid.User,
		Action: "bot.connected", Detail: map[string]any{"phone": jid.User, "wa_jid": bare},
	})
}

func (m *Manager) disconnected(ms *managedSession, reason string) {
	unlock, err := m.lockBot(ms.ctx, ms.botID)
	if err != nil {
		return
	}
	defer unlock()
	if ms.ctx.Err() != nil || m.current(ms.botID) != ms {
		return
	}
	m.failLocked(ms, reason)
}

func (m *Manager) failLocked(ms *managedSession, reason string) {
	ctx, cancel := context.WithTimeout(ms.ctx, 5*time.Second)
	defer cancel()
	if reason == "logged_out" || strings.HasPrefix(reason, "logged_out:") {
		_ = m.repo.ClearBotSession(ctx, ms.tenantID, ms.botID)
	} else {
		_ = m.repo.UpdateBotStatus(ctx, ms.tenantID, ms.botID, sharedbot.StatusDisconnected, "", "")
	}
	_ = m.bus.PublishEvent(ctx, sharedbot.Event{
		Version: 1, Type: sharedbot.EventStatusChange, TenantID: ms.tenantID, BotID: ms.botID,
		Status: sharedbot.StatusDisconnected, Reason: reason, Timestamp: time.Now().UTC(),
	})
	_ = m.repo.AppendAuditLog(ctx, tenant.AuditLog{
		TenantID: ms.tenantID, BotID: ms.botID, ActorType: "whatsapp", Action: "bot.disconnected",
		Detail: map[string]any{"reason": reason},
	})
	cleanupCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	m.stopBot(cleanupCtx, ms.botID)
}

func (m *Manager) stopBot(ctx context.Context, botID string) {
	m.mu.Lock()
	ms := m.sessions[botID]
	delete(m.sessions, botID)
	m.mu.Unlock()
	if ms != nil {
		m.cleanup(ctx, ms)
		select {
		case m.recheck <- struct{}{}:
		default:
		}
	}
}

func (m *Manager) cleanup(ctx context.Context, ms *managedSession) {
	if !m.cleanupSession(ctx, ms) {
		return
	}
	if err := m.lease.Release(ctx, ms.botID, ms.leaseToken); err != nil {
		log.Printf("session %s: lease release failed: %v", ms.botID, err)
	}
}

func (m *Manager) cleanupSession(ctx context.Context, ms *managedSession) bool {
	ms.cancel()
	ms.svc.Stop(ctx)
	if cache := ms.cachedStore.Load(); cache != nil {
		return cache.Stop(ctx, ms.svc.Client().Store.Deleted)
	}
	return ctx.Err() == nil
}

func (m *Manager) runConnected(ctx context.Context, ms *managedSession, initial bool) {
	if !initial {
		select {
		case <-ctx.Done():
			return
		case <-ms.reconnectWake:
		}
		select {
		case <-ms.socketReady:
		default:
		}
		m.noteNetworkLost(ms)
	}
	backoff := 2 * time.Second
	const maxBackoff = 30 * time.Second
	var reconnectingStateStored bool
	var nextStatusUpdate time.Time
	groupsLoaded := !initial
	for {
		err := retryConnect(ctx, func() error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case m.connectSlots <- struct{}{}:
				defer func() { <-m.connectSlots }()
				if !groupsLoaded {
					ms.svc.ReloadGroups(ctx)
					groupsLoaded = true
				}
				return m.dial(ctx, ms)
			}
		},
			[]time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second},
			func(err error, delay time.Duration) {
				log.Printf("session %s: connection failed: %v; retrying in %s", ms.botID, err, delay)
			})
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			// A successful socket dial precedes authentication. Wait for the ownership
			// callback, then supervise the connected socket for the next outage.
			authTimer := time.NewTimer(45 * time.Second)
			select {
			case <-ctx.Done():
				authTimer.Stop()
				return
			case <-ms.reconnectWake:
				authTimer.Stop()
			case <-ms.socketReady:
				authTimer.Stop()
				backoff = 2 * time.Second
				reconnectingStateStored = false
				select {
				case <-ctx.Done():
					return
				case <-ms.reconnectWake:
				}
			case <-authTimer.C:
				ms.svc.Client().Disconnect()
			}
			m.noteNetworkLost(ms)
			err = errors.New("socket disconnected")
		}

		if !reconnectingStateStored && time.Now().After(nextStatusUpdate) {
			reconnectingStateStored = m.markSessionReconnecting(ms, err)
			nextStatusUpdate = time.Now().Add(30 * time.Second)
		}

		delay := jitterDelay(backoff)
		log.Printf("session %s: connection attempts exhausted: %v; retrying in %s", ms.botID, err, delay)
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

func (m *Manager) noteNetworkLost(ms *managedSession) {
	unlock, err := m.lockBot(ms.ctx, ms.botID)
	if err != nil {
		return
	}
	defer unlock()
	if m.current(ms.botID) != ms {
		return
	}
	ms.connected = false
	select {
	case <-ms.socketReady:
	default:
	}
}

func (m *Manager) markSessionReconnecting(ms *managedSession, cause error) bool {
	unlock, err := m.lockBot(ms.ctx, ms.botID)
	if err != nil {
		return false
	}
	defer unlock()
	if m.current(ms.botID) != ms || ms.connected {
		return false
	}
	ctx, cancel := context.WithTimeout(ms.ctx, 5*time.Second)
	defer cancel()
	if err := m.repo.UpdateBotStatus(ctx, ms.tenantID, ms.botID, sharedbot.StatusReconnecting, "", ""); err != nil {
		log.Printf("session %s: update reconnecting status failed: %v", ms.botID, err)
		return false
	}
	if err := m.bus.PublishEvent(ctx, sharedbot.Event{
		Version:   1,
		Type:      sharedbot.EventStatusChange,
		TenantID:  ms.tenantID,
		BotID:     ms.botID,
		Status:    sharedbot.StatusReconnecting,
		Reason:    "connection_retry",
		Timestamp: time.Now().UTC(),
	}); err != nil {
		log.Printf("session %s: publish reconnecting status failed (last error: %v): %v", ms.botID, cause, err)
	}
	return true
}

func (m *Manager) reloadPolicy(ctx context.Context, botID string) {
	m.mu.RLock()
	ms, ok := m.sessions[botID]
	m.mu.RUnlock()
	if !ok {
		return
	}
	b, err := m.repo.GetBotByID(ctx, botID)
	if err != nil {
		return
	}
	pol, err := m.repo.GetAccessPolicy(ctx, b.TenantID, b.ID)
	if err != nil {
		return
	}
	ms.svc.ReloadPolicy(b, pol)
	if revision, err := ms.svc.RefreshRuntimeRules(ctx); err == nil && m.bus != nil {
		_ = m.bus.PublishEvent(ctx, sharedbot.Event{Version: 1, Type: sharedbot.EventPolicyUpdated, TenantID: b.TenantID, BotID: b.ID, ResourceID: b.ID, ResourceStatus: "applied", Revision: revision, Timestamp: time.Now().UTC()})
	}
}
