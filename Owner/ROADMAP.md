# Pibot.id — Master Roadmap & Blueprint Ekosistem Owner (A–I)

Dokumen ini menjadi acuan kerja **terstruktur, teraudit, dan bebas halusinasi** untuk membangun seluruh **53 sistem** pada ekosistem **Pibot.id** (`Website/`, `Website/api/`, `Whatsapp/`, `Telegram/`, `shared/`, dan `Owner/`).

---

## 0. Protokol Wajib Sebelum Mengerjakan Fitur Apa Pun

1. **Audit dulu sebelum menulis kode**: baca file target yang disebut di dokumen ini (`shared/`, `Website/api/`, `Whatsapp/`, `Telegram/`, `Owner/`) dan pastikan nama struct/fungsi/kolom masih cocok.
2. **Expand-only database migration**: perubahan DB baru selalu memakai `CREATE TABLE IF NOT EXISTS` / `ALTER TABLE ... ADD COLUMN IF NOT EXISTS` di `migrations/00XX_*.sql` (jangan drop/rename kolom yang sedang dipakai bot).
3. **Isolasi `Owner/`**: panel Owner tetap berjalan di proses & port terpisah (`127.0.0.1:3003`). Komunikasi lintas layanan wajib lewat **PostgreSQL bersama**, **`shared/core/bus`**, atau **internal HTTP**.
4. **Zero silent mutation**: semua aksi Owner yang mengubah data/state wajib menulis baris ke `audit_logs` dengan `actor_type = 'owner'`.
5. **Verifikasi wajib setelah setiap fase**:
   - `go test ./Owner/api/... ./shared/... ./Website/api/... ./Whatsapp/... ./Telegram/...`
   - `go vet ./Owner/api/... ./shared/... ./Website/api/... ./Whatsapp/... ./Telegram/...`
   - `go build -o Owner\.runtime\pibot-owner.exe ./Owner/api/cmd`
   - `cd Owner\web && npm run build`

---

## 1. Hasil Audit Arsitektur Aktual `pibot_id`

| Komponen | Lokasi Nyata | Fakta Hasil Audit (Terverifikasi) |
| --- | --- | --- |
| Workspace Go | `go.work` | Memuat `./Owner/api`, `./Telegram`, `./Website/api`, `./Whatsapp`, `./shared` (Go `1.27.4`). |
| Event Bus & Lease | `shared/core/bus/bus.go` | Konstanta `ChannelBotEvents = "pibot.v1.bot.events"`, `ChannelBotCommands = "pibot.v1.bot.commands"`, interface `EventBus` & `LeaseManager`. Implementasi: `memory.go`, `postgres.go`, `redis.go`. |
| Guard (Ban & Kuota) | `shared/core/guard/guard.go` | `BanRegistry` & `QuotaLedger` (Postgres-backed via `shared_bans`, `shared_quota_usage`). |
| Runtime Telemetry | `shared/core/runtime/runtime.go` | `CollectSnapshot`, `FormatDiagnostics`, `CleanupStaleMediaDirs` (hanya membersihkan prefix temp media WA `pibot-*`). |
| Billing Webhook | `Website/api/internal/billing/webhook.go` | Sudah memiliki `NewWebhookProcessor`, `VerifySignature`, `Process` (HMAC signature verification siap dipakai). |
| Website API | `Website/api/internal/http/server.go` | Menyediakan `/healthz`, `/readyz`, `/api/system/health`, auth `pibot_session`, dashboard SSE, dan proxy `/api/*` dari Fastify (`5175`). |
| WhatsApp Bot | `Whatsapp/internal/bot/handler.go`, `registry.go` | Pipeline pesan masuk: `onMessage` → `parseCommand` → `lookupCommand` → `CooldownLimiter.Allow` → `planAllows`. Session/lease berada di `Whatsapp/internal/gateway/session/`. |
| Telegram Bot | `Telegram/internal/router/router.go`, `handler/handler.go` | `Router.Dispatch` (rate limit `allow`, ban check `SetBanRegistry`, graceful `Drain`). Handler: `SetSharedState`, `StartEventNotifier`, `OnStart`, `OnBots`, `OnPair`, `OnAllow`, `OnSensitiveRequest`, `OnConfirm`. |
| Owner Panel | `Owner/api/`, `Owner/web/` | Sudah memiliki **12 tab aktif**: Overview (SSE + sparkline + insiden), Maintenance (`system_settings`), Users (CRUD + password + expiry + sessions), Fleet Bot (CRUD + policies + lease + 3 mode power), Grup WA (CRUD moderasi + auto-reply + warn), Billing (`plans`, `promo_codes`, `invoices`), Ops & Support (log viewer + broadcast queue + tiket), Analitik (top user/grup/error/slowest + CSV), Moderasi (ban + kuota), Audit Logs (JSON viewer), SQL & Sesi (SQL console + global sessions), Pengaturan. |
| Migrasi DB | `migrations/0001` – `0011` | `0011_owner_platform_systems.sql` sudah membuat `system_settings`, `plans`, `promo_codes`, `invoices`, `broadcasts`, `support_tickets`, `support_messages`. |

**Legenda Status:**
- `✅ READY` — sudah berjalan penuh di `Owner/`.
- `🟡 PARTIAL` — UI / tabel DB / helper sudah ada, tinggal penyambungan enforcement atau worker di `Website/api`, `Whatsapp`, `Telegram`.
- `⬜ NEW` — belum ada tabel atau implementasi, harus dirancang & dibangun baru.

---

## 2. Blueprint Detail 53 Sistem (Kategori A – I)

### A. Enforcement Real-Time & Kontrol Bot (Integrasi Aktif)

| # | Sistem | Status | Titik Integrasi Nyata | Kebutuhan DB / Bus | Definition of Done |
| --- | --- | --- | --- | --- | --- |
| 1 | **Live Maintenance Enforcer** | `✅ READY` | `Website/api/internal/http/server.go`, `Whatsapp/internal/bot/handler.go` (`onMessage`), `Telegram/internal/router/router.go` (`Dispatch`), `shared/core/settings/settings.go` | Reuse `system_settings` (`key='maintenance'`). Broadcast perubahan via `ChannelBotCommands`. | Toggle ON di Owner memblokir request non-owner ≤2 detik di Web/API/WA/Tele dan mengirim pesan kustom. |
| 2 | **Global Feature Kill-Switch Enforcer** | `✅ READY` | `Whatsapp/internal/bot/registry.go` (`lookupCommand`), `Whatsapp/internal/bot/handler.go`, `shared/core/settings/settings.go` | Reuse `system_settings` (`key='feature_flags'`). | Menambahkan `downloader` ke `disabled_features` langsung menonaktifkan fitur di semua bot tanpa restart. |
| 3 | **Force Reconnect / Logout Bot WA** | `✅ READY` | `Owner/api/internal/http/server.go`, `Owner/api/cmd/main.go`, `Owner/web/src/components/BotsView.svelte` | Publish `bot.EventControlCmd` (`restart`/`logout`/`pause`/`start`) ke `bus.ChannelBotCommands`. | Tombol **Reconnect** & **Logout WA** aktif di modal detail bot. |
| 4 | **Remote Bot Impersonate / Test Runner** | `⬜ NEW` | `Whatsapp/internal/bot/handler.go`, `Owner/api/internal/http/server.go` | Internal HTTP endpoint simulasi command dry-run (tanpa kirim ke grup publik). | Owner bisa menguji command (mis. `.menu`, `.ping`) pada bot tertentu dan melihat respon + latensi ms. |
| 5 | **Remote Service Supervisor** | `⬜ NEW` | `Owner/api/internal/supervisor/` (baru), `Website/.runtime/` | File PID/state lokal atau supervisor daemon ringan (`127.0.0.1`). | Tombol Start / Stop / Restart `pibot-api`, `pibot-wa`, `pibot-telegram` dengan konfirmasi ganda & log hasil. |
| 6 | **Live Config Hot-Reload** | `✅ READY` | `shared/core/bus/bus.go` (`ChannelBotCommands`), `shared/core/settings/settings.go`, `Owner/api/cmd/main.go` | Publish event `config.reload` saat `POST /api/owner/platform/settings/{key}` dipanggil. | Perubahan `command_cooldown_sec`, `rate_limit_per_min`, `max_media_mb` aktif instan di seluruh layanan. |
| 7 | **Bot Pool Migrator** | `⬜ NEW` | `Whatsapp/internal/gateway/session/leases.go`, `shared/core/bus/bus.go` (`LeaseManager`) | Tabel `bot_instance_leases` (sudah ada) + command `bot.migrate`. | Release lease di instance lama & trigger claim di instance target tanpa duplikasi sesi. |
| 8 | **Auto-Healing Watchdog** | `⬜ NEW` | `Owner/api/internal/monitor/watchdog.go` (baru) | Reuse `bot_instance_leases`, `bots.status`, `monitor.Prober`. | Deteksi otomatis bot `reconnecting` > X menit / lease expired orphan → trigger reconnect & catat insiden. |

---

### B. Sistem Billing, Keuangan & Monetisasi

| # | Sistem | Status | Titik Integrasi Nyata | Kebutuhan DB / Bus | Definition of Done |
| --- | --- | --- | --- | --- | --- |
| 9 | **Payment Gateway Webhook Otomatis** | `🟡 PARTIAL` | `Website/api/internal/billing/webhook.go` (`WebhookProcessor`) | Reuse `invoices`, `plans`, `tenants`. Tambah tabel `billing_webhook_events` (idempotency key). | Webhook QRIS/Midtrans/Tripay/Xendit terverifikasi signature → invoice `paid` → plan & `expires_at` user otomatis aktif. |
| 10 | **Dompet / Saldo User (Credit System)** | `✅ READY` | `Owner/api/internal/platform/billing_ext.go`, `Owner/web/src/components/BillingView.svelte` | Tabel `user_wallets` & `wallet_ledger` (auto-created). | Adjust saldo (+ / -) atomik + ledger & audit log di tab Billing. |
| 11 | **Sistem Referral / Afiliasi** | `✅ READY` | `Owner/api/internal/platform/billing_ext.go`, `Owner/web/src/components/BillingView.svelte` | Tabel `referral_codes` (auto-created). | CRUD kode referral & komisi % di tab Billing. |
| 12 | **Auto-Renewal & Reminder Tagihan** | `⬜ NEW` | `Owner/api/internal/scheduler/`, `Telegram/internal/handler/handler.go` | Tabel `billing_reminders_sent` (`tenant_id`, `stage`: `h7`/`h3`/`h1`, `period_key`). | Worker harian kirim notif H-7, H-3, H-1 ke Telegram/WA tanpa duplikasi kirim. |
| 13 | **Upgrade Prorate / Add-on Slot Bot** | `✅ READY` | `Owner/api/internal/platform/billing_ext.go`, `Owner/web/src/components/BillingView.svelte` | Tabel `tenant_addons` (auto-created). | Grant add-on `+Bot Slot` / `+Kuota` dengan audit log di tab Billing. |
| 14 | **Laporan Keuangan & MRR** | `🟡 PARTIAL` | `Owner/api/internal/queries/`, `Owner/web/src/components/BillingView.svelte` | Reuse `invoices` & `tenants`. | Grafik pendapatan harian/bulanan, MRR, ARPU, churn rate, dan tombol export CSV. |
| 15 | **Refund & Dispute Log** | `✅ READY` | `Owner/api/internal/platform/billing_ext.go`, `Owner/web/src/components/BillingView.svelte` | Tabel `invoice_refunds` (auto-created). | Catat refund terhadap invoice + audit log di tab Billing. |

---

### C. Keamanan, Anti-Abuse & Compliance

| # | Sistem | Status | Titik Integrasi Nyata | Kebutuhan DB / Bus | Definition of Done |
| --- | --- | --- | --- | --- | --- |
| 16 | **WAF / Rate Limiter UI** | `✅ READY` | `Owner/api/internal/security/security.go`, `Owner/api/internal/http/server.go`, `Owner/web/src/components/SecurityView.svelte` | Tabel `ip_rules` (`cidr`, `action`: `block`/`allow`, `reason`, `expires_at`). | Middleware menolak IP/CIDR terblokir dengan HTTP `403` (loopback selalu aman). |
| 17 | **Blacklist & Whitelist Nomor/JID/Domain** | `✅ READY` | `Owner/api/internal/security/security.go`, `Owner/web/src/components/SecurityView.svelte` | Tabel `global_domain_rules` (`pattern`, `action`, `reason`) + reuse `shared_bans`. | CRUD domain blacklist/whitelist aktif di tab Keamanan. |
| 18 | **Anomaly & Abuse Detector** | `⬜ NEW` | `shared/core/guard/`, `Owner/api/internal/monitor/` | Counter sliding-window per user/JID di memori + auto-insert `shared_bans` sementara. | Flooding > ambang batas otomatis memicu ban sementara & alert Telegram owner. |
| 19 | **2FA / TOTP untuk Owner** | `⬜ NEW` | `Owner/api/internal/auth/auth.go`, `Owner/web/src/components/LoginView.svelte` | Tabel `owner_totp` (`email`, `secret_enc`, `recovery_hashes`, `enabled`). | Login Owner mewajibkan 6-digit OTP setelah password valid + mendukung recovery code. |
| 20 | **Login History & Device Tracker** | `✅ READY` | `Owner/api/internal/security/security.go`, `Owner/api/internal/http/server.go`, `Owner/web/src/components/SecurityView.svelte` | Tabel `login_history` (`actor_type`, `email`, `ip`, `user_agent`, `success`, `reason`, `created_at`). | Setiap login Owner (sukses/gagal) tercatat otomatis dan tampil di tab Keamanan. |
| 21 | **Secret & API Key Vault Manager** | `⬜ NEW` | `Owner/api/internal/vault/` (baru) | Tabel `secret_vault` (`key`, `value_enc`, `updated_at`) dengan enkripsi AES-256-GCM dari master key env. | Simpan/rotasi key pihak ketiga tanpa tampil plaintext setelah disimpan. |
| 22 | **RBAC / Multi-Staff Admin Roles** | `⬜ NEW` | `Owner/api/internal/auth/auth.go`, `Owner/api/internal/http/server.go` | Tabel `admin_roles` & `admin_permissions` (`super_owner`, `admin`, `finance`, `cs`, `viewer`). | Middleware `requirePerm("users.write")` melindungi setiap route Owner (CS tidak bisa buka SQL Console). |
| 23 | **Audit Diff Viewer** | `🟡 PARTIAL` | `Owner/api/internal/actions/postgres.go`, `Owner/web/src/components/LogsView.svelte` | Simpan `{ before, after }` di kolom `audit_logs.detail` (JSONB sudah ada). | Modal Log menampilkan diff visual *sebelum vs sesudah*. |

---

### D. Automasi, Scheduler & Worker

| # | Sistem | Status | Titik Integrasi Nyata | Kebutuhan DB / Bus | Definition of Done |
| --- | --- | --- | --- | --- | --- |
| 24 | **Cron Job / Task Scheduler UI** | `✅ READY` | `Owner/api/internal/scheduler/scheduler.go`, `Owner/web/src/components/OpsView.svelte` | Tabel `scheduled_jobs` (auto-created + seeded). | Job otomatis (`cleanup_expired_sessions`, `cleanup_expired_leases`, `cleanup_temp_media`, `retention_old_logs`) dengan toggle & **Run Now**. |
| 25 | **Background Job Queue Monitor** | `⬜ NEW` | `Whatsapp/internal/bot/workers.go`, `media_pool.go`, `Owner/api/` | Tabel `job_queue` atau counter worker aktif via internal HTTP WA. | Melihat antrean proses media/PDF/video, status gagal, dan tombol retry. |
| 26 | **Webhook Outbound Manager** | `⬜ NEW` | `Owner/api/internal/webhooks/` (baru), `shared/core/bus/` | Tabel `outbound_webhooks` (`url`, `secret`, `events`, `is_active`) & `webhook_deliveries`. | Event `user.registered`, `service.down`, `invoice.paid` terkirim dengan HMAC signature & retry backoff. |
| 27 | **Auto-Cleanup Media Temp** | `✅ READY` | `shared/core/runtime/runtime.go` (`CleanupStaleMediaDirs`), `Owner/api/internal/http/server.go`, `Owner/web/src/components/OpsView.svelte` | Tidak perlu tabel baru (reuse helper yang sudah ada). | Owner menampilkan tombol *Bersihkan Temp Media* (`POST /api/owner/ops/cleanup-temp`). |

---

### E. Komunikasi, CRM & Support

| # | Sistem | Status | Titik Integrasi Nyata | Kebutuhan DB / Bus | Definition of Done |
| --- | --- | --- | --- | --- | --- |
| 28 | **Broadcast Worker Terjadwal** | `🟡 PARTIAL` | `Owner/api/internal/ops/` (baru), `Telegram/internal/gateway/telegram.go`, `Website/api/` | Reuse tabel `broadcasts` + tambah `broadcast_deliveries`. | Eksekutor nyata mengirim pesan bertahap (throttle anti-ban) & mengupdate status `sending → sent`. |
| 29 | **In-App Notification Center** | `⬜ NEW` | `Website/api/internal/http/`, `Website/src/` | Tabel `user_notifications` (`id`, `tenant_id`, `title`, `body`, `read_at`, `created_at`). | Lonceng notifikasi di dashboard Website user tersinkron dengan broadcast/tiket. |
| 30 | **User Notes & Tagging (CRM)** | `✅ READY` | `Owner/api/internal/platform/content_ext.go`, `Owner/web/src/components/OpsView.svelte` | Tabel `tenant_notes` (auto-created). | Tambah & lihat catatan internal + tags per user di tab Ops. |
| 31 | **Live Chat / Support Bridge** | `🟡 PARTIAL` | `Telegram/internal/handler/handler.go`, `Owner/api/internal/platform/` | Reuse `support_tickets` & `support_messages`. | User kirim `/lapor <pesan>` di Telegram → muncul di `Ops & Support` Owner → balasan Owner terkirim balik ke Telegram user. |
| 32 | **FAQ & Changelog Publisher** | `✅ READY` | `Owner/api/internal/platform/content_ext.go`, `Owner/web/src/components/PlatformView.svelte` | Tabel `cms_articles` (auto-created). | CRUD artikel FAQ & Changelog di tab Maintenance/Platform. |
| 33 | **Feedback & Feature Voting Board** | `⬜ NEW` | `Website/api/internal/http/`, `Owner/web/` | Tabel `feedback_items` & `feedback_votes`. | User kirim saran & vote; Owner bisa ubah status (`planned`/`in_progress`/`done`). |

---

### F. Observability, Infrastruktur & Performa

| # | Sistem | Status | Titik Integrasi Nyata | Kebutuhan DB / Bus | Definition of Done |
| --- | --- | --- | --- | --- | --- |
| 34 | **System Resource Monitor (Host OS)** | `✅ READY` | `Owner/api/internal/monitor/host.go`, `Owner/web/src/components/InfraView.svelte` | Tidak perlu tabel baru. | Menampilkan OS/Arch, CPU, RAM Owner, goroutines, dan Disk free/used drive workspace. |
| 35 | **PostgreSQL Health & Slow Query Inspector** | `✅ READY` | `Owner/api/internal/queries/infra.go`, `Owner/web/src/components/InfraView.svelte` | Read-only query ke `pg_stat_activity`, `pg_stat_user_tables`, `pg_statio_user_tables`. | Menampilkan koneksi aktif, cache hit ratio, 15 tabel terbesar, dan query aktif. |
| 36 | **Redis / Event Bus Inspector** | `⬜ NEW` | `shared/core/bus/redis.go`, `Owner/api/internal/monitor/` | Perintah `INFO memory`, `DBSIZE`, lag subscriber. | Kartu diagnostik Redis/PostgresBus di Overview atau tab Infrastruktur. |
| 37 | **Error & Panic Tracker Terpusat** | `✅ READY` | `Owner/api/internal/queries/infra.go`, `Owner/web/src/components/InfraView.svelte` | Tabel `error_events` (auto-created). | Error terkelompok; Owner bisa Resolve/Mute. |
| 38 | **Uptime Status Page Publik** | `⬜ NEW` | `Website/api/internal/http/`, `Owner/api/internal/monitor/` | Tabel `uptime_samples` (agregasi per menit/jam). | Endpoint publik sanitasi `/api/system/status-page` (uptime 30/90 hari tanpa info internal sensitif). |
| 39 | **Synthetic Health Probe** | `⬜ NEW` | `Owner/api/internal/monitor/synthetic.go` (baru) | Reuse `monitor.Prober`. | Menguji alur nyata (DB read → internal API → bot readyz) & catat latensi end-to-end. |

---

### G. Kontrol Fitur & Konten Bot

| # | Sistem | Status | Titik Integrasi Nyata | Kebutuhan DB / Bus | Definition of Done |
| --- | --- | --- | --- | --- | --- |
| 40 | **Dynamic Command Registry & Alias Editor** | `🟡 PARTIAL` | `Whatsapp/internal/bot/registry.go` (`buildCommandSpecs`), `Owner/api/` | Tabel `command_overrides` (`command_key`, `enabled`, `aliases JSONB`, `min_plan`, `description`, `cooldown_sec`). | Tambah alias/ubah min_plan/matikan command dari panel tanpa compile ulang. |
| 41 | **Global Custom Auto-Reply / Knowledge Base** | `✅ READY` | `Owner/api/internal/platform/content_ext.go`, `Owner/web/src/components/PlatformView.svelte` | Tabel `global_auto_replies` (auto-created). | CRUD global auto-reply (`exact`/`contains`) di tab Maintenance/Platform. |
| 42 | **AI Prompt & Model Manager** | `⬜ NEW` | `system_settings` (`key='ai_config'`), modul AI masa depan | Reuse `system_settings` + tabel `ai_usage_daily`. | Atur system prompt, model default, max token, dan limit biaya harian per user. |
| 43 | **Custom Branding / White-Label per Plan** | `🟡 PARTIAL` | `bot_access_policies.sticker_pack_*`, `shared/core/tenant/` | Tambah kolom `footer_text` & `hide_watermark` di `bot_access_policies`. | User paket tertentu bisa menghapus watermark `Pibot.id`. |
| 44 | **A/B Testing & Beta Rollout** | `⬜ NEW` | `shared/core/settings/`, `Owner/api/` | Tabel `feature_rollouts` (`feature_key`, `rollout_pct`, `beta_tenant_ids JSONB`, `is_active`). | Fitur baru hanya aktif untuk persentase user atau daftar `beta_testers`. |

---

### H. Data, Backup & Disaster Recovery

| # | Sistem | Status | Titik Integrasi Nyata | Kebutuhan DB / Bus | Definition of Done |
| --- | --- | --- | --- | --- | --- |
| 45 | **Scheduled Auto-Backup + Restore UI** | `🟡 PARTIAL` | `Owner/api/internal/platform/postgres.go` (`ExportBackup`) | Simpan file snapshot lokal di `Owner/.backups/` + tabel `backup_runs` (opsi upload S3/R2). | Backup otomatis harian, daftar riwayat, download, dan restore per tabel dengan konfirmasi ganda. |
| 46 | **Data Retention Policy** | `✅ READY` | `Owner/api/internal/scheduler/scheduler.go` | Simpan di `system_settings` (`key='retention'`, default 90 hari). | Job `retention_old_logs` otomatis menghapus `audit_logs` & `group_mod_logs` lama. |
| 47 | **Migration Manager** | `✅ READY` | `migrations/`, `Owner/api/internal/queries/infra.go`, `Owner/web/src/components/InfraView.svelte` | Read-only scan file `migrations/*.sql`. | Tab Infrastruktur menampilkan seluruh file migrasi SQL beserta ukurannya. |
| 48 | **GDPR / Privacy Export** | `✅ READY` | `Owner/api/internal/queries/business.go`, `Owner/web/src/components/UsersView.svelte` | Reuse `tenants`, `bots`, `invoices`, `audit_logs`. | Tombol **Export JSON** di modal detail user (`GET /api/owner/users/{id}/export`). |

---

### I. Analitik Produk & Bisnis

| # | Sistem | Status | Titik Integrasi Nyata | Kebutuhan DB / Bus | Definition of Done |
| --- | --- | --- | --- | --- | --- |
| 49 | **Cohort Retention & Churn Analysis** | `⬜ NEW` | `Owner/api/internal/queries/`, `Owner/web/src/components/AnalyticsView.svelte` | Reuse `tenants.created_at` & `bot_daily_users` / `web_sessions`. | Tabel/matriks persentase user tetap aktif H+7, H+30, H+90 berdasarkan bulan daftar. |
| 50 | **Funnel Onboarding** | `✅ READY` | `Owner/api/internal/queries/business.go`, `Owner/web/src/components/AnalyticsView.svelte` | Reuse `tenants`, `bots`. | Bar visual konversi: Daftar → Link Telegram → Buat Bot → Bot Connected → Upgrade Paid. |
| 51 | **Heatmap Jam Sibuk** | `⬜ NEW` | `Whatsapp/internal/bot/metrics.go`, `Owner/api/` | Tambah tabel `bot_hourly_metrics` (`day`, `hour`, `inbound`, `outbound`, `commands`). | Grid heatmap 7×24 untuk memilih jam paling sepi saat maintenance. |
| 52 | **Bot Reliability Score** | `✅ READY` | `Owner/api/internal/queries/business.go`, `Owner/web/src/components/AnalyticsView.svelte` | Reuse `bots`, `bot_instance_leases`, `bot_daily_features`. | Skor 0–100 tiap bot berdasarkan status, lease aktif, dan rasio sukses 7 hari. |
| 53 | **Export Laporan Otomatis Harian/Mingguan** | `⬜ NEW` | `Owner/api/internal/scheduler/`, bot Telegram alert | Reuse `queries.GetOverview`, `queries.GetAnalytics`, `platform.alerts`. | Ringkasan KPI otomatis terkirim ke Telegram Owner setiap pagi jam `08:00`. |

---

## 3. Urutan Fase Eksekusi (Disarankan)

| Fase | Cakupan Item | Dampak Utama |
| --- | --- | --- |
| **Fase 1 — Enforcement Nyata** | #1, #2, #6, #27 | Toggle Maintenance, Feature Kill-Switch, dan limit dari Owner benar-benar ditegakkan real-time di `Website/api`, `Whatsapp`, dan `Telegram`. |
| **Fase 2 — Infrastruktur & Observability** | #34, #35, #36, #37, #39, #47 | Pantau CPU/RAM/Disk host, slow query PostgreSQL, error tracker terpusat, dan versi migrasi SQL. |
| **Fase 3 — Keamanan Tingkat Tinggi** | #16, #17, #18, #19, #20, #22, #23 | 2FA TOTP Owner, WAF/IP blocklist, login history, anomaly detector, diff viewer, dan RBAC staf. |
| **Fase 4 — Kontrol Bot & Automation** | #3, #4, #5, #7, #8, #24, #25, #45, #46 | Force reconnect/logout WA, supervisor restart layanan, cron scheduler, auto-backup + restore, retention log. |
| **Fase 5 — Monetisasi Penuh** | #9, #10, #11, #12, #13, #14, #15 | Payment gateway otomatis, wallet saldo, referral, reminder tagihan, add-on slot bot, MRR & refund log. |
| **Fase 6 — Komunikasi & Konten** | #26, #28, #29, #30, #31, #32, #33, #40, #41, #43, #44 | Broadcast worker nyata, bridge tiket ↔ Telegram, notifikasi dashboard, CRM tag, command registry, A/B rollout. |
| **Fase 7 — Analitik Bisnis & Skalabilitas** | #38, #42, #48, #49, #50, #51, #52, #53 | Status page publik, cohort retention, onboarding funnel, heatmap 7×24, reliability score, laporan pagi Telegram otomatis. |

---

## 4. Checklist Verifikasi Tiap Selesai 1 Fase

- [ ] Audit file sumber nyata sebelum edit (tanpa asumsi nama fungsi/kolom).
- [ ] Migrasi SQL bersifat *expand-only* di `migrations/`.
- [ ] Semua mutasi Owner menulis ke `audit_logs`.
- [ ] Unit test Go ditambahkan & lulus (`go test`).
- [ ] `go vet` bersih di seluruh modul `go.work`.
- [ ] Build `Owner\.runtime\pibot-owner.exe` dan `Owner\web\dist` sukses tanpa warning.
- [ ] `Owner/ROADMAP.md` diperbarui statusnya (`⬜ NEW` → `🟡 PARTIAL` → `✅ READY`).
