import { $, beginDashboardProgress, clickedDashboardButton, showToast } from "./ui.js";
import { state } from "./state.js";
import { updateOwnerWaGuardUi } from "./sessions.js";

function getCsrfToken() {
  const match = document.cookie.match(/(?:^|;\s*)pibot_csrf=([^;]+)/);
  return match ? decodeURIComponent(match[1]) : "";
}

async function apiFetch(url, options = {}) {
  const finish = clickedDashboardButton ? beginDashboardProgress(clickedDashboardButton) : null;
  try {
    return await performDashboardFetch(url, options);
  } finally {
    finish?.();
  }
}

async function performDashboardFetch(url, options = {}) {
  const csrfToken = getCsrfToken();
  const headers = {
    ...(options.body instanceof FormData ? {} : { "Content-Type": "application/json" }),
    ...(csrfToken ? { "X-CSRF-Token": csrfToken } : {}),
    ...(options.headers || {}),
  };
  const resp = await fetch(url, {
    credentials: "same-origin",
    ...options,
    headers,
  });
  const data = await resp.json().catch(() => ({ ok: false, error: `HTTP ${resp.status}` }));
  if (resp.status === 401) {
    try { localStorage.removeItem("pibot_boot_cache"); } catch {}
    window.location.replace("login.html");
    throw new Error("Sesi berakhir.");
  }
  return { status: resp.status, data };
}

// Read-only results stay in memory for quick profile switches.


function captureProfileView() {
  const sessionId = state.activeSessionId;
  const version = state.profileSelectionVersion;
  return () => sessionId === state.activeSessionId && version === state.profileSelectionVersion;
}

function updatePolicyRevision(sessionId, revision, appliedRevision) {
  const previous = state.policyRevisions.get(sessionId) || { revision: 0, appliedRevision: 0 };
  const next = {
    revision: Math.max(previous.revision, Number(revision) || 0),
    appliedRevision: Math.max(previous.appliedRevision, Number(appliedRevision) || 0),
  };
  state.policyRevisions.set(sessionId, next);
  if (sessionId !== state.activeSessionId) return;
  document.querySelectorAll("[data-runtime-policy-sync]").forEach(el => {
    el.textContent = next.appliedRevision >= next.revision
      ? `Aturan tersinkron · Revisi ${next.revision}`
      : `Menunggu penerapan WA · Revisi ${next.revision}`;
  });
}

const profileReadCache = new Map();
const inFlightReads = new Map();
const profileReadVersions = new Map();
const profileReadActions = new Set(["status", "stats", "groups", "activity_report", "activity_chart", "topcommands", "topusers", "list_backups", "users", "listban", "features",
  "learning", "learn_stats", "responses", "schedules", "notif_status"]);

function profileReadKey(sessionId, action, params) {
  return JSON.stringify([sessionId, action, params]);
}

function invalidateProfileReads(sessionId) {
  profileReadVersions.set(sessionId, (profileReadVersions.get(sessionId) || 0) + 1);
  for (const [key, entry] of profileReadCache) {
    if (entry.sessionId === sessionId) profileReadCache.delete(key);
  }
}

// Serialize writes that replace the same record. Different profiles, groups and
// unrelated actions can still run in parallel.
const writes = new Map();
const policyWrites = new Set(["feat_global", "public", "scope", "setprefix", "allow_wa", "unallow_wa"]);
const groupWrites = new Set(["groupguard", "groupmode", "groupon", "groupoff", "addgroup", "leavegroup"]);
const optionWrites = new Set(["maintenance", "command_toggle", "antiban_toggle", "safemode", "forward", "adaptlevel", "mention", "new_entity", "alert"]);

function botAction(action, params = {}, options = {}) {
  const sessionId = options.sessionId ?? state.activeSessionId;
  const record = policyWrites.has(action) ? "policy" : groupWrites.has(action) ? "group:" + params.groupJid
    : optionWrites.has(action) ? action : null;
  if (!record || !sessionId) return sendAction(action, params, options);
  const key = JSON.stringify([sessionId, record]);
  const send = () => sendAction(action, params, { ...options, sessionId });
  const previous = writes.get(key);
  const next = previous ? previous.then(send, send) : send();
  writes.set(key, next);
  const cleanup = () => {
    if (writes.get(key) === next) writes.delete(key);
  };
  next.then(cleanup, cleanup);
  return next;
}

async function sendAction(action, params, { silent = false, sessionId = state.activeSessionId }) {
  if (!sessionId) {
    if (!silent) showToast("Tambahkan atau pilih nomor WhatsApp terlebih dahulu di Perangkat & Kanal.", true);
    return { ok: false, error: "Belum ada sesi WA dipilih." };
  }
  if (state.capabilities && !state.capabilities.actions.includes(action)) {
    const error = "Fitur ini belum tersedia pada versi backend saat ini.";
    if (!silent) showToast(error, true);
    return { ok: false, code: "unsupported_capability", error };
  }
  const readable = profileReadActions.has(action) && !params.sync;
  const key = readable ? profileReadKey(sessionId, action, params) : "";
  const cached = readable ? profileReadCache.get(key) : null;
  if (cached && state.profileCachePreference?.sessionId === sessionId &&
      Date.now() - cached.at < 120000) {
    state.profileCachePreference.used = true;
    return cached.data;
  }
  if (!readable && !profileReadActions.has(action)) invalidateProfileReads(sessionId);
  const version = profileReadVersions.get(sessionId) || 0;
  // Never coalesce writes or reads from a previous profile revision.
  const requestKey = version + ":" + key;
  let pending = readable && inFlightReads.get(requestKey);
  if (!pending) {
    pending = apiFetch("/api/bot/action", {
      method: "POST",
      body: JSON.stringify({ action, sessionId, params }),
    });
    if (readable) inFlightReads.set(requestKey, pending);
  }
  let data;
  try {
    ({ data } = await pending);
  } finally {
    if (inFlightReads.get(requestKey) === pending) inFlightReads.delete(requestKey);
  }
  if (action === "status" && data.ok && data.capabilities?.version === 1 && Array.isArray(data.capabilities.actions)) {
    state.capabilities = data.capabilities;
  }
  if (data.ok && (data.revision != null || data.runtimePolicy)) {
    const policy = data.runtimePolicy || data;
    updatePolicyRevision(sessionId, policy.revision, policy.appliedRevision);
  }
  if (readable && data.ok && version === (profileReadVersions.get(sessionId) || 0)) {
    profileReadCache.delete(key);
    profileReadCache.set(key, { sessionId, data, at: Date.now() });
    if (profileReadCache.size > 120) profileReadCache.delete(profileReadCache.keys().next().value);
  }
  if (!data.ok && !silent) {
    const errMsg = typeof data.error === "string"
      ? data.error
      : (data.error?.message || `Aksi ${action} gagal.`);
    showToast(errMsg, true);
    if (data.requirePersonalWa) {
      updateOwnerWaGuardUi();
      $("#banner-owner-wa-input")?.focus();
    }
  }
  return data;
}

export { apiFetch, botAction, captureProfileView, getCsrfToken, profileReadVersions, updatePolicyRevision };
