

const SECTION_META = {
  home: [
    "Ringkasan Bot",
    "Pantau status perangkat, kuota grup, dan aktivitas moderasi bot Anda secara langsung.",
  ],
  bots: [
    "Semua Bot WhatsApp",
    "Kelola seluruh profil bot, paket langganan, dan kuota grup per nomor WhatsApp.",
  ],
  channels: [
    "Koneksi & Kanal",
    "Tautkan perangkat WhatsApp bot, atur nomor WA pemilik, dan hubungkan notifikasi Telegram.",
  ],
  community: [
    "Grup & Member",
    "Kelola kuota grup aktif, moderasi otomatis, direktori member, dan daftar blokir.",
  ],
  automation: [
    "Otomasi & FAQ",
    "Atur balasan otomatis berbasis kata kunci, sapaan pelanggan baru, dan jam operasional toko.",
  ],
  customers: [
    "Pelanggan (CRM)",
    "Kelola kontak pelanggan, label segmentasi, catatan, dan status handoff ke admin.",
  ],
  catalog: [
    "Katalog Produk",
    "Kelola produk/jasa, kode SKU, harga, dan stok agar pelanggan bisa cek & pesan langsung di WhatsApp.",
  ],
  orders: [
    "Pesanan & Nota",
    "Pantau pesanan masuk dari WhatsApp, konfirmasi pembayaran, dan input resi pengiriman.",
  ],
  bizgroups: [
    "Grup Bisnis",
    "Kelola grup reseller, VIP, dan pre-order dengan anti-link kompetitor, buka-tutup order, dan pengumuman cepat.",
  ],
  inbox: [
    "Inbox CS",
    "Pantau percakapan pelanggan dari WhatsApp dan balas langsung sebagai admin kapan saja.",
  ],
  messaging: [
    "Pesan & Siaran",
    "Kirim pesan teks atau media, jalankan siaran pengumuman, dan atur pengingat terjadwal.",
  ],
  settings: [
    "Pengaturan Bot",
    "Atur daftar fitur, awalan perintah, template balasan, keamanan kirim, dan jam operasional.",
  ],
  billing: [
    "Analitik & Paket",
    "Pantau performa bot, cadangkan data sesi, serta kelola paket langganan Anda.",
  ],
  workspace: ["Pengaturan Workspace", "Kelola tim workspace dan cadangan data bot."],
  account: [
    "Akun & Profil",
    "Kelola informasi profil, keamanan akun, dan ringkasan keanggotaan Pibot.id Anda.",
  ],
  logs: [
    "Aktivitas & Antrean",
    "Pantau aktivitas bot secara langsung, batas kecepatan kirim, dan status antrean pesan.",
  ],
  api: [
    "API & Webhook",
    "Hubungkan bot WhatsApp ke aplikasi eksternal melalui REST API Key dan Webhook.",
  ],
};

const DEFAULT_SUBTAB = {
  home: "",
  bots: "",
  channels: "wa",
  community: "groups",
  automation: "faq",
  customers: "",
  catalog: "",
  orders: "",
  bizgroups: "",
  inbox: "",
  messaging: "direct",
  settings: "features",
  billing: "stats",
  workspace: "",
  account: "",
  logs: "console",
  api: "",
};

const FEATURE_KEYS = [
  ["sticker", "Sticker Foto"],
  ["stickeraudio", "Sticker Audio"],
  ["addaudio", "Tambah Audio Stiker"],
  ["toimg", "Stiker ke Gambar"],
  ["tovid", "Stiker ke Video"],
  ["toaudio", "Video ke Audio / VN"],
  ["meme", "Meme Generator"],
  ["smeme", "Sticker Meme"],
  ["brat", "Brat Generator"],
  ["bratvid", "Brat Video Animasi"],
  ["qc", "Quoted Chat (QC)"],
  ["twitter", "X / Twitter Downloader"],
  ["tiktok", "TikTok Downloader"],
  ["youtube", "YouTube Downloader"],
  ["threads", "Threads Downloader"],
  ["facebook", "Facebook Downloader"],
  ["instagram", "Instagram Downloader"],
  ["spotify", "Spotify Downloader"],
  ["mediafire", "MediaFire Downloader"],
  ["qr", "Buat QR Code"],
  ["scanqr", "Baca QR Code"],
  ["topdf", "Gambar ke PDF"],
  ["pdftoimg", "PDF ke Gambar"],
  ["pdfmerge", "Gabung File PDF"],
  ["pdfsplit", "Pisah Halaman PDF"],
  ["pdfhapus", "Hapus Halaman PDF"],
  ["resi", "Cek Resi & Kurir"],
  ["hidetag", "Hidetag Grup"],
  ["tagall", "Tag All Grup"],
  ["ping", "Ping / Status Aktif"],
];

const GUARD_KEYS = [
  ["welcome", "welcome", "Sambutan anggota baru"],
  ["goodbye", "goodbye", "Pesan anggota keluar"],
  ["antilink", "antiLink", "Hapus link undangan"],
  ["antispam", "antiSpam", "Cegah spam pesan berulang"],
  ["antitoxic", "antiToxic", "Filter kata kasar"],
  ["antivirtex", "antiVirtex", "Cegah pesan virtex/lag"],
  ["antisticker", "antiStickerSpam", "Cegah spam stiker"],
  ["autokick", "autoKick", "Keluarkan pelanggar otomatis"],
];

const state = {
  user: null,
  profileSelectionVersion: 0,
  groupDetailRequest: 0,
  groupListRequest: 0,
  activityReportRequest: 0,
  profileCachePreference: null,
  initialOverview: null,
  sessions: [],
  plans: [],
  capabilities: null,
  policyRevisions: new Map(),
  activeSessionId: "",
  inspectSessionId: new URLSearchParams(window.location.search).get("inspect") || "",
  currentSection: "home",
  activeSubtabs: { ...DEFAULT_SUBTAB },
  usersPage: 1,
  usersQuery: "",
  groupsPage: 1,
  groupsQuery: "",
  knownGroups: [],
  selectedGroupJid: "",
  templatesMap: {},
  sseSource: null,
  liveEvents: [],
  streamPaused: false,
  logFilter: "all",
  pairingTimer: null,
  tgTimer: null,
};

const dashboardViewOwners = new Map();
const pendingDashboardViews = new WeakMap();

function dashboardViewKey(section, subtab = "") {
  return section + ":" + (subtab || DEFAULT_SUBTAB[section] || "");
}

function isDashboardViewReady(section, subtab = "") {
  return dashboardViewOwners.get(dashboardViewKey(section, subtab)) === (state.activeSessionId || "");
}

export { dashboardViewOwners, pendingDashboardViews, dashboardViewKey, isDashboardViewReady, DEFAULT_SUBTAB, FEATURE_KEYS, GUARD_KEYS, SECTION_META, state };
