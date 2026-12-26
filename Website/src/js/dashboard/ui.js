import { state, isDashboardViewReady } from "./state.js";
import { renderDashboardHtml } from "./render.js";

const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));

// Track user-initiated work separately from background refreshes.
let clickedDashboardButton = null;
let dashboardProgressCount = 0;
let dashboardProgressTimer = null;
let dashboardProgressHideTimer = null;
let dashboardProgressStarted = 0;
const busyDashboardButtons = new WeakMap();

document.addEventListener("click", (event) => {
  const button = event.target.closest?.("button, input[type=submit]");
  if (button && busyDashboardButtons.has(button)) {
    event.preventDefault();
    event.stopImmediatePropagation();
    return;
  }
  // Reversible settings and navigation stay interactive. Keep duplicate submission
  // protection for actions such as sending a message, deleting or paying.
  clickedDashboardButton = button?.matches(
    '[role="switch"], [data-goto], [data-subtab], [data-gmode], [data-g-inspect], [data-forward], [data-adapt], [data-oh-day], #btn-rt-maint-on, #btn-rt-maint-off, #btn-gd-on, #btn-gd-off, #btn-ab-on, #btn-ab-off, #btn-safe-on, #btn-safe-off'
  ) ? null : button;
  const clicked = clickedDashboardButton;
  setTimeout(() => {
    if (clickedDashboardButton === clicked) clickedDashboardButton = null;
  }, 0);
}, true);

function beginDashboardProgress(button = null) {
  const progress = $("#dashboard-loading");
  if (dashboardProgressCount++ === 0 && progress) {
    clearTimeout(dashboardProgressTimer);
    clearTimeout(dashboardProgressHideTimer);
    dashboardProgressStarted = performance.now();
    progress.hidden = false;
    progress.classList.remove("is-finishing");
    progress.classList.add("is-loading");
  }
  if (button) {
    const busy = busyDashboardButtons.get(button);
    if (busy) busy.count++;
    else {
      busyDashboardButtons.set(button, { count: 1, previous: button.getAttribute("aria-busy") });
      button.setAttribute("aria-busy", "true");
      button.classList.add("dashboard-button-busy");
    }
  }
  let finished = false;
  return () => {
    if (finished) return;
    finished = true;
    if (button) {
      const busy = busyDashboardButtons.get(button);
      if (busy && --busy.count === 0) {
        if (busy.previous === null) button.removeAttribute("aria-busy");
        else button.setAttribute("aria-busy", busy.previous);
        button.classList.remove("dashboard-button-busy");
        busyDashboardButtons.delete(button);
      }
    }
    if (--dashboardProgressCount === 0 && progress) {
      const remaining = Math.max(0, 180 - (performance.now() - dashboardProgressStarted));
      dashboardProgressTimer = setTimeout(() => {
        if (dashboardProgressCount !== 0) return;
        progress.classList.remove("is-loading");
        progress.classList.add("is-finishing");
        dashboardProgressHideTimer = setTimeout(() => {
          if (dashboardProgressCount === 0) progress.hidden = true;
        }, 240);
      }, remaining);
    }
  };
}

function esc(str) {
  return String(str ?? "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

function fmtRupiah(n) {
  return "Rp" + Number(n || 0).toLocaleString("id-ID");
}

let botUptimeSample = null;

function fmtUptime(sec) {
  const total = Math.max(0, Math.floor(Number(sec) || 0));
  const days = Math.floor(total / 86400);
  const hours = Math.floor((total % 86400) / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const seconds = total % 60;
  const clock = [hours, minutes, seconds].map(n => String(n).padStart(2, "0")).join(":");
  return days ? `${days} hari ${clock}` : clock;
}

function currentBotUptime() {
  if (!botUptimeSample || botUptimeSample.sessionId !== state.activeSessionId) return 0;
  return botUptimeSample.seconds + Math.floor((performance.now() - botUptimeSample.at) / 1000);
}

function paintBotUptime() {
  const text = fmtUptime(currentBotUptime());
  $$("#kpi-uptime, [data-bot-uptime]").forEach(el => {
    if (el.textContent !== text) el.textContent = text;
  });
}

function sampleBotUptime(sessionId, seconds, online) {
  if (sessionId !== state.activeSessionId) return;
  const value = Number(seconds);
  if (!online || !Number.isFinite(value) || value < 0) {
    botUptimeSample = null;
  } else if (!botUptimeSample || botUptimeSample.sessionId !== sessionId ||
             Math.abs(currentBotUptime() - value) > 2) {
    botUptimeSample = { sessionId, seconds: Math.floor(value), at: performance.now() };
  }
  paintBotUptime();
}

function uptimeValueHtml() {
  return `<span data-bot-uptime class="tabular-nums">${fmtUptime(currentBotUptime())}</span>`;
}

setInterval(() => {
  if (document.visibilityState === "visible") paintBotUptime();
}, 1000);

function fmtDate(iso) {
  if (!iso) return "-";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return String(iso);
  return d.toLocaleString("id-ID", { dateStyle: "medium", timeStyle: "short" });
}

function kvCard(label, valueHtml, extraClass = "") {
  return `
    <div class="p-3.5 rounded bg-light-surface-container-low border border-light-outline-variant ${extraClass}">
      <span class="block font-label text-label-sm text-light-on-surface-variant">${esc(label)}</span>
      <strong class="block font-title text-title-md text-light-on-surface mt-0.5 break-words">${valueHtml}</strong>
    </div>`;
}

let activeConfirmResolver = null;
function confirmAction({
  title = "Konfirmasi Tindakan",
  message = "Apakah Anda yakin ingin melanjutkan?",
  confirmText = "Ya, Lanjutkan",
  cancelText = "Batal",
  danger = true,
} = {}) {
  const modal = $("#action-dialog-modal");
  if (!modal) return Promise.resolve(false);
  if (activeConfirmResolver) {
    activeConfirmResolver(false);
    activeConfirmResolver = null;
  }

  const titleEl = $("#action-dialog-title");
  const msgEl = $("#action-dialog-message");
  const iconWrap = $("#action-dialog-icon-wrap");
  const iconEl = $("#action-dialog-icon");
  const cancelBtn = $("#action-dialog-cancel");
  const confirmBtn = $("#action-dialog-confirm");
  const closeBtn = $("#action-dialog-close");

  if (titleEl) titleEl.textContent = title;
  if (msgEl) msgEl.textContent = message;
  if (cancelBtn) cancelBtn.textContent = cancelText;
  if (confirmBtn) {
    confirmBtn.textContent = confirmText;
    confirmBtn.className = danger
      ? "inline-flex items-center justify-center h-9 px-4 rounded-lg bg-light-error text-light-on-error font-label text-label-sm hover:opacity-90"
      : "inline-flex items-center justify-center h-9 px-4 rounded-lg bg-light-primary text-light-on-primary font-label text-label-sm hover:bg-light-primary-container";
  }
  if (iconWrap) {
    iconWrap.className = danger
      ? "w-9 h-9 rounded-lg bg-light-error-container text-light-on-error-container grid place-items-center shrink-0"
      : "w-9 h-9 rounded-lg bg-[#E8F5EC] text-light-primary grid place-items-center shrink-0";
  }
  if (iconEl) {
    iconEl.innerHTML = danger
      ? `<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M10.29 3.86 1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0Z"/><line x1="12" y1="9" x2="12" y2="13"/><line x1="12" y1="17" x2="12.01" y2="17"/></svg>`
      : `<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="10"/><line x1="12" y1="16" x2="12" y2="12"/><line x1="12" y1="8" x2="12.01" y2="8"/></svg>`;
  }

  modal.hidden = false;
  confirmBtn?.focus();

  return new Promise((resolve) => {
    activeConfirmResolver = resolve;
    const finish = (ok) => {
      modal.hidden = true;
      cancelBtn?.removeEventListener("click", onCancel);
      closeBtn?.removeEventListener("click", onCancel);
      confirmBtn?.removeEventListener("click", onConfirm);
      modal.removeEventListener("click", onBackdrop);
      document.removeEventListener("keydown", onKey);
      if (activeConfirmResolver === resolve) {
        activeConfirmResolver = null;
      }
      resolve(ok);
    };
    const onCancel = () => finish(false);
    const onConfirm = () => finish(true);
    const onBackdrop = (ev) => {
      if (ev.target === modal) finish(false);
    };
    const onKey = (ev) => {
      if (ev.key === "Escape") finish(false);
    };
    cancelBtn?.addEventListener("click", onCancel);
    closeBtn?.addEventListener("click", onCancel);
    confirmBtn?.addEventListener("click", onConfirm);
    modal.addEventListener("click", onBackdrop);
    document.addEventListener("keydown", onKey);
  });
}

const MAX_TOASTS = 3;
const TOAST_DURATION_MS = 3800;

function dismissToast(el) {
  if (!el || el.dataset.closing === "1") return;
  el.dataset.closing = "1";
  if (el._timerId) clearTimeout(el._timerId);
  el.classList.remove("is-visible");
  el.classList.add("is-leaving");
  setTimeout(() => el.remove(), 240);
}

function showToast(message, isError = false) {
  const stack = $("#dashboard-toast");
  if (!stack || !message) return;

  // Keep stack tidy (max 3 visible)
  const existing = Array.from(stack.querySelectorAll(".pb-toast:not([data-closing='1'])"));
  if (existing.length >= MAX_TOASTS) {
    dismissToast(existing[0]);
  }

  const toast = document.createElement("div");
  toast.className = `pb-toast ${isError ? "is-error" : "is-success"}`;
  toast.setAttribute("role", isError ? "alert" : "status");
  toast.style.setProperty("--toast-duration", `${TOAST_DURATION_MS}ms`);

  const iconSvg = isError
    ? `<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 8v5"/><path d="M12 16.5h.01"/></svg>`
    : `<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M20 6 9 17l-5-5"/></svg>`;

  toast.innerHTML = `
    <span class="pb-toast-icon" aria-hidden="true">${iconSvg}</span>
    <span class="pb-toast-text">${esc(String(message))}</span>
    <button type="button" class="pb-toast-close" aria-label="Tutup notifikasi">
      <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M6 6l12 12M18 6 6 18"/></svg>
    </button>
    <span class="pb-toast-progress" aria-hidden="true"></span>`;

  toast.querySelector(".pb-toast-close")?.addEventListener("click", () => dismissToast(toast));

  let remaining = TOAST_DURATION_MS;
  let startedAt = Date.now();
  const startTimer = () => {
    startedAt = Date.now();
    toast.classList.remove("is-paused");
    if (toast._timerId) clearTimeout(toast._timerId);
    toast._timerId = setTimeout(() => dismissToast(toast), remaining);
  };
  const pauseTimer = () => {
    if (toast.dataset.closing === "1") return;
    remaining = Math.max(400, remaining - (Date.now() - startedAt));
    toast.classList.add("is-paused");
    if (toast._timerId) clearTimeout(toast._timerId);
  };

  toast.addEventListener("pointerenter", pauseTimer);
  toast.addEventListener("pointerleave", startTimer);
  toast.addEventListener("focusin", pauseTimer);
  toast.addEventListener("focusout", startTimer);

  stack.appendChild(toast);
  requestAnimationFrame(() => toast.classList.add("is-visible"));
  startTimer();
}

function downloadBase64File(base64, filename, mime = "application/octet-stream") {
  const bin = atob(base64);
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
  const blob = new Blob([bytes], { type: mime });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename || "download.bin";
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

function fileToBase64(file) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      const result = String(reader.result || "");
      const idx = result.indexOf(",");
      resolve(idx !== -1 ? result.slice(idx + 1) : result);
    };
    reader.onerror = reject;
    reader.readAsDataURL(file);
  });
}

function openInfoModal(title, html) {
  if ($("#info-modal-title")) $("#info-modal-title").textContent = title;
  if ($("#info-modal-body")) renderDashboardHtml($("#info-modal-body"), html);
  if ($("#info-modal")) $("#info-modal").hidden = false;
}

function closeInfoModal() {
  if ($("#info-modal")) $("#info-modal").hidden = true;
}

const editedDashboardFields = new WeakSet();
document.addEventListener("input", (event) => {
  if (event.target.matches?.("input, textarea")) editedDashboardFields.add(event.target);
}, true);

function setInputIfNotFocused(el, value) {
  if (!el || document.activeElement === el) return;
  const next = String(value ?? "");
  if (editedDashboardFields.has(el)) {
    if (el.value !== next) return;
    editedDashboardFields.delete(el);
  }
  if (el.value !== next) el.value = next;
}

function hasRenderedDashboardView(element) {
  const section = element?.closest(".workspace-section");
  if (!section) return false;
  const pane = element.closest("[data-pane]");
  const sub = pane?.dataset.pane?.split(":")[1] || "";
  return isDashboardViewReady(section.dataset.section, sub);
}

function on(sel, evt, handler) {
  document.addEventListener(evt, (e) => {
    const target = e.target && e.target.closest ? e.target.closest(sel) : null;
    if (!target) return;
    handler(e, target);
  });
}

export { $, $$, beginDashboardProgress, clickedDashboardButton, closeInfoModal, confirmAction, downloadBase64File, editedDashboardFields, esc, fileToBase64, fmtDate, fmtRupiah, fmtUptime, hasRenderedDashboardView, kvCard, on, openInfoModal, paintBotUptime, sampleBotUptime, setInputIfNotFocused, showToast, uptimeValueHtml };
