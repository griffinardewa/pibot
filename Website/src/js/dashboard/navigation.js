import { dashboardViewOwners, pendingDashboardViews, dashboardViewKey, isDashboardViewReady, DEFAULT_SUBTAB, SECTION_META, state } from "./state.js";
import { $, $$, beginDashboardProgress, clickedDashboardButton, esc, fmtDate, showToast } from "./ui.js";
import { getLinkedSessions, syncHomeEmptyState, syncSessionControlButtons } from "./sessions.js";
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

const BOT_ONLY_SECTIONS = new Set(["home", "channels", "community", "messaging", "settings", "billing", "logs"]);

const SUBROUTE_META = {
  "channels:wa": ["Koneksi WhatsApp", "Tautkan nomor WhatsApp ke bot ini melalui QR Code atau Pairing Code."],
  "channels:personal": ["WA Pribadi Pengelola", "Daftarkan nomor WhatsApp pribadi Anda sebagai pengelola resmi bot."],
  "channels:telegram": ["Bot Telegram Pusat", "Hubungkan bot Telegram untuk menerima notifikasi dan kendali cepat."],
  "settings:features": ["Perintah & Fitur Bot", "Nyalakan, matikan, dan atur aturan tiap perintah serta fitur bot."],
  "settings:cmds": ["Manajer Perintah", "Atur izin dan status aktif tiap perintah bot secara granular."],
  "settings:ai": ["AI Asisten", "Konfigurasi persona asisten AI dan pantau pemakaian kredit AI."],
  "settings:responses": ["Pengaturan Bot", "Identitas balasan, anti-ban, notifikasi, dan jam operasional bot."],
  "settings:antiban": ["Pengaturan Bot", "Konfigurasi batas pengiriman aman dan jeda antrean anti-ban."],
  "settings:notifications": ["Pengaturan Bot", "Atur mode senyap dan notifikasi aktivitas bot."],
  "settings:learning": ["Pengaturan Bot", "Adaptasi gaya bahasa dan perilaku respons bot."],
  "settings:hours": ["Pengaturan Bot", "Atur jam operasional aktif bot dan pesan di luar jam kerja."],
  "settings:humanize": ["Pengaturan Bot", "Pengaturan tolak panggilan otomatis dan simulasi ketikan natural."],
  "messaging:autoreply": ["Balasan Otomatis", "Atur balasan otomatis berbasis kata kunci di chat pribadi maupun grup."],
  "messaging:schedules": ["Jadwal", "Kelola pengingat otomatis dan jadwal pesan berulang."],
  "messaging:direct": ["Pesan & Siaran", "Kirim pesan langsung, media, dan broadcast massal ke grup atau member."],
  "messaging:broadcast": ["Pesan & Siaran", "Kirim siaran massal ke grup atau daftar penerima."],
  "messaging:queue": ["Antrean Pesan", "Pantau antrean pengiriman pesan bot."],
  "messaging:bhist": ["Pesan & Siaran", "Pantau riwayat pengiriman siaran massal."],
  "billing:stats": ["Statistik", "Pantau metrik penggunaan bot dan laporan otomatis."],
  "billing:paket": ["Plan & Paket Bot", "Lihat paket aktif bot ini, bandingkan kuota, dan lakukan upgrade."],
  "billing:aicredits": ["Toko & Kredit AI", "Beli paket kredit AI dan kelola kode voucher untuk bot Anda."],
};

function syncPageHeading(section, curSub = "") {
  const key = curSub ? `${section}:${curSub}` : section;
  const meta = SUBROUTE_META[key] || SECTION_META[section];
  if (!meta) return;
  if ($("#view-title")) $("#view-title").textContent = meta[0];
  if ($("#view-desc")) $("#view-desc").textContent = meta[1];
}

function syncVisibleSubtabs(section, curSub = "") {
  const bar = $(`.subtabs-bar[data-subtabs="${section}"]`);
  if (!bar) return;

  let allowed = null;
  if (section === "channels") {
    // Koneksi WA (bot) vs Kanal Pengelola (WA Pribadi + Telegram)
    allowed = curSub === "personal" || curSub === "telegram" ? ["personal", "telegram"] : ["wa"];
  } else if (section === "billing") {
    // Statistik (bot) vs Paket & Katalog (Paket + Kredit AI)
    allowed = curSub === "paket" || curSub === "aicredits" ? ["paket", "aicredits"] : ["stats"];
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
  const toggleNav = (a, active) => {
    a.classList.toggle("bg-light-mint-container", active);
    a.classList.toggle("text-light-on-mint-container", active);
    a.classList.toggle("text-light-on-primary-container", !active);
    a.classList.toggle("hover:bg-light-primary-container", !active);
    a.classList.toggle("hover:text-light-on-primary", !active);
  };

  let activeGoto = "";
  if (section === "channels") {
    activeGoto = curSub === "personal" || curSub === "telegram" ? "channels:personal" : "channels:wa";
  } else if (section === "settings") {
    activeGoto = ["features", "cmds", "ai"].includes(curSub || "features") ? "settings:features" : "settings:responses";
  } else if (section === "messaging") {
    activeGoto = "messaging:direct";
  } else if (section === "billing") {
    activeGoto = curSub === "paket" || curSub === "aicredits" ? "billing:paket" : "billing:stats";
  }

  $$(".dashboard-nav-main a[data-section-link]").forEach((a) => {
    toggleNav(a, !activeGoto && a.dataset.sectionLink === section);
  });
  $$(".dashboard-nav-main a[data-goto]").forEach((a) => {
    toggleNav(a, Boolean(activeGoto) && a.dataset.goto === activeGoto);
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
  } else if (view && previousOwner !== undefined && previousOwner !== owner) {
    token = {};
    pendingDashboardViews.set(view, token);
    view.style.visibility = "hidden";
  } else if (view && pendingDashboardViews.has(view) && previousOwner === owner) {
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
    if (sub === "wa" || sub === "personal") return loadWhatsAppStatus();
    if (sub === "telegram") return loadTelegramAndPlans();
  }
  if (sec === "community") {
    if (sub === "groups") return loadGroups({ forceSync: !background });
    if (sub === "users" || sub === "blacklist") return loadUsers();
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
  { label: "Beranda — Ringkasan Workspace", goto: "home" },
  { label: "Semua Bot — Daftar Profil & Paket Bot", goto: "bots" },
  { label: "Koneksi & Integrasi — Tautkan WhatsApp (QR / Pairing)", goto: "channels:wa" },
  { label: "Koneksi & Integrasi — WA Pribadi Pengelola", goto: "channels:personal" },
  { label: "Koneksi & Integrasi — Bot Telegram Pusat", goto: "channels:telegram" },
  { label: "Grup & Member — Grup & Moderasi", goto: "community:groups" },
  { label: "Grup & Member — Direktori Member", goto: "community:users" },
  { label: "Grup & Member — Daftar Blokir (Blacklist)", goto: "community:blacklist" },
  { label: "Pesan & Siaran — Kirim Teks & Media", goto: "messaging:direct" },
  { label: "Pesan & Siaran — Broadcast Massal", goto: "messaging:broadcast" },
  { label: "Pesan & Siaran — Broadcast", goto: "messaging:broadcast" },
  { label: "Pengaturan Bot — Fitur & Runtime", goto: "settings:features" },
  { label: "Pengaturan Bot — Template & Bahasa", goto: "settings:responses" },
  { label: "Pengaturan Bot — Anti-Ban & Antrean", goto: "settings:antiban" },
  { label: "Pengaturan Bot — Notifikasi & Mute", goto: "settings:notifications" },
  { label: "Pengaturan Bot — Adaptasi Gaya Chat", goto: "settings:learning" },
  { label: "Statistik", goto: "billing:stats" },
  { label: "Analitik & Paket — Paket & Tagihan", goto: "billing:paket" },
  { label: "Akun & Profil", goto: "account" },
  { label: "Log & Antrean — Live Console (SSE)", goto: "logs:console" },
  { label: "Pesan & Siaran — Antrean Pesan", goto: "messaging:queue" },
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
  const groupItems = (state.knownGroups || []).map((g) => ({
    label: `Grup: ${g.subject} (${g.active ? "Aktif" : "Standby"})`,
    groupJid: g.jid,
  }));
  const all = [...QUICK_ITEMS, ...groupItems].filter((it) => !q || it.label.toLowerCase().includes(q));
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

export { BOT_ONLY_SECTIONS, applySubtab, closeQuickSearch, isDashboardViewReady, loadCurrentModule, openQuickSearch, renderQuickSearchResults, restoreRouteFromHash, switchSection };
