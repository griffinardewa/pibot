import { apiFetch, captureProfileView, updatePolicyRevision } from "./api.js";
import { state } from "./state.js";
import { $, esc, paintBotUptime, showToast } from "./ui.js";
import { renderDashboardHtml } from "./render.js";
import { formatBotStatus, getLinkedSessions, refreshSessions, syncSessionControlButtons, syncWaLinkedLockUi, updateBridgeBadge, updateHeaderSessionState, updateOwnerWaGuardUi } from "./sessions.js";
import { ensureGroupsLoaded } from "./community.js";
import { hideWaQrBox, renderPairingCodeTiles, showWaConnectedBox, startPairingCountdown, startQrCountdown } from "./whatsapp.js";
import { BOT_ONLY_SECTIONS, loadCurrentModule, restoreRouteFromHash, switchSection } from "./navigation.js";

const profileActivityCache = new Map();
let hasActivityHistory = true;

async function fetchRecentActivity(limit = 25) {
  // Some API versions only expose the live SSE feed.
  if (!hasActivityHistory) return;
  const isCurrentProfile = captureProfileView();
  const sessionId = state.activeSessionId;
  const cacheKey = JSON.stringify([sessionId, limit]);
  const cached = profileActivityCache.get(cacheKey);
  if (cached && state.profileCachePreference?.sessionId === sessionId && Date.now() - cached.at < 120000) {
    state.liveEvents = cached.items.slice();
    state.profileCachePreference.used = true;
    renderSseFeed();
    return;
  }
  const actResp = await apiFetch(
    `/api/bot/activity?sessionId=${encodeURIComponent(sessionId)}&limit=${limit}`
  ).catch(() => ({ data: { items: [] } }));
  if (actResp.status === 404) hasActivityHistory = false;
  if (!isCurrentProfile()) return;
  if (Array.isArray(actResp?.data?.items)) {
    state.liveEvents = actResp.data.items;
    profileActivityCache.set(cacheKey, { items: state.liveEvents.slice(), at: Date.now() });
    if (profileActivityCache.size > 40) profileActivityCache.delete(profileActivityCache.keys().next().value);
    if ($("#topbar-notif-dot")) $("#topbar-notif-dot").hidden = !state.liveEvents.length;
  }
}

/* ==================== LIVE EVENT FEED RENDERER ==================== */
function classifyEventLevel(type) {
  const t = String(type || "").toLowerCase();
  if (t.includes("error")) return "error";
  if (t.includes("warn") || t.includes("mute") || t.includes("throttle") || t.includes("alert")) return "warn";
  return "info";
}

function renderSseFeed() {
  const events = state.liveEvents || [];

  // 1. Beranda compact list
  const EVENT_LABELS = {
    groups_update: "Daftar grup diperbarui",
    session_status: "Status koneksi berubah",
    status: "Status koneksi berubah",
    connection: "Status koneksi berubah",
    connected: "WhatsApp terhubung",
    disconnected: "WhatsApp terputus",
    message: "Pesan diproses",
    error: "Terjadi kendala",
  };
  const IGNORED_HOME_EVENTS = new Set(["qr", "heartbeat", "ping", "pong", "noop", "typing", "presence", "metrics"]);
  const homeEvents = events.filter((e) => !IGNORED_HOME_EVENTS.has(String(e.type || "").toLowerCase()));
  const homeEl = $("#home-live-feed");
  if (homeEl) {
    if (!homeEvents.length) {
      renderDashboardHtml(homeEl, `<li class="um-empty">Menunggu aktivitas bot...</li>`);
    } else {
      renderDashboardHtml(homeEl, homeEvents
        .slice(0, 6)
        .map((e) => {
          const ts = e.createdAt
            ? String(e.createdAt).slice(11, 19) || String(e.createdAt)
            : new Date(e.ts || Date.now()).toLocaleTimeString("id-ID", { hour: "2-digit", minute: "2-digit" });
          const lvl = classifyEventLevel(e.type);
          const dotCls = lvl === "error" ? "is-error" : lvl === "warn" ? "is-warn" : "";
          const label = EVENT_LABELS[String(e.type || "").toLowerCase()] || String(e.type || "Aktivitas").replace(/_/g, " ");
          const rawMsg = typeof e.data?.message === "string" && e.data.message.trim() ? e.data.message.trim() : "";
          const summary = e.data?.status
            ? formatBotStatus(e.data.status, Boolean(e.data?.phone || e.data?.waJid)).label
            : rawMsg;
          return `
            <li class="home-feed-item" data-event-type="${esc(e.type || "")}">
              <span class="home-feed-dot ${dotCls}" aria-hidden="true"></span>
              <div class="home-feed-body">
                <span class="home-feed-title">${esc(label)}</span>
                ${summary ? `<span class="home-feed-sub">${esc(summary)}</span>` : ""}
              </div>
              <span class="home-feed-time">${esc(ts)}</span>
            </li>`;
        })
        .join(""));
    }
  }

  // 2. Developer Live Console
  const consoleEl = $("#sse-live-feed");
  if (consoleEl) {
    const filtered =
      state.logFilter === "all"
        ? events
        : events.filter((e) => classifyEventLevel(e.type) === state.logFilter);

    if (!filtered.length) {
      renderDashboardHtml(consoleEl, `<div class="text-light-inverse-on-surface/70">Belum ada log untuk filter "${esc(state.logFilter)}".</div>`);
    } else {
      renderDashboardHtml(consoleEl, filtered
        .slice(0, 50)
        .map((e) => {
          const lvl = classifyEventLevel(e.type);
          const badgeCls =
            lvl === "error"
              ? "bg-light-error-container text-light-on-error-container"
              : lvl === "warn"
              ? "bg-light-warning-container text-light-on-warning-container"
              : "bg-light-primary-container text-light-on-primary-container";
          const ts = e.createdAt || new Date(e.ts || Date.now()).toLocaleTimeString("id-ID");
          return `
            <div class="flex items-start gap-2.5 leading-relaxed">
              <span class="text-light-inverse-primary shrink-0 tabular-nums">[${esc(ts)}]</span>
              <span class="px-1.5 py-0.5 rounded ${badgeCls} text-label-sm uppercase shrink-0">${lvl}</span>
              <span class="break-all">(${esc(e.sessionId || "-")}) <strong>${esc(e.type)}</strong>: ${esc(JSON.stringify(e.data || {}))}</span>
            </div>`;
        })
        .join(""));
    }
  }
}

/* ==================== REALTIME SSE ==================== */
function connectSse() {
  if (state.sseSource) state.sseSource.close();
  const es = new EventSource("/api/events/stream");
  state.sseSource = es;

  const updateServices = (ev) => {
    try {
      const d = JSON.parse(ev.data);
      updateBridgeBadge(Boolean(d.bridgeConnected));
      state.services = d.services || state.services;
    } catch {}
  };
  es.addEventListener("connected", updateServices);
  es.addEventListener("services", updateServices);

  es.addEventListener("groups_update", (ev) => {
    try {
      const payload = JSON.parse(ev.data);
      const sid = payload.data?.sessionId;
      if (!sid || sid !== state.activeSessionId) return;
      ensureGroupsLoaded({ forceSync: false, forceReload: true }).catch(() => {});
      queueDashboardRefresh(sid);
      if (!state.streamPaused) {
        state.liveEvents.unshift({ sessionId: sid, type: "groups_update", data: payload.data, ts: payload.ts });
        state.liveEvents = state.liveEvents.slice(0, 60);
        if ($("#topbar-notif-dot")) $("#topbar-notif-dot").hidden = false;
        renderSseFeed();
      }
    } catch {}
  });

  es.addEventListener("connection_update", (ev) => {
    try {
      const payload = JSON.parse(ev.data);
      const { sessionId, phone, status, pngBase64 } = payload.data || {};
      const sid = sessionId || phone;
      const st = String(status || "").toLowerCase();

      const activeMode = $("#add-mode")?.value || "qr";
      const pairingCode = payload.data?.pairingCode || payload.data?.code || "";

      if (activeMode === "qr" && pngBase64 && (!state.pairingSessionId || sid === state.pairingSessionId)) {
        if ($("#pairing-result")) $("#pairing-result").hidden = true;
        if ($("#qr-phone")) $("#qr-phone").textContent = phone || "Deteksi otomatis";
        if ($("#qr-image")) $("#qr-image").src = `data:image/png;base64,${pngBase64}`;
        if ($("#qr-result")) $("#qr-result").hidden = false;
        startQrCountdown(45);
      } else if (activeMode === "pairing" && pairingCode && (!state.pairingSessionId || sid === state.pairingSessionId)) {
        if ($("#qr-result")) $("#qr-result").hidden = true;
        if ($("#pairing-phone")) $("#pairing-phone").textContent = phone || sid || "-";
        renderPairingCodeTiles(pairingCode);
        if ($("#pairing-result")) $("#pairing-result").hidden = false;
        startPairingCountdown(120);
      }

      if (st === "logged_out" || st === "removed") {
        const prevTarget = state.sessions.find((s) => s.sessionId === sid);
        if (st === "removed") {
          state.sessions = state.sessions.filter((s) => s.sessionId !== sid);
          if (state.activeSessionId === sid) {
            state.activeSessionId = state.sessions[0]?.sessionId || "";
            state.activeBotOwners = [];
            state.activeBotOwnersLoaded = false;
            try {
              if (state.activeSessionId) sessionStorage.setItem("pibot_active_session", state.activeSessionId);
              else sessionStorage.removeItem("pibot_active_session");
            } catch {}
          }
        } else if (prevTarget) {
          prevTarget.status = "disconnected";
          prevTarget.waJid = "";
          prevTarget.phone = "";
        }
        if (state.activeSessionId === sid || st === "removed") {
          state.knownGroups = [];
          state.pairingSessionId = "";
          hideWaQrBox();
        }
        updateHeaderSessionState();
        syncSessionControlButtons();
        syncWaLinkedLockUi();
        if (getLinkedSessions().length === 0 && BOT_ONLY_SECTIONS.has(state.currentSection)) {
          switchSection("bots", "");
        } else {
          queueDashboardRefresh(sid);
        }
        showToast(
          st === "removed"
            ? `Perangkat ${prevTarget?.label || sid} telah dihapus dari daftar.`
            : `Perangkat ${prevTarget?.label || sid} telah logout dari WhatsApp.`
        );
      } else {
        const target = state.sessions.find((s) => s.sessionId === sid);
        if (target && status) {
          target.status = status;
          if (phone) target.phone = phone;
          if (st === "online" || st === "connected") {
            state.pairingSessionId = "";
            showWaConnectedBox();
            showToast(`Perangkat ${phone || sid} berhasil terhubung (Online)!`);
          }
          updateHeaderSessionState();
          if (sid === state.activeSessionId) {
            queueDashboardRefresh(sid);
          }
        } else if (st === "online" || st === "connected") {
          state.pairingSessionId = "";
          showWaConnectedBox();
          showToast(`Perangkat ${phone || sid} berhasil terhubung (Online)!`);
          refreshSessions(sid).then(() => queueDashboardRefresh(sid));
        }
      }
      if (!state.streamPaused && sid && sid === state.activeSessionId) {
        state.liveEvents.unshift({ sessionId: sid, type: "connection_update", data: payload.data, ts: payload.ts });
        if (state.liveEvents.length > 60) state.liveEvents.length = 60;
        if ($("#topbar-notif-dot")) $("#topbar-notif-dot").hidden = false;
        renderSseFeed();
      }
    } catch {}
  });

  const otherTypes = [
    "message_update",
    "queue_update",
    "policy_update",
    "schedule_update",
    "broadcast_update",
    "subscription_update",
    "group_action_update",
    "forward_chat",
    "mention_alert",
    "keyword_alert",
    "new_entity",
    "vip_message",
    "critical_error",
    "auto_backup",
    "auto_report",
  ];
  for (const t of otherTypes) {
    es.addEventListener(t, (ev) => {
      try {
        const payload = JSON.parse(ev.data);
        const sessionId = payload.data?.sessionId || payload.sessionId;
        if(t === "subscription_update"){
          refreshSessions().then(() => queueDashboardRefresh(state.activeSessionId));
        }
        if (!sessionId || sessionId !== state.activeSessionId) return;
        if (t === "policy_update" && payload.data?.resourceStatus === "applied") updatePolicyRevision(sessionId, payload.data.revision, payload.data.revision);
        queueDashboardRefresh(sessionId);
        if (state.streamPaused) return;
        state.liveEvents.unshift({
          sessionId,
          type: t,
          data: payload.data,
          ts: payload.ts,
        });
        if (state.liveEvents.length > 60) state.liveEvents.length = 60;
        if ($("#topbar-notif-dot")) $("#topbar-notif-dot").hidden = false;
        renderSseFeed();
      } catch {}
    });
  }
}

/* ==================== BOOTSTRAP & REALTIME AUTO-SYNC ==================== */
let autoSyncTimer = null;
let dashboardRefreshTimer = null;
let liveViewRefreshPromise = null;
let lastLiveViewRefreshAt = 0;
let lastDashboardBootstrapAt = 0;

function refreshActiveDashboard() {
  if (document.visibilityState !== "visible" || syncInFlight || liveViewRefreshPromise) return;
  lastLiveViewRefreshAt = performance.now();
  liveViewRefreshPromise = loadCurrentModule({ background: true })
    .catch(() => {})
    .finally(() => { liveViewRefreshPromise = null; });
}

function queueDashboardRefresh(sessionId) {
  if (sessionId && sessionId !== state.activeSessionId) return;
  if (document.visibilityState !== "visible" || dashboardRefreshTimer) return;
  const delay = Math.max(250, 1500 - (performance.now() - lastLiveViewRefreshAt));
  dashboardRefreshTimer = setTimeout(() => {
    dashboardRefreshTimer = null;
    if (syncInFlight || liveViewRefreshPromise) {
      queueDashboardRefresh(sessionId);
      return;
    }
    refreshActiveDashboard();
  }, delay);
}

let syncInFlight = false;
let bootstrapPromise = null;
let combinedBootstrap = false;

function refreshBootstrap(options = {}) {
  if (bootstrapPromise) return bootstrapPromise;
  bootstrapPromise = performRefreshBootstrap(options).finally(() => { bootstrapPromise = null; });
  return bootstrapPromise;
}

async function performRefreshBootstrap({ silent = false, initialAuthData = null } = {}) {
  syncInFlight = true;
  lastDashboardBootstrapAt = performance.now();
  try {
    let data = initialAuthData;
    if (initialAuthData) combinedBootstrap = Boolean(data.sessionList);
    if (!data && combinedBootstrap) {
      const query = new URLSearchParams({ sessionId: state.inspectSessionId || state.activeSessionId });
      if (state.currentSection === "home") query.set("home", "1");
      const response = await apiFetch("/api/dashboard/bootstrap?" + query, { cache: "no-store" });
      if (response.status === 404 || response.status === 405) combinedBootstrap = false;
      else data = response.data;
    }
    if (data) {
      if (!data.ok) throw new Error("Dashboard belum dapat dimuat.");
      await refreshSessions(state.inspectSessionId, data.sessionList);
    } else {
      const [auth] = await Promise.all([apiFetch("/api/auth/me"), refreshSessions(state.inspectSessionId)]);
      data = auth.data;
    }
    if (!data.ok) return;

    state.user = data.user;
    state.plans = data.plans || [];
    state.capabilities = data.capabilities?.version === 1 && Array.isArray(data.capabilities.actions)
      ? data.capabilities : null;
    if ($("#user-display-name")) $("#user-display-name").textContent = state.user.name;
    if ($("#user-display-role")) {
      const userPlan = String(state.user.plan || state.user.planCode || "free").toLowerCase();
      $("#user-display-role").textContent = userPlan.startsWith("max") ? "Pibot Max" : userPlan.startsWith("pro") || userPlan === "paid" ? "Pibot Pro" : "Pibot Free";
    }
    if ($("#user-avatar-letter")) $("#user-avatar-letter").textContent = (state.user.name || "A").slice(0, 1).toUpperCase();

    updateBridgeBadge(Boolean(data.bridge?.connected), data.bridge?.error || "");
    updateOwnerWaGuardUi();
    state.services = data.services;
    state.initialOverview = state.currentSection === "home" ? data.overview : null;
    if (getLinkedSessions().length === 0 && BOT_ONLY_SECTIONS.has(state.currentSection)) {
      await switchSection("bots", "", { skipLoad: true });
    }
    try {
      await loadCurrentModule({ background: silent });
    } catch (moduleErr) {
      console.error("[Pibot] Sebagian panel gagal dimuat:", moduleErr);
      if (!silent) showToast("Sebagian data panel belum termuat. Coba segarkan sebentar lagi.", true);
    }
  } finally {
    syncInFlight = false;
  }
}

function startAutoSync() {
  if (autoSyncTimer) clearInterval(autoSyncTimer);
  lastDashboardBootstrapAt = performance.now();
  autoSyncTimer = setInterval(() => {
    if (document.visibilityState !== "visible" || syncInFlight) return;
    if ((combinedBootstrap && state.currentSection === "home") || performance.now() - lastDashboardBootstrapAt >= 30000) {
      refreshBootstrap({ silent: true }).catch(() => {});
    } else {
      refreshActiveDashboard();
    }
  }, 15000);

  const maybeRefreshOnReturn = () => {
    if (syncInFlight || performance.now() - lastDashboardBootstrapAt < 5000) return;
    refreshBootstrap({ silent: true }).catch(() => {});
  };

  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible") {
      paintBotUptime();
      maybeRefreshOnReturn();
    }
  });
  window.addEventListener("focus", () => {
    maybeRefreshOnReturn();
  });
  window.addEventListener("hashchange", () => {
    restoreRouteFromHash({ load: true, skipHash: true });
  });
  window.addEventListener("popstate", (ev) => {
    if (ev.state?.pibotGuard === "sentinel") {
      const sec = state.currentSection || "home";
      const sub = state.activeSubtabs[sec] || "";
      const route = sub ? `${sec}:${sub}` : sec;
      try {
        history.pushState({ pibotRoute: route }, "", `#${route}`);
      } catch {}
      return;
    }
    restoreRouteFromHash({ load: true, skipHash: true });
  });
}

export { connectSse, fetchRecentActivity, refreshBootstrap, renderSseFeed, startAutoSync };
