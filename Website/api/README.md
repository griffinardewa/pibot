# Pibot Website API

Modul backend Go untuk `pibot.id` (`pibot/website/api`), terpisah dari frontend statis di `../web/`.

## Batas Tanggung Jawab
- Satu-satunya layanan yang menulis data bisnis (sesuai `README.md` §2 & §11).
- Tidak mengimpor `whatsapp/` atau `telegram/`.
- Konfigurasi dan rahasia dibaca dari environment variable (lihat `.env.example`), tidak di-hardcode.

## Menjalankan Lokal
```powershell
go run ./cmd
```

Endpoint dasar:
- `GET /healthz` — liveness check
- `GET /readyz` — readiness check
- `GET /api/system/health` — status database, WhatsApp, Telegram, dan event bus

API memeriksa WhatsApp lewat `WA_INTERNAL_URL` (bawaan `http://127.0.0.1:3001`) dan Telegram lewat `TELEGRAM_HEALTH_URL` (bawaan `http://127.0.0.1:3002`). Endpoint internal bot menguji koneksi database dan event bus; status Telegram juga menguji long polling ke Telegram.
