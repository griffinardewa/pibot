package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	coreanalytics "pibot/shared/core/analytics"
	"pibot/shared/core/bus"
	"pibot/shared/core/communication"
	"pibot/shared/core/control"
	coredb "pibot/shared/core/db"
	coreguard "pibot/shared/core/guard"
	coresettings "pibot/shared/core/settings"
	"pibot/shared/core/tenant"
	"pibot/telegram/internal/config"
	"pibot/telegram/internal/gateway"
	"pibot/telegram/internal/handler"
	"pibot/telegram/internal/router"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg := config.Load()
	if cfg.BotToken == "" {
		log.Fatal("TELEGRAM_BOT_TOKEN wajib diisi")
	}
	if cfg.DatabaseURL == "" {
		log.Fatal("DATABASE_URL wajib diisi")
	}

	poolCfg, err := coredb.ParsePoolConfig(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("parse postgres pool config: %v", err)
	}
	poolCfg.MinConns = 2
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
		pgBus := bus.NewPostgresBusWithNotify(pool, os.Getenv("DATABASE_URL_UNPOOLED"))
		eventBus = pgBus
		eventBusHealthCheck = func(_ context.Context) error {
			if !pgBus.ListenConnected() {
				return errors.New("postgres LISTEN connection is not active")
			}
			return nil
		}
	}

	repo := tenant.NewPostgresRepository(pool)
	ctrl := control.NewService(repo, eventBus)
	tgClient := gateway.NewClient(cfg.BotToken)
	if err := tgClient.SetMyCommands(ctx, []gateway.BotCommand{
		{Command: "start", Description: "Mulai / cek tautan akun"},
		{Command: "help", Description: "Daftar semua perintah"},
		{Command: "inbox", Description: "Pengumuman dari Owner"},
		{Command: "lapor", Description: "Kirim laporan ke Owner"},
		{Command: "tiket", Description: "Status & balasan tiket"},
		{Command: "bots", Description: "Daftar bot WhatsApp"},
		{Command: "use", Description: "Pilih bot aktif"},
		{Command: "newbot", Description: "Buat profil bot baru"},
		{Command: "status", Description: "Status & kuota bot"},
		{Command: "sys", Description: "Kesehatan sistem Telegram"},
		{Command: "quota", Description: "Cek kuota harian akun"},
		{Command: "setpack", Description: "Ubah footer stiker WA"},
		{Command: "analytics", Description: "Statistik pemakaian"},
		{Command: "pair", Description: "Minta QR pairing WA"},
		{Command: "startbot", Description: "Nyalakan sesi bot"},
		{Command: "pause", Description: "Jeda sesi bot"},
		{Command: "restart", Description: "Restart sesi bot"},
		{Command: "groups", Description: "Daftar grup & kuota"},
		{Command: "syncgroups", Description: "Sinkron grup dari WA"},
		{Command: "groupadd", Description: "Aktifkan slot grup"},
		{Command: "groupdel", Description: "Hapus slot grup"},
		{Command: "groupon", Description: "Aktifkan bot di grup"},
		{Command: "groupoff", Description: "Matikan bot di grup"},
		{Command: "groupmode", Description: "Atur mode grup"},
		{Command: "groupguard", Description: "Atur guard moderasi grup"},
		{Command: "leavegroup", Description: "Keluarkan bot dari grup"},
		{Command: "features", Description: "Daftar fitur bot"},
		{Command: "feature", Description: "Toggle fitur bot"},
		{Command: "setprefix", Description: "Ubah prefix perintah"},
		{Command: "scope", Description: "Atur scope respon bot"},
		{Command: "public", Description: "Toggle mode publik"},
		{Command: "maintenance", Description: "Toggle mode maintenance"},
		{Command: "owneradd", Description: "Tambah pengelola WA"},
		{Command: "ownerdel", Description: "Hapus pengelola WA"},
		{Command: "allow", Description: "Beri izin kontrol WA"},
		{Command: "unallow", Description: "Cabut izin kontrol WA"},
		{Command: "logout", Description: "Hapus sesi login WA"},
		{Command: "delete", Description: "Hapus profil bot permanen"},
		{Command: "confirm", Description: "Konfirmasi aksi sensitif"},
	}); err != nil {
		log.Printf("warning: setMyCommands failed: %v", err)
	}
	h := handler.New(repo, ctrl, eventBus, tgClient)
	analytics := coreanalytics.NewPostgresTracker(pool)
	quota := coreguard.NewPostgresQuotaLedger(pool, 50, 0)
	h.SetSharedState(
		coreguard.NewPostgresBanRegistry(pool),
		quota,
		analytics,
	)
	h.StartEventNotifier(ctx)
	r := router.New(h, 20)
	r.SetBanRegistry(h.BanRegistry())
	settingsMgr := coresettings.NewManager(pool)
	if err := settingsMgr.Reload(ctx); err != nil {
		log.Fatalf("load platform settings: %v", err)
	}
	go settingsMgr.Start(ctx, eventBus)
	ctrl.SetGlobalSettings(settingsMgr)
	quota.SetPlanQuotaProvider(settingsMgr.PlanQuota)
	ctrl.SetCommunication(communication.New(pool))
	h.SetGlobalSettings(settingsMgr)
	r.SetGlobalSettings(settingsMgr)

	log.Printf("Pibot Telegram control bot started")
	healthMux := http.NewServeMux()
	healthMux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":                 true,
			"service":            "telegram",
			"settings_loaded_at": settingsMgr.Snapshot().LoadedAt,
			"telegram":           tgClient.Healthy(),
		})
	})
	healthMux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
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
		telegramOK := tgClient.Healthy()
		if !databaseOK || !eventBusOK || !telegramOK {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": false, "service": "telegram", "telegram": telegramOK,
				"database": databaseOK, "eventBus": eventBusOK,
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true, "service": "telegram", "telegram": true, "settings_loaded_at": settingsMgr.Snapshot().LoadedAt,
			"database": true, "eventBus": true,
		})
	})
	healthServer := &http.Server{
		Addr:              cfg.HealthAddr,
		Handler:           healthMux,
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	go func() {
		log.Printf("Telegram health endpoint listening on %s", cfg.HealthAddr)
		if err := healthServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("warning: Telegram health endpoint stopped: %v", err)
		}
	}()
	if err := tgClient.Poll(ctx, func(msgCtx context.Context, msg gateway.IncomingMessage) {
		if msg.IsCallback {
			r.DispatchCallback(msgCtx, msg.ChatID, msg.UserID, msg.MessageID, msg.CallbackID, msg.Username, msg.Text)
			return
		}
		r.Dispatch(msgCtx, msg.ChatID, msg.UserID, msg.Username, msg.Text)
	}); err != nil && ctx.Err() == nil {
		log.Fatalf("telegram poll error: %v", err)
	}

	httpCtx, cancelHTTP := context.WithTimeout(context.Background(), 2*time.Second)
	if err := healthServer.Shutdown(httpCtx); err != nil {
		log.Printf("Telegram health endpoint shutdown: %v", err)
	}
	cancelHTTP()
	drainCtx, cancelDrain := context.WithTimeout(context.Background(), 5*time.Second)
	if err := r.Drain(drainCtx); err != nil {
		log.Printf("telegram router drain timed out: %v", err)
	}
	cancelDrain()
	flushCtx, cancelFlush := context.WithTimeout(context.Background(), 3*time.Second)
	if err := analytics.Flush(flushCtx); err != nil {
		log.Printf("flush analytics: %v", err)
	}
	cancelFlush()
}
