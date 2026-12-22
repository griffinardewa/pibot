# Roadmap Implementasi Pibot.id

Dokumen kerja untuk melengkapi fitur WhatsApp Bot, website pelanggan, API Go, serta sistem operasional yang mendukung keduanya. Setiap fitur memiliki urutan prioritas, titik integrasi, kontrak data, dan kriteria selesai yang dapat diuji.

**Status dokumen** — Rencana implementasi berdasarkan audit source code. Seluruh pekerjaan baru dalam roadmap berstatus direncanakan. Nama tabel, endpoint dan paket baru yang ditulis di bagian berikut merupakan rancangan.

**Cakupan** — `Whatsapp/`, `Website/`, `Website/api/`, `shared/`, dan `migrations/`. `Owner/` dan `Telegram/` ikut disesuaikan ketika berbagi kebijakan, paket, notifikasi, atau kontrol bot agar hasilnya konsisten. Roadmap ini melengkapi [roadmap Owner](Owner/ROADMAP.md).

## 1. Baseline dan sasaran

| Area | Kondisi hasil audit | Hasil akhir yang ditargetkan |
| --- | --- | --- |
| WhatsApp | 51 command terdaftar, 15 khusus grup, serta kontrol `.bot`. Media, downloader, PDF, QR dan resi telah tersedia. | Semua command lama tetap bekerja. Command dan otomatisasi baru menggunakan kebijakan, pengiriman, dan pencatatan yang sama. |
| Grup | Moderasi, welcome/goodbye, rules, warning, auto-reply teks, clone konfigurasi dan lockdown tersedia. | Pengelolaan grup penuh melalui WA dan dashboard, termasuk izin granular, jadwal, moderasi lanjutan, dan aktivitas anggota. |
| Chat pribadi | Command umum dan akses pemilik tersedia. Balasan otomatis pribadi dan pengelolaan percakapan belum lengkap. | Auto-reply, custom command, pengingat, asisten AI, inbox, serta handover ke admin. |
| Website | Dari 72 nama aksi literal `botAction()` yang ditemukan, 48 belum memiliki handler di API. Aksi dinamis dan panel placeholder menambah kesenjangan. | Seluruh tindakan yang dipublikasikan di dashboard mempunyai API dan perilaku runtime yang teruji. |
| Sistem pesan | Worker pesan, cooldown, rate limiter, dedup, dan pengelolaan sesi telah ada. | Outbox dan antrean persisten, scheduler, retry, status pengiriman dan kontrol antrean melalui web. |
| Langganan | Katalog web statis, tabel paket dan invoice Owner, webhook billing dengan `onApply` bernilai `nil`. | Katalog dan kuota konsisten, checkout, pembayaran, aktivasi, perpanjangan, dan masa aktif diterapkan oleh runtime. |

Referensi baseline, [registry WA](Whatsapp/internal/bot/registry.go), [handler WA](Whatsapp/internal/bot/handler.go), [kontrol grup](shared/core/control/groups.go), [dispatcher aksi dashboard](Website/api/internal/http/auth.go), [router API](Website/api/internal/http/server.go), [frontend API](Website/src/js/dashboard/api.js), dan [skema wajib](shared/core/tenant/migrate.go).

Saat audit sebelumnya, pengujian Go pada WhatsApp, Website API, dan shared lulus. Suite browser fixture juga lulus 12/12. Skenario PostgreSQL/Redis multiproses serta akun WhatsApp nyata masih memerlukan pengujian terisolasi. Baseline tes diulang sebelum kode baru dikembangkan.

## 2. Prioritas dan urutan pengiriman

| Prioritas | Definisi |
| --- | --- |
| **P0** | Fondasi yang diperlukan untuk integrasi, keandalan runtime serta pengoperasian paket dan pengiriman. |
| **P1** | Fitur utama yang langsung memberi nilai kepada admin grup, pengelola bot dan pengguna pribadi. |
| **P2** | Produktivitas tambahan, keterlibatan komunitas dan fitur premium setelah sistem utama stabil. |

Setiap sprint merupakan paket pekerjaan yang menghasilkan satu integrasi teruji. Durasi kalender ditentukan setelah tugas dipecah sesuai kapasitas pengembang dan hasil uji. Urutan di bawah mengikuti dependensi teknis.

| Fase | Sprint | Prioritas | Hasil yang harus dapat dipakai |
| --- | --- | --- | --- |
| 0. Baseline kontrak | S01 | P0 | Daftar fitur, kontrak, migrasi, fixture dan matriks kemampuan yang disepakati. |
| 1. Kebijakan dan keandalan pesan | S02–S04 | P0 | Kontrol fitur konsisten, pesan dari WA dan web melewati outbox, antrean terkelola, status real-time. |
| 2. Scheduler dan pengiriman | S05–S06 | P0/P1 | Kirim teks/media, pengingat, pesan terjadwal, broadcast dan riwayat berfungsi. |
| 3. Langganan | S07–S08 | P0 | Paket, invoice dan pembayaran menyatu; masa aktif serta kuota diterapkan saat runtime. |
| 4. Grup lanjutan | S09–S11 | P1 | Pengelolaan grup, member, moderasi, jadwal dan izin granular dari dua kanal. |
| 5. Chat pribadi | S12–S15 | P1 | Auto-reply, command kustom, jam operasional, anti-call, inbox dan kontak. |
| 6. Integrasi dan operasional | S16–S18 | P1 | API eksternal, webhook, backup, laporan, notifikasi dan keamanan akun. |
| 7. Asisten AI | S19–S20 | P1/P2 | AI Assistant, kredit, OCR, transkripsi suara, TTS dan penerjemahan. |
| 8. Produktivitas dan komunitas | S21–S22 | P2 | Voting, absensi, XP, catatan pribadi, profil grup, PDF compress, remove background. |
| 9. Kesiapan rilis | S23 | P0 | Regression, pengujian lintas layanan, pemulihan dan pilot end-to-end pada akun penguji. |

```mermaid
flowchart TD
    F0[Kontrak, fixture dan migrasi] --> F1[Policy engine dan message outbox]
    F1 --> F2[Scheduler, direct send dan broadcast]
    F1 --> F3[Entitlement dan subscription]
    F2 --> F4[Manajemen grup]
    F3 --> F4
    F2 --> F5[Otomatisasi dan inbox pribadi]
    F3 --> F5
    F4 --> F6[API, laporan, backup dan akses tim]
    F5 --> F6
    F5 --> F7[AI dan kredit]
    F3 --> F7
    F4 --> F8[Komunitas dan utilitas lanjutan]
    F7 --> F8
    F6 --> F9[Regression dan pilot]
    F8 --> F9
```

## 3. Arsitektur integrasi yang digunakan pada semua fase

### 3.1 Alur lintas layanan

```mermaid
flowchart LR
    UI[Website 5175] --> API[Website API Go 3000]
    WAUSER[Chat WhatsApp] <--> WA[WhatsApp Bot 3001]
    OWNER[Owner Panel] --> CORE[Shared domain / policy / control]
    API --> CORE
    WA --> CORE
    CORE --> DB[(PostgreSQL bersama)]
    CORE --> BUS[Event bus]
    DB --> WORKER[WA session worker pemegang lease]
    BUS --> WORKER
    WORKER --> WA
    WORKER --> DB
    WORKER --> BUS
    BUS --> API
    API -->|SSE dan API query| UI
    CORE --> TG[Telegram pengelola]
```

- Frontend tetap memakai Fastify proxy dan modul dashboard yang ada. Browser mengirim operasi ke Website API Go menggunakan sesi akun yang terotorisasi.
- Command WhatsApp dan aksi web memanggil use case yang sama di shared services. API menerjemahkan permintaan, memvalidasi data, dan mengotorisasi akses. Engine WhatsApp menjalankan operasi jaringan di sesi yang terhubung.
- PostgreSQL menyimpan konfigurasi, status pengiriman, jadwal, invoice, dan audit sebagai data otoritatif. Event bus yang sudah ada memberi sinyal kerja dan perubahan data. Setiap consumer dapat melakukan pemulihan dengan membaca ulang data persisten ketika event terlewat.
- Pertahankan session lease `bot_instance_leases`, `session.Manager`, worker pool, cache grup, dan mekanisme reconnect yang sudah tersedia. Pekerjaan WhatsApp diproses oleh pemegang lease bot terkait.
- Gunakan SSE `/api/events/stream` dan `/api/bots/{id}/events`. Perluas event secara kompatibel, dan refetch snapshot apabila koneksi SSE pulih atau profil aktif berubah.
- Owner Panel memperbarui pengaturan global dan paket melalui use case yang sama, dan Telegram pengelola mendapat status/notifikasi yang berasal dari peristiwa tersebut. Panel Owner tetap merupakan proses terpisah.

Target integrasi untuk fungsi pengelolaan adalah kesetaraan aksi dan hasil WA–website. Command utilitas yang ditujukan untuk pengguna chat mempunyai kontrol akses, bantuan dan statistik di dashboard. Apabila dashboard menyediakan eksekusi utilitas, gunakan operasi pemrosesan yang sama seperti command WA, dengan input upload, job ID dan tautan hasil yang terotorisasi. Fitur otomatis seperti jadwal, moderasi dan auto-reply memiliki konfigurasi dan riwayat eksekusi yang dapat dikelola dari website.

### 3.2 Kontrak umum frontend dan API

Gunakan `B = /api/bots/{id}` pada tabel endpoint berikutnya. `{id}` merupakan bot ID milik tenant yang telah diautentikasi. Endpoint di bawah ini adalah rancangan kecuali endpoint yang ditandai sudah ada.

- Pertahankan `POST /api/bot/action` dengan `action`, `sessionId` dan `params` sebagai adapter dashboard lama. Aksi lama maupun endpoint terstruktur menjalankan fungsi domain yang sama.
- Operasi baca mengembalikan snapshot yang sesuai profil dan grup, dengan pagination cursor/limit untuk daftar besar. Mutasi konfigurasi mengembalikan nilai aktual, `revision` dan status penerapan ke runtime.
- Operasi asinkron, seperti mengirim pesan, menghapus pesan grup atau mengeksekusi broadcast, mengembalikan HTTP `202` dan ID pekerjaan. UI menampilkan status sesuai tahap pekerjaan tersebut.
- Mutasi memakai `Idempotency-Key` atau kunci domain yang unik. Permintaan yang diulang dengan kunci dan payload yang sama menerima ID pekerjaan yang sama. Payload berbeda pada kunci yang sama menghasilkan conflict.
- Gunakan kode error terstruktur yang stabil, termasuk `forbidden`, `feature_disabled`, `quota_exceeded`, `bot_offline`, `not_group_admin`, `validation_error`, `conflict`, `unsupported_capability` dan `retryable_error`.
- Terapkan `tenant_id` dan `bot_id` pada query/repository serta filter SSE. `group_jid`, contact JID, job ID, invoice ID dan media ID divalidasi kepemilikannya pada setiap operasi server.

Contoh kontrak pengiriman yang dirancang untuk implementasi Fase 1–2.

```http
POST /api/bots/{id}/messages
Idempotency-Key: 4c36d3a6-7ee2-4fe1-8db7-96febd9df39d
Content-Type: application/json

{"target":"6281234567890","type":"text","text":"Pesan pengujian"}
```

```json
{
  "ok": true,
  "messageId": "msg_123",
  "jobId": "job_123",
  "status": "queued"
}
```

Contoh event SSE yang dipublikasikan setelah transaksi perubahan status berhasil.

```text
event: message_update
data: {"version":1,"eventId":"evt_001","botId":"bot_001","resourceId":"msg_123","status":"sent","revision":2}
```

Jenis event tambahan yang direncanakan meliputi `message_update`, `queue_update`, `schedule_update`, `broadcast_update`, `policy_update`, `member_update`, `automation_update`, `conversation_update`, `subscription_update`, `notification_update`, `backup_update` dan `credit_update`. Payload SSE berisi status dan referensi resource; isi percakapan diambil melalui API dengan izin yang sesuai. `eventId` dan `revision` memungkinkan UI mendeteksi duplikasi dan data yang terlambat.

### 3.3 Otorisasi dan kebijakan terpusat

Perluas `shared/core/control`, `shared/core/guard`, `shared/core/settings` dan `shared/core/tenant/auth.go`. Definisikan actor untuk pemilik bot, anggota workspace, admin grup, anggota umum, integrasi API dan proses sistem. Identitas nomor PN/LID di WhatsApp dinormalisasi memakai mekanisme yang sudah ada.

Urutan pemeriksaan untuk command, auto-reply, job terjadwal dan pengiriman dashboard:

1. Identitas actor, kepemilikan bot, dan sesi/izin workspace atau API key.
2. Global maintenance, kill switch, status bot dan paket aktif.
3. Ban nomor atau grup, scope bot, akses publik, registrasi grup, dan akses operasional.
4. Scope command, role yang diwajibkan, feature flag plan, bot, grup serta pengguna.
5. Jam operasional dan human takeover untuk respons otomatis, dengan pengecualian eksplisit bagi command kontrol yang diperlukan pemilik.
6. Cooldown, kuota, dan pembatas pengiriman. Pekerjaan yang dijadwalkan atau masih mengantre diperiksa lagi tepat sebelum dieksekusi.

Kebijakan yang membatasi fitur memiliki prioritas. Pengaturan grup atau pengguna dapat mempersempit izin paket dan bot. Batas minimal admin pada command moderasi tetap berlaku. Global maintenance dan suspend menghentikan tindakan otomatis yang relevan. Moderasi berjalan sesuai mode kebijakan yang ditampilkan di UI; admin dapat memilih apakah mode senyap hanya menghentikan balasan atau juga moderasi. Alur kontrol pemilik untuk mengaktifkan kembali bot menggunakan izin eksplisit.

### 3.4 Data dan migrasi

Skema awal berasal dari [`migrations/0001`–`0011`](migrations/) dan [`shared/core/tenant/migrate.go`](shared/core/tenant/migrate.go). `Owner` juga mendefinisikan beberapa skema pada startup. Audit duplikasi DDL dalam satu fase migrasi sebelum tabel baru digunakan. Gunakan DDL expand-only, default kompatibel, backfill bertahap dan constraint setelah validasi. Migrasi yang dipakai WhatsApp/Website harus berhasil baik pada database baru maupun database lama yang telah berjalan; startup kedua layanan memakai mekanisme migrasi yang konsisten.

| Urutan migrasi usulan | Entitas yang ditambah atau diperluas | Fase |
| --- | --- | --- |
| 0012 | `bot_policy_revisions`, `bot_command_policies`, `bot_group_feature_policies`, `bot_user_feature_policies`, `bot_member_quota_overrides`; revisi konfigurasi lama | 1 |
| 0013 | `bot_messages`, `bot_jobs`, `bot_job_attempts`, `bot_message_receipts`, `bot_media_assets`, `bot_queue_settings`; `bot_event_outbox` bila diperlukan untuk publikasi atomik | 1 |
| 0014 | `bot_schedules`, `bot_schedule_runs`, `bot_broadcasts`, `bot_broadcast_recipients` | 2 |
| 0015 | Perluas `plans` dan `invoices`; `bot_subscriptions`, `billing_webhook_events`, `billing_reminders_sent`; integrasi add-on, saldo dan promo yang ada | 3 |
| 0016 | `bot_group_members`, `bot_group_member_daily`, `bot_group_join_requests`, `bot_group_reports`, `bot_group_sanctions`; perluas `mod_config`, warning dan auto-reply grup | 4 |
| 0017 | `bot_auto_replies`, `bot_custom_commands`, `bot_response_templates`, `bot_automation_rules`, `bot_office_hours`, `bot_call_settings`, `bot_contacts`, `bot_contact_labels`, `bot_conversations` | 5 |
| 0018 | `bot_api_keys`, `bot_webhooks`, `bot_webhook_deliveries`, `bot_backups`, `bot_notification_settings`, `bot_notifications`, `workspace_members`, `workspace_invites`, perluasan `web_sessions`, token reset dan 2FA | 6 |
| 0019 | `bot_ai_settings`, `ai_credit_accounts`, `ai_credit_ledger`, `ai_usage`, `bot_ai_context` | 7 |
| 0020 | `bot_polls`, `bot_poll_votes`, `bot_attendance_sessions`, `bot_attendance_records`, `bot_member_xp`, `bot_personal_notes` | 8 |

Nomor migrasi final menggunakan nomor berikutnya yang tersedia ketika implementasi dimulai. Gunakan skema existing yang dapat diperluas dengan aman. `bot_groups`, `group_auto_replies`, `group_warnings`, `group_mod_logs`, `shared_bans`, `shared_quota_usage`, `audit_logs` dan `bot_daily_*` tetap menjadi sumber data domain terkait. `broadcasts` dan `scheduled_jobs` milik Owner memiliki fungsi platform yang berbeda dari tugas per bot. Hubungkan keduanya dengan use case terkait apabila dibutuhkan.

Tabel berisi data bot mempunyai FK dan indeks tenant/bot yang memadai. Buat unique key untuk identitas pesan/occurrence/peristiwa pembayaran dan dimensi statistik. Queue membutuhkan indeks `status`/`run_at` dengan `bot_id`, serta penyimpanan riwayat usaha. Simpan metadata media dan referensi objek pada database; upload/download melewati layanan yang memeriksa kepemilikan dan batas paket. Data berisi percakapan, token atau lampiran memiliki retention dan akses terpisah sesuai fungsinya.

## 4. Fase 0 — Baseline dan kontrak (P0)

**Target S01**

- [ ] **F0-01 — Inventaris fitur**. Ambil metadata `FeatureSpec`, `CatalogFeatures()`, action literal, action dinamis, dan `data-unsupported` HTML. Buat matriks implementasi yang menautkan command/aksi, handler, hak akses dan tampilan. Periksa action 48 dari lampiran A, serta aksi di `controls.js`, `switches.js` dan `messaging.js`.
- [ ] **F0-02 — Model akses dan data**. Cocokkan `tenant.Actor`, `CanRunSensitiveCommand`, tabel tenant/bot dan session lease. Definisikan peran dan matriks lintas tenant, dan klasifikasi data sensitif untuk inbox, AI dan backup.
- [ ] **F0-03 — Fixture integrasi**. Perluas fixture `Website/api/internal/http/dashboard_test.go` dan `Website/tests/` dengan mock client WA atau gateway yang merekam permintaan, menghasilkan receipt dan mensimulasikan offline. Siapkan PostgreSQL/Redis disposable untuk pengujian konkurensi, restart dan failover.
- [ ] **F0-04 — Kontrak kemampuan runtime**. API memberi katalog capabilities pada bootstrap/status. Panel membaca capabilities untuk menampilkan aksi yang siap, indicator implementasi, status bot, hak akses, atau alasan fitur terkunci. Matikan badge placeholder saat kontrak nyata dan runtime telah lulus tes.
- [ ] **F0-05 — Snapshot regresi**. Jalankan command/build saat ini dan catat API routes, pairing QR/pairing code, pergantian profil, status SSE, moderasi dan command lama sebagai baseline.

**Lulus fase** apabila inventaris mencakup semua kontrol yang akan diaktifkan, fixture dapat menyimulasikan hasil WA, database disposable siap, dan baseline tes tercatat. Folder utama untuk pekerjaan ini adalah [registry](Whatsapp/internal/bot/registry.go), [catalog](shared/core/control/features.go), [dashboard JS](Website/src/js/dashboard/) dan [router API](Website/api/internal/http/server.go).

## 5. Fase 1 — Policy engine, message outbox dan delivery (P0)

Fase ini membangun alur yang akan digunakan oleh seluruh fitur WA, termasuk fitur lama yang saat ini memanggil `client.SendMessage()` langsung. Perubahan dipecah menjadi jalur pengiriman terkontrol dan migrasi consumer bertahap agar hasil media, format quote dan mention tetap kompatibel.

### S02 — Policy engine dan metrik nyata

| ID | Pekerjaan | Integrasi WA dan web | Kriteria selesai |
| --- | --- | --- | --- |
| F1-01 | Satukan pemeriksaan akses ke policy engine untuk command, otomatisasi, grup event dan pengiriman. | `handler.go`, `moderation.go`, `control.go`; shared settings dan kontrol dashboard. | Maintenance, suspend, scope, ban dan kill switch diterapkan konsisten. Perubahan pemilik terkonfirmasi melalui revision. |
| F1-02 | Perbaiki definisi scope dan role per command. Gunakan key stabil untuk alias dan metadata. | `FeatureSpec`, `CatalogFeatures`; `commands`, `command_toggle`, `command_role`, `feat_group`, `feat_user`, cooldown. | Command grup dibatasi sesuai scope. ScopePrivate diterapkan untuk command pribadi baru. Role UI cocok dengan enforcement WA dan alias. |
| F1-03 | Perbaiki statistik command, pesan, dan moderasi. Handler mengembalikan hasil terstruktur secara bertahap. | `registry.go`, `handler.go`, `metrics.go`, `group_mod_logs_store.go`; statistik dashboard. | Kegagalan API/media/WA tercatat sebagai gagal, latensi memakai hasil operasi nyata, log delete/kick mengikuti hasil server WA. |
| F1-04 | Tambahkan revision pada konfigurasi dan invalidasi berbasis event dengan fallback load. | Shared repo/service, session manager, `api.js`, `switches.js`, SSE. | Perubahan cepat lintas web dan WA tersimpan konsisten. Event terlewat dapat dipulihkan dari database. |

### S03 — Outbox dan pengiriman persisten

| ID | Pekerjaan | Integrasi | Kriteria selesai |
| --- | --- | --- | --- |
| F1-05 | Buat domain job dan store PostgreSQL untuk message serta operasi bot asinkron. | Paket shared baru `shared/core/messaging/` (usulan), adaptasi API dan WA. | Setiap permintaan memiliki job ID, jenis operasi, bot ID, target, payload/media ref, source, idempotency key, status dan referensi message/resource yang relevan. |
| F1-06 | Bangun worker claim dengan lease dan kontrol konkurensi. | `Whatsapp/internal/gateway/session/manager.go`, `leases.go`, `Whatsapp/internal/bot/` dan queue store. | Hanya pemegang lease bot yang mengirim. Pekerjaan bertahan setelah restart, disconnect dan failover. |
| F1-07 | Pembatas laju per bot dan per chat, prioritas command response/interactive/schedule/broadcast. | Reuse rate limiter serta `WorkLimits`; simpan konfigurasi antrean per bot. | Broadcast tidak menyebabkan command ringan macet. Laju baru diterapkan pada pengiriman. Fairness antarbot dan antrean FIFO per chat diuji. |
| F1-08 | Retry, timeout, cancel dan penanganan hasil tidak pasti. | Worker, attempts store, dead-letter/failed list, operasi retry dashboard. | Error sementara dijadwalkan ulang dengan backoff dan jitter; error permanen dihentikan. Kunci pesan mencegah duplikasi sejauh mekanisme WA memungkinkan. |
| F1-09 | Penyimpanan aset media, upload stream dan batas ukuran. | Media handler Go, frontend `messaging.js`, worker WA. | File hingga batas efektif paket dapat diunggah sebagai multipart, disimpan dengan media ID dan dibaca pemegang bot. Tangani cleanup, ukuran, MIME dan file sementara. |

Worker menyimpan `wa_message_id` stabil sebelum pengiriman, apabila SDK memungkinkan melalui `SendRequestExtra`, lalu menyimpan hasil `SendMessage`. Jika proses mati di antara pengiriman dan commit status, simpan kondisi `unknown` atau lakukan rekonsiliasi berdasar ID pesan/receipt. Pengiriman ulang untuk hasil ambigu membutuhkan aturan yang menjaga risiko duplikasi. Claim dan status transition menggunakan transaksi serta token lease/generation. PostgreSQL menyimpan pekerjaan, sehingga publish event yang gagal tidak menghilangkan job.

`bot_jobs` juga mencakup pekerjaan native grup (`group_action`) dan tugas utilitas/media (`utility`) yang dijalankan secara asinkron, dengan `kind`, `operation`, `resource_id`, `run_at`, `state`, `attempt_count`, `claimed_by`, token/generation dan key idempotency. Gunakan executor sesuai kategori pekerjaan dan batas rate yang diperlukan, sehingga satu scheduler dan kontrak job status dapat digunakan oleh API, command WA, dan automation. Receipt WhatsApp diterapkan pada pekerjaan yang menghasilkan pesan. Operasi grup menyimpan hasil remote dan rekonsiliasi state grup.

Pada Fase 1, policy engine membaca entitlement dari plan existing melalui adapter kompatibilitas. Fase 3 mengganti sumber entitlement dengan data langganan yang otoritatif melalui antarmuka yang sama. Endpoint kuota per member diaktifkan saat ledger dan override terintegrasi pada Fase 3–4. `sendmedia` saat ini mengirim base64 lewat request JSON, sedangkan dispatcher legacy membatasi body menjadi 32 KiB. F1-09 dan F2-02 mengatasi batas kontrak ini dengan upload multipart terpisah dan penggunaan media ID pada aksi pengiriman.

### S04 — Delivery tracking dan panel antrean

| ID | Pekerjaan | Integrasi | Kriteria selesai |
| --- | --- | --- | --- |
| F1-10 | Tangani `events.Receipt` untuk delivery/read per pesan dan penerima. | `client.go`, `bot_message_receipts`; SSE `message_update`. | Status up-to-date, receipt duplikat atau out-of-order tidak menurunkan status. Status grup dapat menyimpan receipt per peserta. |
| F1-11 | Endpoint control antrean, status dan rate. | `B/queue`, `B/queue/pause`, `B/queue/resume`, `B/queue/settings`, `B/jobs/{jobId}/cancel`, `B/jobs/{jobId}/retry`, `B/queue/clear`; adapter `queue`, `antiban`, `antiban_toggle`, `safemode`, `setdelay`, `ratelimit`, `pausequeue`, `resumequeue`, `clearqueue`. | Panel `messaging`, `settings`, `logs` menunjukkan state persisten, pause/clear sesuai cakupan dan hasil nyata. |
| F1-12 | Timeline status pesan pada website. | `GET B/messages`, `GET B/messages/{messageId}`, `GET B/jobs/{jobId}`; `realtime.js` dan `messaging.js`. | UI membedakan queued, processing, sent, delivered, read, retrying, failed, unknown dan canceled. Refresh browser memulihkan tampilan. |
| F1-13 | Integrasi seluruh jalur keluar. | Audit kiriman langsung di registry, downloader, media, grup welcome/goodbye, auto-reply, pending audio/PDF, kontrol bot. | Pengiriman pesan yang relevan memakai satu jalur tracking/pacing. Presence dan protocol operation diproses dengan pembatas/adapter yang sesuai. |

State pekerjaan dan receipt harus dibedakan. `queued → claimed → sending → sent` atau `retrying/failed/unknown/canceled`; receipt menambah informasi `delivered` atau `read` apabila tersedia dari WhatsApp. `sent` berarti request diterima layanan WA. Dashboard tidak menganggap anggota telah membaca hingga receipt terkait diterima.

**Lulus fase** apabila pesan yang dihasilkan command WA bisa ditemukan di website, perubahan queue dari website berlaku pada runtime, restart dapat dilanjutkan, receipt dapat disimulasikan, dan hasil grup/media lama tetap kompatibel. Uji dua tenant dan dua instance yang berebut job yang sama, antrean penuh, event bus putus, DB putus, timeout dan graceful shutdown. Sediakan metrik antrean, usia job, jumlah retry dan job ambiguous.

## 6. Fase 2 — Kirim pesan, jadwal dan broadcast (P0/P1)

### S05 — Scheduler dan direct send

| ID | Fitur | Implementasi WA | Website / API | Kriteria selesai |
| --- | --- | --- | --- | --- |
| F2-01 | Kirim teks pribadi/grup | Gateway `SendMessage` terkontrol melalui outbox. Normalisasi nomor dan group JID. | Panel `messaging.html`; `POST B/messages`; adapter `send`, `sendgroup`. | Web menampilkan ID/status; kiriman sampai pada chat penguji. Penolakan target invalid dan lintas tenant teruji. |
| F2-02 | Kirim media | Upload WA untuk image, video, audio, dokumen, caption dan MIME yang valid. | `POST B/media` multipart kemudian `POST B/messages` dengan media ID; adapter `sendmedia`. | Media yang valid dapat dikirim sesuai limit. Permintaan berulang, upload gagal dan pemulihan dibuktikan. |
| F2-03 | Scheduler persisten | Proses scheduler berbasis DB menghasilkan job outbox/action dengan occurrence key. | `GET/POST B/schedules`, `PATCH/DELETE B/schedules/{scheduleId}`; `schedule`, `schedules`, `delschedule`. | Mendukung sekali jalan, harian, mingguan, timezone, edit, pause dan cancel. Restart dan dua worker tidak menggandakan occurrence. |
| F2-04 | Reminder pribadi | `.remind <durasi/waktu> <pesan>`, `.reminders`, `.remindcancel <id>`. | Tab jadwal dan daftar reminder milik actor. | Pengingat tiba di chat yang diizinkan. Pengguna dapat mengelola reminder miliknya. |
| F2-05 | Pacing dan simulasi mengetik | Gunakan `startTyping()` dan pengaturan presence yang terikat konteks. | Sakelar mengetik, delay terukur, status queue. | Presence berhenti saat tugas selesai/dibatalkan. Jeda mengikuti konfigurasi dan tidak menahan worker media. |

Simpan jadwal dengan `timezone` IANA, representasi waktu lokal asal dan `next_run_at` UTC. Untuk jadwal berulang, unique `(schedule_id, occurrence_at)` mengikat satu jadwal ke satu eksekusi. Aturan missed run configurable dengan default yang ditetapkan saat S05. Reminder pribadi dapat dijalankan sekali dalam jendela keterlambatan; jadwal grup yang sudah terlewat merekonsiliasi keadaan yang seharusnya berlaku sekarang. Edit/cancel dan worker memeriksa revision sebelum enqueue. Audit waktu berikutnya dan alasan skip/fail.

### S06 — Broadcast dan riwayat

| ID | Fitur | Implementasi WA dan API | Website dan kriteria selesai |
| --- | --- | --- | --- |
| F2-06 | Broadcast teks/media, segmentasi penerima | `POST B/broadcasts/preview`, `POST B/broadcasts`, `GET B/broadcasts/{id}`, `POST B/broadcasts/{id}/cancel`; satu job per penerima yang valid dan telah diizinkan. | Tab broadcast: preview target, ukuran, estimasi, konfirmasi, progress penerima terkirim/gagal/belum dikirim. |
| F2-07 | Broadcast terjadwal, pause dan retry | Jadwal F2-03, job state F1; idempotency per `(broadcast_id, recipient_jid)`. | Control jadwal, riwayat dan retry penerima yang memenuhi syarat; `broadcast`, `broadcast_history`. |
| F2-08 | Calendar event dan riwayat eksekusi | `GET B/schedule-runs`, query per tanggal/bot/JID. | Kalender menampilkan jadwal, perubahan, run dan error dengan timezone kecocokan. |

Perubahan list penerima setelah konfirmasi ditangani melalui revalidasi izin dan opt-out saat pengiriman. Job yang telah terkirim tetap memiliki riwayat. Pembatalan menghentikan item tersisa. Group mention massal memakai hak admin dan pacing yang sama.

**Lulus fase** apabila teks, media, pesan terjadwal dan broadcast dapat dibuat dari dashboard, eksekusi diterima di WA fixture, status tersinkron via SSE, dan data tetap tersedia setelah restart, cancel serta retry. Reminder yang dibuat melalui WA terdaftar di website dan penghapusan di dashboard efektif.

## 7. Fase 3 — Subscription, paket dan billing (P0)

Fase ini menyatukan katalog statis `defaultPlans()`, data Owner pada `plans`, `invoices`, `promo_codes`, `tenant_addons`, dan akses yang sekarang dihitung dari `bot.Pool`, `tenant.Plan`, `MaxGroupsForPlan()` serta ledger kuota.

| ID | Sprint | Pekerjaan | Titik integrasi dan kriteria selesai |
| --- | --- | --- | --- |
| F3-01 | S07 | Katalog dan entitlement tunggal | Reuse tabel `plans`, tambahkan max groups dan feature quota yang diperlukan. Definisikan mapping `free`, `paid`, `pro30`, `max30` berdasarkan data aktual. Pertahankan hak existing lewat backfill eksplisit, jumlah slot dan fitur dipakai bersama web, Owner, WA. |
| F3-02 | S07 | Siklus hidup langganan per bot | `bot_subscriptions` menyimpan tenant, bot, plan, status, periode dan invoice terkait. Satu sumber masa aktif; tenant plan tetap kompatibel untuk akses lama. Enforce jumlah bot/grup, kuota, fitur dan expired state saat permission check serta worker. |
| F3-03 | S07 | Kuota per user, tenant dan bot | Perluas `QuotaLedger` dengan override yang terisolasi per bot serta audit pemakaian. `.quota` dan dashboard menunjukkan sumber kuota yang sama. Reserve/settle untuk operasi berbiaya; reset terkontrol dan tidak melewati batas global. |
| F3-04 | S07 | Checkout dan invoice | `GET /api/plans`, `GET/POST /api/orders`, `GET /api/orders/{id}`, `POST /api/orders/quote`, `GET /api/orders/{id}/payment`. Gunakan invoice Owner yang sudah ada. Voucher, harga, diskon, durasi dan target bot divalidasi server. Riwayat order dashboard menampilkan status aktual. |
| F3-05 | S08 | Payment gateway dan webhook | Pilih provider QRIS/gateway yang digunakan proyek sebelum integrasi nyata; buat adapter dan sandbox. Webhook inbound diverifikasi signature, invoice, nominal, currency serta status. `Website/api/internal/billing` mengaktifkan `onApply` transaksional dan dedup persisten berdasarkan event ID. |
| F3-06 | S08 | Aktivasi dan pembaruan paket | Invoice paid mengaktifkan/perpanjang subscription yang tepat, menerbitkan policy revision dan `subscription_update`. Aksi manual Owner memakai use case yang sama. Downgrade memproses batas grup/bot secara deterministik dan meminta pengelola memilih resource yang tetap aktif sesuai aturan produk. |
| F3-07 | S08 | Renewal, expiry dan notifikasi | Scheduler mengirim pengingat H-7/H-3/H-1 (dapat dikonfigurasi), notifikasi pembayaran/expired via website, WA pemilik atau Telegram sesuai pengaturan. Pembayaran ulang mengubah status bot/fitur tanpa perlu pairing ulang apabila sesi tetap valid. |
| F3-08 | S08 | Promo, saldo dan add-on | Hubungkan data platform Owner yang telah tersedia ke perhitungan checkout, batas bot dan kuota. Voucher redemption dan saldo menggunakan transaksi, audit dan idempotency. Tampilkan saldo, invoice dan kuota hasil aktual. |

Status subscription `active`, `expired`, `suspended`, `canceled` serta invoice `pending`, `paid`, `expired`, `canceled`, dan refund apabila didukung alur pembayaran. Catat webhook receipt sebelum penerapan, mark processed setelah commit, dan izinkan retry bila transaksi gagal. Aktivasi berlaku satu kali untuk invoice/periodenya, termasuk webhook duplikat dan pengiriman out-of-order. Secret dan kunci pembayaran dikelola melalui konfigurasi backend.

**Lulus fase** apabila order test dibayar melalui gateway sandbox/fixture, webhook sukses mengubah paket, kuota dan fitur dalam dashboard serta runtime WA. Webhook duplikat, invoice salah, signature salah, jumlah tidak tepat, transaksi gagal, renewal dan expiry diuji. Pengembangan pembayaran dapat maju dengan provider fixture sementara akses sandbox dan provider produksi masih dipilih.

## 8. Fase 4 — Manajemen grup lanjutan (P1)

Fase ini memakai `bot_groups`, `GroupModConfig`, `group_warnings`, `group_mod_logs`, `group_auto_replies`, cache peserta, `SetGroupGuards`, `CloneGroupSettings` dan `group_admin.go`. Fitur baru dimasukkan ke katalog command dan policy engine, lalu ditambahkan pada panel `community.html` serta modul `community.js`.

### S09 — Pengelolaan grup inti

| ID | Fitur | Command WA (usulan) | API / kontrol website | Kriteria selesai |
| --- | --- | --- | --- | --- |
| F4-01 | Jadwal buka/tutup | `.groupschedule add`, `.groupschedule list`, `.groupschedule del` / kontrol `.bot`. | `B/groups/{jid}/schedules`, kalender jadwal. | Scheduler memakai action grup yang sama dengan `.open`/`.close`. Jadwal, timezone dan hasil WA tercatat. |
| F4-02 | Tautan undangan | `.linkgroup`, `.resetlink` | `GET B/groups/{jid}/invite`, `POST B/groups/{jid}/invite/reset`. | Tautan aktual berasal dari WA, reset benar-benar mengubah tautan; reset dan pembacaan dibatasi role. |
| F4-03 | Permintaan masuk | `.joinrequests`, `.approve <nomor>`, `.reject <nomor>` | `GET B/groups/{jid}/join-requests`, `POST .../{requestId}/approve` atau `/reject`; pengaturan join approval. | Gunakan `GetGroupRequestParticipants`, `UpdateGroupRequestParticipants`, `SetGroupJoinApprovalMode` dari whatsmeow dan validasi admin WA. Perubahan tampil pada dua kanal. |
| F4-04 | Direktori anggota grup | `.members`, `.memberinfo @anggota` | `GET B/groups/{jid}/members`, filter role, status dan pencarian. | Data peserta disinkron lewat event grup, dilakukan batch refresh dan dirender dengan identitas PN/LID yang konsisten. |

### S10 — Moderasi dan izin granular

| ID | Fitur | Implementasi WA dan shared | Website dan kriteria selesai |
| --- | --- | --- | --- |
| F4-05 | Fitur per grup/per member | Policy F1-02, `.bot feature` dengan target grup/user; konfigurasi deny/allow dengan role dan kuota. | `PATCH B/groups/{jid}/feature-policies`, `PATCH B/members/{jid}/feature-policies`; `feat_group`, `feat_user`, command cooldown per member serta override role. Toggle berpengaruh pada command, alias dan automation yang terkait. |
| F4-06 | Anti-media | Tambah aturan image/video/audio/document/sticker/jenis pesan ke `mod_config` dengan exemptions, `delete`/`warn`/`kick` sebagai aksi sesuai kemampuan. | Switch dan threshold pada panel moderasi. File sah sesuai jenis aturan; owner/admin/exempt terlindungi sesuai konfigurasi. |
| F4-07 | Report member | `.report [alasan]` dengan reply pesan, rate limit, anti-abuse dan ID report. Catat referensi pesan/aktor, antrean review dan keputusan moderator. | `B/groups/{jid}/reports`, assign, dismiss, resolve/warn/kick; keputusan tampil di log moderasi. |
| F4-08 | Warning lanjutan | Expiry warning, batas, sanksi dan log keberhasilan. Mute anggota dapat diterapkan sebagai pembatas command bot atau kebijakan hapus pesan selama periode hanya ketika bot admin dan mode dipilih, sesuai kemampuan grup WA. | `grouprules`, `groupwarns`, `groupwarns_clear` diperluas; daftar sanksi, expiry dan alasan. Pastikan deskripsi UI menjelaskan ruang lingkup mute. |
| F4-09 | Log moderasi lintas grup | Reuse `group_mod_logs` dengan kategori tindakan, target, actor, outcome dan pagination. | `GET B/moderation/logs`, `groupmodlogs`, `modlog`; filter, cari, rentang waktu, export sesuai izin. |

### S11 — Statistik, kuota dan notes grup

| ID | Fitur | WA / shared | Website / kriteria selesai |
| --- | --- | --- | --- |
| F4-10 | Statistik anggota dan anggota tidak aktif | Agregasi event per `(bot_id, group_jid, member_jid, tanggal)`, hitung pesan/command/last_seen. `.topmember`, `.inactive <hari>` untuk admin. | `GET B/groups/{jid}/statistics` dan `/members`; tabel aktivitas, filter periode, export dan pagination. Last seen berarti aktivitas yang diamati bot. |
| F4-11 | Manajemen member dan kuota | Data kontak/member, label, role, catatan, ban scoped bot, override kuota F3-03. `.ban`, `.unban`, `.quota` tetap memakai guard yang sama. | `B/members`, `/quota`, `/bans`; `users`, `user_info`, `adduser`, `deluser`, `setlevel`, `setlimit`, `resetlimit`, `ban`, `unban`, `listban`. Penghapusan entri direktori dan kick grup diperlakukan sesuai masing-masing operasi. |
| F4-12 | Notes dan auto-reply grup multimedia | Perluas `group_auto_replies` dengan media ID, format exact/contains/trigger, cooldown dan role. `.noteadd`, `.note`, `.notedel`, `.notelist` untuk akses yang sesuai. | `groupnotes_*`, preview dan upload media; jawaban menggunakan antrean F1. Clone pengaturan mendukung aturan dan asset reference yang valid dengan pilihan yang jelas. |

Semua operasi WA yang mengubah state remote seperti approve, reset link, kick, set group name atau open/close memeriksa membership, admin bot dan role peminta **saat eksekusi**, lalu mencatat outcome. Gunakan API/action ID untuk melaporkan progress dan hasil; simpan data di DB setelah hasil aktual diketahui atau beri state pending. Event `GroupInfo` menjadi salah satu sumber konfirmasi perubahan.

**Lulus fase** apabila perubahan fitur grup dari web memengaruhi WA, command admin WA memperbarui website, hasil operasi grup gagal tidak ditampilkan sebagai sukses, jadwal open/close bekerja setelah restart, report dan moderasi tersimpan, notes media dikirim, serta seluruh anti-guard lama lulus regresi.

## 9. Fase 5 — Chat pribadi, custom commands dan inbox (P1)

### S12 — Auto-reply pribadi dan jam operasional

| ID | Fitur | WA / runtime | Website / API dan kriteria selesai |
| --- | --- | --- | --- |
| F5-01 | Auto-reply pribadi | Rule keyword, exact, contains, starts-with, first contact, fallback. Pemicu bisa dibatasi kontak/label, scope, jam dan role. | `GET/POST B/auto-replies`, `PATCH/DELETE B/auto-replies/{id}`; editor, tester dan statistik hit. Rule yang disimpan berlaku juga setelah restart. |
| F5-02 | Template balasan | Gunakan template terstruktur dengan placeholder yang tervalidasi, bahasa `id`/`en`, gaya simpel/ramah/profesional. | `B/response-templates`, preview/reset; `responses`, `setstyle`, `setlang`, `setresponse`, `preview`, `resetresp`. Output WA cocok dengan preview dan default lama tetap berlaku. |
| F5-03 | Jam operasional | `.bot officehours` untuk kontrol, hari aktif, timezone, rentang yang dapat melewati tengah malam, away/silent. Batasi away reply per chat dan jendela waktu. | `GET/PATCH B/office-hours`; adapter `officehours`, `setofficehours`; UI timezone WIB/WITA/WIT. Simulasi waktu dan perubahan konfigurasi teruji. |
| F5-04 | Anti-call | Tangani `events.CallOffer`, dedup call ID, pengecualian kontak dan `RejectCall` bila diaktifkan. Balasan teks masuk outbox dengan cooldown. | `GET/PATCH B/call-settings` dan log hasil reject; sakelar panel anti-call. Uji accept/reject sesuai perilaku yang dikonfigurasi dan respons yang didukung SDK. |

Aturan auto-reply non-command memiliki prioritas yang ditentukan di konfigurasi, mencegah satu pesan memicu banyak jawaban secara tidak sengaja. Command eksplisit diproses sebagai command yang telah lulus policy. Greeting, matching rule, fallback, dan AI dapat diatur dengan precedence; setiap evaluasi menyimpan rule ID/outcome. Deteksi self/echo/duplikat memakai guard dan message ID. Trigger berbasis isi percakapan hanya dipakai sesuai scope dan retention yang disetujui tenant.

### S13 — Custom command dan automation builder

| ID | Fitur | WA / shared | Website / kriteria selesai |
| --- | --- | --- | --- |
| F5-05 | Custom command engine | Command `.harga`, `.menujualan` dan lainnya ditambahkan per bot; key/alias unik, scope, role, cooldown, template text/media dan parameter yang divalidasi. Command reserved dan command bawaan dipertahankan. | `B/custom-commands`, CRUD editor, preview, aktif/nonaktif, statistika. Command baru muncul di `.menu` yang relevan dan bekerja setelah update/refresh. |
| F5-06 | Automation builder | Rule `trigger → conditions → actions` untuk `message`, `keyword`, `first_contact`, `group_join`, `schedule`. Action terkontrol meliputi reply, enqueue message, add label, notification, schedule dan handover. | `B/automations` dan `/preview`, draft/publish/editor visual secara bertahap; template rule yang bisa digunakan. Simulasi dan execution history tampil di UI. |
| F5-07 | Akses command dan fitur | Manajer command memperlihatkan command bawaan dan custom, role, scope, cooldown dan status efektif dari policy F1. | Lengkapi `settings:cmds`, pencarian, tab per grup/member, status locked dan penyebabnya. Penyimpanan cepat dan pergantian profil tetap benar. |

Eksekusi automation memakai action yang terdaftar, batas langkah, cooldown, dedup event dan pencegahan loop. Jadwal dan validasi target memakai layanan F1–F2. Draft berhasil divalidasi sebelum dipublikasikan, perubahan menggunakan revision dan audit. Preview tanpa mengirim pesan nyata mengembalikan keputusan, template output dan alasan rule dipilih.

### S14 — Kontak, inbox dan human takeover

| ID | Fitur | WA / shared | Website / API dan kriteria selesai |
| --- | --- | --- | --- |
| F5-08 | Kontak & label pelanggan | Upsert dari pesan pribadi yang relevan, simpan display name/identitas kanonis, label dan opt-out; integrasi direktori anggota F4. | `B/contacts`, `/labels`; pencarian, tambah/edit/hapus label, filter dan segmentasi broadcast. |
| F5-09 | Inbox real-time | Inbound/outbound `bot_messages` dihubungkan ke conversation. Event terbaru dan status receipt memperbarui unread count, last message dan queue. | `B/conversations`, `B/conversations/{id}/messages`, `/read`; panel inbox, pencarian, chat timeline, kirim teks/media, status dan pagination. |
| F5-10 | Human takeover | Conversation dapat berpindah bot ↔ agent, `pause_until`/resume, assign operator. Periksa mode sebelum auto-reply dan job otomatis mengirim. | `POST B/conversations/{id}/takeover`, `/assign`, `/resume`; operator membalas lewat outbox yang sama. Pesan masuk tetap tercatat selama takeover. |
| F5-11 | Pesan dari perangkat WA sendiri | Tangani `IsFromMe` secara terkontrol pada jalur logging/inbox, serta pisahkan pesan user yang dibuat lewat perangkat tertaut dari outbound bot. | Timeline konsisten untuk pesan yang benar-benar diterima dari SDK. Duplikasi diminimalkan melalui message ID dan self echo filtering. History lama diimpor hanya bila didukung/diaktifkan. |

Inbox perlu akses per role, aktivitas baca, dan kebijakan retensi. Simpan jenis pesan, metadata, status, referensi media dan isi yang diperlukan untuk fitur. Dashboard harus menjelaskan cakupan riwayat yang tersedia. Kontak tetap dapat dihapus/diarsipkan sesuai kebijakan retensi. Laporan dan SSE menggunakan metadata sesuai izin.

### S15 — Notifikasi pribadi dan adaptasi respons

| ID | Fitur | WA / shared | Website dan kriteria selesai |
| --- | --- | --- | --- |
| F5-12 | Forward dan alert | Trigger khusus keyword, nomor VIP dan peristiwa penting; pesan atau ringkasan dikirim ke pengelola yang terhubung sesuai scope/izin. | `B/notification-settings`, `forward`, `addkeyword`, `delkeyword`, `vip_number`, `notif_status`; filter dan preview tujuan. |
| F5-13 | Mute bot/alert sementara | Durasi, target bot/chat, `muted_until`; alert prioritas menurut aturan eksplisit. | `mute` dan sakelar notifikasi; expiry otomatis, status dapat dibaca setelah refresh dan WA mengikuti kebijakan. |
| F5-14 | Pengaturan adaptasi gaya dan pembelajaran | Gunakan preferensi gaya dan bahasa deterministik terlebih dahulu. Penyimpanan adaptasi per user/grup bersifat opt-in, dengan data minimal dan dapat direset. Integrasi AI memakai konteks yang disetujui pada Fase 7. | `adaptlevel`, `learning`, `learn_stats`, `learn_user`, `learn_group`, `learn_reset`, `learn_export`; inspeksi sumber data, reset/export nyata. |

**Lulus fase** apabila auto-reply, custom command, jam operasional dan anti-call bekerja menurut konfigurasi web; pesan WA menghasilkan update inbox; operator dapat mengambil alih dari web dan mengembalikan mode bot; rule, data kontak, schedule dan notifikasi terisolasi antarbot; serta template/automation dapat dipreview secara akurat. Uji dua operator bersamaan, takeover ketika auto-reply terantre, pesan echo, jam lintas tengah malam dan rule berulang.

## 10. Fase 6 — Integrasi eksternal, operasional dan keamanan akun (P1)

### S16 — REST API, webhook dan workspace

| ID | Fitur | Implementasi | Kriteria selesai |
| --- | --- | --- | --- |
| F6-01 | API key untuk developer | CRUD key via `B/api-keys`, scope read/send/groups/schedules/analytics sesuai entitlements, expiry/revoke, hash key, last used, dan limit. Public integration route `/api/v1/bots/{id}/messages`, `/schedules`, `/groups`, `/jobs` memanggil shared use case; route lama dipertahankan sesuai auth yang berlaku. | Key hanya ditunjukkan ketika dibuat, hash tersimpan, revoke efektif segera, request lintas bot/tenant ditolak, idempotency dan throttle diuji. Halaman `api.html` menampilkan docs dan riwayat pemakaian. |
| F6-02 | Webhook pengguna | `B/webhooks`, event subscription dan test ping. Delivery job persisten, signature HMAC SHA256, timestamp dan event ID, retry/cancel, log respons. Gunakan guard tujuan HTTPS, validasi URL/DNS/redirect dan waktu respons yang aman. | Event message, status, group, schedule sesuai subscription; retry kegagalan sementara, delivery duplikat memakai event ID stabil. Secret dapat dirotasi, endpoint uji dan riwayat tersedia. |
| F6-03 | Workspace team dan role | `workspace_members`, `workspace_invites`, role owner/admin/operator/viewer, permission per bot atau workspace; undangan one-use/expiry, revoke, audit. | Panel `workspace.html` undang, edit role dan hapus akses; permission berlaku di API, SSE, inbox, konfigurasi serta job eksekusi. Situs menampilkan kemampuan actor saat ini. |

API developer memakai autentikasi scoped yang terpisah dari cookie akun. Resource dan status respons mengikuti model message job F1. Webhook keluar adalah sistem berbeda dari webhook pembayaran masuk, tetapi dapat berbagi komponen signing, idempotency dan delivery retry yang relevan.

### S17 — Backup, restore dan laporan

| ID | Fitur | Integrasi | Kriteria selesai |
| --- | --- | --- | --- |
| F6-04 | Backup konfigurasi | `POST/GET B/backups`, `GET .../{backupId}/download`, file versioned dengan manifest/hash dan scope. Sertakan konfigurasi bot, grup, rules, policy, templates, custom commands serta automation yang didukung. | Daftar backup nyata, download terotorisasi, checksum dan kompatibilitas schema dapat diperiksa. Bot/tenant lain tidak bisa mengakses backup. |
| F6-05 | Restore dan auto backup | `POST B/backups/{backupId}/restore/preview`, `/restore`, setting jadwal auto-backup. Reuse scheduler F2; import dengan transaksi, audit, preview konflik dan publish revision. | Restore valid mengubah setting/runtime, percobaan rusak atau data lintas tenant ditolak. `list_backups`, `backup`, `restore`, `autobackup` aktif. Scope konfigurasi dan pemulihan sesi WhatsApp dienkripsi dan dipisahkan bila session backup diimplementasikan. |
| F6-06 | Statistik dan export | Reuse `bot_daily_*`, data F1/F4, agregat fitur, user, group, message status, latency/error, queue, broadcast. | `GET B/analytics`, `/exports`, `activity_report`, `activity_chart`, `stats`, `topcommands`, `topusers`, `export`. Export CSV/JSON sesuai filter dan permission. Angka dashboard konsisten dengan data yang tersimpan. |
| F6-07 | Auto report | Jadwal laporan pilihan pemilik dengan periode dan zona waktu, ringkasan via WA sendiri/Telegram dan file dashboard. | `autoreport`, konfigurasi dan riwayat delivery; satu laporan per periode, dashboard memperlihatkan data yang sama. |

Pemulihan konfigurasi dan pemulihan sesi otentikasi WA memiliki perilaku berbeda. Backup sesi, jika didukung dengan aman, memerlukan enkripsi, validasi kepemilikan perangkat, session generation dan penghentian sesi lama saat restore yang terotorisasi. Preview backup memberitahu resource yang akan dipulihkan dan pengaturan yang berbeda. Gunakan file aset referensi atau snapshot yang disertai manifest sehingga notes media dapat dipulihkan sebagaimana dijanjikan.

### S18 — Account security dan notifikasi sistem

| ID | Fitur | Integrasi | Kriteria selesai |
| --- | --- | --- | --- |
| F6-08 | Ubah password dan reset password | Perluas `Website/api/internal/http/auth.go` dan repository sesi. Current password, token reset satu kali dengan expiry, delivery via kanal verifikasi yang dikonfigurasi; session invalidation sesuai aksi. | Halaman akun dan form lupa password end-to-end dengan test delivery. Sesi yang dicabut kehilangan akses API/SSE. |
| F6-09 | 2FA dan sesi login lintas perangkat | TOTP dengan secret terenkripsi dan recovery codes hash, challenge login, daftar perangkat/session, revoke, login history dengan data minimum. | `account.html` menampilkan konfigurasi, recovery, daftar sesi dan event keamanan. CSRF, auth, rate limit dan challenge diuji. |
| F6-10 | OAuth Google (opsional sesuai provider setup) | Implementasi identitas akun terverifikasi, linking akun yang sah, redirect URI/state/PKCE sesuai alur yang dipilih. | Tombol login Google tersedia saat konfigurasi OAuth valid, fixture/sandbox callback diuji dan akun tertaut tidak menggandakan tenant. |
| F6-11 | Arsip akun dan penghapusan akun | Export data tenant dengan audit, reauth untuk operasi sensitif, alur penghapusan terjadwal sesuai kebijakan retensi, revoke session/keys, cancel pending jobs dan disconnect bot. | Pemilik dapat meminta, mengunduh arsip dan mengikuti alur penghapusan dari akun. Status jelas dan tindakan terdokumentasi. |
| F6-12 | Notification engine | Event offline, reconnect, login, ban, quota, command error threshold, queue backlog, expiry dan pembayaran. Simpan preferensi per bot/tenant, dedup dan rate limit, notifikasi web/SSE, WA pemilik dan Telegram tertaut. | Notif center menampilkan read/unread, severity, bot dan timestamp; kanal penerima berfungsi, log delivery jelas, dan notif storm tertangani. |

**Lulus fase** apabila aplikasi penguji menggunakan API key untuk mengirim WA dan menerima webhook, restore konfigurasi mengubah runtime, laporan dapat diunduh, invite workspace membatasi akses, reset password dan 2FA teruji, notifikasi muncul di dashboard dan kanal pengelola yang dipilih. OAuth dapat diuji penuh setelah konfigurasi provider tersedia; halaman menggunakan capabilities sampai saat itu.

## 11. Fase 7 — AI Assistant dan fitur berbasis AI (P1/P2)

Fase ini menggunakan private auto-reply, custom template, policy/plan, credit ledger dan media worker. Buat provider interface untuk model chat, speech-to-text, text-to-speech, OCR/translate bila perlu. Penentuan provider dan harga kredit aktual dilakukan sebelum mengaktifkan fitur berbiaya. Worker memakai timeout, ukuran input/output, quota dan pemisahan tugas berat yang sudah tersedia.

### S19 — AI Assistant sebagai fitur inti (P1)

| ID | Fitur | WA / shared | Website / API dan kriteria selesai |
| --- | --- | --- | --- |
| F7-01 | AI utility dan persona | `.ai <pertanyaan>`, optional mention atau mode DM. Persona per bot, konfigurasi maksimum token, konteks terbatas per chat, timeout, explicit persona dan handover. | `GET/PATCH B/ai/settings`, preview, enable scope grup/pribadi, status provider, usage. Chat lain dan tenant lain tidak tercampur dalam konteks. |
| F7-02 | Kredit AI | Atomic reserve sebelum provider call, settle menurut pemakaian aktual, release saat failure yang memenuhi aturan, dedup per usage ID. | `GET B/ai/credits`, `/usage`, pembelian kredit melalui billing/invoice F3, histori ledger, limit dan notifikasi. Paralel request tidak menembus saldo. |
| F7-03 | AI auto-response dan adaptasi | Integrasi dengan rule engine sesuai opt-in, preferensi gaya bahasa F5-14 dan human takeover. Pengguna dapat reset konteks dan mematikan mode otomatis. | `B/ai/context` dan konfigurasi learning; dashboard preview persona, usage dan pengaturan konteks per scope. AI menghormati maintenance, jam operasional, feature quota dan mute. |

AI perlu membatasi isi WA yang dikirim ke provider sesuai pilihan dan scope tenant, serta menjelaskan penggunaan konteks melalui website. Fitur menggunakan output sebagai respons yang terotorisasi; aksi bot sensitif tetap mengikuti policy dan persetujuan actor. Riwayat data learning dapat direset dan pemakaian kredit dicatat tanpa menyimpan rahasia provider.

### S20 — Utilitas AI/media tambahan (P2)

| ID | Fitur | Command WA | Website / acceptance |
| --- | --- | --- | --- |
| F7-04 | OCR | `.ocr` reply/kirim gambar | Toggle fitur, role/kuota, bahasa OCR, statistik. Foto penguji menghasilkan teks, error/format tidak valid jelas. |
| F7-05 | Speech-to-text | `.transcribe` reply audio/VN | Pengaturan bahasa, limit durasi, job progress, hasil transkripsi dan usage; file rusak ditangani. |
| F7-06 | Text-to-speech | `.tts <teks>` atau reply | Konfigurasi voice/bahasa/limit, audio dikirim melalui outbox dan kredit aktual bila provider berbayar. |
| F7-07 | Translate | `.translate <bahasa> <teks>` atau reply | Daftar bahasa yang didukung provider, role/limit, statistik; hasil dan pesan error yang tepat. |
| F7-08 | Remove background | `.removebg` reply gambar | Fitur media dengan batas ukuran, PNG transparan sebagai hasil, penggunaan dan tracking worker. |

Perintah utilitas ditambahkan ke `FeatureSpec`, katalog shared, policy/role, cooldown dan dashboard. OCR, TTS, STT, penerjemahan dan remove background dapat menggunakan library lokal atau adapter provider sesuai hasil uji dan biaya. Model/provider dipilih berdasarkan kebutuhan produk dan ketersediaan, dengan fixture yang dapat diuji tanpa koneksi pihak ketiga.

**Lulus fase** apabila WA merespons `.ai`, profil bot menentukan persona/scope, website menunjukkan usage dan ledger yang sama, kredit habis menolak proses sesuai aturan, provider gagal memberikan outcome jelas, dan semua utilitas memiliki pengujian media valid/invalid, timeout, serta keterisolasian tenant.

## 12. Fase 8 — Produktivitas dan komunitas (P2)

### S21 — Aktivitas komunitas dan profil grup

| ID | Fitur | Command WA | Website / API dan kriteria selesai |
| --- | --- | --- | --- |
| F8-01 | Polling / voting | `.poll <pertanyaan> \| <opsi>` dan `.pollresults` | `B/groups/{jid}/polls`; gunakan WhatsApp native poll dengan `BuildPollCreation` dan penerimaan vote yang didukung SDK. Poll ID, opsi, waktu, tally dan perubahan vote tampil pada dua kanal; perhitungan didedup. |
| F8-02 | Absensi | `.absenstart`, `.absen`, `.absenlist`, `.absenclose` | `B/groups/{jid}/attendance`, sesi, waktu buka/tutup, satu record per anggota, export CSV. Admin dapat menutup dan melihat riwayat; anggota hanya mengisi sesi yang aktif. |
| F8-03 | Level & XP | `.rank`, `.leaderboard`, `.level` | `B/groups/{jid}/xp`, konfigurasi per grup, opt-in, decay/reset bila dipilih, leaderboard. Counter didedup dan di-rate limit agar spam serta abuse tidak menaikkan XP tanpa batas. |
| F8-04 | Edit profil grup | `.setgroupname`, `.setgroupdesc`, `.setgroupphoto` dengan reply foto | `PATCH B/groups/{jid}/profile`, upload media; memakai `SetGroupName`, `SetGroupTopic`, `SetGroupPhoto` dengan admin check, hasil remote dan sync metadata. |

### S22 — Utilitas dokumen dan catatan

| ID | Fitur | Command WA | Website / kriteria selesai |
| --- | --- | --- | --- |
| F8-05 | PDF compress | `.pdfcompress [level]` melalui media worker | Katalog fitur PDF, panduan penggunaan, ukuran awal/akhir, batas media dan job outcome. Hasil valid tetap memiliki halaman yang sesuai, transparansi kualitas serta error bila dokumen tidak dapat diolah. |
| F8-06 | Catatan pribadi | `.notes add <judul> \| <isi>`, `.notes list`, `.notes get`, `.notes del` | `B/personal-notes`, akses pemilik catatan berdasarkan actor WA dan linkage akun yang sah; user WA yang tidak tertaut melihat catatan hanya lewat identitas WA-nya. Pemilik akun website hanya melihat catatan yang diotorisasi. |
| F8-07 | Pengalaman fitur lengkap | Beri kategori dan bantuan per command berdasarkan scope/role/plan/flag. | Pencarian katalog, dokumentasi penggunaan, halaman fitur premium, clipboard command, statistik penggunaan. Capability dan outcome job ditampilkan sesuai kondisi aktual. |

**Lulus fase** apabila poll, absensi, XP dan profil grup konsisten, catatan pribadi terisolasi, PDF compress mengembalikan hasil yang valid, dan semua fitur baru punya policy, command help, dashboard control/visibility, usage dan pengujian.

## 13. Fase 9 — Verifikasi kesiapan rilis (P0, dijalankan sejak awal)

### S23 — Sistem pengujian, operasi dan pilot

- [ ] **F9-01 — Regression menyeluruh**. Ulangi pairing QR/pair code, multi-profile, logout, reconnect, scope, grup, warning, moderation, welcome/goodbye, downloader dan media/PDF lama. Uji command/custom alias dan role baru.
- [ ] **F9-02 — Integrasi dua arah**. Setiap perubahan konfigurasi dari website berlaku pada runtime WA dan revision diperbarui. Perubahan dari WA terlihat di dashboard. Job asinkron menampilkan status aktual (termasuk gagal), SSE reconnect memuat snapshot yang benar.
- [ ] **F9-03 — Konsistensi dan failover**. Uji dua proses WA, DB/Redis putus, event bus kehilangan notifikasi, worker mati setelah claim dan setelah send, scheduler dua proses, penyelesaian out-of-order, pemulihan pending jobs, dan backup restore.
- [ ] **F9-04 — Multi-tenant/security**. Uji akses ID bot, grup, media, member, invoice, job, inbox dan konfigurasi tenant lain via API dan SSE. Uji tenant/role downgrade, revoked API key/session, CSRF, dedup webhook dan input media/file. Gunakan fixture dan database uji.
- [ ] **F9-05 — Beban dan observability**. Pantau throughput, antrian, p95 enqueue/worker job, error rate, latency sync, backlog, provider error, duplicate/ambiguous count, quota dan DB connections. Lakukan load test sesuai kapasitas hardware target, tetapkan SLO dan threshold alert dari hasil baseline.
- [ ] **F9-06 — Pilot WhatsApp nyata**. Akun dan grup penguji terpisah, terkendali. Validasi direct send, media, schedule, broadcast kecil, invite reset/join approval, open/close, moderation, anti-call, poll, receipt, dan inbox/handover. Fitur native yang bergantung pada role, versi client atau perilaku SDK memiliki persyaratan capabilities yang teruji.
- [ ] **F9-07 — Pilot pembayaran dan layanan eksternal**. Provider sandbox, SMTP/OAuth fixture atau konfigurasi test, delivery webhook listener dan AI provider test. Konfirmasi ledger, status invoice, retry, signature dan pemulihan.
- [ ] **F9-08 — Rilis incremental**. Aktifkan feature caps per bot pilot, pantau error/latency dan log, rekonsiliasi konfigurasi, kemudian perluas aktifasi menurut readiness. Rollback aplikasi menggunakan migrasi kompatibel; pause worker jika diperlukan dan simpan job existing agar dapat dilanjutkan.

### Matriks uji wajib lintas fase

| Skenario | Stimulus | Hasil WA dan website yang harus terlihat |
| --- | --- | --- |
| Config web → WA | Toggle grup/command saat bot online. | Command berikutnya mengikuti konfigurasi baru; UI menunjukkan revision applied setelah WA memuatnya. |
| Config WA → web | `.bot` mengubah prefix/scope/policy. | API/SSE memperbarui dashboard profil terkait dan konfigurasi bertahan setelah reload. |
| Direct send | Kirim dari web saat bot online. | Job queued → sent; receipt memperbarui delivered/read bila tersedia; chat penguji menerima pesan. |
| Offline | Buat job lalu putuskan koneksi bot. | Job tersimpan dalam antrean, status offline jelas, lanjut sesuai expiry/policy setelah reconnect. |
| Retry / duplicate | Gandakan permintaan dan hentikan worker di tengah proses. | Satu job logis per idempotency key, claim pulih, outcome ambigu dapat direkonsiliasi tanpa retry buta. |
| Scheduler | Reminder WA dibuat, web pause atau hapus. | Jadwal/occurrence terlihat dan eksekusi berhenti sesuai status. |
| Grup event | Join, leave, promote, moderation, invite request. | Cache/direktori/log mengikuti hasil event, admin melihat state yang sama pada dua kanal. |
| Inbox | Chat masuk, operator takeover, reply dari web. | Chat tampil, automation dihentikan sesuai state, respons dikirim dan status tercatat. |
| Billing | Webhook paid dua kali dan masa aktif habis. | Satu aktivasi; dashboard, Owner, quota dan WA policy berubah konsisten; expiry berlaku. |
| AI credit | Dua `.ai` paralel dengan saldo terbatas. | Saldo terkunci atomik, hasil pemanggilan settle/release dan riwayat web sesuai. |
| Multi tenant | Akses resource bot tenant lain melalui REST/SSE/asset. | Akses ditolak dan isi data tidak terungkap. |
| Profil aktif | Berganti bot saat request/SSE lama masih berjalan. | Tampilan hanya memperbarui profil yang sesuai. |

### Perintah verifikasi

Jalankan dari root proyek menggunakan Go workspace yang ada. Suite tambahan dibuat untuk regression/kontrak integrasi dan failure mode yang belum tercakup suite existing.

```powershell
go test ./Whatsapp/... ./Website/api/... ./shared/... ./Telegram/... ./Owner/api/...
go vet ./Whatsapp/... ./Website/api/... ./shared/... ./Telegram/... ./Owner/api/...
```

Build dan browser tests dari folder `Website`:

```powershell
npm test
npm run build
```

Build Owner frontend dari `Owner/web`:

```powershell
npm run build
```

Lakukan integration tests PostgreSQL/Redis dan test failover menggunakan database uji terisolasi. Gunakan `Website/tests/harness.mjs` dan API fixture yang sudah tersedia. Uji live WhatsApp pada akun penguji ketika session dan dependensi nyata siap. Rekam perintah, versi, hasil, dan kendala dalam catatan setiap fase.

## 14. Definition of Done untuk setiap feature ID

| Checklist | Bukti yang harus tersedia |
| --- | --- |
| Data | Skema upgrade dan fresh install berhasil, FK/indeks dan kompatibilitas data lama terverifikasi. |
| Shared domain | Validasi, izin, kuota, idempotency, race dan error handling sesuai fitur. |
| WA runtime | Handler/event/job memakai fungsi domain yang sama dan mencatat outcome nyata. |
| Website API | Route dan adapter lama bila relevan, request/response/error terdokumentasi, actor dan bot scope teruji. |
| Dashboard | Panel, affordance, loading/empty/error, feedback pending/failed, capabilities, refresh, SSE dan multi-profil berjalan sesuai tugas. |
| Owner / Telegram | Konsistensi kontrol dan status untuk fitur yang termasuk tanggung jawab dua kanal tersebut. |
| Audit / metrik | Perubahan sensitif tercatat, log/metrics dapat ditelusuri, hasil nyata terlihat pada status operasi. |
| Tests | Unit, integration, browser fixture dan skenario kegagalan yang relevan lulus; native WA/provider diuji di akun/sandbox yang sesuai. |
| Rilis | Feature dapat diaktifkan bertahap, rollback kompatibel, pengelola memiliki panduan penggunaan dan pemulihan. |

Sebuah fitur dianggap selesai setelah alur yang biasa dipakai pengguna berhasil. Contoh, fitur broadcast selesai ketika form web membuat campaign, WA mengirim ke target yang diizinkan, status per penerima kembali ke dashboard, dan retry/cancel serta restart bekerja. Catat bukti per feature ID.

## Lampiran A — Peta aksi dashboard yang harus diselesaikan

48 aksi berikut adalah hasil pencocokan literal `botAction("…")` ketika audit. Daftar lengkap mencakup load dan mutasi. Alias lama bisa dipertahankan melalui adapter ke endpoint/use case yang diimplementasikan pada fase terkait. Aksi dinamis/indirect di bawah tabel menambah cakupan.

| Fase | Aksi (literal) | Service/feature ID |
| --- | --- | --- |
| 1 | `antiban`, `queue`, `setdelay`, `ratelimit`, `pausequeue`, `resumequeue`, `clearqueue` | F1-07, F1-11 |
| 2 | `sendmedia`, `broadcast`, `schedule`, `schedules`, `delschedule` | F2-02, F2-03, F2-06 |
| 4 | `feat_group`, `feat_user` | F4-05 |
| 4 | `users`, `user_info`, `adduser`, `deluser`, `setlevel`, `setlimit`, `resetlimit`, `ban`, `unban`, `listban` | F4-11 dan F3-03 |
| 5 | `responses`, `setstyle`, `setlang`, `setresponse`, `preview`, `resetresp` | F5-02 |
| 5 | `adaptlevel`, `learning`, `learn_stats`, `learn_user`, `learn_group`, `learn_reset`, `learn_export` | F5-14 dan F7-03 |
| 5 | `forward`, `notif_status`, `mute`, `addkeyword`, `delkeyword`, `vip_number` | F5-12, F5-13 |
| 6 | `backup`, `autobackup`, `restore`, `export`, `autoreport` | F6-04–F6-07 |

Tambahan aksi dinamis dan sebagian panel yang ditemukan pada pembacaan `controls.js`, `messaging.js`, `switches.js`, serta halaman akun/billing/API:

| Aksi / kontrol | Fase |
| --- | --- |
| `commands`, `command_toggle`, `command_role`, cooldown per member | F1, F4, F5 |
| `antiban_toggle`, `safemode`, pengaturan typing | F1, F2 |
| `send`, `sendgroup`, `broadcast_history` | F2 |
| `warn_config`, `set_warn_config`, `warn_list`, `warn_reset` jika masih dipakai melalui alias; implementasi existing `grouprules`, `groupwarns`, `groupwarns_clear` dapat diperluas | F4 |
| `modlog` dan moderasi lintas grup | F4 |
| `officehours`, `setofficehours`, anti-call, custom command, auto-reply pribadi | F5 |
| Sakelar notifikasi yang diteruskan secara dinamis | F5, F6 |
| `list_backups` (placeholder mengembalikan `[]`) | F6 |
| `/api/orders`, checkout, voucher, katalog paket dan pembayaran | F3 |
| API key, webhook, workspace/team, password, 2FA, sesi login, Google login, export/deletion data akun | F6 |
| AI persona/kredit dan pemicu AI | F7 |

Aksi existing seperti `groupguard`, `groupmode`, `groupclone`, `grouplockdown`, `groupannounce`, `grouprules`, `groupnotes_*`, `groupmodlogs`, `features`, `feat_global`, `scope`, `setprefix`, `public`, `maintenance`, `status` serta history dan pairing tetap melewati jalur teruji. Masing-masing dipindahkan/perluas seperlunya ke policy dan action use case sesuai fase.

## Lampiran B — Titik perubahan source code

| Modul / file existing | Peran utama dalam implementasi |
| --- | --- |
| [`Whatsapp/internal/bot/handler.go`](Whatsapp/internal/bot/handler.go) | Pipeline incoming command, policy, dedup, dispatch, otomatisasi, tracking outcome. |
| [`Whatsapp/internal/bot/registry.go`](Whatsapp/internal/bot/registry.go) | Metadata command lama/baru, scope, role, min plan, help dan kategori. |
| [`Whatsapp/internal/bot/client.go`](Whatsapp/internal/bot/client.go) | Routing event WA, receipt, call, incoming dan group events. |
| [`Whatsapp/internal/bot/moderation.go`](Whatsapp/internal/bot/moderation.go), [`group_admin.go`](Whatsapp/internal/bot/group_admin.go) | Moderasi, event peserta, auto-reply grup, operasi native WA. |
| [`Whatsapp/internal/bot/workers.go`](Whatsapp/internal/bot/workers.go), [`media_pool.go`](Whatsapp/internal/bot/media_pool.go), [`metrics.go`](Whatsapp/internal/bot/metrics.go) | Batas concurrency, media worker, observability dan hasil command. |
| [`Whatsapp/internal/gateway/session/manager.go`](Whatsapp/internal/gateway/session/manager.go), [`leases.go`](Whatsapp/internal/gateway/session/leases.go) | Lifecycle, pemegang lease, job runner, reload policy, shutdown. |
| [`shared/core/control/`](shared/core/control/), [`shared/core/guard/`](shared/core/guard/), [`shared/core/settings/`](shared/core/settings/) | Shared use case, authorization, limiter, flags, kuota dan perubahan setting. |
| [`shared/core/bot/state.go`](shared/core/bot/state.go), [`shared/core/bus/`](shared/core/bus/) | Event envelope, lifecycle, pub/sub dan lease. Tambah event resource dengan kompatibilitas consumer lama. |
| [`shared/core/tenant/`](shared/core/tenant/), [`migrations/`](migrations/) | Model dan store persisten, SQL migration dan dukungan pembacaan konfigurasi lama. |
| [`Website/api/internal/http/server.go`](Website/api/internal/http/server.go) | Pendaftaran route, middleware, wiring dependensi dan health. |
| [`Website/api/internal/http/auth.go`](Website/api/internal/http/auth.go) | Dispatcher `/api/bot/action`, auth/account, adapter legacy. Pisahkan handler domain baru berdasarkan fungsi ketika file berkembang. |
| [`Website/api/internal/http/bots.go`](Website/api/internal/http/bots.go), [`dashboard.go`](Website/api/internal/http/dashboard.go) | SSE, snapshot status/bot, pairing, capabilities, bootstrap. |
| [`Website/api/internal/billing/`](Website/api/internal/billing/) | Billing webhook dan integrasi subscription/payment. |
| [`Website/src/js/dashboard/api.js`](Website/src/js/dashboard/api.js), [`realtime.js`](Website/src/js/dashboard/realtime.js), [`switches.js`](Website/src/js/dashboard/switches.js) | Fetch API, cache/revision, replay SSE, switch sequencing dan session scope. |
| [`Website/src/panels/messaging.html`](Website/src/panels/messaging.html), [`Website/src/js/dashboard/messaging.js`](Website/src/js/dashboard/messaging.js) | Direct send, media, scheduler, broadcast, queue dan riwayat. |
| [`Website/src/panels/community.html`](Website/src/panels/community.html), [`Website/src/js/dashboard/community.js`](Website/src/js/dashboard/community.js) | Grup, member, proteksi, notes, laporan dan stats. |
| [`Website/src/panels/settings.html`](Website/src/panels/settings.html), [`settings.js`](Website/src/js/dashboard/settings.js), [`controls.js`](Website/src/js/dashboard/controls.js) | Command manager, policy, template, AI, jam aktif, notifikasi dan automation. |
| [`Website/src/panels/`](Website/src/panels/) dan [`Website/src/js/dashboard/navigation.js`](Website/src/js/dashboard/navigation.js) | Tambah panel inbox/automation/kalendar yang diperlukan, lazy mounting, route dan mobile. |
| [`Website/src/panels/billing.html`](Website/src/panels/billing.html), [`account.js`](Website/src/js/dashboard/account.js), [`statistics.js`](Website/src/js/dashboard/statistics.js) | Order/invoice, membership, laporan, export dan backup. |
| [`Website/src/panels/api.html`](Website/src/panels/api.html), [`workspace.html`](Website/src/panels/workspace.html), [`account.html`](Website/src/panels/account.html) | External API, webhook, team, reset password, 2FA dan sesi. |
| [`Owner/api/internal/platform/`](Owner/api/internal/platform/), [`Owner/api/internal/scheduler/`](Owner/api/internal/scheduler/), [`Telegram/internal/handler/`](Telegram/internal/handler/) | Paket/invoice/limit global, operasional dan notifikasi pengelola. |
| [`Website/tests/`](Website/tests/), [`Website/api/internal/http/dashboard_test.go`](Website/api/internal/http/dashboard_test.go), [`Whatsapp/internal/gateway/session/`](Whatsapp/internal/gateway/session/) | Fixture web, contract tests, native WA mock, lease/failover dan integration tests. |

## Lampiran C — Checklist cakupan akhir dari audit

| Kategori | Fitur yang akan dituntaskan | Feature ID |
| --- | --- | --- |
| Grup | Jadwal buka/tutup, invite/reset link, approval, manajemen peserta | F4-01–04 |
| Grup | Fitur per grup/member, anti-media, report, warning/sanksi, mod log | F4-05–09 |
| Grup | Statistik anggota, inactive members, kuota dan notes multimedia | F4-10–12 |
| Grup | Polling/voting, absensi, level/XP, edit profil | F8-01–04 |
| Pribadi | Auto-reply, template, jam operasional, anti-call | F5-01–04 |
| Pribadi | Custom command, automation builder, command manager | F5-05–07 |
| Pribadi | Kontak, label, inbox dan human takeover | F5-08–11 |
| Pribadi | Reminder, forward/alert, mute dan learning | F2-04, F5-12–14 |
| Pribadi | AI Assistant, OCR, STT, TTS, translate, remove background | F7-01, F7-03–08 |
| Pribadi | PDF compress dan catatan pribadi | F8-05–06 |
| Sistem | Policy engine, success/error metrics, queue, delivery, rate-limit, retry | F1-01–13 |
| Sistem | Direct send, media, scheduler, broadcast, calendaring | F2-01–08 |
| Sistem | Katalog paket, checkout, langganan, billing, promo dan add-on | F3-01–08 |
| Sistem | API key, webhook pengguna, tim workspace | F6-01–03 |
| Sistem | Backup/restore, auto backup, statistik, export dan auto report | F6-04–07 |
| Sistem | Reset password, ubah password, 2FA, sesi login, Google login, arsip dan penghapusan akun, notifikasi | F6-08–12 |
| Sistem | AI credit dan penggunaan | F7-02 |
| Website | Katalog dan controls konsisten, status SSE, semua aksi pada Lampiran A | F0–F8 |
| Rilis | Integration, regression, native WA, database, provider dan load tests | F9-01–08 |

## 15. Cara menggunakan roadmap

Mulai S01, kemudian ambil feature ID sesuai dependensi. Setiap pekerjaan diberi status `planned`, `in_progress`, `implemented`, `verified` atau `blocked`, serta disertai bukti uji. Status `verified` dipakai setelah Definition of Done terpenuhi. Jika kemampuan native WA atau provider belum dapat dikonfirmasi, simpan hasil pengecekan dan capability yang relevan. Kerjakan bagian domain, API, dashboard, mock/fixture dan dependensi yang dapat diselesaikan sambil menyiapkan pengujian nyata. Saat semua fitur diverifikasi, seluruh kontrol dashboard dalam cakupan ini memiliki perilaku aktual di bot dan seluruh aktivitas penting tercatat dan terpantau dari website.
