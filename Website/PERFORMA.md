# Hasil pengujian Pibot.id

**Target 3× tercapai terhadap frontend Vite mode pengembangan yang dijalankan oleh peluncur lama.** Terhadap salinan statis versi lama yang telah dikompresi Gzip, peningkatan yang terukur berada di kisaran **1,46–2,51×**. Pengukuran ini tidak menjamin peningkatan 3× di produksi.

## Waktu muat median

| Halaman | Vite lama → baru | Percepatan | Statis Gzip lama → baru | Percepatan |
| --- | ---: | ---: | ---: | ---: |
| Beranda | 2.030 → 488 ms | 4,16× | 703 → 479 ms | 1,47× |
| Masuk | 1.436 → 309 ms | 4,65× | 599 → 315 ms | 1,90× |
| Daftar | 1.436 → 310 ms | 4,63× | 601 → 313 ms | 1,92× |
| Dashboard siap | 4.638 → 421 ms | 11,02× | 1.107 → 441 ms | 2,51× |
| Kebijakan privasi | 1.339 → 321 ms | 4,17× | 646 → 442 ms | 1,46× |
| Syarat dan ketentuan | 1.338 → 312 ms | 4,29× | 633 → 348 ms | 1,82× |

Setiap kolom perbandingan berasal dari pengujian tersendiri sehingga waktu frontend baru dapat berbeda. Waktu halaman publik dihitung dari navigasi hingga peristiwa `load` selesai. Dashboard menggunakan waktu hingga `data-dashboard-entry="ready"` sesudah akun dan ringkasan dimuat. Untuk peristiwa `load` dashboard, pengukuran Vite menghasilkan 4.233 → 630 ms dan Gzip menghasilkan 948 → 640 ms.

## Metode

- Chrome 159 di Windows, ukuran 1440 × 900. Lima pengulangan per versi dan per rute, tiap kali dengan konteks baru dan cache browser dinonaktifkan. Urutan versi diselang-seling.
- Simulasi unduh 4 Mbps, unggah 1 Mbps dan latensi 100 ms. Kedua versi memakai router Go yang sama dengan data di memori. Font disajikan lokal menggunakan berkas yang sama agar hasil tidak dipengaruhi kondisi CDN.
- `npm run benchmark:vite` menjalankan server Vite dari dependensi `Website/web` terhadap salinan sementara situs lama. Mode pengembangan membawa kode tambahan Vite. Versi baru dilayani dari hasil build terkompresi yang sama dengan peluncur barunya.
- `npm run benchmark` membandingkan sumber statis lama dengan Gzip terhadap hasil build baru dengan Brotli pada server yang sama. Ini pembanding yang lebih relevan bila website lama sudah dioptimalkan saat deployment.
- Data rinci tersedia di [laporan Vite](reports/benchmark-vite.json) dan [laporan Gzip](reports/benchmark-gzip.json). Pengukuran dilakukan sebelum pembaruan akhir `@fastify/static` dan penyesuaian penyegaran data di latar belakang. Angka di atas mencakup pemuatan awal. Kecepatan jaringan bot, database produksi, transaksi, dan durasi pengiriman pesan tidak diukur.

## Tampilan dan integrasi

Pengujian `npm run visual` membandingkan 19 kondisi pada masing-masing ukuran 1440 × 900 dan 390 × 844. Seluruh 38 pasang tangkapan layar pada pengujian akhir memiliki **0 piksel berbeda**. Animasi CSS dan transisi dinonaktifkan selama perbandingan. Hasil ini berlaku untuk area layar dan data yang diuji. Rincian tersedia di `reports/visual.json`.

Pengujian browser mencakup pilihan paket, daftar, masuk, keluar, akses tamu, API lama, gangguan API, perpindahan profil, statistik, navigasi panel, SSE, QR WhatsApp, dan tautan Telegram. Pengujian memakai backend Go asli dengan penyimpanan sementara, event bus di memori, dan pengganti layanan bot lokal. Koneksi akun nyata, pemindaian QR di ponsel, serta penerimaan pesan Telegram dan WhatsApp belum diverifikasi.

Router Go yang tersedia saat migrasi belum mendaftarkan `/api/orders`, `/api/custom-request`, atau `/api/bot/activity`. Pemanggilan dari frontend dipertahankan untuk kompatibilitas. Sejumlah perintah lanjutan di panel juga masih bergantung pada dukungan backend. Pembaruan aktivitas langsung melalui SSE diuji secara terpisah.
