# Pibot.id — Owner Panel

Panel monitoring dan kontrol **standalone** untuk mengawasi seluruh ekosistem **Pibot.id** (Website utama, API Go, WhatsApp Bot, Telegram Bot, PostgreSQL, dan Event Bus) tanpa mengganggu proses utama Pibot.

## Arsitektur

- **Backend (`Owner/api`)**: Go (`net/http` + `pgxpool` + `shared/core/runtime`), port tunggal **`127.0.0.1:3003`**.
- **Real-time**: Server-Sent Events (`GET /api/owner/stream`) dengan heartbeat 15 detik dan auto-reconnect di browser.
- **Frontend (`Owner/web`)**: Svelte 5 + Vite + TypeScript (~64 kB gzipped JS), disajikan langsung oleh `pibot-owner.exe` pada port `3003`.
- **Isolasi**: Berjalan di proses & port sendiri. Mematikan/me-restart `Owner` tidak memengaruhi `Website (5175)`, `API (3000)`, `WhatsApp (3001)`, atau `Telegram (3002)`.

## Menjalankan

1. *(Opsional)* Salin `Owner/.env.example` ke `Owner/.env` jika ingin menyesuaikan port, interval probe, atau bootstrap `OWNER_EMAIL` + `OWNER_PASSWORD_HASH` (bcrypt).
2. Jalankan `Owner\start-owner.bat`.
3. Buka **`http://127.0.0.1:3003`**.

> Login hanya diizinkan untuk akun dengan `role = 'owner'` di tabel `tenants` (atau `OWNER_EMAIL` + `OWNER_PASSWORD_HASH` di `Owner/.env`). Cookie sesi `pibot_owner_session` terpisah dari sesi pengguna Website.

## Development Frontend (Hot Reload)

```powershell
cd Owner\web
npm run dev
```

Akses `http://127.0.0.1:5176` (otomatis mem-proxy `/api` dan `/healthz` ke `127.0.0.1:3003`).

## Pengujian

```powershell
go test -v ./Owner/api/...
go vet ./Owner/api/...
cd Owner\web && npm run build
```

## Integrasi lintas layanan

`start-all.bat` pada root proyek sekarang juga membangun serta menjalankan Owner Panel. Untuk kontrol platform, inbox, tiket, konfigurasi billing, dan detail pemeriksaan serta batas fitur, lihat [AUDIT.md](AUDIT.md).

Pengumuman diterbitkan melalui tab Ops & Support. Pesan akan muncul pada inbox Website, Telegram (`/inbox`) dan WhatsApp (`.bot inbox`) sesuai target yang ditentukan.
