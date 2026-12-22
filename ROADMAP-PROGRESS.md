# Progres implementasi roadmap Pibot.id

Dokumen ini mencatat bukti implementasi dan pengujian dari [roadmap utama](ROADMAP-IMPLEMENTASI.md). Status `verified` memerlukan implementasi dan pengujian jalur penggunaan terkait. Fitur dengan uji fixture belum menjadi bukti penggunaan akun WhatsApp nyata.

## Fase 0 — Baseline dan kontrak

| ID | Status | Bukti / pekerjaan |
| --- | --- | --- |
| F0-01 | verified | Inventaris di bawah, katalog kemampuan API serta tes kesesuaian dengan dispatcher. |
| F0-02 | verified | Matriks akses, klasifikasi data dasar, uji status bot lintas tenant dan filter stream event. |
| F0-03 | verified | Fixture HTTP WA untuk status online/offline dan pairing, simulasi receipt melalui SSE, PostgreSQL 16 dan Redis 7 disposable pada loopback. Worker/sink delivery aktual akan ditambahkan di Fase 1. |
| F0-04 | verified | `DashboardCapabilities` pada bootstrap/status. `botAction` menangani aksi yang belum tersedia melalui katalog server dan tetap kompatibel dengan API lama. Tes Go dan browser metadata lulus. |
| F0-05 | verified | Baseline `go test` seluruh modul Go lulus; `npm test` Website lulus 12/12 sebelum perubahan Fase 0. |

### Inventaris command WhatsApp

| Kelompok / scope | Command | Hak minimum saat baseline | Referensi UI / domain |
| --- | --- | --- | --- |
| Umum | `.menu`, `.ping`, `.status`, `.quota` | Publik sesuai policy | Settings, statistik, kuota |
| Kontrol | `.bot`, `.ban`, `.unban` | Owner/nomor yang diizinkan menurut `CanRunSensitiveCommand` dan handler | Channels, Settings, Community |
| Media / semua chat | `.sticker`, `.stickeraudio`, `.addaudio`, `.batal`, `.toimg`, `.tovid`, `.toaudio`, `.vn`, `.meme`, `.smeme`, `.brat`, `.bratvid`, `.qc` | Publik sesuai policy | Feature catalog dan media worker |
| Downloader / semua chat | `.x`, `.tt`, `.yt`, `.th`, `.fb`, `.ig`, `.spoti`, `.mf` | Publik sesuai policy | Feature catalog dan downloader |
| Utilitas / semua chat | `.qr`, `.scanqr`, `.topdf`, `.pdftoimg`, `.pdfmerge`, `.pdfhapus`, `.pdfsplit`, `.resi`, `.kurir` | Publik sesuai policy | Feature catalog dan media worker |
| Grup admin | `.kick`, `.hidetag`, `.tagall`, `.open`, `.close`, `.promote`, `.demote`, `.delete`, `.warn`, `.unwarn`, `.setrules` | Admin grup atau owner, dengan pemeriksaan admin bot untuk operasi native | Community, feature catalog, group admin |
| Grup umum | `.warnings`, `.rules`, `.tagadmin`, `.groupinfo` | Anggota grup sesuai policy | Community |

Semua 51 `FeatureSpec` memiliki min plan `free` pada baseline. Alias berbagi key di `Whatsapp/internal/bot/registry.go`; metadata role aktual seperti `.ban` dan `.unban` diperiksa di handler. `shared/core/control/features.go` menyimpan katalog feature key yang tersedia untuk website/Telegram. `.bot` mempunyai dispatcher kontrol tersendiri.

### Inventaris aksi dashboard

| Area | Aksi yang telah memiliki handler pada baseline | Aksi yang perlu diimplementasikan |
| --- | --- | --- |
| Koneksi/policy | `start_session`, `stop_session`, `restart_session`, `logout`, `remove_number`, `status`, `allow_wa`, `unallow_wa`, `features`, `feat_global`, `toggle_feature`, `setprefix`, `scope`, `public`, `maintenance` | `commands`, `command_toggle`, `command_role`, `feat_group`, `feat_user`, cooldown per pengguna |
| Analitik | `activity_chart`, `activity_report`, `stats`, `topcommands`, `topusers` | `export`, `autoreport`, `backup`, `autobackup`, `restore`, `list_backups` (placeholder) |
| Grup | `groups`, `addgroup`, `delgroup`, `groupinfo`, `groupon`, `groupoff`, `leavegroup`, `groupmessages`, `grouprules`, `groupwarns`, `groupwarns_clear`, `groupmodconfig`, `groupnotes_list`, `groupnotes_save`, `groupnotes_delete`, `groupclone`, `groupmodlogs`, `grouplockdown`, `groupannounce`, `groupmode`, `groupguard` | `modlog`, warning lanjutan, jadwal, peserta/invite, moderasi media/report |
| Member | — | `users`, `user_info`, `adduser`, `deluser`, `setlevel`, `setlimit`, `resetlimit`, `ban`, `unban`, `listban` |
| Pengiriman pesan | — | `send`, `sendgroup`, `sendmedia`, `queue`, `antiban`, `antiban_toggle`, `safemode`, `setdelay`, `ratelimit`, `pausequeue`, `resumequeue`, `clearqueue`, `schedule`, `schedules`, `delschedule`, `broadcast`, `broadcast_history` |
| Respons/otomatisasi | — | `responses`, `setstyle`, `setlang`, `setresponse`, `preview`, `resetresp`, `officehours`, `setofficehours`, `adaptlevel`, `learning`, `learn_stats`, `learn_user`, `learn_group`, `learn_reset`, `learn_export`, `forward`, `notif_status`, `mute`, `addkeyword`, `delkeyword`, `vip_number`, sakelar notifikasi dinamis |
| Panel akun/integrasi | Auth/profile, linkage Telegram, account inbox/tiket; webhook billing telah mendapat perubahan baru | Placeholder reset/ubah password, 2FA, sesi perangkat, Google login, arsip/penghapusan akun, API key, webhook eksternal, undangan workspace, AI persona dan kredit |

Katalog server di `Website/api/internal/http/capabilities.go` ditest terhadap semua case pada `handleLegacyBotAction` (placeholder `list_backups` dikecualikan sampai benar-benar tersedia). Daftar ini meliputi 48 aksi literal yang belum didukung pada audit dan tambahan aksi dinamis dari modul `controls.js`, `switches.js`, `messaging.js` serta halaman panel.

Source code berubah setelah audit terdahulu. Migrasi existing `0012_broadcast_inbox.sql`, `shared/core/communication` dan `shared/core/billing` perlu digunakan dalam fase terkait. Nomor migrasi selanjutnya mengikuti nomor yang belum dipakai.

### Matriks akses dan data

| Actor | Batas akses existing / arah implementasi |
| --- | --- |
| Website | Cookie akun dan tenant ID harus sama dengan bot. `GetBotWithPolicy` memanggil kontrol shared. |
| WA pemilik/pengguna yang diizinkan | Nomor WA terdaftar dalam access policy. Self-message tidak memperoleh akses kontrol sensitif secara otomatis. |
| Admin grup | Pemeriksaan keanggotaan dan role berdasarkan WhatsApp. Bot perlu izin native terkait untuk operasi admin. |
| Member biasa | PublicFeatures, scope, grup terdaftar aktif, feature flag, ban dan kuota. |
| Owner platform | `ChannelOwner`, identitas Owner dan tenant target; mutasi dicatat ke audit log. |
| Telegram pengelola | Tenant linkage atau Telegram ID yang diizinkan sesuai access policy. |
| Tim workspace/API key/system | Scope resource, role dan identitas eksekutor akan ditambahkan dalam fase terkait. Pekerjaan asinkron mempertahankan tenant/bot dan actor/intent asal. |

Konfigurasi bot dan grup bersifat tenant/bot-scoped. Isi percakapan, media, konteks AI dan data kontak memerlukan kontrol baca, konfigurasi retensi serta isolasi identitas. Token login, API key, provider key dan material autentikasi perangkat merupakan secret. Backup konfigurasi dan backup sesi harus dipisahkan serta dicegah dari akses lintas tenant. `bot_instance_leases` menjamin pemegang sesi, sedangkan kontrol job akan memeriksa lease/generation saat claim dan eksekusi.

### Pengujian

Fixture yang disiapkan memakai `tests/docker-compose.test.yml`. Jalankan dari root pada mesin penguji Docker yang tersedia:

```powershell
docker compose -p pibot-roadmap-test -f tests/docker-compose.test.yml up -d --wait
$env:PIBOT_TEST_POSTGRES = 'postgres://pibot_test:pibot_test@127.0.0.1:15432/pibot_test?sslmode=disable'
$env:PIBOT_TEST_TEMP_POSTGRES = $env:PIBOT_TEST_POSTGRES
$env:PIBOT_TEST_REDIS = '127.0.0.1:16379'
go test ./Whatsapp/... ./Website/api/... ./shared/... ./Telegram/... ./Owner/api/... -count=1
```

Docker menyediakan DB sementara di loopback. Test browser fixture masih bekerja tanpa akun WA atau data produksi.

Hasil Fase 0, seluruh paket Go lulus dengan PostgreSQL/Redis test aktif; `npm test` Website lulus 13/13 (termasuk metadata capabilities). `TestDashboardStreamThroughMiddleware`, `TestDashboardBridgeOffline`, dan pengujian capability lulus, termasuk simulasi receipt serta penolakan lintas tenant. Load simulation 2.000 sesi memiliki opt-in terpisah dan dicadangkan untuk pengujian kapasitas. Pengiriman nyata tetap memerlukan akun WA penguji pada fase yang mengimplementasikannya.

## Fase 1 — Policy engine, message outbox dan delivery

Status **inti fase terintegrasi dan teruji melalui fixture**. Verifikasi native WA nyata tetap dilacak pada F9-06.

| ID | Status | Bukti |
| --- | --- | --- |
| F1-01 | verified | Shared runtime policy, pemeriksaan suspend/expiry, scope, global/local flags, dan jalur otomatisasi/moderasi. |
| F1-02 | verified | Command catalog sesuai registry WA, role minimum, toggle command dan override fitur per grup/user melalui API/dashboard. |
| F1-03 | implemented | Seluruh pengiriman reguler melewati measured sender, outcome transport dan kegagalan operasi utama dicatat. Penyempurnaan klasifikasi seluruh error domain dilanjutkan saat tiap modul diuji. |
| F1-04 | verified | Runtime policy revisions/acknowledgment, policy SSE, reload dan fallback batched revision/TTL. |
| F1-05 | verified | Skema `bot_messages`, `bot_jobs`, `bot_job_attempts`, payload, idempotency dan referensi aset untuk pengiriman. Jenis job native grup/utility diperluas pada fase domain terkait. |
| F1-06 | verified | Worker pada sesi pemegang lease, polling fleet secara batch, claim transaksional dan pemulihan pekerjaan ambiguous. |
| F1-07 | verified | Pacing, limit per bot/chat, priority/FIFO per chat, pause dan safe mode. |
| F1-08 | verified | Retry untuk kegagalan yang diketahui sebelum send, cancel, terminal failure dan status unknown untuk send ambigu; receipt terlambat merekonsiliasi status. |
| F1-09 | verified | Aset media scoped tenant/bot, upload multipart, penyimpanan referensi, batas ukuran dan cleanup ketika aset tidak lagi terkait job aktif. |
| F1-10 | verified | Event WA receipt, status persisten tanpa downgrade, SSE message_update dan pengujian receipt berulang/terlambat. |
| F1-11 | verified | API dan adapter kontrol antrean, status, pause/resume, delay/rate, clear dan retry/cancel per job. |
| F1-12 | verified | Endpoint message/job history, panel riwayat dan browser test yang melihat queued lalu delivered melalui SSE. |
| F1-13 | implemented | Jalur kiriman lama dimigrasikan ke `sendMessage` yang menggunakan outbox dan raw transport; maintenance notice menggunakan jalur kontrol tersendiri. Verifikasi media/album native akan dilakukan melalui pilot WA. |

**Bukti pengujian:** `go test` semua modul Go dengan PostgreSQL/Redis disposable lulus. Pengujian tambahan `TestPersistentMessageLifecycle`, `TestMessageQueueTransport`, `TestMessageAPIUsesPersistentQueue`, `TestRuntimeRulesPostgres`, dan `TestDashboardCommandPolicy` lulus. Browser fixture dengan PostgreSQL dan simulasi receipt lulus **14/14**. Regression pada browser yang sebelumnya timeout berhasil pada pengulangan.

## Fase 2 — Pengiriman, scheduler dan broadcast

Status **inti fase terintegrasi dan teruji melalui fixture**. Validasi pengiriman native dan receipt dari akun WA nyata tetap terjadwal di Fase 9.

| ID | Status | Bukti |
| --- | --- | --- |
| F2-01–02 | verified | Direct send teks dan upload media menggunakan message ID, media ID serta job ID persisten. |
| F2-03 | verified | Jadwal sekali/harian/mingguan, timezone, pause/resume/ubah/batal, occurrence dan job dibuat dalam transaksi, dua worker tidak menggandakan run. |
| F2-04 | verified | Command `.remind`, `.reminders`, `.remindcancel` terdaftar, scope pribadi, identitas creator dan jadwal yang sama dapat dikelola dari web (pengiriman native diuji pada pilot). |
| F2-05 | implemented | Pengaturan indikator mengetik di queue, presence dengan context, pacing dan batas laju. |
| F2-06–07 | verified | Preview campaign, target grup aktif/member opt-in, teks/media, jadwal, job unik per penerima, detail progres, cancel dan retry kasus gagal. |
| F2-08 | implemented | Agenda daftar jadwal dan riwayat eksekusi di dashboard; tampilan kalender visual tambahan dapat dikembangkan dari data yang sama. |

**Bukti pengujian:** `TestScheduleTimeParsing`, `TestSchedulesAndBroadcastPostgres`, `TestMessageQueueTransport` dan regression semua modul Go lulus pada PostgreSQL/Redis disposable. Browser fixture lulus **16/16**, termasuk reminder persisten, cancel, preview broadcast, campaign dan pembatalannya. Fixture browser menggunakan rate limit test yang lebih tinggi karena seluruh subtest berjalan dari satu IP loopback; konfigurasi produksi tidak diubah.

## Fase 3 — Subscription dan billing

Status **integrasi dasar billing teruji, penyambungan provider nyata menunggu konfigurasi**.

| ID | Status | Bukti |
| --- | --- | --- |
| F3-01 | verified | Katalog dinamis, batas grup, bot, kuota, masa aktif dan fitur dibaca dari tabel plans oleh API, WA dan panel Owner. Paket legacy dipertahankan. |
| F3-02 | verified | Entitlement per bot, invoice legacy per akun, masa aktif dan proyeksi plan akun. Bot baru mengikuti batas slot akun dan memulai paket Free ketika langganan bersifat per bot. |
| F3-03 | implemented | Kuota atomik per pengguna/bot/tenant dengan override, add-on, API dan .quota. Reservasi biaya AI khusus dilanjutkan pada Fase 7. |
| F3-04 | verified | API plans, quote, order, detail dan payment; checkout dashboard, harga server, voucher dan idempotency. |
| F3-05 | implemented | Settlement webhook HMAC dengan invoice, tenant, plan, nominal, currency dan deduplikasi persisten. Pembayaran manual dan saldo tersedia. Provider QRIS dan sandbox resmi menunggu pilihan serta konfigurasi provider. |
| F3-06 | implemented | Aktivasi, perpanjangan, expiry, pembaruan Owner dan antrean event subscription untuk reload policy/group WA serta refresh website. Kelebihan grup dinonaktifkan deterministik, pembuatan bot baru dibatasi. Pemilihan slot bot lama ketika kuota akun turun masih perlu dilengkapi. |
| F3-07 | implemented | Scheduler expiry dan notifikasi H-7/H-3/H-1 melalui inbox persisten terintegrasi website dan command inbox WA/Telegram. Pengiriman notifikasi aktif dan konfigurasi kanal pengingat belum diverifikasi. |
| F3-08 | verified | Voucher dan debit saldo penuh transaksional, invoice, ledger, addon slot dan kuota. Riwayat order, saldo dan kuota aktual tampil di dashboard. |

**Bukti pengujian:** seluruh modul Go lulus dengan PostgreSQL/Redis disposable dan `PIBOT_TEST_OWNER_POSTGRES` aktif. `TestCheckoutSettlementAndExpiry`, `TestScopedQuotaIsAtomic`, `TestOrderAndVerifiedWebhookAPI`, dan `TestOwnerEcosystemPostgres` lulus. Browser website **17/17** termasuk checkout persisten dan semua pengujian fase sebelumnya. Panel Owner lulus `npm run check` (0 error/0 warning) dan `npm run build`.

## Fase 4 — Administrasi grup dan moderasi

Status `in_progress`. Mulai dari pekerjaan native grup persisten dan jadwal buka/tutup, dilanjutkan direktori, moderasi, statistik, dan notes.
