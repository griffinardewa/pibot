# Pibot.id · New Website

Frontend ini mempertahankan URL, struktur halaman, tema, dan alur dari `Website/web/site` di port 5173. Proyek Vue di `Website/new web` tetap terpisah. [Hasil pengukuran dan batas pengujian](PERFORMA.md) mencakup kedua skenario pembanding untuk versi 5173.

## Menjalankan di Windows

Buka **start-all.bat** di folder ini. Peluncur memasang dependensi jika perlu, membangun frontend, lalu menjalankan API dan bot yang belum aktif. Semua log tampil dalam satu jendela. Buka [Pibot](http://127.0.0.1:5175/) atau [dashboard](http://127.0.0.1:5175/dashboard.html). Gunakan Ctrl+C untuk menghentikan proses yang dimulai oleh peluncur ini.

Perintah setara dari akar proyek menggunakan Node.js 22 atau lebih baru, npm, dan Go sesuai `go.work`.

```powershell
Set-Location "New Website"
npm ci
npm run start:all
```

| Layanan | Port bawaan | Sumber |
| --- | ---: | --- |
| Frontend | 5175 | New Website |
| API | 3000 | Website/api |
| WhatsApp | 3001 | Whatsapp |
| Telegram | 3002 | Telegram |

Peluncur memakai konfigurasi lokal yang sudah ada dan menjalankan layanan Go dari akar repositori. Ketiga layanan harus berbagi database dan event bus. Jika menggunakan `WA_INTERNAL_TOKEN`, samakan nilainya di API dan WhatsApp. Simpan rahasia hanya di konfigurasi backend. Menjalankan semua layanan dapat mengaktifkan sesi bot yang terhubung ke akun nyata.

Peluncur memeriksa kesiapan layanan selama sekitar satu menit setelah startup. Jalankan `npm run health` untuk memeriksa ulang database, kedua layanan bot, dan event bus lewat [API website](http://127.0.0.1:5175/api/system/health). API terbaru memakai `/internal/readyz` WhatsApp dan `/readyz` Telegram. Telegram perlu menyelesaikan permintaan polling pertama. Bila API lama masih berjalan, frontend memakai jalur kompatibilitas. Muat ulang API dari sumber terbaru untuk mendapatkan pemeriksaan kesiapan, endpoint gabungan dan perbaikan SSE.

## Restart API tanpa menghentikan bot

Saat website berjalan, buka `restart-api.bat` untuk membangun dan mengganti proses API lokal di port 3000. Skrip memeriksa lokasi biner dan pemilik port sebelum menghentikan proses. Jika proses baru langsung keluar, skrip mencoba memulihkan versi sebelumnya. Proses API pengganti berjalan terpisah dari jendela peluncur awal. Log ada di `.runtime/api-*.log`.

## Verifikasi akun asli

Status layanan yang siap belum membuktikan bahwa akun tertentu tertaut. Masuk sebagai pemilik bot, lalu periksa profil yang dipilih di [Koneksi WhatsApp](http://127.0.0.1:5175/dashboard.html#channels:wa). Sesi yang sudah tersambung tidak perlu dipasangkan ulang.

Di [Bot Telegram Pusat](http://127.0.0.1:5175/dashboard.html#channels:telegram), periksa status tautan. Jika belum tertaut, pilih **Hubungkan Telegram**, **Buka Telegram**, lalu **Start** dari akun Telegram pemilik. Tautan sekali pakai berlaku 10 menit dan memberi kendali ke akun tersebut. Jangan membagikannya. Kirim `/bots` di chat pribadi bot Telegram, lalu cocokkan profil dan statusnya dengan dashboard. Untuk memeriksa balasan WhatsApp, gunakan nomor lain milik penguji dan perintah baca yang diaktifkan pada profil itu.

## Frontend saja

Dengan API yang sudah aktif, jalankan `npm run dev` untuk membangun ulang dan melayani hasilnya. Perintah `npm start` memakai build terakhir. Untuk alamat khusus, gunakan `PORT` dan `PIBOT_API_URL` sebelum `npm start`. Peluncur semua layanan memakai port backend bawaan.

```powershell
npm run build
npm start
```

## Susunan kode

| Lokasi | Isi |
| --- | --- |
| `src/pages/` | Enam halaman Eleventy dan template bersama di `_includes/` |
| `src/panels/` | Sepuluh panel dashboard yang dimuat sesuai kebutuhan. Panel ringkasan sudah ada di HTML awal |
| `src/js/dashboard/` | Navigasi, sesi, API, SSE, statistik, WhatsApp, Telegram di `account.js`, dan modul lain |
| `src/js/landing/`, `src/js/shared/` | Interaksi beranda dan elemen bersama |
| `src/styles/`, `src/fonts/`, `public/` | CSS, font lokal dan lisensinya, logo, ikon, maskot |
| `scripts/`, `server.mjs` | Build, peluncur, pemeriksaan layanan, server statis dan proksi |
| `tests/` | Pengujian Chrome dan server Go lokal dengan data di memori |
| `dist/`, `.runtime/`, `reports/` | Hasil build web, biner Go, dan laporan pengujian. Git menyertakan tiga laporan JSON utama. |

Eleventy merender HTML saat build. PostCSS memisahkan aturan halaman, esbuild mengemas modul dan aset, lalu Node membuat versi Brotli dan Gzip. CSS, JavaScript awal, dan karakter font yang sering dipakai disertakan dalam HTML agar halaman cepat dibuka tanpa jaringan eksternal. Font lengkap tetap tersedia untuk teks lain. Font berasal dari Google Fonts yang digunakan website acuan. Subset Material Symbols mencakup ikon yang dipakai saat migrasi. Perbarui subset ketika menambah ikon.

Fastify, `@fastify/static`, dan `@fastify/http-proxy` melayani berkas terkompresi dan meneruskan cookie, permintaan API serta SSE melalui origin yang sama. Hanya nama aset yang mengandung hash yang menggunakan cache immutable. Halaman HTML divalidasi ulang. Jika memakai server lain, aktifkan pemilihan `.br` atau `.gz` menurut `Accept-Encoding`, pertahankan path `/api/*` ke Go dan nonaktifkan buffering untuk SSE. Jangan menerapkan cache publik ke respons akun.

## Integrasi API

`GET /api/dashboard/bootstrap?home=1&sessionId=...` memeriksa sesi pengguna lalu mengirim akun, paket, status layanan, daftar sesi, dan ringkasan bot terpilih. Parameter `sessionId` opsional dan diperiksa terhadap daftar milik akun. Respons bersifat privat dan tidak disimpan di cache HTTP. Rute ini ditangani di `Website/api/internal/http/dashboard.go`. Pembacaan grup dan metrik berbagi pemeriksaan otorisasi di `shared/core/control/dashboard.go`. Perubahan di `server.go` dan `bots.go` juga memungkinkan SSE melewati pencatatan permintaan.

Browser hanya mengakses API Go. Tautan Telegram memakai `/api/telegram/link-token`, penautan WhatsApp memakai `/api/bot/sessions/add`, dan peristiwa langsung datang dari `/api/events/stream`. Saat beralih profil, pembacaan yang sama untuk bot yang sama dapat memakai satu permintaan yang sedang berjalan. Aksi perubahan tetap dikirim satu per satu.

## Pengujian

Gunakan Chrome atau Edge. Atur `CHROME_PATH` jika lokasi instalasi berbeda. Puppeteer Core menjalankan browser dan pngjs membandingkan piksel. Tes membuat router Go lokal di port acak, dengan data sementara dan simulasi layanan bot. Tidak ada token ataupun database produksi yang diperlukan. Untuk pengukuran Vite, dependensi asli `Website/web` juga perlu tersedia.

```powershell
npm test
npm run visual
npm run benchmark:vite
npm run benchmark
```

Dari akar repositori, jalankan `go test ./Website/api/... ./shared/... ./Whatsapp/... ./Telegram/...` untuk seluruh modul Go. Peluncur lama dan konfigurasi deployment yang ada tetap tersedia.
