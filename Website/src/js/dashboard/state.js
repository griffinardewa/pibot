

const SECTION_META = {
  home: ["Ringkasan", "Status perangkat, KPI utama, dan aktivitas bot."],
  bots: ["Bot Saya", "Kelola profil bot, paket, dan kuota grup."],
  guide: ["Panduan Pibot", "Langkah cepat dan tips menggunakan bot."],
  channels: ["Koneksi & Kanal", "Tautkan WhatsApp bot, WA pengelola, dan Telegram."],
  community: ["Grup & Member", "Kelola grup aktif, moderasi, dan direktori member."],
  automation: ["Otomasi & FAQ", "Balasan otomatis FAQ, profil toko, dan jam kerja."],
  customers: ["Data Pelanggan", "Daftar kontak, label segmentasi, dan status handoff."],
  catalog: ["Katalog Produk", "Kelola produk, kode SKU, harga, dan stok."],
  orders: ["Pesanan & Nota", "Konfirmasi pembayaran dan input resi pengiriman."],
  bizgroups: ["Grup Bisnis", "Kelola grup reseller, VIP, PO, dan pengumuman."],
  inbox: ["Inbox CS", "Pantau chat pelanggan dan balas langsung sebagai admin."],
  messaging: ["Pesan & Siaran", "Kirim pesan, broadcast massal, jadwal, dan antrean."],
  settings: ["Fitur & Pengaturan", "Atur prefix, fitur aktif, template, dan keamanan bot."],
  billing: ["Paket & Statistik", "Pantau performa bot dan kelola langganan."],
  workspace: ["Workspace", "Cadangan data dan pengaturan tim workspace."],
  account: ["Profil", "Informasi akun dan preferensi regional Anda."],
  logs: ["Aktivitas & Log", "Pantau aktivitas langsung dan riwayat moderasi."],
  api: ["API & Webhook", "Integrasi eksternal via REST API Key dan Webhook."],
};

const DEFAULT_SUBTAB = {
  home: "",
  bots: "",
  guide: "",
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
