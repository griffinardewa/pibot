package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"pibot/owner/api/internal/actions"
	"pibot/owner/api/internal/auth"
	"pibot/owner/api/internal/config"
	httpapi "pibot/owner/api/internal/http"
	"pibot/owner/api/internal/monitor"
	"pibot/owner/api/internal/platform"
	"pibot/owner/api/internal/queries"
	"pibot/owner/api/internal/scheduler"
	"pibot/owner/api/internal/security"
	"pibot/owner/api/internal/stream"
	"pibot/shared/core/bot"
	"pibot/shared/core/bus"
	"pibot/shared/core/control"
	coredb "pibot/shared/core/db"
	coresettings "pibot/shared/core/settings"
	"pibot/shared/core/tenant"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	startedAt := time.Now().UTC()
	cfg := config.Load()
	hub := stream.NewHub()

	var (
		pool          *pgxpool.Pool
		eventBus      bus.EventBus
		queryStore    queries.Store
		actionStore   actions.Store
		platformStore platform.Store
		securityStore security.Store
		schedEngine   *scheduler.Engine
		dbCheck       func(context.Context) error
		busCheck      func(context.Context) error
		dbReady       bool
		busReady      bool
		ownerLookup   auth.LookupFunc
	)

	if cfg.DatabaseURL != "" {
		poolCfg, err := coredb.ParsePoolConfig(cfg.DatabaseURL)
		if err != nil {
			log.Printf("[owner] warning: gagal parse DATABASE_URL: %v", err)
		} else {
			poolCfg.MinConns = 1
			poolCfg.MaxConns = 4 // Ringan agar tidak membebani pool DB utama Pibot.
			p, err := pgxpool.NewWithConfig(ctx, poolCfg)
			if err != nil {
				log.Printf("[owner] warning: gagal membuat pool PostgreSQL: %v", err)
			} else {
				pool = p
				defer pool.Close()
				dbReady = true
				dbCheck = pool.Ping
				if err := tenant.EnsureSchema(ctx, pool); err != nil {
					log.Printf("[owner] warning: gagal ensure schema bersama: %v", err)
				}
				ownerLookup = makeTenantOwnerLookup(pool)
				qs := queries.NewPostgresStore(pool)
				if err := qs.EnsureErrorEventsTable(ctx); err != nil {
					log.Printf("[owner] warning: gagal ensure tabel error_events: %v", err)
				}
				queryStore = qs
				actionStore = actions.NewPostgresStore(pool)
				ps := platform.NewPostgresStore(pool)
				if err := ps.EnsureSchema(ctx); err != nil {
					log.Printf("[owner] warning: gagal ensure schema platform: %v", err)
				}
				if err := ps.EnsureBillingExtSchema(ctx); err != nil {
					log.Printf("[owner] warning: gagal ensure schema billing ext: %v", err)
				}
				if err := ps.EnsureContentExtSchema(ctx); err != nil {
					log.Printf("[owner] warning: gagal ensure schema content ext: %v", err)
				}
				platformStore = ps
				sec := security.NewPostgresStore(pool)
				if err := sec.EnsureSchema(ctx); err != nil {
					log.Printf("[owner] warning: gagal ensure schema security: %v", err)
				}
				securityStore = sec
				se := scheduler.New(pool)
				if err := se.EnsureSchema(ctx); err != nil {
					log.Printf("[owner] warning: gagal ensure schema scheduler: %v", err)
				} else {
					go se.Start(ctx)
				}
				schedEngine = se
			}
		}
	} else {
		log.Printf("[owner] DATABASE_URL kosong: monitoring DB berstatus unconfigured")
	}

	if cfg.RedisURL != "" || cfg.RedisAddr != "" {
		rdb, err := bus.NewRedisClient(cfg.RedisURL, cfg.RedisAddr, cfg.RedisPass)
		if err != nil {
			log.Printf("[owner] warning: gagal inisialisasi Redis event bus: %v", err)
		} else {
			defer func() { _ = rdb.Close() }()
			busReady = true
			busCheck = func(checkCtx context.Context) error { return rdb.Ping(checkCtx).Err() }
			eventBus = bus.NewRedisBus(rdb)
		}
	} else if pool != nil {
		busReady = true
		pgBus := bus.NewPostgresBusWithNotify(pool, cfg.DatabaseURLUnpooled)
		busCheck = func(checkCtx context.Context) error {
			if err := pool.Ping(checkCtx); err != nil {
				return err
			}
			if !pgBus.ListenConnected() {
				return errors.New("postgres LISTEN connection is not active")
			}
			return nil
		}
		eventBus = pgBus
	}

	authMgr := auth.NewManager(auth.Options{
		Lookup:       ownerLookup,
		EnvEmail:     cfg.OwnerEmail,
		EnvHash:      cfg.OwnerPasswordHash,
		SessionTTL:   cfg.SessionTTL,
		CookieSecure: cfg.CookieSecure,
	})

	alerts := monitor.NewAlerts(pool, cfg.TelegramAlertToken)
	go alerts.Start(ctx)
	prober := monitor.NewProber(monitor.Target{
		WebsiteURL:         cfg.WebsiteURL,
		APIInternalURL:     cfg.APIInternalURL,
		WAInternalURL:      cfg.WAInternalURL,
		WAInternalToken:    cfg.WAInternalToken,
		TelegramHealthURL:  cfg.TelegramHealthURL,
		DatabaseConfigured: dbReady,
		DatabaseCheck:      dbCheck,
		EventBusConfigured: busReady,
		EventBusCheck:      busCheck,
		Interval:           cfg.ProbeInterval,
		Timeout:            cfg.ProbeTimeout,
		StartedAt:          startedAt,
		OnSnapshot: func(snap monitor.SystemSnapshot) {
			alerts.Observe(snap)
			hub.Broadcast(stream.Event{
				Type:      "health",
				Timestamp: snap.CheckedAt.Format(time.RFC3339Nano),
				Data:      snap,
			})
		},
	})

	go prober.Start(ctx)

	staticDir := resolveWebDist(cfg.WebDistDir)
	if staticDir != "" {
		log.Printf("[owner] serving frontend SPA from %s", staticDir)
	} else {
		log.Printf("[owner] Owner/web/dist belum ditemukan: mode API-only")
	}

	srv := &http.Server{
		Addr: cfg.Addr,
		Handler: httpapi.NewRouter(httpapi.Options{
			Auth:      authMgr,
			Prober:    prober,
			Hub:       hub,
			Queries:   queryStore,
			Actions:   actionStore,
			Platform:  platformStore,
			Security:  securityStore,
			Scheduler: schedEngine,
			OnBotCommand: func(cmdCtx context.Context, actor auth.Identity, botID, command string) error {
				if eventBus == nil {
					return errors.New("event bus belum aktif")
				}
				if pool == nil {
					return errors.New("database belum aktif")
				}
				repo := tenant.NewPostgresRepository(pool)
				target, err := repo.GetBotByID(cmdCtx, botID)
				if err != nil {
					return err
				}
				identity := tenant.Actor{Channel: tenant.ChannelOwner, TenantID: target.TenantID, OwnerID: actor.Email}
				ctrl := control.NewService(repo, eventBus)
				switch command {
				case "reload_policy", "reload_groups":
					return eventBus.PublishCommand(cmdCtx, bot.Event{Version: 1, Type: bot.EventControlCmd, TenantID: target.TenantID, BotID: botID, Command: command, Timestamp: time.Now().UTC()})
				case "start":
					return ctrl.StartBot(cmdCtx, identity, botID)
				case "pause":
					return ctrl.PauseBot(cmdCtx, identity, botID)
				case "restart":
					return ctrl.RestartBot(cmdCtx, identity, botID)
				case "logout":
					return ctrl.LogoutBotPermanent(cmdCtx, identity, botID)
				default:
					return errors.New("perintah bot tidak dikenal")
				}
			},
			OnSettingSaved: func(bgCtx context.Context, key string) {
				if eventBus == nil {
					return
				}
				pubCtx, cancel := context.WithTimeout(bgCtx, 2*time.Second)
				defer cancel()
				_ = eventBus.PublishCommand(pubCtx, bot.Event{
					Version:   1,
					Type:      bot.EventControlCmd,
					Command:   coresettings.EventConfigReload,
					Reason:    key,
					Timestamp: time.Now().UTC(),
				})
			},
			LogDirs: []string{
				filepath.Join("Website", ".runtime"),
				filepath.Join("Owner", ".runtime"),
				filepath.Join("..", "Website", ".runtime"),
				filepath.Join("..", ".runtime"),
			},
			Settings: &httpapi.SettingsInfo{
				Addr:              cfg.Addr,
				ProbeInterval:     cfg.ProbeInterval.String(),
				ProbeTimeout:      cfg.ProbeTimeout.String(),
				SessionTTL:        cfg.SessionTTL.String(),
				CookieSecure:      cfg.CookieSecure,
				WebsiteURL:        cfg.WebsiteURL,
				APIInternalURL:    cfg.APIInternalURL,
				WAInternalURL:     cfg.WAInternalURL,
				WATokenConfigured: cfg.WAInternalToken != "",
				TelegramHealthURL: cfg.TelegramHealthURL,
				DBConfigured:      dbReady,
				RedisConfigured:   cfg.RedisURL != "" || cfg.RedisAddr != "",
			},
			StaticDir:  staticDir,
			CORSOrigin: cfg.CORSOrigin,
			StartedAt:  startedAt,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("[owner] Pibot Owner Panel API listening on http://%s (probe every %s)", cfg.Addr, cfg.ProbeInterval)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		log.Printf("[owner] shutting down gracefully...")
	case err := <-errCh:
		if err != nil {
			log.Fatalf("[owner] server error: %v", err)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}

func resolveWebDist(configured string) string {
	candidates := []string{
		configured,
		filepath.Join("Owner", "web", "dist"),
		filepath.Join("web", "dist"),
		filepath.Join("..", "web", "dist"),
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "..", "web", "dist"),
			filepath.Join(exeDir, "web", "dist"),
		)
	}
	for _, dir := range candidates {
		if dir == "" {
			continue
		}
		if info, err := os.Stat(filepath.Join(dir, "index.html")); err == nil && !info.IsDir() {
			return dir
		}
	}
	return ""
}

func makeTenantOwnerLookup(pool *pgxpool.Pool) auth.LookupFunc {
	return func(ctx context.Context, email string) (auth.CredentialRecord, error) {
		var rec auth.CredentialRecord
		err := pool.QueryRow(ctx, `
			SELECT id, name, email, role, password_hash
			FROM tenants
			WHERE LOWER(email) = LOWER($1) AND LOWER(role) = 'owner'
			LIMIT 1
		`, email).Scan(
			&rec.Identity.ID,
			&rec.Identity.Name,
			&rec.Identity.Email,
			&rec.Identity.Role,
			&rec.PasswordHash,
		)
		return rec, err
	}
}
