# Audit Owner Panel dan integrasi Pibot.id

## Lingkup

Audit kode dilakukan pada Owner, Website (frontend dan API Go), WhatsApp, Telegram, modul shared, serta migrasi PostgreSQL. Panel menggunakan satu database bersama, event bus konfigurasi/lifecycle, dan health endpoint setiap layanan. Pengujian browser memakai fixture lokal agar perubahan tidak menyentuh akun dan sesi pengguna aktif.

## Temuan dan hasil perbaikan

| Area | Temuan awal | Perbaikan |
| --- | --- | --- |
| Konfigurasi global | Sesi WA tidak menerima manager pengaturan; beberapa input hanya disimpan | Manager terpasang pada sesi baru dan sesi yang dipulihkan; maintenance, feature kill-switch, cooldown minimum, limit media WA, limit per menit, auto-reply dan kebijakan akses diterapkan saat runtime. |
| Maintenance Website | Toggle website sebelumnya tidak mengatur static server | Server Website memeriksa status publik dan menyajikan halaman HTTP 503 dengan pesan Owner. API, WA dan Telegram punya toggle masing-masing. Health check tetap tersedia. |
| Lifecycle WA | Event Owner tidak memiliki tenant ID dan status yang dibutuhkan session manager | Start, pause, restart, logout memakai shared control dengan tenant yang benar. Perubahan power, policy, dan grup mengirim reload. Reconcile memeriksa perubahan pool, power, dan metadata. |
| Power bot | Mode tersimpan di database tanpa pengaruh konsisten | Mode paused menghentikan pemrosesan pesan WA. Mode safe membatasi eksekusi perintah reguler menjadi menu/ping, dengan kontrol dan moderasi grup tetap tersedia. |
| Akses global | Registrasi, pembuatan bot dan pairing belum dapat ditutup secara independen | Tiga kontrol onboarding tersedia di Kontrol Platform; pembatasan pembuatan bot dan pairing digunakan shared control serta bridge WA. |
| Keamanan | Ban tenant tidak diterapkan secara konsisten; aturan domain hanya tersimpan; sesi Website tetap dapat diterima selama cache | Ban tenant diterapkan di Website, WA dan Telegram; IP/CIDR berlaku di API Website dan Owner; domain URL difilter pada WA/Telegram; sesi Website diperiksa ke database dan reset password mencabut sesi. Owner DB memeriksa kembali peran dan hash kredensial pada permintaan. |
| Billing | Status invoice lunas belum mengaktifkan akun; kode paket pendaftaran dapat memilih paid | Pendaftaran dimulai dari free. Pembayaran manual mengubah paket, masa berlaku, dan pool bot dalam transaksi dengan tanda aktivasi sekali. Webhook HMAC dapat memproses invoice yang cocok dengan ID event persisten. |
| Slot dan kuota | Paket serta add-on disimpan tetapi batas slot/daily quota tidak digunakan oleh runtime | Slot bot diperiksa dalam transaksi dengan lock tenant. Kuota dan daftar fitur paket WA serta add-on kuota dibaca dari konfigurasi. Paket free/paid menjadi tier runtime. |
| Konten | Template, FAQ dan global reply belum dipakai seluruh layanan | Banner dan artikel terbit tampil pada Website; welcome/expired Telegram serta pesan akun dibatasi menggunakan template; auto-reply global tersedia di WA dan Telegram. |
| Komunikasi | Broadcast berhenti di queued dan tiket hanya dibuat dari Owner | Owner menerbitkan pengumuman ke inbox dengan daftar tenant yang dipilih saat publikasi. Website, WA dan Telegram dapat membaca inbox serta membuat tiket; balasan Owner muncul saat pengguna membuka tiket. |
| Monitoring | Status konfigurasi layanan sulit diketahui | Waktu pemuatan pengaturan terbaru masuk telemetry; ringkasan layanan dan kontrol global berdampingan di UI. Alert Telegram untuk perubahan kesehatan dan agregat registrasi/invoice menggunakan token yang dikonfigurasi. |
| UI/UX | Navigasi padat dan kontrol tersebar | Ringkasan operasi, akses cepat, kartu layanan, switch kebijakan, konfirmasi tindakan, tema gelap tersimpan dan navigasi responsif. |
| Startup | Owner dibangun dan dijalankan secara terpisah dari start-all | Start-all juga membangun dan menjalankan Owner. Owner masih dapat dijalankan sendiri. |

## Cara mengoperasikan

1. Jalankan `start-all.bat` dari root.
2. Buka `http://127.0.0.1:3003` dan login sebagai Owner.
3. Pilih **Kontrol Platform** untuk kebijakan global, **Fleet Bot** untuk pengaturan sesi WA, **Billing** untuk paket, kuota dan invoice, atau **Ops & Support** untuk pengumuman, tiket dan job.
4. Pengumuman dapat diakses melalui **Info & bantuan** pada Website, `/inbox` pada Telegram, atau `.bot inbox` pada chat WA pribadi yang terdaftar sebagai pemilik.
5. Untuk membuat tiket, gunakan form bantuan Website, `/lapor <pesan>` pada Telegram atau `.bot lapor <pesan>` pada WhatsApp. Balasan dapat dilihat lewat `/tiket` atau `.bot tiket`.
6. Aktifkan job **Downgrade paket berakhir ke Free** di Ops bila ingin penurunan paket otomatis setelah expiry.

Pengaturan biasanya dimuat melalui event bus atau polling PostgreSQL dengan interval lima detik. Pengaturan paket/pool bot berlaku setelah rekonsiliasi sesi. Alert membutuhkan `OWNER_ALERT_TELEGRAM_TOKEN` atau `TELEGRAM_BOT_TOKEN` pada proses Owner serta chat ID yang telah menerima akses bot.

## Pembayaran dan migrasi

Migrasi `0012_broadcast_inbox.sql` menambah penerima broadcast, penanda aktivasi invoice, dan deduplikasi event pembayaran. Definisi skema terkait juga diterapkan idempotent saat layanan Go mulai.

Untuk menghubungkan payment gateway, tetapkan `BILLING_WEBHOOK_SECRET` pada Website API dan gunakan adapter provider yang mengirim JSON berisi `event_id`, `invoice_id`, `tenant_id`, `plan` dan `status` melalui `POST /api/billing/webhook`. Header `X-Pibot-Signature` harus merupakan HMAC-SHA256 hex dari payload asli. Invoice harus sudah dibuat dan sesuai dengan tenant serta plan. Integrasi provider spesifik (QRIS/Midtrans/dll.) memerlukan konfigurasi provider.

## Batas cakupan dan item lanjutan

- Broadcast menggunakan inbox yang dibaca pengguna. Pengiriman push massal ke nomor atau chat Telegram, retry per-penerima, serta status baca belum diimplementasikan.
- Tier runtime masih menggunakan free dan paid. Produk invoice tambahan dapat dibuat, tetapi fitur paket custom dipetakan ke tier paid; voucher, referral, wallet dan refund masih memerlukan checkout/redeem/implementasi provider di Website.
- Job expiry bersifat opt-in dan bekerja selama scheduler Owner aktif. Kontrol restart/stop proses host, migrasi pool antar-instance, 2FA/RBAC staff, vault dan sistem lain dalam ROADMAP masih perlu implementasi tersendiri.
- Auto-reply global mencocokkan teks non-command. Domain rules memfilter URL HTTP(S) dan tautan WA yang dikenal; moderasi penghapusan pesan mengikuti kemampuan admin dan kebijakan grup.
- Verifikasi eksternal dengan database produksi, pairing asli WA, pengiriman alert Telegram dan gateway riil belum dijalankan. Pengujian browser menggunakan data fixture, bukan data pelanggan.


## Hasil verifikasi

- Semua unit test Go pada Owner, shared, Website API, WhatsApp, dan Telegram lulus.
- `go vet` seluruh modul lulus.
- Svelte check lulus tanpa error atau warning. Build Owner dan Website berhasil, termasuk empat binary Go.
- Seluruh 13 pengujian browser Website lulus. Smoke test Owner desktop/mobile, tema gelap, navigasi, dan penyimpanan maintenance pada fixture lulus.
- PostgreSQL 16 sementara: skema baru, quota slot/add-on, aktivasi invoice idempotent, webhook idempotent, segmentasi broadcast, akses tiket, dan reload kebijakan lulus. Pengujian PostgreSQL pada session manager WA dan analytics/quota juga lulus.
- Owner API, Website API, dan bridge WhatsApp dijalankan pada port lokal khusus menggunakan database PostgreSQL sementara. Login Owner, penyimpanan maintenance, reload konfigurasi WA, pembatasan registrasi/pairing dan pemulihan status publik berhasil.
