import { state } from "./state.js";
import { apiFetch } from "./api.js";
import { $, $$, esc } from "./ui.js";
import { renderDashboardHtml } from "./render.js";
import { getPersonalWaPhonesList } from "./whatsapp.js";

function selectActiveBotProfile(sessionId) {
  if (state.activeSessionId === sessionId) return;
  state.activeSessionId = sessionId;
  state.profileSelectionVersion++;
  state.groupDetailRequest++;
  state.groupListRequest++;
  state.activityReportRequest++;
  state.selectedGroupJid = "";
  state.knownGroups = [];
  state.liveEvents = [];
  state.activeBotOwners = [];
  state.activeBotOwnersLoaded = false;
  try {
    if (sessionId) sessionStorage.setItem("pibot_active_session", sessionId);
    else sessionStorage.removeItem("pibot_active_session");
  } catch {}
  updateHeaderSessionState();
}

function formatBotStatus(status, linked = true) {
  const s = String(status || "offline").toLowerCase().trim();
  if (s === "online" || s === "connected") {
    return { label: "Terhubung", pill: "Online", badgeClass: "badge-green", isOnline: true };
  }
  if (s === "pairing" || s === "qr_ready") {
    return { label: "Menunggu Tautan", pill: "Proses", badgeClass: "badge-sky", isOnline: false };
  }
  if (s === "connecting" || s === "reconnecting") {
    return { label: "Menghubungkan", pill: "Proses", badgeClass: "badge-sky", isOnline: false };
  }
  if (s === "paused" || s === "suspended") {
    return { label: "Dijeda", pill: "Dijeda", badgeClass: "badge-amber", isOnline: false };
  }
  if (!linked || s === "pending") {
    return { label: "Offline", pill: "Offline", badgeClass: "badge-muted", isOnline: false };
  }
  if (s === "expired" || s === "logged_out" || s === "removed" || s === "disconnected") {
    return { label: "Terputus", pill: "Offline", badgeClass: "badge-red", isOnline: false };
  }
  const fallback = s ? s.charAt(0).toUpperCase() + s.slice(1) : "Offline";
  return { label: fallback, pill: "Offline", badgeClass: "badge-muted", isOnline: false };
}

function statusBadgeHtml(status, linked = true) {
  const info = formatBotStatus(status, linked);
  return `<span class="badge ${info.badgeClass}"><i class="badge-dot"></i> ${esc(info.label)}</span>`;
}

function getActiveSessionObj() {
  return state.sessions.find((s) => s.sessionId === state.activeSessionId) || null;
}

function getSessionPhone(sess) {
  if (!sess || !isBotWaLinked(sess)) return "";
  const direct = String(sess.phone || "").trim();
  if (direct) return direct;
  const jid = String(sess.waJid || "").trim();
  if (jid) {
    const user = jid.split("@")[0].split(":")[0].trim();
    if (user) return user;
  }
  return "";
}

function isSessionLinked(s) {
  return Boolean(s && s.sessionId);
}

function isBotWaLinked(sess) {
  return Boolean(sess && String(sess.waJid || "").trim());
}

const SESSION_CTRL_BASE_CLASS =
  "inline-flex items-center justify-center gap-1 h-7 px-2.5 rounded-md font-label text-[12px] leading-none transition-colors whitespace-nowrap";

const SESSION_CTRL_STATE_CLASSES = {
  neutral: "bg-white border border-light-outline-variant text-light-on-surface hover:bg-light-surface-container",
  active: "bg-light-primary border border-light-primary text-light-on-primary hover:bg-light-primary-container",
  paused: "bg-[#D97706] border border-[#B45309] text-white hover:bg-[#B45309]",
  restarting: "bg-[#0284C7] border border-[#0369A1] text-white hover:bg-[#0369A1]",
};

const pendingSessionCtrl = new Map();

function setPendingSessionControl(sessionId, mode) {
  if (!sessionId) return;
  const holdMs = mode === "restarting" ? 2500 : 8000;
  pendingSessionCtrl.set(sessionId, {
    mode,
    expectedPaused: mode === "paused",
    until: Date.now() + holdMs,
  });
  applySessionControlVisualState(mode);
}

function clearPendingSessionControl(sessionId) {
  if (sessionId) pendingSessionCtrl.delete(sessionId);
}

function applySessionControlVisualState(mode = "active") {
  $$("[data-session-ctrl]").forEach((btn) => {
    const action = btn.dataset.sessionCtrl;
    const isDisabled = btn.disabled;
    let variant = SESSION_CTRL_STATE_CLASSES.neutral;
    let pressed = false;

    if (mode === "paused" && action === "stop_session") {
      variant = SESSION_CTRL_STATE_CLASSES.paused;
      pressed = true;
    } else if (mode === "restarting" && action === "restart_session") {
      variant = SESSION_CTRL_STATE_CLASSES.restarting;
      pressed = true;
    } else if (mode === "active" && action === "start_session") {
      variant = SESSION_CTRL_STATE_CLASSES.active;
      pressed = true;
    }

    btn.className = `${SESSION_CTRL_BASE_CLASS} ${variant}${isDisabled ? " opacity-50 cursor-not-allowed" : ""}`;
    btn.setAttribute("aria-pressed", pressed ? "true" : "false");

    if (action === "restart_session") {
      const icon = btn.querySelector(".material-symbols-outlined, svg");
      if (icon) icon.classList.toggle("animate-spin", mode === "restarting");
    }
  });

  const quickCtrl = $("#quick-control");
  const waCtrlCard = $("#wa-status-ctrl-card");
  const quickLabel = $("#quick-control-label");
  if (quickCtrl || waCtrlCard) {
    const sess = getActiveSessionObj();
    const isLinked = Boolean(state.activeSessionId && isBotWaLinked(sess));
    const displayMode = !isLinked ? "offline" : mode;
    if (quickCtrl) quickCtrl.dataset.mode = displayMode;
    if (waCtrlCard) waCtrlCard.dataset.mode = displayMode;
    if (quickLabel) {
      quickLabel.textContent =
        displayMode === "offline"
          ? "Offline"
          : displayMode === "paused"
            ? "Dijeda"
            : displayMode === "restarting"
              ? "Memuat ulang…"
              : "Bot aktif";
    }
  }
}

function syncSessionControlButtons() {
  const sess = getActiveSessionObj();
  const canControl = Boolean(state.activeSessionId && isBotWaLinked(sess));
  const botLabel = sess?.label || "Bot WhatsApp";
  const disabledReason = !state.activeSessionId
    ? "Pilih profil bot terlebih dahulu."
    : `Nomor WhatsApp untuk profil "${botLabel}" belum dikaitkan dengan sistem.`;

  const status = String(sess?.status || "").toLowerCase().trim();
  const isPaused = status === "paused" || status === "suspended" || status === "stopped";

  $$("[data-session-ctrl]").forEach((btn) => {
    btn.disabled = !canControl;
    btn.setAttribute("aria-disabled", canControl ? "false" : "true");
    btn.title = canControl ? `Kontrol untuk profil ${botLabel}` : disabledReason;
  });

  const pending = pendingSessionCtrl.get(state.activeSessionId);
  if (pending) {
    const expired = Date.now() >= pending.until;
    const confirmed = pending.mode !== "restarting" && isPaused === pending.expectedPaused;
    if (expired || confirmed) {
      pendingSessionCtrl.delete(state.activeSessionId);
    } else {
      applySessionControlVisualState(pending.mode);
      return;
    }
  }

  applySessionControlVisualState(isPaused ? "paused" : "active");
}

function getLinkedSessions() {
  return (state.sessions || []).filter(isSessionLinked);
}

function syncHomeEmptyState() {
  const hasBots = getLinkedSessions().length > 0;
  const hasOwner = Boolean(
    state.user?.personalWaPhone || (Array.isArray(state.user?.personalWaPhones) && state.user.personalWaPhones.length > 0)
  );
  if ($("#home-empty-bot-card")) $("#home-empty-bot-card").hidden = hasBots;
  if ($("#home-active-content")) $("#home-active-content").hidden = !hasBots;
  if ($("#btn-empty-set-owner")) $("#btn-empty-set-owner").hidden = hasOwner;
}

function updateHeaderSessionState() {
  const linkedSessions = getLinkedSessions();
  const hasBots = linkedSessions.length > 0;
  const picker = $("#workspace-picker");
  if (picker) picker.hidden = !hasBots;

  const sel = $("#active-session-select");
  if (sel) {
    if (!hasBots) {
      renderDashboardHtml(sel, `<option value="">Belum ada nomor WA</option>`);
    } else {
      renderDashboardHtml(sel, linkedSessions
        .map((s) => {
          const title = s.label || "Bot WhatsApp";
          const phone = getSessionPhone(s);
          const sub = phone ? ` · ${phone}` : "";
          const status = String(s.status || "offline").toLowerCase();
          const plan = String(s.planCode || "free").toLowerCase();
          const avatarUrl = isBotWaLinked(s) ? String(s.avatarUrl || "").trim() : "";
          return `<option value="${esc(s.sessionId)}" data-label="${esc(title)}" data-phone="${esc(phone)}" data-status="${esc(status)}" data-plan="${esc(plan)}" data-avatar-url="${esc(avatarUrl)}" ${s.sessionId === state.activeSessionId ? "selected" : ""}>${esc(title + sub)}</option>`;
        })
        .join(""));
    }
  }

  const sess = getActiveSessionObj();
  const badge = $("#session-status-badge");
  if (badge) {
    badge.outerHTML = `<span id="session-status-badge"${hasBots ? "" : " hidden"}>${statusBadgeHtml(sess?.status || "offline", isBotWaLinked(sess))}</span>`;
  }

  const botGroup = $("#sidebar-bot-group");
  if (botGroup) botGroup.hidden = !hasBots;

  const activeMode = sess?.botMode === "business" ? "business" : "community";
  document.documentElement.dataset.botMode = hasBots ? activeMode : "community";
  if ($("#pb-side-mode-pill")) {
    $("#pb-side-mode-pill").textContent = activeMode === "business" ? "Bisnis" : "Komunitas";
  }
  document.querySelectorAll("[data-label-business][data-label-community]").forEach((el) => {
    el.textContent = activeMode === "business" ? el.dataset.labelBusiness : el.dataset.labelCommunity;
  });
  document.dispatchEvent(new CustomEvent("pibot:bot-mode-change", { detail: { mode: activeMode } }));
  const homeQuotaCard = $("#home-quota-card");
  if (homeQuotaCard) homeQuotaCard.dataset.goto = activeMode === "business" ? "bizgroups" : "community:groups";
  const homeMemberCard = $("#home-member-card");
  if (homeMemberCard) homeMemberCard.dataset.goto = activeMode === "business" ? "customers" : "community:users";

  syncHomeEmptyState();

  const planCodeRaw = String(sess?.planCode || state.user?.plan || "free").toLowerCase();
  const planCodeUp = planCodeRaw.toUpperCase();
  const planLabel = planCodeRaw.startsWith("max") ? "Pibot Max" : planCodeRaw.startsWith("pro") || planCodeRaw === "paid" ? "Pibot Pro" : "Pibot Free";
  if ($("#user-display-role")) $("#user-display-role").textContent = planLabel;
  const planPill = $("#sidebar-plan-pill");
  if (planPill) planPill.textContent = planCodeUp;
  const enginePlanPill = $("#engine-plan-pill");
  if (enginePlanPill) enginePlanPill.textContent = planCodeUp;

  const expBanner = $("#expired-banner");
  if (expBanner) {
    expBanner.hidden = !(sess && sess.expired && state.user?.role !== "admin");
  }
  syncSessionControlButtons();
}

function updateBridgeBadge(connected, errorMsg = "") {
  const el = $("#bridge-status-badge");
  if (el) {
    el.className = connected ? "badge badge-green" : "badge badge-red";
    renderDashboardHtml(el, `<i class="badge-dot"></i> ${connected ? "Layanan Aktif" : "Layanan Terputus"}`);
  }
  const banner = $("#bridge-offline-banner");
  if (banner) {
    banner.hidden = connected;
    if (!connected && errorMsg && $("#bridge-offline-text")) {
      $("#bridge-offline-text").textContent = errorMsg;
    }
  }
}

function syncWaLinkedLockUi() {
  const sess = getActiveSessionObj();
  const linked = isBotWaLinked(sess);
  const grid = $("#wa-channels-grid");
  const linkCard = $("#wa-link-card");
  const notice = $("#wa-already-linked-notice");
  const pairBody = $("#wa-pair-body");
  const pills = $("#wa-login-mode-pills");
  const cardTitle = $("#wa-link-card-title");
  const cardDesc = $("#wa-link-card-desc");
  const cardBadge = $("#wa-link-card-badge");

  if (linkCard) {
    linkCard.hidden = false;
    linkCard.classList.remove("hidden");
  }
  if (grid) {
    grid.className = "wa-channels-grid";
  }
  if (notice) {
    notice.hidden = !linked;
    notice.classList.toggle("hidden", !linked);
  }
  if (pairBody) {
    pairBody.hidden = linked;
    pairBody.classList.toggle("hidden", linked);
  }
  if (pills) {
    pills.hidden = linked;
    pills.classList.toggle("hidden", linked);
  }
  if (cardTitle) cardTitle.textContent = linked ? "WhatsApp terhubung" : "Tautkan perangkat";
  if (cardDesc) {
    cardDesc.textContent = linked
      ? "Perangkat aktif untuk bot ini."
      : "Nomor WA otomatis terbaca saat scan QR.";
  }
  if (cardBadge) {
    cardBadge.hidden = !linked;
    cardBadge.classList.toggle("hidden", !linked);
  }
  if (linked) {
    const phone = getSessionPhone(sess) || "WhatsApp";
    const label = sess?.label || "Bot WhatsApp";
    const nameEl = $("#wa-linked-bot-name");
    const phoneEl = $("#wa-already-linked-phone");
    if (nameEl) nameEl.textContent = label;
    if (phoneEl) phoneEl.textContent = phone;
  }
}

function updateOwnerWaGuardUi() {
  if ($("#owner-wa-banner")) $("#owner-wa-banner").hidden = true;
  if ($("#wa-owner-lock-notice")) $("#wa-owner-lock-notice").hidden = true;
  const submitBtn = $("#btn-add-number-submit");
  if (submitBtn) {
    submitBtn.disabled = false;
    submitBtn.classList.remove("opacity-50", "cursor-not-allowed");
  }
}

function updateOnboardingChecklist(activeGroups) {
  if (activeGroups !== undefined && activeGroups !== null) {
    state.lastActiveGroups = Number(activeGroups) || 0;
  }
  const hasBot = getLinkedSessions().length > 0;
  const hasWa = isBotWaLinked(getActiveSessionObj());
  const hasGroup = Number(state.lastActiveGroups || 0) > 0;
  const hasOwner = getPersonalWaPhonesList().length > 0;
  const toggleDone = (sel, done) => {
    const el = $(sel);
    if (!el) return;
    el.classList.toggle("border-light-primary", done);
    el.classList.toggle("bg-light-mint-container/25", done);
  };
  toggleDone("#step-wa", hasWa);
  toggleDone("#step-group", hasGroup);
  toggleDone("#step-tg", hasOwner);

  const card = $("#onboarding-steps-card");
  if (card) {
    const dismissed = (() => {
      try { return localStorage.getItem("pibot_hide_onboarding") === "1"; } catch { return false; }
    })();
    const allDone = hasWa && hasGroup && hasOwner;
    card.hidden = !hasBot || dismissed || allDone;
  }

  syncHomeEmptyState();
  updateOwnerWaGuardUi();
}

async function refreshSessions(preferSessionId = "", initialSessions = null) {
  const q = state.inspectSessionId ? `?inspect=${encodeURIComponent(state.inspectSessionId)}` : "";
  const data = initialSessions || (await apiFetch(`/api/bot/sessions${q}`)).data;
  if (!data.ok) return;
  state.sessions = data.sessions || [];
  updateBridgeBadge(Boolean(data.bridgeConnected));

  const savedSession = (() => { try { return sessionStorage.getItem("pibot_active_session") || ""; } catch { return ""; } })();
  if (preferSessionId && state.sessions.some((s) => s.sessionId === preferSessionId)) {
    state.activeSessionId = preferSessionId;
  } else if (state.inspectSessionId && state.sessions.some((s) => s.sessionId === state.inspectSessionId)) {
    state.activeSessionId = state.inspectSessionId;
  } else if (state.activeSessionId && state.sessions.some((s) => s.sessionId === state.activeSessionId)) {
    // keep current
  } else if (savedSession && state.sessions.some((s) => s.sessionId === savedSession)) {
    state.activeSessionId = savedSession;
  } else {
    state.activeSessionId = state.sessions[0]?.sessionId || "";
  }
  try {
    if (state.activeSessionId) {
      sessionStorage.setItem("pibot_active_session", state.activeSessionId);
    } else {
      sessionStorage.removeItem("pibot_active_session");
      state.activeBotOwners = [];
      state.activeBotOwnersLoaded = false;
    }
  } catch {}
  updateHeaderSessionState();
}

export { applySessionControlVisualState, clearPendingSessionControl, formatBotStatus, getActiveSessionObj, getLinkedSessions, getSessionPhone, isBotWaLinked, refreshSessions, selectActiveBotProfile, setPendingSessionControl, statusBadgeHtml, syncHomeEmptyState, syncSessionControlButtons, syncWaLinkedLockUi, updateBridgeBadge, updateHeaderSessionState, updateOnboardingChecklist, updateOwnerWaGuardUi };
