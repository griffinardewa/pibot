package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.mau.fi/whatsmeow/store/sqlstore"
	waLog "go.mau.fi/whatsmeow/util/log"

	coreanalytics "pibot/shared/core/analytics"
	"pibot/shared/core/bus"
	"pibot/shared/core/business"
	"pibot/shared/core/communication"
	"pibot/shared/core/control"
	coredb "pibot/shared/core/db"
	coreguard "pibot/shared/core/guard"
	"pibot/shared/core/messaging"
	coreruntime "pibot/shared/core/runtime"
	coresettings "pibot/shared/core/settings"
	"pibot/shared/core/tenant"
	"pibot/whatsapp/internal/bot"
	"pibot/whatsapp/internal/config"
	"pibot/whatsapp/internal/gateway/session"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if removed, err := coreruntime.CleanupStaleMediaDirs(); err != nil {
		log.Printf("warning: temp cleanup failed: %v", err)
	} else if removed > 0 {
		log.Printf("cleaned up %d stale temporary directory(ies)", removed)
	}

	cfg := config.Load()
	if cfg.DatabaseURL != "" {
		runManaged(ctx, cfg)
		return
	}

	svc, err := bot.New(ctx, cfg)
	if err != nil {
		log.Fatalf("init bot: %v", err)
	}

	if err := svc.Start(ctx); err != nil {
		log.Fatalf("start bot: %v", err)
	}

	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	svc.Stop(shutdownCtx)
}

func runManaged(ctx context.Context, cfg config.Config) {
	poolCfg, err := coredb.ParsePoolConfig(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("parse postgres pool config: %v", err)
	}
	poolCfg.MinConns = 1
	poolCfg.MaxConns = int32(cfg.ControlDBConns)
	poolCfg.MinConns = min(poolCfg.MinConns, poolCfg.MaxConns)
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		log.Fatalf("connect postgres pool: %v", err)
	}
	defer pool.Close()

	if err := tenant.EnsureSchema(ctx, pool); err != nil {
		log.Fatalf("ensure schema: %v", err)
	}

	storeDSN := cfg.DatabaseURLUnpooled
	if storeDSN == "" {
		storeDSN = cfg.DatabaseURL
	}
	sqlDB, err := coredb.OpenStdlibDB(storeDSN)
	if err != nil {
		log.Fatalf("open pgx stdlib db: %v", err)
	}
	defer func() { _ = sqlDB.Close() }()
	sqlDB.SetMaxOpenConns(cfg.SignalDBConns)
	sqlDB.SetMaxIdleConns(min(2, cfg.SignalDBConns))
	sqlDB.SetConnMaxLifetime(30 * time.Minute)
	sqlDB.SetConnMaxIdleTime(5 * time.Minute)

	dbLog := waLog.Stdout("Database", cfg.LogLevel, true)
	container := sqlstore.NewWithDB(sqlDB, "postgres", dbLog)
	if err := container.Upgrade(ctx); err != nil {
		log.Fatalf("upgrade whatsmeow postgres store: %v", err)
	}
	if err := session.EnsureDeviceIndex(ctx, sqlDB); err != nil {
		log.Printf("warning: device lookup index unavailable: %v", err)
	}
	if err := session.BackfillDeviceBindings(ctx, sqlDB); err != nil {
		log.Printf("warning: legacy device bindings could not be refreshed: %v", err)
	}
	// Leave the shared LID cache lazy. An eager full-table load multiplies RAM per
	// instance and treats mappings written by another instance after startup as absent.

	var (
		eventBus            bus.EventBus
		leaseMgr            bus.LeaseManager
		eventBusHealthCheck func(context.Context) error
	)
	if cfg.RedisURL != "" || cfg.RedisAddr != "" {
		rdb, err := bus.NewRedisClient(cfg.RedisURL, cfg.RedisAddr, cfg.RedisPassword)
		if err != nil {
			log.Fatalf("init redis: %v", err)
		}
		defer func() { _ = rdb.Close() }()
		if err := rdb.Ping(ctx).Err(); err != nil {
			log.Fatalf("ping redis: %v", err)
		}
		rb := bus.NewRedisBus(rdb)
		eventBus = rb
		leaseMgr = rb
		eventBusHealthCheck = func(checkCtx context.Context) error { return rdb.Ping(checkCtx).Err() }
	} else {
		log.Printf("REDIS_URL/REDIS_ADDR belum diisi: memakai PostgresBus untuk sinkronisasi lintas layanan")
		pb := bus.NewPostgresBusWithNotify(pool, cfg.DatabaseURLUnpooled)
		eventBus = pb
		leaseMgr = pb
	}

	repo := tenant.NewPostgresRepository(pool)
	controlSvc := control.NewService(repo, eventBus)
	mgr := session.NewManager(cfg, repo, eventBus, leaseMgr, controlSvc, container)
	settingsMgr := coresettings.NewManager(pool)
	if err := settingsMgr.Reload(ctx); err != nil {
		log.Fatalf("load platform settings: %v", err)
	}
	go settingsMgr.Start(ctx, eventBus)
	controlSvc.SetGlobalSettings(settingsMgr)
	controlSvc.SetCommunication(communication.New(pool))
	mgr.SetGlobalSettings(settingsMgr)
	mgr.SetMessaging(messaging.NewStore(pool, eventBus))
	mgr.SetBusinessStore(business.NewStore(pool))
	mgr.SetSQLDB(sqlDB)
	analytics := coreanalytics.NewPostgresTracker(pool)
	quota := coreguard.NewPostgresQuotaLedger(pool, 50, 0)
	quota.SetPlanQuotaProvider(settingsMgr.PlanQuota)
	mgr.SetSharedProtection(
		coreguard.NewPostgresBanRegistry(pool),
		quota,
		analytics,
	)

	if err := mgr.Start(ctx); err != nil {
		log.Fatalf("start session manager: %v", err)
	}
	log.Printf("Pibot WhatsApp multi-session manager started (instance=%s)", cfg.InstanceID)

	startedAt := time.Now().UTC()
	var internalSrv *http.Server
	if strings.TrimSpace(cfg.InternalAddr) != "" {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /internal/health", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":                 true,
				"service":            "whatsapp",
				"activeSessions":     mgr.ActiveCount(),
				"settings_loaded_at": settingsMgr.Snapshot().LoadedAt,
				"capacity":           mgr.Capacity(),
				"runtime":            coreruntime.CollectSnapshot("whatsapp", startedAt, nil),
			})
		})
		mux.HandleFunc("GET /internal/readyz", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			checkCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()
			var databaseOK, eventBusOK bool
			var checks sync.WaitGroup
			checks.Add(1)
			go func() { defer checks.Done(); databaseOK = pool.Ping(checkCtx) == nil }()
			if eventBusHealthCheck != nil {
				checks.Add(1)
				go func() { defer checks.Done(); eventBusOK = eventBusHealthCheck(checkCtx) == nil }()
			}
			checks.Wait()
			// PostgresBus uses the same pool. Only Redis needs a separate probe.
			if eventBusHealthCheck == nil {
				eventBusOK = databaseOK
			}
			if !databaseOK || !eventBusOK {
				w.WriteHeader(http.StatusServiceUnavailable)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok": false, "service": "whatsapp",
					"database": databaseOK, "eventBus": eventBusOK,
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":                 true,
				"service":            "whatsapp",
				"activeSessions":     mgr.ActiveCount(),
				"settings_loaded_at": settingsMgr.Snapshot().LoadedAt,
				"capacity":           mgr.Capacity(),
				"database":           true,
				"eventBus":           true,
			})
		})
		mux.HandleFunc("POST /internal/pair", pairHandler(cfg.InternalToken, mgr.PairDirect))
		mux.HandleFunc("GET /internal/avatar", avatarHandler(cfg.InternalToken, mgr.GetBotAvatar))
		internalSrv = &http.Server{
			Addr:              cfg.InternalAddr,
			Handler:           mux,
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       10 * time.Second,
			WriteTimeout:      35 * time.Second,
			IdleTimeout:       60 * time.Second,
		}
		go func() {
			log.Printf("Pibot WhatsApp internal bridge listening on %s", cfg.InternalAddr)
			if err := internalSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Printf("warning: internal bridge stopped: %v", err)
			}
		}()
	}

	<-ctx.Done()

	if internalSrv != nil {
		httpCtx, cancelHTTP := context.WithTimeout(context.Background(), 2*time.Second)
		_ = internalSrv.Shutdown(httpCtx)
		cancelHTTP()
	}
	mgrCtx, cancelMgr := context.WithTimeout(context.Background(), 10*time.Second)
	mgr.Stop(mgrCtx)
	cancelMgr()
	flushCtx, cancelFlush := context.WithTimeout(context.Background(), 3*time.Second)
	if err := analytics.Flush(flushCtx); err != nil {
		log.Printf("flush analytics: %v", err)
	}
	cancelFlush()
}
