package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	coreanalytics "pibot/shared/core/analytics"
	corebilling "pibot/shared/core/billing"
	"pibot/shared/core/bus"
	"pibot/shared/core/control"
	coredb "pibot/shared/core/db"
	"pibot/shared/core/messaging"
	coresettings "pibot/shared/core/settings"
	"pibot/shared/core/tenant"
	"pibot/website/api/internal/config"
	httpapi "pibot/website/api/internal/http"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	startedAt := time.Now().UTC()
	cfg := config.Load()
	opts := httpapi.RouterOptions{
		CORSOrigin:          cfg.CORSOrigin,
		BillingSecret:       cfg.BillingSecret,
		AllowDevAuth:        cfg.AllowDevAuth,
		TelegramBotUsername: cfg.TelegramBotUsername,
		WAInternalURL:       cfg.WAInternalURL,
		WAInternalToken:     cfg.WAInternalToken,
		TelegramHealthURL:   cfg.TelegramHealthURL,
		WebStaticDir:        cfg.WebStaticDir,
		StartedAt:           startedAt,
	}

	if cfg.DatabaseURL != "" {
		poolCfg, err := coredb.ParsePoolConfig(cfg.DatabaseURL)
		if err != nil {
			log.Fatalf("parse postgres pool config: %v", err)
		}
		poolCfg.MinConns = 1
		poolCfg.MaxConns = 8
		pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
		if err != nil {
			log.Fatalf("connect postgres pool: %v", err)
		}
		defer pool.Close()

		if err := tenant.EnsureSchema(ctx, pool); err != nil {
			log.Fatalf("ensure schema: %v", err)
		}

		var eventBus bus.EventBus
		var eventBusHealthCheck func(context.Context) error
		if cfg.RedisURL != "" || cfg.RedisAddr != "" {
			rdb, err := bus.NewRedisClient(cfg.RedisURL, cfg.RedisAddr, cfg.RedisPass)
			if err != nil {
				log.Fatalf("init redis: %v", err)
			}
			defer func() { _ = rdb.Close() }()
			if err := rdb.Ping(ctx).Err(); err != nil {
				log.Fatalf("ping redis: %v", err)
			}
			eventBus = bus.NewRedisBus(rdb)
			eventBusHealthCheck = func(checkCtx context.Context) error { return rdb.Ping(checkCtx).Err() }
		} else {
			log.Printf("REDIS_URL/REDIS_ADDR belum diisi: memakai PostgresBus untuk sinkronisasi lintas layanan")
			pgBus := bus.NewPostgresBusWithNotify(pool, cfg.DatabaseURLUnpooled)
			eventBus = pgBus
			eventBusHealthCheck = func(checkCtx context.Context) error {
				if !pgBus.ListenConnected() {
					return errors.New("postgres LISTEN connection is not active")
				}
				return pool.Ping(checkCtx)
			}
		}

		repo := tenant.NewPostgresRepository(pool)
		settingsMgr := coresettings.NewManager(pool)
		if err := settingsMgr.Reload(ctx); err != nil {
			log.Fatalf("load platform settings: %v", err)
		}
		go settingsMgr.Start(ctx, eventBus)
		opts.Pool = pool
		opts.Analytics = coreanalytics.NewPostgresTracker(pool)
		opts.Repo = repo
		opts.Control = control.NewService(repo, eventBus)
		opts.Control.SetGlobalSettings(settingsMgr)
		opts.Bus = eventBus
		opts.GlobalSettings = settingsMgr
		opts.EventBusHealthCheck = eventBusHealthCheck
		opts.ReadinessCheck = pool.Ping
		go messaging.NewStore(pool, eventBus).RunScheduler(ctx)
		go corebilling.RunLifecycle(ctx, pool, eventBus)
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           httpapi.NewRouterWithOptions(opts),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("Website API listening on %s", cfg.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			log.Fatalf("server error: %v", err)
		}
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Printf("graceful shutdown error: %v", err)
		}
		if opts.Analytics != nil {
			if err := opts.Analytics.Flush(shutdownCtx); err != nil {
				log.Printf("flush analytics: %v", err)
			}
		}
	}
}
