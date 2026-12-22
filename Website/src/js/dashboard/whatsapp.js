import { state } from "./state.js";
import { $, $$, confirmAction, esc, hasRenderedDashboardView, kvCard, on, sampleBotUptime, showToast, uptimeValueHtml } from "./ui.js";
import { renderDashboardHtml } from "./render.js";
import { apiFetch, botAction, captureProfileView } from "./api.js";
import { applySessionControlVisualState, clearPendingSessionControl, formatBotStatus, getActiveSessionObj, getSessionPhone, isBotWaLinked, refreshSessions, setPendingSessionControl, syncHomeEmptyState, syncSessionControlButtons, syncWaLinkedLockUi, updateHeaderSessionState, updateOnboardingChecklist, updateOwnerWaGuardUi } from "./sessions.js";
import { loadAccountSection } from "./account.js";

/* ==================== MODUL 1: KONEKSI & SESI ==================== */
function extractPhonesFromJids(jids) {
  if (!Array.isArray(jids)) return [];
  const out = [];
  const seen = new Set();
  for (const raw of jids) {
    const s = String(raw || "").trim();
    if (!s) continue;
    const phone = s.split("@")[0].split(":")[0].trim();
    if (phone && !seen.has(phone)) {
      seen.add(phone);
      out.push(phone);
    }
  }
  return out;
}

function getPersonalWaPhonesList() {
  return Array.isArray(state.activeBotOwners) ? state.activeBotOwners : [];
}

function syncPersonalWaView(mode = "view", editTarget = "") {
  const savedBox = $("#personal-wa-saved-box");
  const form = $("#form-personal-wa");
  const addBtn = $("#btn-personal-wa-add");
  if (!state.activeSessionId) {
    if (savedBox) savedBox.hidden = true;
    if (form) form.hidden = true;
    if (addBtn) addBtn.hidden = true;
    return;
  }
  if (!state.activeBotOwnersLoaded) {
    if (savedBox) savedBox.hidden = true;
    if (form) form.hidden = true;
    if (addBtn) addBtn.hidden = true;
    return;
  }
  const phones = getPersonalWaPhonesList();
  const hasSaved = phones.length > 0;
  const isAdding = mode === "add";
  const isInlineEditing = mode === "edit" && Boolean(editTarget);
  const listEl = $("#personal-wa-list");
  const actionInput = $("#personal-wa-action");
  const editTargetInput = $("#personal-wa-edit-target");
  const formLabel = $("#personal-wa-form-label");
  const submitBtn = $("#btn-personal-wa-submit");
  const cancelBtn = $("#btn-personal-wa-cancel");
  const pill = $("#personal-wa-status-pill");

  if (pill) {
    pill.textContent = hasSaved ? `${phones.length} aktif` : "Belum diatur";
    pill.className = hasSaved ? "pw-status-text is-active" : "pw-status-text";
  }

  if (addBtn) addBtn.hidden = !hasSaved || isAdding || isInlineEditing;

  if (listEl) {
    renderDashboardHtml(listEl, phones
      .map((phone, idx) => {
        if (isInlineEditing && phone === editTarget) {
          return `
      <div class="pw-row is-editing">
        <div class="flex items-center gap-2 min-w-0 flex-1">
          <input id="personal-wa-inline-input" type="text" placeholder="Nomor baru (628...)" class="gd-input font-mono flex-1 min-w-0" />
        </div>
        <div class="flex items-center gap-1.5 shrink-0">
          <button type="button" data-save-inline-owner="${esc(phone)}" class="gd-btn gd-btn-primary um-btn-sm">
            <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M20 6 9 17l-5-5"/></svg>
            <span>Simpan</span>
          </button>
          <button type="button" data-cancel-inline-owner="1" title="Batal" class="gd-btn gd-btn-secondary um-btn-sm">Batal</button>
        </div>
      </div>`;
        }
        return `
      <div class="pw-row">
        <div class="flex items-center gap-2.5 min-w-0">
          <span class="pw-row-icon" aria-hidden="true">
            <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/></svg>
          </span>
          <strong class="font-mono text-[13.5px] font-semibold text-light-on-surface tabular-nums truncate">${esc(phone)}</strong>
          <span class="pw-role-tag">${idx === 0 ? "Utama" : `#${idx + 1}`}</span>
        </div>
        <div class="flex items-center gap-1 shrink-0">
          <button type="button" data-edit-owner-phone="${esc(phone)}" title="Ubah nomor ini" class="pw-icon-btn">
            <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z"/></svg>
          </button>
          ${
            phones.length > 1
              ? `<button type="button" data-remove-owner-phone="${esc(phone)}" title="Hapus nomor ini" class="pw-icon-btn is-danger">
                  <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 6h18"/><path d="M8 6V4h8v2"/><path d="M19 6l-1 14H6L5 6"/></svg>
                </button>`
              : ""
          }
        </div>
      </div>`;
      })
      .join(""));
  }

  if (actionInput) actionInput.value = "add";
  if (editTargetInput) editTargetInput.value = "";
  if (formLabel) {
    formLabel.textContent = hasSaved ? "Tambah nomor pengelola (628...)" : "Nomor WA pengelola (628...)";
  }
  if (submitBtn) {
    renderDashboardHtml(submitBtn, `<span>${hasSaved ? "Tambah nomor" : "Simpan nomor"}</span>`);
  }

  if (savedBox) savedBox.hidden = !hasSaved;
  if (form) form.hidden = hasSaved && !isAdding;
  if (cancelBtn) cancelBtn.hidden = !(hasSaved && isAdding);
}

async function loadWaConnectionHistory() {
  const listEl = $("#wa-connection-history-list");
  if (!listEl) return;
  if (!state.activeSessionId) {
    renderDashboardHtml(listEl, `<div class="py-4 text-center font-body text-[12px] text-light-on-surface-variant">Pilih profil bot terlebih dahulu untuk melihat riwayat koneksi.</div>`);
    return;
  }
  const sessionId = state.activeSessionId;
  const qs = new URLSearchParams({ limit: "30", sessionId });
  const { data } = await apiFetch(`/api/bot/connection-history?${qs.toString()}`);
  if (sessionId !== state.activeSessionId) return;
  if (!data?.ok) {
    renderDashboardHtml(listEl, `<div class="py-4 text-center font-body text-[12px] text-light-on-surface-variant">Gagal memuat riwayat koneksi WhatsApp.</div>`);
    return;
  }
  const items = Array.isArray(data.items) ? data.items : [];
  if (!items.length) {
    renderDashboardHtml(listEl, `<div class="py-4 text-center font-body text-[12px] text-light-on-surface-variant">Belum ada catatan aktivitas login atau logout WhatsApp.</div>`);
    return;
  }
  const actionMeta = {
    "bot.connected": { label: "Terhubung", color: "text-light-primary" },
    "bot.start": { label: "Bot Diaktifkan", color: "text-light-primary" },
    "bot.pause": { label: "Bot Dijeda", color: "text-[#B45309]" },
    "bot.restart": { label: "Bot Dimulai Ulang", color: "text-[#0369A1]" },
    "bot.logout": { label: "Sesi Dihapus", color: "text-light-error" },
    "bot.logout_permanent": { label: "Sesi Dihapus Permanen", color: "text-light-error" },
    "bot.disconnected": { label: "Koneksi Terputus", color: "text-light-error" },
  };
  renderDashboardHtml(listEl, items
    .map((item) => {
      let meta = actionMeta[item.action] || { label: item.action, color: "text-light-on-surface" };
      if (item.action === "bot.pair") {
        const m = String(item.detail?.method || "").toLowerCase();
        meta =
          m === "pairing" || m === "code"
            ? { label: "Login via Pairing Code", color: "text-[#0369A1]" }
            : m === "qr"
              ? { label: "Login via QR Code", color: "text-[#0369A1]" }
              : { label: "Tautkan Perangkat", color: "text-[#0369A1]" };
      }
      const phone = item.detail?.phone || item.botPhone || "";
      const subParts = [];
      if (phone) subParts.push(phone);
      if (item.detail?.reason) subParts.push(item.detail.reason);
      const subText = subParts.join(" · ");
      const dt = item.createdAt
        ? new Date(item.createdAt).toLocaleString("id-ID", {
            day: "2-digit",
            month: "short",
            hour: "2-digit",
            minute: "2-digit",
          })
        : "-";
      return `
        <div class="py-2.5 first:pt-1 last:pb-1 flex items-start justify-between gap-3">
          <div class="flex flex-col min-w-0">
            <span class="font-label text-[12.5px] font-semibold leading-tight ${meta.color}">${esc(meta.label)}</span>
            ${subText ? `<span class="font-mono text-[11px] text-light-on-surface-variant truncate mt-0.5">${esc(subText)}</span>` : ""}
          </div>
          <span class="font-body text-[11px] text-light-on-surface-variant tabular-nums whitespace-nowrap shrink-0">${esc(dt)}</span>
        </div>`;
    })
    .join(""));
}

async function loadWhatsAppStatus(initialStatus) {
  const isCurrentProfile = captureProfileView();
  if (state.currentSection === "channels") loadWaConnectionHistory().catch(() => {});
  syncWaLinkedLockUi();
  syncHomeEmptyState();
  const kv = $("#session-status-kv");
  const sess = getActiveSessionObj();
  const sessSt = String(sess?.status || "").toLowerCase();
  if (sess && (sessSt === "connected" || sessSt === "online") && !state.pairingSessionId) {
    hideWaQrBox();
  }

  if (!state.activeSessionId) {
    state.activeBotOwners = [];
    state.activeBotOwnersLoaded = false;
    syncPersonalWaView("view");
    updateOnboardingChecklist(0);
    if ($("#kpi-conn-status")) $("#kpi-conn-status").textContent = "Belum Aktif";
    if ($("#kpi-conn-pill")) $("#kpi-conn-pill").textContent = "Offline";
    if ($("#kpi-conn-phone")) $("#kpi-conn-phone").textContent = "Tambahkan perangkat pertama Anda";
    if ($("#kpi-groups-ratio")) $("#kpi-groups-ratio").textContent = "0 / 2";
    if ($("#kpi-plan-label")) $("#kpi-plan-label").textContent = "Paket Free";
    if ($("#kpi-plan-badge")) $("#kpi-plan-badge").textContent = "FREE";
    if ($("#kpi-active-users")) $("#kpi-active-users").textContent = "0";
    if ($("#kpi-msg-total-pill")) $("#kpi-msg-total-pill").textContent = "0 pesan";
    if ($("#home-inbound-legend")) $("#home-inbound-legend").textContent = "Pesan Masuk: 0";
    if ($("#home-outbound-legend")) $("#home-outbound-legend").textContent = "Pesan Keluar: 0";
    sampleBotUptime(state.activeSessionId, 0, false);
    if ($("#kpi-runtime-mode")) $("#kpi-runtime-mode").textContent = "Awalan perintah (.) · Semua chat";
    if ($("#home-quota-text")) $("#home-quota-text").textContent = "0 / 2";
    if ($("#home-quota-bar")) $("#home-quota-bar").style.width = "0%";
    if (kv) {
      renderDashboardHtml(kv, kvCard(
        "Status Perangkat",
        "Belum ada perangkat tertaut. Masukkan nomor WhatsApp di panel sebelah kiri untuk menautkan.",
        "sm:col-span-2"
      ));
    }
    return;
  }

  const uptimeSessionId = state.activeSessionId;
  const res = initialStatus ?? await botAction("status", {}, { silent: true });
  if (!isCurrentProfile()) return;
  if (res.ok && res.policy) {
    state.activeBotOwners = extractPhonesFromJids(res.policy.owner_wa_jids);
    state.activeBotOwnersLoaded = true;
  }
  if (!res.ok) {
    if (hasRenderedDashboardView(kv)) return;
    const stInfo = formatBotStatus(sess?.status || "offline", isBotWaLinked(sess));
    const maxG = Number(sess?.maxGroups || 2);
    const planUp = (sess?.planCode || "free").toUpperCase();
    const offlinePhone = getSessionPhone(sess) || "Belum tertaut";
    if ($("#kpi-conn-status")) $("#kpi-conn-status").textContent = stInfo.label;
    if ($("#kpi-conn-pill")) {
      $("#kpi-conn-pill").textContent = stInfo.pill;
      $("#kpi-conn-pill").className =
        "inline-flex items-center px-2 py-0.5 rounded-full bg-light-surface-container text-light-on-surface-variant font-label text-label-sm";
    }
    if ($("#kpi-conn-phone")) $("#kpi-conn-phone").textContent = offlinePhone;
    if ($("#kpi-groups-ratio")) $("#kpi-groups-ratio").textContent = `0 / ${maxG}`;
    if ($("#kpi-plan-label")) $("#kpi-plan-label").textContent = `Paket ${planUp}`;
    if ($("#kpi-plan-badge")) $("#kpi-plan-badge").textContent = planUp;
    if ($("#home-quota-text")) $("#home-quota-text").textContent = `0 / ${maxG}`;
    if (kv) {
      renderDashboardHtml(kv, kvCard("Status Koneksi", esc(stInfo.label)) +
        kvCard("Nomor WhatsApp", esc(offlinePhone)) +
        kvCard("Paket Aktif", `${esc(planUp)} (Maks ${maxG} grup)`) +
        kvCard("Keterangan", esc(res.error || "Menunggu koneksi layanan bot")));
    }
    return;
  }

  const hasWaJidField = Object.prototype.hasOwnProperty.call(res, "waJid");
  const linked = hasWaJidField ? Boolean(String(res.waJid || "").trim()) : isBotWaLinked(sess);
  if (sess && hasWaJidField) {
    const nextJid = String(res.waJid || "").trim();
    const nextPhone = linked ? String(res.phone || "").trim() : "";
    const nextStatus = res.status || (linked ? sess.status : "disconnected");
    if (sess.waJid !== nextJid || sess.phone !== nextPhone || sess.status !== nextStatus) {
      sess.waJid = nextJid;
      sess.phone = nextPhone;
      sess.status = nextStatus;
      updateHeaderSessionState();
      syncSessionControlButtons();
      syncWaLinkedLockUi();
    }
  }
  const stInfo = formatBotStatus(res.status || "offline", linked);
  const activeG = linked ? Number(res.activeGroups || 0) : 0;
  const activeUsers = linked ? Number(res.activeUsers || 0) : 0;
  const uptimeSec = linked ? Number(res.uptimeSec || 0) : 0;
  const maxG = Number(res.maxGroups || sess?.maxGroups || 2);
  const planUp = (res.planCode || sess?.planCode || "free").toUpperCase();
  const pct = Math.min(100, Math.round((activeG / Math.max(1, maxG)) * 100));

  updateOnboardingChecklist(activeG);
  if ($("#kpi-conn-status")) $("#kpi-conn-status").textContent = stInfo.label;
  if ($("#kpi-conn-pill")) {
    $("#kpi-conn-pill").textContent = stInfo.pill;
    $("#kpi-conn-pill").className = stInfo.isOnline
      ? "inline-flex items-center px-2 py-0.5 rounded-full bg-light-mint-container text-light-on-mint-container font-label text-label-sm"
      : "inline-flex items-center px-2 py-0.5 rounded-full bg-light-surface-container text-light-on-surface-variant font-label text-label-sm";
  }
  const resolvedPhone = linked ? (String(res.phone || "").trim() || getSessionPhone(sess) || "Belum tertaut") : "Belum ada nomor tertaut";
  if ($("#kpi-conn-phone")) $("#kpi-conn-phone").textContent = resolvedPhone;
  const quotaFull = activeG >= maxG && maxG > 0;
  if ($("#kpi-groups-ratio")) $("#kpi-groups-ratio").textContent = `${activeG} / ${maxG}`;
  if ($("#kpi-plan-label")) {
    $("#kpi-plan-label").textContent = quotaFull ? `Kuota penuh · ${planUp}` : `Paket ${planUp}`;
  }
  $("#home-quota-card")?.classList.toggle("is-full", quotaFull);
  $("#home-upgrade-btn")?.classList.toggle("is-alert", quotaFull);
  if ($("#kpi-plan-badge")) $("#kpi-plan-badge").textContent = planUp;
  if ($("#kpi-active-users")) $("#kpi-active-users").textContent = String(activeUsers);
  if (!linked) {
    if ($("#kpi-msg-total-pill")) $("#kpi-msg-total-pill").textContent = "0 pesan";
    if ($("#home-inbound-legend")) $("#home-inbound-legend").textContent = "Masuk: 0";
    if ($("#home-outbound-legend")) $("#home-outbound-legend").textContent = "Keluar: 0";
  }
  sampleBotUptime(uptimeSessionId, uptimeSec, linked && stInfo.isOnline);
  if ($("#kpi-runtime-mode")) {
    $("#kpi-runtime-mode").textContent = linked && stInfo.isOnline ? "Sedang berjalan" : "Tidak aktif";
  }
  if ($("#home-quota-text")) $("#home-quota-text").textContent = `${activeG} / ${maxG}`;
  if ($("#home-quota-bar")) $("#home-quota-bar").style.width = `${pct}%`;
  if ($("#home-maint-status")) $("#home-maint-status").textContent = res.maintenance ? "Maintenance" : "Normal";

  if (kv) {
    renderDashboardHtml(kv, kvCard("Status Koneksi", esc(stInfo.label)) +
      kvCard("Nomor WhatsApp", esc(resolvedPhone)) +
      kvCard("Lama Aktif", uptimeValueHtml()) +
      kvCard("Grup & Member", `${activeG}/${maxG} grup · ${activeUsers} member`) +
      kvCard("Awalan Perintah", `<code class="font-mono text-light-primary">${esc(res.prefix || ".")}</code> (${esc(res.scope || "semua")})`) +
      kvCard("Mode Operasi", res.maintenance ? "Perbaikan" : "Normal"));
  }
}

function stopQrCountdown() {
  if (state.qrTimer) {
    clearInterval(state.qrTimer);
    state.qrTimer = null;
  }
}

function startQrCountdown(seconds = 45) {
  stopQrCountdown();
  let secs = Number(seconds) || 45;
  const wrap = $("#qr-countdown-wrap");
  const pill = $("#qr-timer-pill");
  const update = () => {
    if (wrap) {
      renderDashboardHtml(wrap, secs > 0 ? `<strong id="qr-countdown">${secs}</strong> dtk` : `Kedaluwarsa`);
    }
    if (pill) {
      pill.className =
        secs <= 10
          ? "inline-flex items-center gap-1 h-6 px-2 rounded-full bg-light-error-container border border-light-error/30 font-label text-[11px] text-light-on-error-container tabular-nums shrink-0"
          : "inline-flex items-center gap-1 h-6 px-2 rounded-full bg-light-surface-container-low border border-light-outline-variant font-label text-[11px] text-light-on-surface-variant tabular-nums shrink-0";
    }
  };
  update();
  state.qrTimer = setInterval(() => {
    secs -= 1;
    update();
    if (secs <= 0) {
      stopQrCountdown();
      const qrBox = $("#qr-result");
      const refreshBtn = $("#btn-refresh-qr");
      const activeMode = $("#add-mode")?.value || "qr";
      if (qrBox && !qrBox.hidden && activeMode === "qr" && refreshBtn && !refreshBtn.disabled) {
        if (wrap) wrap.textContent = "Memuat ulang...";
        refreshBtn.click();
      }
    }
  }, 1000);
}

function hideWaQrBox() {
  stopQrCountdown();
  if ($("#qr-result")) $("#qr-result").hidden = true;
  if ($("#qr-image")) $("#qr-image").src = "";
  if ($("#pairing-result")) $("#pairing-result").hidden = true;
}

function showWaConnectedBox() {
  hideWaQrBox();
}

function syncWaStageMode(mode) {
  const isQr = mode !== "pairing";
  const phoneGroup = $("#add-phone-group");
  const ownerGroup = $("#add-owner-group");
  const phoneInput = $("#add-phone");
  if (phoneGroup) {
    phoneGroup.hidden = isQr;
    phoneGroup.classList.toggle("hidden", isQr);
  }
  if (ownerGroup) {
    ownerGroup.classList.toggle("col-span-2", isQr);
  }
  if (phoneInput) {
    phoneInput.required = !isQr;
    if (!isQr) setTimeout(() => phoneInput.focus(), 0);
  }
  if ($("#wa-stage-placeholder-icon")) {
    renderDashboardHtml(
      $("#wa-stage-placeholder-icon"),
      isQr
        ? `<svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><path d="M14 14h3v3h-3zM20 14v3M14 20h6"/></svg>`
        : `<svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="4" y="6" width="16" height="12" rx="2"/><path d="M8 12h.01M12 12h.01M16 12h.01"/></svg>`
    );
  }
  if ($("#wa-stage-placeholder-title")) $("#wa-stage-placeholder-title").textContent = isQr ? "QR Code" : "Pairing Code";
  if ($("#wa-stage-placeholder-desc")) {
    $("#wa-stage-placeholder-desc").textContent = isQr
      ? "Klik Tampilkan QR Code, lalu scan dari WhatsApp. Nomor terdeteksi otomatis."
      : "Masukkan nomor WhatsApp bot, lalu klik Buat Kode Tautan.";
  }
}

function renderPairingCodeTiles(raw, loading = false) {
  const el = $("#pairing-code-text");
  if (!el) return;
  if (loading) {
    el.dataset.code = "";
    renderDashboardHtml(el, `<span class="wa-pair-tile is-loading">0</span>`.repeat(4) +
      `<span class="wa-pair-sep">-</span>` +
      `<span class="wa-pair-tile is-loading">0</span>`.repeat(4));
    return;
  }
  const clean = String(raw || "").trim().toUpperCase().replace(/[^A-Z0-9]/g, "");
  el.dataset.code = clean;
  if (!clean) {
    renderDashboardHtml(el, `<span class="font-body text-body-md text-light-on-surface-variant">Kode belum tersedia</span>`);
    return;
  }
  const chars = clean.split("");
  const parts = [];
  chars.forEach((ch, idx) => {
    if (chars.length === 8 && idx === 4) {
      parts.push(`<span class="wa-pair-sep">-</span>`);
    }
    parts.push(`<span class="wa-pair-tile">${esc(ch)}</span>`);
  });
  renderDashboardHtml(el, parts.join(""));
}

function startPairingCountdown(seconds = 120) {
  clearInterval(state.pairingTimer);
  let secs = Number(seconds) || 120;
  const el = $("#pairing-countdown");
  const pill = $("#pairing-timer-pill");
  const render = () => {
    if (el) el.textContent = String(Math.max(0, secs));
    if (pill) {
      pill.className =
        secs <= 20
          ? "inline-flex items-center gap-1 h-6 px-2.5 rounded-full bg-light-error-container border border-light-error/30 font-label text-[11px] text-light-on-error-container tabular-nums shrink-0"
          : "inline-flex items-center gap-1 h-6 px-2.5 rounded-full bg-[#F2F8F3] border border-[#CFE2D2] font-label text-[11px] text-light-primary tabular-nums shrink-0";
    }
  };
  render();
  state.pairingTimer = setInterval(() => {
    secs -= 1;
    render();
    if (secs <= 0) clearInterval(state.pairingTimer);
  }, 1000);
}

function bindWhatsapp() {
  // Modul 1: Toggle QR vs Pairing & Add Number

  syncWaStageMode($("#add-mode")?.value || "qr");

  on("[data-wa-mode]", "click", (_e, pill) => {
      const mode = pill.dataset.waMode;
      if ($("#add-mode")) $("#add-mode").value = mode;
      $$("[data-wa-mode]").forEach((p) => {
        const act = p === pill;
        p.classList.toggle("is-active", act);
        p.classList.toggle("bg-light-surface-container-lowest", act);
        p.classList.toggle("text-light-primary", act);
        p.classList.toggle("shadow-sm", act);
        p.classList.toggle("text-light-on-surface-variant", !act);
      });
      if ($("#btn-add-number-submit")) {
        $("#btn-add-number-submit").textContent = mode === "qr" ? "Tampilkan QR Code" : "Buat Kode Tautan";
      }
      syncWaStageMode(mode);
      if ($("#qr-result")) $("#qr-result").hidden = true;
      if ($("#pairing-result")) $("#pairing-result").hidden = true;
    });

  async function copyTextWithFallback(text) {
    if (!text) return false;
    if (navigator.clipboard?.writeText) {
      try {
        await navigator.clipboard.writeText(text);
        return true;
      } catch {}
    }
    try {
      const ta = document.createElement("textarea");
      ta.value = text;
      ta.setAttribute("readonly", "");
      ta.style.position = "fixed";
      ta.style.opacity = "0";
      document.body.appendChild(ta);
      ta.select();
      const ok = document.execCommand("copy");
      document.body.removeChild(ta);
      return ok;
    } catch {
      return false;
    }
  }

  async function requestWaConnect() {
    const activeSess = getActiveSessionObj();
    if (isBotWaLinked(activeSess)) {
      const linkedPhone = getSessionPhone(activeSess) || "WhatsApp";
      showToast(`Profil ini sudah terhubung (${linkedPhone}). Hapus sesi terlebih dahulu untuk mengganti nomor.`, true);
      syncWaLinkedLockUi();
      return;
    }
    const mode = $("#add-mode")?.value || "qr";
    const rawPhone = $("#add-phone")?.value.trim() || "";
    const phone =
      mode === "pairing"
        ? rawPhone || state.lastQrPhone || getSessionPhone(getActiveSessionObj()) || ""
        : "";
    const ownerPhone = $("#add-owner-phone")?.value.trim() || "";
    const btn = $("#btn-add-number-submit");
    const refreshBtn = $("#btn-refresh-qr");
    const refreshPairingBtn = $("#btn-refresh-pairing");
    if (mode === "pairing" && !phone) {
      showToast("Masukkan nomor WhatsApp bot terlebih dahulu.", true);
      $("#add-phone")?.focus();
      return;
    }
    if (phone) state.lastQrPhone = phone;
    if (btn) {
      btn.disabled = true;
      btn.textContent = mode === "qr" ? "Menyiapkan QR Code..." : "Meminta kode...";
    }
    if (refreshBtn) refreshBtn.disabled = true;
    if (refreshPairingBtn) refreshPairingBtn.disabled = true;
    if (mode === "pairing") {
      if ($("#qr-result")) $("#qr-result").hidden = true;
      if ($("#pairing-phone")) $("#pairing-phone").textContent = phone;
      renderPairingCodeTiles("", true);
      if ($("#pairing-result")) $("#pairing-result").hidden = false;
    }
    try {
      const { data } = await apiFetch("/api/bot/sessions/add", {
        method: "POST",
        body: JSON.stringify({ sessionId: state.activeSessionId || "", phone, ownerPhone, mode }),
      });
      if (!data.ok) {
        hideWaQrBox();
        showToast(data.error || "Gagal menautkan nomor WA.", true);
        return;
      }

      if (data.alreadyConnected) {
        state.pairingSessionId = "";
        showWaConnectedBox();
        showToast(data.message || "Nomor ini sudah terhubung!");
      } else if (mode === "qr") {
        state.pairingSessionId = data.sessionId || "";
        if ($("#pairing-result")) $("#pairing-result").hidden = true;
        if ($("#qr-phone")) $("#qr-phone").textContent = data.phone || "Deteksi otomatis";
        if (data.pngBase64 && $("#qr-image")) {
          $("#qr-image").src = `data:image/png;base64,${data.pngBase64}`;
          if ($("#qr-result")) $("#qr-result").hidden = false;
          startQrCountdown(45);
          showToast("QR Code siap! Silakan scan dari WhatsApp Anda.");
        } else {
          if ($("#qr-result")) $("#qr-result").hidden = false;
          showToast("Menyiapkan QR Code dari server WhatsApp...");
        }
      } else {
        state.pairingSessionId = data.sessionId || "";
        if ($("#qr-result")) $("#qr-result").hidden = true;
        if ($("#pairing-phone")) $("#pairing-phone").textContent = data.phone || phone || "-";
        if (data.code) {
          renderPairingCodeTiles(data.code);
          if ($("#pairing-result")) $("#pairing-result").hidden = false;
          startPairingCountdown(120);
          showToast("Pairing Code berhasil dibuat!");
        } else {
          renderPairingCodeTiles("", true);
          if ($("#pairing-result")) $("#pairing-result").hidden = false;
          showToast("Menunggu Pairing Code dari WhatsApp...", true);
        }
      }

      await refreshSessions(data.sessionId || data.phone);
      loadWhatsAppStatus();
    } finally {
      if (btn) {
        btn.disabled = false;
        btn.textContent = mode === "qr" ? "Tampilkan QR Code" : "Buat Kode Tautan";
      }
      if (refreshBtn) refreshBtn.disabled = false;
      if (refreshPairingBtn) refreshPairingBtn.disabled = false;
    }
  }

  on("#form-add-number", "submit", async (e, _el) => {
    e.preventDefault();
    await requestWaConnect();
  });

  on("#btn-refresh-qr", "click", async (_e, _el) => {
    if ($("#add-mode")) $("#add-mode").value = "qr";
    await requestWaConnect();
  });

  on("#btn-refresh-pairing", "click", async (_e, _el) => {
    if ($("#add-mode")) $("#add-mode").value = "pairing";
    await requestWaConnect();
  });

  on("#btn-refresh-conn-history", "click", () => loadWaConnectionHistory());

  on("#btn-copy-pairing", "click", async (_e, _el) => {
    const cleanCode = ($("#pairing-code-text")?.dataset?.code || "").trim();
    if (!cleanCode) {
      showToast("Kode belum tersedia untuk disalin.", true);
      return;
    }
    const copied = await copyTextWithFallback(cleanCode);
    if (!copied) {
      showToast("Gagal menyalin otomatis. Silakan salin manual dari kotak kode.", true);
      return;
    }
    const icon = $("#btn-copy-pairing-icon");
    const label = $("#btn-copy-pairing-label");
    if (icon) icon.textContent = "check";
    if (label) label.textContent = "Tersalin!";
    setTimeout(() => {
      if (icon) icon.textContent = "content_copy";
      if (label) label.textContent = "Salin Kode";
    }, 1800);
    const formatted = cleanCode.length === 8 ? `${cleanCode.slice(0, 4)}-${cleanCode.slice(4)}` : cleanCode;
    showToast(`Pairing Code ${formatted} disalin!`);
  });

  const sessionCtrlQueue = new Map();
  let sessionCtrlRefreshTimer = null;
  document.addEventListener("click", (e) => {
    const btn = e.target.closest("[data-session-ctrl]");
    if (!btn) return;
    const sess = getActiveSessionObj();
    if (!state.activeSessionId || !isBotWaLinked(sess)) {
      const botLabel = sess?.label || "Bot WhatsApp";
      showToast(
        !state.activeSessionId
          ? "Pilih profil bot terlebih dahulu."
          : `Nomor WhatsApp untuk profil "${botLabel}" belum dikaitkan dengan sistem.`,
        true
      );
      return;
    }
    const action = btn.dataset.sessionCtrl;
    const targetBotId = state.activeSessionId;
    const botName = sess?.label || "Bot WhatsApp";
    const nextMode =
      action === "stop_session" ? "paused" : action === "restart_session" ? "restarting" : "active";

    // Instant optimistic feedback + clear any queued background refresh.
    setPendingSessionControl(targetBotId, nextMode);
    clearTimeout(sessionCtrlRefreshTimer);

    const existing = sessionCtrlQueue.get(targetBotId);
    const job = { action, botName, nextMode };
    if (existing) {
      existing.next = job;
      return;
    }

    const runner = { next: job };
    sessionCtrlQueue.set(targetBotId, runner);
    void (async () => {
      let lastOk = false;
      let lastJob = null;
      try {
        while (runner.next) {
          const current = runner.next;
          runner.next = null;
          lastJob = current;
          const res = await botAction(current.action, { phone: targetBotId }, { sessionId: targetBotId, silent: true })
            .catch(() => ({ ok: false, error: "Koneksi terputus." }));
          // If the user clicked again while this request was in flight, immediately send the latest one.
          if (runner.next) continue;
          lastOk = Boolean(res.ok);
          if (!res.ok) {
            clearPendingSessionControl(targetBotId);
            if (targetBotId === state.activeSessionId) {
              syncSessionControlButtons();
              showToast(res.error?.message || res.error || "Perintah gagal dikirim.", true);
            }
          }
        }
        if (lastOk && lastJob && targetBotId === state.activeSessionId) {
          const actionLabels = {
            start_session: "Start",
            stop_session: "Jeda",
            restart_session: "Restart",
          };
          showToast(`Perintah ${actionLabels[lastJob.action] || lastJob.action} untuk profil "${lastJob.botName}" berhasil dikirim.`);
          clearTimeout(sessionCtrlRefreshTimer);
          sessionCtrlRefreshTimer = setTimeout(() => {
            if (targetBotId !== state.activeSessionId) return;
            refreshSessions(targetBotId);
            loadWhatsAppStatus();
          }, 400);
        }
      } finally {
        sessionCtrlQueue.delete(targetBotId);
      }
    })();
  });

  const permanentChk = $("#chk-remove-session-permanent");
  const syncRemoveSessionUi = () => {
    const isPerm = Boolean(permanentChk?.checked);
    if ($("#btn-remove-session-label")) {
      $("#btn-remove-session-label").textContent = isPerm ? "Hapus Permanen" : "Hapus Sesi";
    }
    if ($("#remove-session-desc")) {
      $("#remove-session-desc").textContent = isPerm
        ? "Menghapus seluruh data sesi WhatsApp (nomor & kredensial login) dari database secara permanen. Profil bot tetap tersimpan."
        : "Memutuskan tautan WA saat ini. Profil bot & pengaturan tetap tersimpan.";
    }
  };
  permanentChk?.addEventListener("change", syncRemoveSessionUi);

  on("#btn-remove-session", "click", async (_e, _el) => {
    if (!state.activeSessionId) {
      showToast("Pilih profil bot terlebih dahulu.", true);
      return;
    }
    const sess = getActiveSessionObj();
    const label = sess?.label || state.activeSessionId;
    const isPermanent = Boolean(permanentChk?.checked);
    const ok = await confirmAction(
      isPermanent
        ? {
            title: "Hapus Permanen Sesi WhatsApp?",
            message: `Seluruh data sesi WhatsApp (nomor & kredensial login) untuk profil "${label}" akan dihapus permanen dari database. Profil bot & pengaturannya tetap tersimpan.`,
            confirmText: "Hapus Permanen",
            danger: true,
          }
        : {
            title: "Hapus Sesi Login WhatsApp?",
            message: `Sesi login WhatsApp untuk profil "${label}" akan diputus. Profil bot tetap tersimpan dan bisa ditautkan ulang kapan saja.`,
            confirmText: "Hapus Sesi",
            danger: true,
          }
    );
    if (!ok) return;

    const res = await botAction("logout", { phone: state.activeSessionId, permanent: isPermanent });
    if (res.ok) {
      if (isPermanent && permanentChk) {
        permanentChk.checked = false;
        syncRemoveSessionUi();
      }
      hideWaQrBox();
      state.pairingSessionId = "";
      state.lastQrPhone = "";
      state.knownGroups = [];
      showToast(
        isPermanent
          ? "Sesi WhatsApp dihapus permanen dari database. Profil bot tetap tersimpan."
          : "Sesi login WhatsApp dihapus. Profil bot tetap tersimpan."
      );
      await refreshSessions(state.activeSessionId);
      loadWhatsAppStatus();
    }
  });

  async function saveOwnerWaPhone(phoneVal, action = "add", editTarget = "") {
    const personalWaPhone = String(phoneVal || "").trim();
    if (!personalWaPhone) {
      showToast("Masukkan nomor WA terlebih dahulu.", true);
      return false;
    }
    if (!state.activeSessionId) {
      showToast("Pilih atau tambahkan profil bot terlebih dahulu.", true);
      return false;
    }

    if (action === "edit" && editTarget) {
      const addRes = await botAction("allow_wa", { phone: personalWaPhone, asOwner: true });
      if (!addRes.ok) {
        showToast(addRes.error || "Gagal menyimpan nomor WA pemilik.", true);
        return false;
      }
      const rmRes = await botAction("unallow_wa", { phone: editTarget });
      if (!rmRes.ok) {
        showToast(rmRes.error || "Gagal menghapus nomor lama.", true);
        return false;
      }
      state.activeBotOwners = extractPhonesFromJids(rmRes.policy?.owner_wa_jids);
    } else if (action === "remove") {
      const phones = getPersonalWaPhonesList();
      if (phones.length <= 1) {
        showToast("Minimal satu nomor WA pengelola harus tersimpan pada bot ini.", true);
        return false;
      }
      const rmRes = await botAction("unallow_wa", { phone: personalWaPhone });
      if (!rmRes.ok) {
        showToast(rmRes.error || "Gagal menghapus nomor WA pemilik.", true);
        return false;
      }
      state.activeBotOwners = extractPhonesFromJids(rmRes.policy?.owner_wa_jids);
    } else {
      const addRes = await botAction("allow_wa", { phone: personalWaPhone, asOwner: true });
      if (!addRes.ok) {
        showToast(addRes.error || "Gagal menyimpan nomor WA pemilik.", true);
        return false;
      }
      state.activeBotOwners = extractPhonesFromJids(addRes.policy?.owner_wa_jids);
    }

    state.activeBotOwnersLoaded = true;
    if ($("#personal-wa-input")) $("#personal-wa-input").value = "";
    if ($("#banner-owner-wa-input")) $("#banner-owner-wa-input").value = "";
    syncPersonalWaView("view");
    updateOwnerWaGuardUi();
    updateOnboardingChecklist();
    showToast(
      action === "add"
        ? "Nomor WA Pemilik berhasil ditambahkan ke bot ini."
        : action === "remove"
          ? "Nomor WA Pemilik berhasil dihapus dari bot ini."
          : "Nomor WA Pemilik berhasil diperbarui."
    );
    return true;
  }

  on("#btn-personal-wa-add", "click", (_e, _el) => {
    if ($("#personal-wa-input")) $("#personal-wa-input").value = "";
    syncPersonalWaView("add");
    $("#personal-wa-input")?.focus();
  });

  on("#btn-personal-wa-cancel", "click", (_e, _el) => {
    if ($("#personal-wa-input")) $("#personal-wa-input").value = "";
    syncPersonalWaView("view");
  });

  on("#personal-wa-list", "click", async (e, _el) => {
    const editBtn = e.target.closest("[data-edit-owner-phone]");
    if (editBtn) {
      const targetPhone = editBtn.getAttribute("data-edit-owner-phone") || "";
      syncPersonalWaView("edit", targetPhone);
      $("#personal-wa-inline-input")?.focus();
      return;
    }
    const saveInlineBtn = e.target.closest("[data-save-inline-owner]");
    if (saveInlineBtn) {
      const targetPhone = saveInlineBtn.getAttribute("data-save-inline-owner") || "";
      await saveOwnerWaPhone($("#personal-wa-inline-input")?.value, "edit", targetPhone);
      return;
    }
    if (e.target.closest("[data-cancel-inline-owner]")) {
      syncPersonalWaView("view");
      return;
    }
    const rmBtn = e.target.closest("[data-remove-owner-phone]");
    if (!rmBtn) return;
    const phone = rmBtn.getAttribute("data-remove-owner-phone") || "";
    if (!phone) return;
    await saveOwnerWaPhone(phone, "remove");
  });

  on("#personal-wa-list", "keydown", async (e, _el) => {
    if (e.target?.id !== "personal-wa-inline-input") return;
    if (e.key === "Enter") {
      e.preventDefault();
      const saveBtn = $("#personal-wa-list")?.querySelector("[data-save-inline-owner]");
      const targetPhone = saveBtn?.getAttribute("data-save-inline-owner") || "";
      if (targetPhone) await saveOwnerWaPhone(e.target.value, "edit", targetPhone);
    } else if (e.key === "Escape") {
      syncPersonalWaView("view");
    }
  });

  on("#form-personal-wa", "submit", async (e, _el) => {
    e.preventDefault();
    const action = $("#personal-wa-action")?.value || "add";
    const editTarget = $("#personal-wa-edit-target")?.value || "";
    await saveOwnerWaPhone($("#personal-wa-input")?.value, action, editTarget);
  });

  on("#form-banner-owner-wa", "submit", async (e, _el) => {
    e.preventDefault();
    await saveOwnerWaPhone($("#banner-owner-wa-input")?.value);
  });

  document.addEventListener("click", (e) => {
    if (!e.target.closest("#btn-dismiss-onboarding")) return;
    try { localStorage.setItem("pibot_hide_onboarding", "1"); } catch {}
    if ($("#onboarding-steps-card")) $("#onboarding-steps-card").hidden = true;
  });

  // Account Profile Form (Update Name)
  on("#form-account-profile", "submit", async (e, _el) => {
    e.preventDefault();
    const name = $("#acc-name")?.value.trim() || "";
    const { data } = await apiFetch("/api/auth/profile", {
      method: "PATCH",
      body: JSON.stringify({ name }),
    });
    if (!data.ok) {
      showToast(data.error || "Gagal memperbarui profil.", true);
      return;
    }
    state.user = data.user;
    if ($("#user-display-name")) $("#user-display-name").textContent = state.user.name;
    if ($("#user-avatar-letter")) $("#user-avatar-letter").textContent = (state.user.name || "A").slice(0, 1).toUpperCase();
    loadAccountSection();
    showToast("Nama profil berhasil disimpan.");
  });
}

export { syncWaStageMode, bindWhatsapp, getPersonalWaPhonesList, hideWaQrBox, loadWhatsAppStatus, renderPairingCodeTiles, showWaConnectedBox, startPairingCountdown, startQrCountdown };
