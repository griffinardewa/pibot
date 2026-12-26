import { dashboardViewOwners, pendingDashboardViews, dashboardViewKey, isDashboardViewReady, DEFAULT_SUBTAB, SECTION_META, state } from "./state.js";
import { $, $$, beginDashboardProgress, clickedDashboardButton, esc, fmtDate, showToast } from "./ui.js";
import { getActiveSessionObj, getLinkedSessions, syncHomeEmptyState, syncSessionControlButtons } from "./sessions.js";
import { mountPanel } from "./panels.js";
import { botAction, captureProfileView } from "./api.js";
import { loadActivityReport, loadStatistics, resetStatisticsView } from "./statistics.js";
import { loadBotsOverview, loadHomeOverview } from "./home.js";
import { fetchRecentActivity, renderSseFeed } from "./realtime.js";
import { syncBotsOverviewKpis } from "./bots.js";
import { loadWhatsAppStatus } from "./whatsapp.js";
import { loadAccountSection, loadTelegramAndPlans } from "./account.js";
import { ensureGroupsLoaded, loadGroups, loadUsers } from "./community.js";
import { loadQueue, loadSchedules, loadMessages, loadBroadcastCounts } from "./messaging.js";
import { loadAutomationFaqs, loadBusinessProfile } from "./automation.js";
import { loadCustomersSection } from "./customers.js";
import { loadCatalogSection } from "./catalog.js";
import { loadOrdersSection } from "./orders.js";
import { loadBizGroupsSection } from "./bizgroups.js";
import { loadInboxSection } from "./inbox.js";
import { loadFeatures, loadLearning, loadNotifications, loadResponses } from "./settings.js";
import { renderDashboardHtml } from "./render.js";
import { initControls } from "./controls.js";

/* ==================== NAVIGATION (9 SECTIONS + SUB-TABS + HASH PERSISTENCE) ==================== */
function syncUrlHash({ replace = false } = {}) {
  const sec = state.currentSection || "home";
  const sub = state.activeSubtabs[sec] || "";
  const route = sub ? `${sec}:${sub}` : sec;
  try {
    sessionStorage.setItem("pibot_route", route);
    const nextHash = `#${route}`;
    if (window.location.hash !== nextHash) {
      if (replace) {
        history.replaceState({ pibotRoute: route }, "", nextHash);
      } else {
        history.pushState({ pibotRoute: route }, "", nextHash);
      }
    }
  } catch {}
}

function parseRouteString(raw) {
  const cleaned = String(raw || "").replace(/^#/, "").trim();
  if (!cleaned) return { section: "home", subtab: "" };
  const [sec, sub] = cleaned.split(":");
  if (Object.hasOwn(SECTION_META, sec)) {
    return { section: sec, subtab: sub || "" };
  }
  return { section: "home", subtab: "" };
}

function restoreRouteFromHash({ load = false, skipHash = false } = {}) {
  const raw = window.location.hash || (() => { try { return sessionStorage.getItem("pibot_route") || ""; } catch { return ""; } })();
  const { section, subtab } = parseRouteString(raw);
  return switchSection(section, subtab, { skipLoad: !load, skipHash });
}

const BOT_ONLY_SECTIONS = new Set(["home", "channels", "community", "automation", "customers", "catalog", "orders", "bizgroups", "inbox", "messaging", "settings", "billing", "logs"]);
const BUSINESS_ONLY_SECTIONS = new Set(["automation", "customers", "catalog", "orders", "bizgroups", "inbox"]);
const COMMUNITY_ONLY_SECTIONS = new Set(["community", "settings"]);

const SUBROUTE_META = {
  "channels:wa": ["Koneksi WA", "Tautkan WhatsApp bot via QR Code atau Pairing Code."],
  "channels:personal": ["WA Pribadi Pengelola", "Nomor WhatsApp pribadi pengelola resmi bot."],
  "channels:telegram": ["Bot Telegram Pusat", "Notifikasi dan kendali cepat lewat Telegram."],
  "settings:features": ["Fitur & Pengaturan", "Prefix, jangkauan, dan status fitur aktif bot."],
  "settings:cmds": ["Manajer Perintah", "Atur izin dan status tiap perintah bot."],
  "settings:ai": ["AI Asisten", "Persona AI dan kuota kredit AI."],
  "settings:responses": ["Gaya & Respons", "Template balasan dan gaya bahasa bot."],
  "settings:antiban": ["Keamanan", "Batas kirim aman dan jeda antrean anti-ban."],
  "settings:notifications": ["Jadwal & Notifikasi", "Mode senyap, jam aktif, dan notifikasi."],
  "settings:learning": ["Adaptasi Chat", "Penyesuaian gaya bahasa bot."],
  "settings:hours": ["Jam Operasional", "Jam aktif bot dan pesan di luar jam kerja."],
  "settings:humanize": ["Humanisasi", "Tolak panggilan dan simulasi ketikan."],
  "messaging:autoreply": ["Balasan Otomatis", "Balasan kata kunci untuk chat dan grup."],
  "messaging:schedules": ["Jadwal", "Pengingat otomatis dan pesan berulang."],
  "messaging:direct": ["Pesan & Siaran", "Kirim pesan teks, media, atau jadwal."],
  "messaging:broadcast": ["Broadcast", "Kirim siaran massal secara bertahap."],
  "messaging:queue": ["Antrean Pesan", "Pantau status antrean kirim bot."],
  "messaging:bhist": ["Riwayat Siaran", "Pantau hasil pengiriman siaran massal."],
  "billing:stats": ["Statistik", "Metrik aktivitas bot dan ekspor laporan."],
  "billing:paket": ["Paket & Tagihan", "Bandingkan kuota dan kelola paket bot ini."],
  "billing:aicredits": ["Kredit AI & Voucher", "Paket kredit AI dan kode voucher."],
};

function syncPageHeading(section, curSub = "") {
  const isBusiness = document.documentElement.dataset.botMode === "business";
  const key = curSub ? `${section}:${curSub}` : section;
  let meta = SUBROUTE_META[key] || SECTION_META[section];
  if (section === "home") {
    meta = isBusiness
      ? ["Ringkasan", "Performa toko, pesanan masuk, dan status bot."]
      : ["Ringkasan", "Status perangkat, kuota grup, dan aktivitas bot."];
  } else if (section === "channels" && (curSub === "personal" || curSub === "telegram")) {
    meta = ["Kanal Pengelola", "WA pribadi pengelola dan integrasi Telegram."];
  } else if (section === "settings") {
    meta = ["Fitur & Pengaturan", "Prefix, daftar fitur aktif, perintah, dan AI."];
  } else if (section === "billing" && (curSub === "paket" || curSub === "aicredits")) {
    meta = ["Paket & Tagihan", "Bandingkan kuota dan kelola langganan bot ini."];
  } else if (isBusiness && (section === "bizgroups" || section === "messaging")) {
    meta = ["Grup & Pesan", "Kelola grup bisnis, kirim pesan, broadcast, dan antrean."];
  } else if (isBusiness && (section === "inbox" || section === "customers")) {
    meta = ["Pelanggan & CS", "Balas chat pelanggan dan kelola label CRM."];
  } else if (isBusiness && (section === "catalog" || section === "orders")) {
    meta = ["Toko & Pesanan", "Kelola katalog produk, pesanan masuk, dan resi."];
  } else if (isBusiness && key === "billing:stats") {
    meta = ["Ringkasan", "Laporan performa bot bisnis dan ekspor data."];
  } else if (!isBusiness && section === "messaging") {
    meta = ["Pesan & Siaran", "Kirim pesan, jadwal pengingat, broadcast, dan antrean."];
  } else if (section === "community") {
    meta = ["Grup & Member", "Moderasi grup aktif dan direktori member."];
  }
  if (!meta) return;
  if ($("#view-title")) $("#view-title").textContent = meta[0];
  if ($("#view-desc")) $("#view-desc").textContent = meta[1];
}

function syncVisibleSubtabs(section, curSub = "") {
  const bar = $(`.subtabs-bar[data-subtabs="${section}"]`);
  if (!bar) return;
  const isBusiness = document.documentElement.dataset.botMode === "business";

  let allowed = null;
  if (section === "channels") {
    // Koneksi WA (bot) vs Kanal Pengelola (WA Pribadi + Telegram digabung berdampingan)
    allowed = curSub === "personal" || curSub === "telegram" ? ["personal"] : ["wa"];
  } else if (section === "billing") {
    const bridgeBtn = $('[data-billing-bridge="home"]', bar);
    const statsBtn = $('[data-subtab="stats"]', bar);
    if (statsBtn) statsBtn.textContent = isBusiness ? "Laporan & Ekspor" : "Statistik";
    const showStatsBridge = isBusiness && curSub !== "paket" && curSub !== "aicredits";
    if (bridgeBtn) bridgeBtn.hidden = !showStatsBridge;
    // Statistik (bot) vs Paket & Katalog (Paket + Kredit AI)
    allowed = curSub === "paket" || curSub === "aicredits" ? ["paket", "aicredits"] : ["stats"];
    $$(".subtab-btn[data-subtab]", bar).forEach((b) => {
      b.hidden = !allowed.includes(b.dataset.subtab);
    });
    bar.hidden = showStatsBridge ? false : allowed.length <= 1;
    return;
  } else if (section === "settings") {
    // Perintah & Fitur vs Pengaturan
    if (["features", "cmds", "ai"].includes(curSub || "features")) {
      allowed = ["features", "cmds", "ai"];
    } else {
      allowed = ["responses", "antiban", "notifications", "learning", "hours", "humanize"];
    }
  }

  if (!allowed) {
    bar.hidden = false;
    $$(".subtab-btn", bar).forEach((b) => { b.hidden = false; });
    return;
  }

  $$(".subtab-btn", bar).forEach((b) => {
    b.hidden = !allowed.includes(b.dataset.subtab);
  });
  bar.hidden = allowed.length <= 1;
}

function syncSidebarNavHighlight(section, curSub = "") {
  const isBusiness = document.documentElement.dataset.botMode === "business";
  const toggleNav = (a, active) => {
    a.classList.toggle("bg-light-mint-container", active);
    a.classList.toggle("text-light-on-mint-container", active);
    a.classList.toggle("text-light-on-primary-container", !active);
    a.classList.toggle("hover:bg-light-primary-container", !active);
    a.classList.toggle("hover:text-light-on-primary", !active);
  };

  let activeSection = section;
  let activeGoto = "";
  if (section === "channels") {
    activeGoto = curSub === "personal" || curSub === "telegram" ? "channels:personal" : "channels:wa";
  } else if (section === "settings") {
    activeGoto = ["features", "cmds", "ai"].includes(curSub || "features") ? "settings:features" : "settings:responses";
  } else if (isBusiness && (section === "messaging" || section === "bizgroups")) {
    activeSection = "bizgroups";
    activeGoto = "";
  } else if (section === "messaging") {
    activeGoto = "messaging:direct";
  } else if (section === "billing") {
    if (curSub === "paket" || curSub === "aicredits") {
      activeGoto = "billing:paket";
    } else if (isBusiness) {
      activeSection = "home";
    } else {
      activeGoto = "billing:stats";
    }
  } else if (isBusiness && section === "customers") {
    activeSection = "inbox";
  } else if (isBusiness && section === "orders") {
    activeSection = "catalog";
  }

  $$(".dashboard-nav-main a[data-section-link]").forEach((a) => {
    toggleNav(a, !activeGoto && a.dataset.sectionLink === activeSection);
  });
  $$(".dashboard-nav-main a[data-goto]").forEach((a) => {
    toggleNav(a, Boolean(activeGoto) && a.dataset.goto === activeGoto);
  });
  const bottomNavKey = isBusiness
    ? (activeSection === "home" || activeSection === "inbox" || activeSection === "catalog" || activeSection === "automation" ? activeSection : "more")
    : (activeSection === "home" || activeSection === "community" || activeSection === "messaging" || activeSection === "settings" ? activeSection : "more");
  $$("#pb-bottom-nav [data-bottom-nav]").forEach((btn) => {
    const active = btn.dataset.bottomNav === bottomNavKey;
    btn.classList.toggle("is-active", active);
    btn.setAttribute("aria-current", active ? "page" : "false");
  });
  syncVisibleSubtabs(section, curSub);
  syncPageHeading(section, curSub);
}

function dashboardViewElement(section, subtab) {
  const pane = Array.from(document.querySelectorAll("[data-pane]"))
    .find(el => el.dataset.pane === section + ":" + subtab);
  return pane || Array.from(document.querySelectorAll(".workspace-section"))
    .find(el => el.dataset.section === section);
}

function getLoadedBotMode() {
  const sess = getActiveSessionObj();
  if (!sess) return "";
  return sess.botMode === "business" ? "business" : "community";
}

function isSectionAllowedForMode(section, mode) {
  if (!mode) return true;
  if (mode === "business" && COMMUNITY_ONLY_SECTIONS.has(section)) return false;
  if (mode === "community" && BUSINESS_ONLY_SECTIONS.has(section)) return false;
  return true;
}

async function switchSection(section, subtab = "", { skipLoad = false, skipHash = false, preferCached = false } = {}) {
  if (section === "logs" && subtab === "queue") {
    section = "messaging";
    subtab = "queue";
    skipHash = false;
  }
  if (!Object.hasOwn(SECTION_META, section)) return;
  if (state.user && getLinkedSessions().length === 0 && BOT_ONLY_SECTIONS.has(section)) {
    section = "bots";
    subtab = "";
  } else if (state.activeSessionId && !isSectionAllowedForMode(section, getLoadedBotMode())) {
    section = "home";
    subtab = "";
    skipHash = false;
  }
  state.currentSection = section;
  if (subtab) state.activeSubtabs[section] = subtab;

  const curSub = state.activeSubtabs[section] || DEFAULT_SUBTAB[section] || "";
  syncSidebarNavHighlight(section, curSub);
  const cta = $("#heading-cta");
  if (cta) cta.hidden = section !== "home";

  const cached = isDashboardViewReady(section, curSub);
  const finish = cached ? () => {} : beginDashboardProgress(clickedDashboardButton);
  try {
    await mountPanel(section);
    if (state.currentSection !== section || curSub !== state.activeSubtabs[section]) return;
    syncSessionControlButtons();

    $$(".workspace-section").forEach((el) => {
      el.hidden = el.dataset.section !== section;
    });

    if (curSub) applySubtab(section, curSub, { skipHash: true });
    if (!skipHash) syncUrlHash();
    if (!skipLoad) await loadCurrentModule({ background: cached || preferCached, preferCached });
  } catch (err) {
    showToast(err?.message || "Gagal memuat halaman.", true);
  } finally {
    finish();
  }
}

function applySubtab(section, subtab, { skipHash = false } = {}) {
  if (section === "channels" && subtab === "telegram") subtab = "personal";
  state.activeSubtabs[section] = subtab;
  const bar = $(`.subtabs-bar[data-subtabs="${section}"]`);
  if (bar) {
    $$(".subtab-btn", bar).forEach((b) => {
      const active = b.dataset.subtab === subtab;
      b.setAttribute("aria-selected", String(active));
      b.classList.toggle("border-light-primary", active);
      b.classList.toggle("text-light-primary", active);
      b.classList.toggle("border-transparent", !active);
      b.classList.toggle("text-light-on-surface-variant", !active);
    });
  }
  $$(`[data-pane^="${section}:"]`).forEach((pane) => {
    pane.hidden = pane.dataset.pane !== `${section}:${subtab}`;
  });
  if (section === state.currentSection) {
    syncSidebarNavHighlight(section, subtab);
  }
  if (!skipHash) syncUrlHash();
}

async function loadCurrentModule({ background = false, preferCached = false } = {}) {
  const isCurrentProfile = captureProfileView();
  const section = state.currentSection;
  if (state.activeSessionId && !isSectionAllowedForMode(section, getLoadedBotMode())) {
    return switchSection("home", "", { preferCached });
  }
  const sub = state.activeSubtabs[section] || DEFAULT_SUBTAB[section] || "";
  const key = dashboardViewKey(section, sub);
  const owner = state.activeSessionId || "";
  const previousOwner = dashboardViewOwners.get(key);
  const view = dashboardViewElement(section, sub);
  const preference = preferCached ? { sessionId: owner, used: false } : null;
  if (preference) state.profileCachePreference = preference;
  let token;
  if (section === "billing" && sub === "stats" && view && previousOwner !== owner) {
    resetStatisticsView();
    dashboardViewOwners.set(key, owner);
  } else if (view && previousOwner !== undefined && previousOwner !== owner && key !== "channels:personal") {
    token = {};
    pendingDashboardViews.set(view, token);
    view.style.visibility = "hidden";
  } else if (view && pendingDashboardViews.has(view) && (previousOwner === owner || key === "channels:personal")) {
    pendingDashboardViews.delete(view);
    view.style.removeProperty("visibility");
  }
  try {
    await Promise.all([
      loadCurrentModuleData({ background }),
      controlLoaders[section + ":" + sub]?.(),
    ]);
    if (!isCurrentProfile()) return;
    if (view) dashboardViewOwners.set(key, owner);
  } finally {
    if (state.profileCachePreference === preference) state.profileCachePreference = null;
    if (token && pendingDashboardViews.get(view) === token) {
      view.style.removeProperty("visibility");
      pendingDashboardViews.delete(view);
    }
  }
  if (preference?.used) {
    setTimeout(() => {
      const currentSub = state.activeSubtabs[state.currentSection] || DEFAULT_SUBTAB[state.currentSection] || "";
      if ((state.activeSessionId || "") === owner && dashboardViewKey(state.currentSection, currentSub) === key) {
        loadCurrentModule({ background: true }).catch(() => {});
      }
    }, 0);
  }
}

async function loadCurrentModuleData({ background = false } = {}) {
  const sec = state.currentSection;
  const sub = state.activeSubtabs[sec] || DEFAULT_SUBTAB[sec] || "";
  if (sec === "home") {
    syncHomeEmptyState();
    await loadHomeOverview();
    renderSseFeed();
    syncSessionControlButtons();
    return;
  }
  if (sec === "bots") {
    loadBotsOverview();
    syncBotsOverviewKpis();
    return;
  }
  if (sec === "channels") {
    if (sub === "wa") return loadWhatsAppStatus();
    if (sub === "personal" || sub === "telegram") {
      return Promise.all([loadWhatsAppStatus(), loadTelegramAndPlans()]);
    }
  }
  if (sec === "community") {
    if (sub === "groups") return loadGroups({ forceSync: !background });
    if (sub === "users" || sub === "blacklist") return loadUsers();
  }
  if (sec === "automation") {
    if (sub === "profile") return loadBusinessProfile();
    return loadAutomationFaqs();
  }
  if (sec === "customers") {
    return loadCustomersSection();
  }
  if (sec === "catalog") {
    return loadCatalogSection();
  }
  if (sec === "orders") {
    return loadOrdersSection();
  }
  if (sec === "bizgroups") {
    return loadBizGroupsSection({ sync: !background });
  }
  if (sec === "inbox") {
    return loadInboxSection();
  }
  if (sec === "messaging") {
    ensureGroupsLoaded();
    if (sub === "queue") return loadQueue();
    if (sub === "schedules") return loadSchedules();
    if (sub === "direct") return Promise.all([loadMessages(), $('[data-msg-dir-panel="schedule"]:not([hidden])') ? loadSchedules() : null]);
    if (sub === "broadcast") return Promise.all([controlLoaders["messaging:bhist"]?.(), loadBroadcastCounts()]);
    return;
  }
  if (sec === "settings") {
    ensureGroupsLoaded();
    if (sub === "features") return loadFeatures();
    if (sub === "responses") return loadResponses();
    if (sub === "antiban") return loadQueue();
    if (sub === "notifications") return loadNotifications();
    if (sub === "learning") return loadLearning();
  }
  if (sec === "billing") {
    if (sub === "stats") {
      loadActivityReport().catch(() => {});
      return loadStatistics();
    }
    if (sub === "paket") return loadTelegramAndPlans();
  }
  if (sec === "workspace") return loadStatistics();
  if (sec === "account") {
    return loadAccountSection();
  }
  if (sec === "logs") {
    if (sub === "console") {
      await fetchRecentActivity(30);
      renderSseFeed();
      return;
    }
    if (sub === "queue") return loadQueue();
  }
}

/* ==================== QUICK SEARCH (CTRL+K) ==================== */
const QUICK_ITEMS = [
  { label: "Ringkasan — Status & KPI Bot", goto: "home" },
  { label: "Bot Saya — Daftar Profil & Paket Bot", goto: "bots" },
  { label: "Panduan Pibot — Langkah Cepat & Tips Bot", goto: "guide" },
  { label: "Koneksi WA — Tautkan WhatsApp (QR / Pairing)", goto: "channels:wa" },
  { label: "Kanal Pengelola — WA Pribadi Pengelola", goto: "channels:personal" },
  { label: "Kanal Pengelola — Bot Telegram Pusat", goto: "channels:telegram" },
  { label: "Pelanggan & CS — Inbox CS", goto: "inbox", mode: "business" },
  { label: "Pelanggan & CS — Data Pelanggan (CRM)", goto: "customers", mode: "business" },
  { label: "Toko & Pesanan — Pesanan & Nota", goto: "orders", mode: "business" },
  { label: "Toko & Pesanan — Katalog Produk", goto: "catalog", mode: "business" },
  { label: "Pesan & Grup — Grup Bisnis", goto: "bizgroups", mode: "business" },
  { label: "Otomasi & FAQ — Auto-Reply & FAQ", goto: "automation:faq", mode: "business" },
  { label: "Otomasi & FAQ — Profil & Jam Kerja", goto: "automation:profile", mode: "business" },
  { label: "Ringkasan — Laporan & Ekspor", goto: "billing:stats", mode: "business" },
  { label: "Grup & Member — Grup & Moderasi", goto: "community:groups", mode: "community" },
  { label: "Grup & Member — Direktori Member", goto: "community:users", mode: "community" },
  { label: "Grup & Member — Daftar Blokir (Blacklist)", goto: "community:blacklist", mode: "community" },
  { label: "Pesan & Siaran — Kirim Teks & Media", goto: "messaging:direct" },
  { label: "Pesan & Siaran — Broadcast Massal", goto: "messaging:broadcast" },
  { label: "Pesan & Siaran — Antrean Pesan", goto: "messaging:queue" },
  { label: "Pengaturan Bot — Fitur & Runtime", goto: "settings:features", mode: "community" },
  { label: "Pengaturan Bot — Template & Bahasa", goto: "settings:responses", mode: "community" },
  { label: "Pengaturan Bot — Anti-Ban & Antrean", goto: "settings:antiban", mode: "community" },
  { label: "Pengaturan Bot — Notifikasi & Mute", goto: "settings:notifications", mode: "community" },
  { label: "Pengaturan Bot — Adaptasi Gaya Chat", goto: "settings:learning", mode: "community" },
  { label: "Statistik", goto: "billing:stats", mode: "community" },
  { label: "Paket & Tagihan — Paket & Kuota Bot", goto: "billing:paket" },
  { label: "Akun & Profil", goto: "account" },
  { label: "Log & Antrean — Live Console (SSE)", goto: "logs:console" },
  { label: "Developer — API & Webhook", goto: "api" },
];

function openQuickSearch() {
  const modal = $("#search-modal");
  if (!modal) return;
  modal.hidden = false;
  const input = $("#quick-search-input");
  if (input) {
    input.value = "";
    renderQuickSearchResults("");
    setTimeout(() => input.focus(), 20);
  }
}

function closeQuickSearch() {
  if ($("#search-modal")) $("#search-modal").hidden = true;
}

function renderQuickSearchResults(query) {
  const box = $("#quick-search-results");
  if (!box) return;
  const q = String(query || "").trim().toLowerCase();
  const mode = document.documentElement.dataset.botMode === "business" ? "business" : "community";
  const groupItems = (state.knownGroups || []).map((g) => ({
    label: `Grup: ${g.subject} (${g.active ? "Aktif" : "Standby"})`,
    groupJid: g.jid,
  }));
  const all = [...QUICK_ITEMS.filter((it) => !it.mode || it.mode === mode), ...groupItems].filter((it) => !q || it.label.toLowerCase().includes(q));
  if (!all.length) {
    renderDashboardHtml(box, `<div class="p-4 text-center font-body text-body-md text-light-on-surface-variant">Tidak ditemukan hasil untuk "${esc(query)}".</div>`);
    return;
  }
  renderDashboardHtml(box, all
    .slice(0, 12)
    .map(
      (it) => `
      <button type="button" ${it.goto ? `data-qs-goto="${esc(it.goto)}"` : `data-qs-group="${esc(it.groupJid)}"`} class="w-full px-4 py-2.5 text-left font-body text-body-md text-light-on-surface hover:bg-light-surface-container-low flex items-center justify-between gap-2">
        <span>${esc(it.label)}</span>
        <span class="material-symbols-outlined text-[16px] text-light-on-surface-variant">arrow_forward</span>
      </button>`
    )
    .join(""));
}

const controlLoaders = initControls({ botAction, showToast, esc, fmtDate, state, ensureGroupsLoaded, QUICK_ITEMS });

document.addEventListener("pibot:bot-mode-change", () => {
  const sec = state.currentSection || "home";
  const curSub = state.activeSubtabs[sec] || DEFAULT_SUBTAB[sec] || "";
  if (state.activeSessionId && !isSectionAllowedForMode(sec, getLoadedBotMode())) {
    switchSection("home", "", { preferCached: true }).catch(() => {});
    return;
  }
  syncSidebarNavHighlight(sec, curSub);
});

export { BOT_ONLY_SECTIONS, applySubtab, closeQuickSearch, isDashboardViewReady, loadCurrentModule, openQuickSearch, renderQuickSearchResults, restoreRouteFromHash, switchSection };
