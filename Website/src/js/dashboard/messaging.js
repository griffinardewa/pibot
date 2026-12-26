import { $, $$, confirmAction, esc, fmtDate, hasRenderedDashboardView, kvCard, on, setInputIfNotFocused, showToast } from "./ui.js";
import { apiFetch, botAction, captureProfileView } from "./api.js";
import { renderDashboardHtml } from "./render.js";
import { chooseOption } from "./switches.js";
import { state } from "./state.js";
import { renderSseFeed } from "./realtime.js";

function formatQueueTarget(raw) {
  const s = String(raw || "").trim();
  if (!s) return { label: "-", kind: "" };
  if (s.endsWith("@g.us")) return { label: s.replace(/@g\.us$/i, ""), kind: "Grup" };
  if (s.endsWith("@s.whatsapp.net")) return { label: "+" + s.replace(/@s\.whatsapp\.net$/i, ""), kind: "Pribadi" };
  if (s.endsWith("@lid")) return { label: s.replace(/@lid$/i, ""), kind: "Kontak" };
  return { label: s, kind: "" };
}

const messageStatus = {
  queued: "Menunggu", sending: "Mengirim", retrying: "Menunggu ulang", sent: "Terkirim",
  delivered: "Diterima", read: "Dibaca", failed: "Gagal", unknown: "Belum terkonfirmasi", canceled: "Dibatalkan",
};

async function loadMessages() {
  const tbody = $("#messages-tbody");
  const sessionId = state.activeSessionId;
  if (!tbody || !sessionId) return;
  const current = captureProfileView();
  const { data } = await apiFetch(`/api/bots/${encodeURIComponent(sessionId)}/messages?limit=50`);
  if (!current()) return;
  if (!data.ok) {
    renderDashboardHtml(tbody, `<tr><td colspan="4" class="um-empty">${esc(data.error?.message || data.error || "Riwayat belum tersedia.")}</td></tr>`);
    return;
  }
  const rows = (data.items || []).map(item => `<tr class="um-row"><td>${esc(formatQueueTarget(item.target).label)}</td><td class="um-muted">${esc(item.text || `[${item.type}]`)}</td><td>${esc(messageStatus[item.status] || item.status)}${item.error ? `<div class="um-muted">${esc(item.error)}</div>` : ""}</td><td class="um-muted">${esc(fmtDate(item.createdAt))}</td></tr>`).join("");
  renderDashboardHtml(tbody, rows || '<tr><td colspan="4" class="um-empty">Belum ada riwayat pesan.</td></tr>');
}

function renderQueueView(qRes, abRes) {
  if (!qRes || !qRes.ok) {
    const errMsg = qRes?.error || "Gagal memuat status antrean pesan keluar.";
    return `
      <div class="flex items-start gap-2.5 p-3 rounded-lg bg-light-warning-container/60 border border-light-outline-variant text-light-on-warning-container">
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="shrink-0 mt-0.5" aria-hidden="true"><circle cx="12" cy="12" r="10"/><line x1="12" y1="8" x2="12" y2="12"/><line x1="12" y1="16" x2="12.01" y2="16"/></svg>
        <div class="flex flex-col gap-0.5">
          <strong class="font-label text-[12.5px]">Status antrean belum dapat dimuat</strong>
          <span class="font-body text-[12px] opacity-85">${esc(errMsg)}</span>
        </div>
      </div>`;
  }

  const rawItems =
    (Array.isArray(qRes.items) && qRes.items) ||
    (Array.isArray(qRes.queue) && qRes.queue) ||
    (Array.isArray(qRes.jobs) && qRes.jobs) ||
    (Array.isArray(qRes.messages) && qRes.messages) ||
    (Array.isArray(qRes.pendingItems) && qRes.pendingItems) ||
    [];

  const paused = Boolean(qRes.paused ?? abRes?.paused ?? false);
  const pendingCount = Number(
    qRes.pending ?? qRes.pendingQueue ?? qRes.size ?? qRes.length ?? qRes.count ?? rawItems.length ?? abRes?.pendingQueue ?? 0
  );
  const processing = Boolean(qRes.processing ?? qRes.isProcessing ?? qRes.running ?? false);
  const outboundPerMin = Number(qRes.recentOutboundPerMinute ?? qRes.outboundPerMinute ?? abRes?.recentOutboundPerMinute ?? 0);
  const rateLimit = Number(qRes.effectiveRateLimit ?? qRes.rateLimitPerMinute ?? abRes?.effectiveRateLimit ?? abRes?.rateLimitPerMinute ?? 0);
  const minMs = Number(qRes.minIntervalMs ?? abRes?.minIntervalMs ?? 0);
  const maxMs = Number(qRes.maxIntervalMs ?? abRes?.maxIntervalMs ?? 0);

  let statusBadge = "";
  let emptyIcon = `<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="text-light-primary shrink-0" aria-hidden="true"><circle cx="12" cy="12" r="10"/><path d="m9 12 2 2 4-4"/></svg>`;
  if (paused) {
    statusBadge = `<span class="badge badge-amber"><span class="badge-dot"></span>Dijeda</span>`;
    emptyIcon = `<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="text-amber-600 shrink-0" aria-hidden="true"><circle cx="12" cy="12" r="10"/><line x1="10" y1="15" x2="10" y2="9"/><line x1="14" y1="15" x2="14" y2="9"/></svg>`;
  } else if (pendingCount > 0 || processing) {
    statusBadge = `<span class="badge badge-sky"><span class="badge-dot"></span>Mengirim</span>`;
    emptyIcon = `<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="text-sky-600 shrink-0" aria-hidden="true"><circle cx="12" cy="12" r="10"/><polyline points="12 6 12 12 16 14"/></svg>`;
  } else if (Number(qRes.totalFailed || 0) || Number(qRes.totalUnknown || 0)) {
    statusBadge = `<span class="badge badge-amber">Perlu ditinjau</span>`;
  }

  const statCell = (label, value) => `
    <div class="msg-q-stat">
      <span class="msg-q-stat-label">${esc(label)}</span>
      <strong class="msg-q-stat-value tabular-nums">${esc(value)}</strong>
    </div>`;

  const metrics = [
    statCell("Antrean", `${pendingCount}`),
    statCell("Kecepatan", rateLimit ? `${outboundPerMin}/${rateLimit} /mnt` : `${outboundPerMin} /mnt`),
    statCell("Jeda", minMs && maxMs ? `${(minMs / 1000).toFixed(1)}–${(maxMs / 1000).toFixed(1)} dtk` : "-"),
  ];

  const extraStats = [];
  if (qRes.sent != null || qRes.totalSent != null) {
    extraStats.push(`Terkirim ${qRes.sent ?? qRes.totalSent}`);
  }
  if (qRes.failed != null || qRes.totalFailed != null) {
    extraStats.push(`Gagal ${qRes.failed ?? qRes.totalFailed}`);
  }
  if (qRes.totalUnknown) extraStats.push(`Belum pasti ${qRes.totalUnknown}`);
  if (qRes.nextSendInMs != null && Number(qRes.nextSendInMs) > 0) {
    extraStats.push(`Berikutnya ${(Number(qRes.nextSendInMs) / 1000).toFixed(1)} dtk`);
  }

  let listHtml = "";
  if (rawItems.length > 0) {
    const rowsHtml = rawItems
      .slice(0, 50)
      .map((item, idx) => {
        const message = typeof item.message === "object" && item.message ? item.message : item;
        const targetRaw = typeof item === "string" ? item : message.to || message.jid || message.chatJid || message.target || message.recipient || "-";
        const target = formatQueueTarget(targetRaw);
        const msgText =
          typeof item === "string"
            ? "-"
            : message.text || (typeof item.message === "string" ? item.message : "") || message.body || message.caption || message.preview || (message.mediaType ? `[Media: ${message.mediaType}]` : message.type ? `[${message.type}]` : "-");
        const st = String(item?.status || (paused ? "paused" : "queued")).toLowerCase();
        const stBadge =
          st === "sending" || st === "processing"
            ? `<span class="badge badge-sky">Mengirim</span>`
            : st === "failed" || st === "error" || st === "unknown"
            ? `<span class="badge badge-red">${esc(messageStatus[st] || "Gagal")}</span>`
            : st === "paused"
            ? `<span class="badge badge-amber">Dijeda</span>`
            : `<span class="badge badge-muted">Menunggu</span>`;
        const ts = message.createdAt || item?.queuedAt || item?.createdAt || item?.scheduledAt || item?.at || "";
        const action = item?.id && ["queued", "retrying", "failed"].includes(st) ? `<button type="button" class="um-link-btn" data-message-job="${esc(item.id)}" data-job-action="${st === "failed" ? "retry" : "cancel"}">${st === "failed" ? "Coba lagi" : "Batalkan"}</button>` : "";
        return `
          <tr>
            <td class="px-3 py-2 font-body text-[12px] text-light-on-surface-variant tabular-nums">${idx + 1}</td>
            <td class="px-3 py-2 font-body text-[12.5px] text-light-on-surface">
              <div class="flex items-center gap-1.5 flex-wrap">
                <span class="font-medium">${esc(item?.name || item?.subject || target.label)}</span>
                ${target.kind ? `<span class="badge badge-muted">${esc(target.kind)}</span>` : ""}
              </div>
            </td>
            <td class="px-3 py-2 font-body text-[12px] text-light-on-surface-variant max-w-[260px] truncate" title="${esc(msgText)}">${esc(msgText)}</td>
            <td class="px-3 py-2">${stBadge}${action ? `<div class="mt-0.5">${action}</div>` : ""}</td>
            <td class="px-3 py-2 font-body text-[12px] text-light-on-surface-variant whitespace-nowrap">${ts ? esc(fmtDate(ts)) : "-"}</td>
          </tr>`;
      })
      .join("");

    listHtml = `
      <div class="overflow-x-auto border border-light-outline-variant rounded-lg">
        <table class="w-full border-collapse text-left">
          <thead class="bg-light-surface-container-low border-b border-light-outline-variant">
            <tr>
              <th class="px-3 py-2 font-label text-[11px] text-light-on-surface-variant">#</th>
              <th class="px-3 py-2 font-label text-[11px] text-light-on-surface-variant">Tujuan</th>
              <th class="px-3 py-2 font-label text-[11px] text-light-on-surface-variant">Pesan</th>
              <th class="px-3 py-2 font-label text-[11px] text-light-on-surface-variant">Status</th>
              <th class="px-3 py-2 font-label text-[11px] text-light-on-surface-variant">Masuk</th>
            </tr>
          </thead>
          <tbody>${rowsHtml}</tbody>
        </table>
      </div>`;
  } else {
    listHtml = `
      <div class="msg-q-empty">
        ${emptyIcon}
        <span class="font-body text-[12px] text-light-on-surface-variant">${
          pendingCount > 0 ? `${pendingCount} pesan menunggu giliran.` : "Antrean kosong."
        }</span>
      </div>`;
  }

  const topRow = statusBadge || extraStats.length
    ? `<div class="flex flex-wrap items-center justify-between gap-2">
        ${statusBadge}
        ${extraStats.length ? `<span class="font-label text-[12px] text-light-on-surface-variant tabular-nums">${esc(extraStats.join(" · "))}</span>` : ""}
      </div>`
    : "";

  return `
    ${topRow}
    <div class="msg-q-stats">${metrics.join("")}</div>
    ${listHtml}`;
}

/* ==================== MODUL 7: ANTI-BAN & QUEUE ==================== */
async function loadQueue() {
  const isCurrentProfile = captureProfileView();
  const [abRes, qRes] = await Promise.all([
    botAction("antiban", {}, { silent: true }),
    botAction("queue", {}, { silent: true }),
  ]);
  if (!isCurrentProfile()) return;
  if (abRes.ok) {
    if ($("#queue-typing-enabled")) $("#queue-typing-enabled").checked = Boolean(abRes.typingEnabled);
    if ($("#antiban-kv")) {
      renderDashboardHtml($("#antiban-kv"), kvCard("Anti-Ban", abRes.enabled ? "AKTIF" : "NONAKTIF") +
        kvCard("Safe Mode", abRes.safeMode ? "KETAT (ON)" : "Normal") +
        kvCard("Jeda Min–Max", `${abRes.minIntervalMs}–${abRes.maxIntervalMs} ms`) +
        kvCard("Rate Limit", `${abRes.rateLimitPerMinute}/mnt (Efektif: ${abRes.effectiveRateLimit})`) +
        kvCard("Antrean Aktif", `${abRes.pendingQueue} (${abRes.paused ? "Dijeda" : "Berjalan"})`) +
        kvCard("Outbound/Menit", String(abRes.recentOutboundPerMinute || 0)));
    }
    setInputIfNotFocused($("#ab-min-ms"), abRes.minIntervalMs || 1500);
    setInputIfNotFocused($("#ab-max-ms"), abRes.maxIntervalMs || 3000);
    setInputIfNotFocused($("#ab-rate"), abRes.rateLimitPerMinute || 20);
    setInputIfNotFocused($("#logs-delay-min"), abRes.minIntervalMs || 1500);
    setInputIfNotFocused($("#logs-delay-max"), abRes.maxIntervalMs || 3000);
  }
  const isPaused = Boolean(qRes?.paused ?? abRes?.paused ?? false);
  if ($("#btn-logs-q-pause")) $("#btn-logs-q-pause").hidden = isPaused;
  if ($("#btn-logs-q-resume")) $("#btn-logs-q-resume").hidden = !isPaused;
  const qHtml = renderQueueView(qRes, abRes);
  if ($("#queue-output")) renderDashboardHtml($("#queue-output"), qHtml);
  if ($("#logs-queue-output")) renderDashboardHtml($("#logs-queue-output"), qHtml);
}

/* ==================== MODUL 8: SCHEDULES ==================== */
let scheduleItems = [];
let scheduleEditing = null;
async function loadSchedules() {
  const isCurrentProfile = captureProfileView();
  if (scheduleEditing && scheduleEditing.sessionId !== state.activeSessionId) { scheduleEditing = null; $("#form-schedule")?.reset(); if ($("#btn-schedule-submit")) $("#btn-schedule-submit").textContent = "Tambah"; if ($("#btn-schedule-cancel-edit")) $("#btn-schedule-cancel-edit").hidden = true; }
  const tbody = $("#schedules-tbody");
  if (!tbody) return;
  const res = await botAction("schedules", {}, { silent: true });
  if (!isCurrentProfile()) return;
  if (!res.ok) {
    if (hasRenderedDashboardView(tbody)) return;
    renderDashboardHtml(tbody, `<tr><td colspan="5" class="um-empty">${esc(res.error || "Gagal memuat jadwal.")}</td></tr>`);
    return;
  }
  scheduleItems = res.items || [];
  const runs = $("#schedule-runs-tbody");
  if (runs) {
    const { data } = await apiFetch(`/api/bots/${encodeURIComponent(state.activeSessionId)}/schedule-runs`);
    if (!isCurrentProfile()) return;
    renderDashboardHtml(runs, (data.items || []).map(item => `<tr class="um-row"><td class="um-muted">${esc(item.scheduleId.slice(0,8))}</td><td>${esc(fmtDate(item.occurrenceAt))}</td><td>${esc(messageStatus[item.status] || item.status)}</td><td class="um-muted">${esc(item.reason || "")}</td></tr>`).join("") || '<tr><td colspan="4" class="um-empty">Belum ada eksekusi.</td></tr>');
  }
  if (!res.items?.length) {
    renderDashboardHtml(tbody, `<tr><td colspan="5" class="um-empty">Belum ada jadwal aktif.</td></tr>`);
    return;
  }
  renderDashboardHtml(tbody, res.items
    .map(
      (s) => `
    <tr class="um-row">
      <td class="um-jid" title="${esc(s.id)}">${esc(s.id.slice(0, 8))}</td>
      <td class="um-name">${esc(s.display || s.chatJid)}</td>
      <td class="um-muted">${esc(s.text)}</td>
      <td class="um-muted">${esc(s.nextRunAtText)}<br>${esc(s.frequency || "once")} · ${esc(s.status || "active")}</td>
      <td class="text-right">${s.status !== "completed" ? `<button type="button" class="um-link-btn" data-schedule-action="edit" data-schedule-id="${esc(s.id)}">Edit</button> <button type="button" class="um-link-btn" data-schedule-action="${s.status === "paused" ? "resume" : "pause"}" data-schedule-id="${esc(s.id)}">${s.status === "paused" ? "Lanjut" : "Jeda"}</button> ` : ""}<button type="button" class="um-link-btn is-danger" data-del-sch="${esc(s.id)}">Hapus</button></td>
    </tr>`
    )
    .join(""));
}

const mediaTypeLabels = {
  image: "Gambar",
  video: "Video",
  audio: "Audio",
  document: "Dokumen",
};

function detectMediaTypeFromMime(mimeType) {
  const mime = String(mimeType || "").toLowerCase();
  if (mime.startsWith("image/")) return "image";
  if (mime.startsWith("video/")) return "video";
  if (mime.startsWith("audio/")) return "audio";
  return "document";
}

function detectMediaType(mimeType, fileName = "") {
  const byMime = detectMediaTypeFromMime(mimeType);
  if (byMime !== "document") return byMime;
  const ext = String(fileName || "").toLowerCase().split(".").pop();
  if (["jpg", "jpeg", "jfif", "png", "gif", "webp", "bmp", "svg", "heic", "heif"].includes(ext)) return "image";
  if (["mp4", "mov", "webm", "mkv", "avi", "3gp", "m4v"].includes(ext)) return "video";
  if (["mp3", "ogg", "oga", "wav", "m4a", "aac", "flac", "opus"].includes(ext)) return "audio";
  return "document";
}

const bcCounts = { users: null, groups: null, all: null };
let bcWhenMode = "now";
let bcPresetValue = "";

function formatDateTimeLocalWIB(date) {
  const parts = new Intl.DateTimeFormat("sv-SE", {
    timeZone: "Asia/Jakarta",
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  }).formatToParts(date);
  const get = (t) => parts.find((p) => p.type === t)?.value || "00";
  const hh = get("hour") === "24" ? "00" : get("hour");
  return `${get("year")}-${get("month")}-${get("day")}T${hh}:${get("minute")}`;
}

function presetToDateTimeLocal(preset) {
  const now = new Date();
  if (preset === "1h") return formatDateTimeLocalWIB(new Date(now.getTime() + 3600 * 1000));
  const m = /^besok\s+(\d{2}):(\d{2})$/i.exec(String(preset || "").trim());
  if (m) {
    const tomorrow = new Date(now.getTime() + 24 * 3600 * 1000);
    const dayStr = formatDateTimeLocalWIB(tomorrow).slice(0, 10);
    return `${dayStr}T${m[1]}:${m[2]}`;
  }
  return "";
}

function syncBroadcastSubmitLabel() {
  const btn = $("#btn-bc-submit");
  if (!btn) return;
  const targetType = $("#bc-target-type")?.value || "users";
  const count = bcCounts[targetType];
  if (bcWhenMode === "schedule") {
    btn.textContent = typeof count === "number" && count > 0 ? `Jadwalkan ke ${count} penerima` : "Jadwalkan broadcast";
    return;
  }
  btn.textContent = typeof count === "number" && count > 0 ? `Kirim ke ${count} penerima` : "Kirim broadcast";
}

function syncBroadcastMediaChip(file) {
  const chip = $("#bc-media-chip");
  const hint = $("#bc-media-hint");
  const label = $("#bc-media-name");
  if (!chip || !label) return;
  if (!file) {
    chip.hidden = true;
    if (hint) hint.hidden = false;
    label.textContent = "Pilih file dari perangkat";
    return;
  }
  const mb = file.size >= 1024 * 1024 ? `${(file.size / (1024 * 1024)).toFixed(1)} MB` : `${Math.max(1, Math.round(file.size / 1024))} KB`;
  label.textContent = `${file.name} · ${mb} · ${mediaTypeLabels[detectMediaType(file.type, file.name)]}`;
  chip.hidden = false;
  if (hint) hint.hidden = true;
}

async function loadBroadcastCounts() {
  const sessionId = state.activeSessionId;
  if (!sessionId || !$("[data-bc-count]")) return;
  const isCurrentProfile = captureProfileView();
  const types = ["users", "groups", "all"];
  await Promise.all(
    types.map(async (targetType) => {
      const res = await botAction("broadcast_preview", { targetType }, { sessionId, silent: true });
      if (!isCurrentProfile()) return;
      if (res.ok && typeof res.total === "number") {
        bcCounts[targetType] = res.total;
        const badge = $(`[data-bc-count="${targetType}"]`);
        if (badge) badge.textContent = String(res.total);
      }
    })
  );
  if (isCurrentProfile()) syncBroadcastSubmitLabel();
}

function bindMessaging() {
  on("#queue-typing-enabled", "change", async (_e, input) => {const res=await botAction("typing_toggle",{enabled:input.checked});if (!res.ok) input.checked=!input.checked;});
  const bindFileLabel = (inputSel, labelSel, showType = false) => {
    on(inputSel, "change", (_e, input) => {
      const label = $(labelSel);
      if (!label) return;
      const f = input.files?.[0];
      if (!f) {
        label.textContent = "Pilih file dari perangkat";
        label.classList.remove("has-file");
        return;
      }
      const mb = f.size >= 1024 * 1024 ? `${(f.size / (1024 * 1024)).toFixed(1)} MB` : `${Math.max(1, Math.round(f.size / 1024))} KB`;
      const typeLabel = showType ? ` · ${mediaTypeLabels[detectMediaType(f.type, f.name)]}` : "";
      label.textContent = `${f.name} · ${mb}${typeLabel}`;
      label.classList.add("has-file");
    });
  };
  bindFileLabel("#media-file", "#media-file-name", true);
  on("#bc-media", "change", (_e, input) => syncBroadcastMediaChip(input.files?.[0] || null));
  on("#bc-target-help-btn", "click", (e, btn) => {
    e.stopPropagation();
    const wrap = btn.closest("[data-bc-help]");
    if (!wrap) return;
    const open = wrap.classList.toggle("is-open");
    btn.setAttribute("aria-expanded", String(open));
  });
  document.addEventListener("click", (e) => {
    $$("[data-bc-help].is-open").forEach((wrap) => {
      if (!wrap.contains(e.target)) {
        wrap.classList.remove("is-open");
        wrap.querySelector("#bc-target-help-btn")?.setAttribute("aria-expanded", "false");
      }
    });
  });
  document.addEventListener("keydown", (e) => {
    if (e.key !== "Escape") return;
    $$("[data-bc-help].is-open").forEach((wrap) => {
      wrap.classList.remove("is-open");
      wrap.querySelector("#bc-target-help-btn")?.setAttribute("aria-expanded", "false");
    });
  });
  on("#bc-media-clear", "click", () => {
    const input = $("#bc-media");
    if (input) input.value = "";
    syncBroadcastMediaChip(null);
  });
  on("[data-bc-target]", "click", (_e, btn) => {
    const val = btn.dataset.bcTarget;
    if ($("#bc-target-type")) $("#bc-target-type").value = val;
    $$("[data-bc-target]").forEach((b) => {
      const active = b.dataset.bcTarget === val;
      b.classList.toggle("is-active", active);
      b.setAttribute("aria-checked", String(active));
    });
    syncBroadcastSubmitLabel();
  });
  on("[data-bc-when]", "click", (_e, btn) => {
    bcWhenMode = btn.dataset.bcWhen === "schedule" ? "schedule" : "now";
    $$("[data-bc-when]").forEach((b) => {
      const active = b.dataset.bcWhen === bcWhenMode;
      b.classList.toggle("is-active", active);
      b.setAttribute("aria-selected", String(active));
    });
    if ($("#bc-schedule-panel")) $("#bc-schedule-panel").hidden = bcWhenMode !== "schedule";
    if (bcWhenMode === "now") {
      bcPresetValue = "";
      if ($("#bc-time")) $("#bc-time").value = "";
      $$("[data-bc-preset]").forEach((c) => c.classList.remove("is-active"));
    }
    syncBroadcastSubmitLabel();
  });
  on("[data-bc-preset]", "click", (_e, chip) => {
    bcPresetValue = chip.dataset.bcPreset || "";
    $$("[data-bc-preset]").forEach((c) => c.classList.toggle("is-active", c === chip));
    const localVal = presetToDateTimeLocal(bcPresetValue);
    if ($("#bc-time") && localVal) $("#bc-time").value = localVal;
  });
  on("#bc-time", "input", () => {
    bcPresetValue = "";
    $$("[data-bc-preset]").forEach((c) => c.classList.remove("is-active"));
  });

  on("[data-msg-dir-tab]", "click", (_e, btn) => {
    const tab = btn.dataset.msgDirTab;
    $$("[data-msg-dir-tab]").forEach((b) => {
      const active = b.dataset.msgDirTab === tab;
      b.classList.toggle("is-active", active);
      b.setAttribute("aria-selected", String(active));
    });
    $$("[data-msg-dir-panel]").forEach((panel) => {
      panel.hidden = panel.dataset.msgDirPanel !== tab;
    });
    if (tab === "schedule") loadSchedules();
  });

  // Modul 7: Anti-Ban & Queue (both in Settings & Logs section)
  on("#btn-ab-on, #btn-ab-off, #btn-safe-on, #btn-safe-off", "click", (_e, button) => {
    const enabled = button.id.endsWith("-on");
    const safe = button.id.startsWith("btn-safe");
    const action = safe ? "safemode" : "antiban_toggle";
    chooseOption(action, action, { enabled }, res => {
      if (!res.ok) return;
      showToast((safe ? "Safe Mode" : "Anti-Ban") + (enabled ? " diaktifkan." : " dinonaktifkan."));
      loadQueue();
    });
  });
  on("#form-delay", "submit", async (e, _el) => {
    e.preventDefault();
    const res = await botAction("setdelay", { minMs: Number($("#ab-min-ms")?.value), maxMs: Number($("#ab-max-ms")?.value) });
    if (res.ok) { showToast("Rentang jeda diperbarui."); loadQueue(); }
  });
  on("#form-ratelimit", "submit", async (e, _el) => {
    e.preventDefault();
    const res = await botAction("ratelimit", { rate: Number($("#ab-rate")?.value) });
    if (res.ok) { showToast("Rate limit diperbarui."); loadQueue(); }
  });
  on("#btn-q-refresh", "click", () => loadQueue());
  on("#btn-q-pause", "click", async (_e, _el) => {
    const res = await botAction("pausequeue", {});
    if (res.ok) { showToast("Antrean dijeda."); loadQueue(); }
  });
  on("#btn-q-resume", "click", async (_e, _el) => {
    const res = await botAction("resumequeue", {});
    if (res.ok) { showToast("Antrean dilanjutkan."); loadQueue(); }
  });
  on("#btn-q-clear", "click", async (_e, _el) => {
    if (!(await confirmAction({ title: "Bersihkan Antrean?", message: "Bersihkan semua pesan dalam antrean?", confirmText: "Bersihkan", danger: true }))) return;
    const res = await botAction("clearqueue", {});
    if (res.ok) { showToast(`${res.canceled ?? res.cleared ?? 0} pesan dibersihkan.`); loadQueue(); }
  });

  // Logs & Queue Controls
  on("#btn-logs-save-delay", "click", async (_e, _el) => {
    const minMs = Number($("#logs-delay-min")?.value || 1500);
    const maxMs = Number($("#logs-delay-max")?.value || 3000);
    const res = await botAction("setdelay", { minMs, maxMs });
    if (res.ok) { showToast("Aturan jeda rate limiter disimpan."); loadQueue(); }
  });
  on("#btn-logs-flush-queue", "click", async (_e, _el) => {
    if (!(await confirmAction({ title: "Bersihkan Antrean?", message: "Bersihkan semua pesan dalam antrean?", confirmText: "Bersihkan", danger: true }))) return;
    const res = await botAction("clearqueue", {});
    if (res.ok) { showToast(`${res.canceled ?? res.cleared ?? 0} pesan dibersihkan.`); loadQueue(); }
  });
  on("#btn-logs-q-pause", "click", async (_e, _el) => {
    const res = await botAction("pausequeue", {});
    if (res.ok) { showToast("Antrean dijeda."); loadQueue(); }
  });
  on("#btn-logs-q-resume", "click", async (_e, _el) => {
    const res = await botAction("resumequeue", {});
    if (res.ok) { showToast("Antrean dilanjutkan."); loadQueue(); }
  });

  on("#btn-pause-stream", "click", (e, _el) => {
    state.streamPaused = !state.streamPaused;
    renderDashboardHtml(_el, state.streamPaused
      ? `<span class="material-symbols-outlined text-[15px]" aria-hidden="true">play_arrow</span><span>Lanjutkan</span>`
      : `<span class="material-symbols-outlined text-[15px]" aria-hidden="true">pause</span><span>Jeda Stream</span>`);
    showToast(state.streamPaused ? "Stream log dijeda." : "Stream log dilanjutkan.");
  });
  on("#btn-clear-logs", "click", (_e, _el) => {
    state.liveEvents = [];
    renderSseFeed();
    showToast("Tampilan log console dibersihkan.");
  });
  on("[data-log-filter]", "click", (_e, btn) => {
      state.logFilter = btn.dataset.logFilter;
      $$("[data-log-filter]").forEach((b) => {
        const act = b === btn;
        b.classList.toggle("bg-light-primary", act);
        b.classList.toggle("text-light-on-primary", act);
        b.classList.toggle("bg-light-surface-container-low", !act);
        b.classList.toggle("border", !act);
        b.classList.toggle("border-light-outline-variant", !act);
      });
      renderSseFeed();
    });

  // Modul 8: Messaging, Media, Broadcast & Schedules
  on("#form-send-text", "submit", async (e, _el) => {
    e.preventDefault();
    const kind = $("#send-kind")?.value || "send";
    const target = kind === "sendgroup" ? $("#send-group-picker")?.value.trim() : $("#send-target")?.value.trim();
    const text = $("#send-text")?.value.trim() || "";
    if (!target) {
      showToast(kind === "sendgroup" ? "Pilih grup tujuan terlebih dahulu." : "Masukkan nomor WhatsApp tujuan.", true);
      return;
    }
    const idempotencyKey = crypto.randomUUID();
    const params = kind === "sendgroup" ? { groupJid: target, text, idempotencyKey } : { target, text, idempotencyKey };
    const res = await botAction(kind, params);
    if (res.ok) { showToast("Pesan masuk antrean pengiriman."); if ($("#send-text")) $("#send-text").value = ""; loadMessages(); }
  });

  on("#form-send-media", "submit", async (e, _el) => {
    e.preventDefault();
    const file = $("#media-file")?.files?.[0];
    if (!file) return;
    if (file.size > 25 * 1024 * 1024) {
      showToast("Ukuran file maksimal 25 MB.", true);
      return;
    }
    const sessionId = state.activeSessionId;
    if (!sessionId) return;
    const formData = new FormData();
    formData.append("file", file);
    const target = $("#media-target")?.value.trim();
    const caption = $("#media-caption")?.value.trim();
    const { data: upload } = await apiFetch(`/api/bots/${encodeURIComponent(sessionId)}/media`, { method: "POST", body: formData });
    if (!upload.ok) { showToast(upload.error?.message || upload.error || "Upload media gagal.", true); return; }
    const mediaType = detectMediaTypeFromMime(upload.mimeType || file.type);
    const res = await botAction("sendmedia", {
      target, mediaType, caption, mediaId: upload.mediaId, idempotencyKey: crypto.randomUUID(),
    }, { sessionId });
    if (res.ok) {
      showToast("Media masuk antrean pengiriman.");
      if (sessionId === state.activeSessionId) {
        e.target.reset();
        const label = $("#media-file-name");
        if (label) {
          label.textContent = "Pilih file dari perangkat";
          label.classList.remove("has-file");
        }
        loadMessages();
      }
    }
  });
  on("#btn-refresh-messages", "click", () => loadMessages());
  document.addEventListener("click", async e => {
    const button = e.target.closest("[data-message-job]");
    if (!button || !state.activeSessionId) return;
    const sessionId = state.activeSessionId;
    const action = button.dataset.jobAction;
    const { data } = await apiFetch(`/api/bots/${encodeURIComponent(sessionId)}/jobs/${encodeURIComponent(button.dataset.messageJob)}/${action}`, { method: "POST" });
    if (!data.ok) showToast(data.error?.message || "Aksi antrean gagal.", true);
    else if (sessionId === state.activeSessionId) loadQueue();
  });

  on("#form-broadcast", "submit", async (e, _el) => {
    e.preventDefault();
    const sessionId = state.activeSessionId;
    const targetType = $("#bc-target-type")?.value;
    const text = $("#bc-text")?.value.trim();
    const file = $("#bc-media")?.files?.[0];
    const scheduledAt = bcWhenMode === "schedule" ? (bcPresetValue || $("#bc-time")?.value.trim() || "") : "";
    if (!sessionId || (!text && !file)) { showToast("Isi pesan atau pilih media terlebih dahulu.", true); return; }
    if (bcWhenMode === "schedule" && !scheduledAt) { showToast("Pilih waktu jadwal broadcast terlebih dahulu.", true); return; }
    const preview = await botAction("broadcast_preview", { targetType }, { sessionId });
    if (!preview.ok || sessionId !== state.activeSessionId) return;
    if (typeof preview.total === "number") {
      bcCounts[targetType] = preview.total;
      const badge = $(`[data-bc-count="${targetType}"]`);
      if (badge) badge.textContent = String(preview.total);
      syncBroadcastSubmitLabel();
    }
    if (!preview.total || preview.total > preview.limit) { showToast(preview.total ? `Batas ${preview.limit} penerima per broadcast.` : "Tidak ada penerima yang memenuhi syarat.", true); return; }
    const whenText = bcWhenMode === "schedule" ? ` pada ${bcPresetValue || scheduledAt.replace("T", " ")} WIB` : " sekarang";
    if (!(await confirmAction({ title: "Kirim Broadcast?", message: `Antrekan pengiriman ke ${preview.total} penerima${whenText}?`, confirmText: bcWhenMode === "schedule" ? "Jadwalkan" : "Kirim", danger: false }))) return;
    let mediaId = "";
    let mediaType = "";
    if (file) {
      if (file.size > 25 * 1024 * 1024) { showToast("Ukuran file maksimal 25 MB.", true); return; }
      const formData = new FormData(); formData.append("file", file);
      const { data } = await apiFetch(`/api/bots/${encodeURIComponent(sessionId)}/media`, { method: "POST", body: formData });
      if (!data.ok) { showToast(data.error?.message || "Upload gagal.", true); return; }
      mediaId = data.mediaId;
      mediaType = detectMediaTypeFromMime(data.mimeType || file.type);
    }
    const res = await botAction("broadcast", { targetType, text, type: file ? "media" : "text", mediaId, mediaType, scheduledAt, expectedCount: preview.total, idempotencyKey: crypto.randomUUID() }, { sessionId });
    if (res.ok) {
      if (sessionId === state.activeSessionId) {
        if ($("#bc-report")) $("#bc-report").textContent = `Siaran ${res.id.slice(0,8)} · ${res.total} penerima · ${res.pending} menunggu`;
        if ($("#bc-text")) $("#bc-text").value = "";
        if ($("#bc-media")) $("#bc-media").value = "";
        syncBroadcastMediaChip(null);
      }
      $("#bh-refresh")?.click();
      showToast(bcWhenMode === "schedule" ? "Broadcast dijadwalkan." : "Broadcast masuk antrean.");
    }
  });

  on("#form-schedule", "submit", async (e, _el) => {
    e.preventDefault();
    const input = {
      time: $("#sch-time")?.value.trim(),
      target: $("#sch-target")?.value.trim(),
      text: $("#sch-text")?.value.trim(),
      frequency: $("#sch-frequency")?.value, timezone: $("#sch-timezone")?.value,
      idempotencyKey: crypto.randomUUID(),
    };
    const editing = scheduleEditing?.sessionId === state.activeSessionId ? scheduleEditing : null;
    const res = editing ? (await apiFetch(`/api/bots/${encodeURIComponent(editing.sessionId)}/schedules/${encodeURIComponent(editing.id)}`, { method: "PATCH", body: JSON.stringify(input) })).data : await botAction("schedule", input);
    if (res.ok) { showToast("Jadwal tersimpan."); e.target.reset(); scheduleEditing = null; $("#btn-schedule-submit").textContent = "Tambah"; $("#btn-schedule-cancel-edit").hidden = true; loadSchedules(); }
    else if (editing) showToast(res.error?.message || "Edit jadwal gagal.", true);
  });
  on("#btn-schedule-cancel-edit", "click", () => { scheduleEditing = null; $("#form-schedule")?.reset(); $("#btn-schedule-submit").textContent = "Tambah"; $("#btn-schedule-cancel-edit").hidden = true; });
  on("#btn-refresh-schedules", "click", () => loadSchedules());
  on("#schedules-tbody", "click", async (e, _el) => {
    const btn = e.target.closest("[data-del-sch]");
    if (btn) { const res = await botAction("delschedule", { id: btn.dataset.delSch }); if (res.ok) { showToast("Jadwal dibatalkan."); loadSchedules(); } return; }
    const control = e.target.closest("[data-schedule-action]"); if (!control) return;
    const item = scheduleItems.find(s => s.id === control.dataset.scheduleId); if (!item) return;
    const action = control.dataset.scheduleAction;
    const sessionId = state.activeSessionId;
    if (action === "edit") {
      scheduleEditing = { sessionId, id: item.id };
      $("#sch-time").value = item.nextRunAt; $("#sch-target").value = item.chatJid; $("#sch-text").value = item.text; $("#sch-frequency").value = item.frequency; $("#sch-timezone").value = item.timezone;
      $("#btn-schedule-submit").textContent = "Simpan edit"; $("#btn-schedule-cancel-edit").hidden = false; return;
    }
    const { data } = await apiFetch(`/api/bots/${encodeURIComponent(sessionId)}/schedules/${encodeURIComponent(item.id)}/${action}`, { method: "POST" });
    if (data.ok) loadSchedules(); else showToast(data.error?.message || "Aksi jadwal gagal.", true);
  });
}

export { bindMessaging, loadQueue, loadSchedules, loadMessages, loadBroadcastCounts };
