<<<<<<< HEAD
<<<<<<< HEAD
# Pibot.id

Folder ini menyatukan **Website** (frontend Eleventy + PostCSS + esbuild + Fastify dan backend Go API di `Website/api`), **WhatsApp Bot**, dan **Telegram Bot** dalam satu susunan bersih.

## Struktur Folder

| Path | Peran | Port |
| --- | --- | ---: |
| `Website/` | Frontend statis + server Fastify & proxy `/api/*` | `5175` |
| `Website/api/` | Backend Go API (auth, dashboard bootstrap, SSE) | `3000` |
| `Whatsapp/` | Bot WhatsApp Go (`whatsmeow`) + internal HTTP | `3001` |
| `Telegram/` | Bot Telegram Go + health HTTP | `3002` |
| `Owner/` | Panel kontrol ekosistem (Go API + Svelte) | `3003` |
| `shared/` | Kode bersama (event bus, kontrol bot, tenant, runtime) | — |
| `migrations/` | Migrasi SQL database | — |
| `.env.local` | Koneksi database bersama (Docker PostgreSQL & Redis) | — |

## Konfigurasi Koneksi Antar-Layanan

- **Website (`5175`) → API Go (`3000`)**: lewat proxy `@fastify/http-proxy` di `Website/server.mjs` (`PIBOT_API_URL`, default `http://127.0.0.1:3000`).
- **API Go (`3000`)**:
  - `API_CORS_ORIGIN=http://127.0.0.1:5175`
  - `WA_INTERNAL_URL=http://127.0.0.1:3001`
  - `TELEGRAM_HEALTH_URL=http://127.0.0.1:3002`
  - `TELEGRAM_BOT_USERNAME=ID_Pibot`
- **WhatsApp (`3001`)**: `WA_INTERNAL_ADDR=127.0.0.1:3001`
- **Telegram (`3002`)**: `TELEGRAM_HEALTH_ADDR=127.0.0.1:3002`
- **Database & Event Bus**: ketiga layanan Go membaca `.env.local` yang sama dari folder ini.

> Jika mengaktifkan `WA_INTERNAL_TOKEN`, gunakan nilai yang sama di `Website/api/.env` dan `Whatsapp/.env`.

## Menjalankan

1. Jika server lama masih aktif, hentikan dulu agar tidak bentrok di port `3000`, `3001`, `3002`, dan `5175`.
2. Jalankan `start-all.bat` di folder ini.
3. Buka:
   - Website: http://127.0.0.1:5175/
   - Dashboard: http://127.0.0.1:5175/dashboard.html
   - Owner Panel: http://127.0.0.1:3003/
   - Health check gabungan: http://127.0.0.1:5175/api/system/health

Perintah tambahan:
- `build-all.bat` — menjalankan Go unit tests, build binary ke `Website/.runtime/`, dan build frontend.
- `restart-api.bat` — build ulang dan restart `pibot-api.exe` tanpa mematikan bot WA/Telegram.
- `cd "Website" && npm run health` — cek ulang status API, database, WhatsApp, Telegram, dan event bus.
=======
# Pibot.id
>>>>>>> 20ba57859bd025a742673d823d4dc8aee162cb46
=======
# pibot
>>>>>>> 9e3428cbbfe693a44da9323b5051d9faa8df4186
