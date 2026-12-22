import { $, $$, confirmAction, downloadBase64File, esc, fmtUptime, kvCard, on, sampleBotUptime, showToast, uptimeValueHtml } from "./ui.js";
import { renderDashboardHtml } from "./render.js";
import { state } from "./state.js";
import { botAction, captureProfileView, profileReadVersions } from "./api.js";
import { formatBotStatus, getActiveSessionObj, isBotWaLinked } from "./sessions.js";
import { exportStatisticsCsv, exportStatisticsJson, getFilteredGroups, renderStatisticsInsights, resetStatisticsInsights } from "./statistics-insights.js";

/* ==================== MODUL 10: MONITORING & BACKUP ==================== */

let chartInstanceCounter = 0;

function renderStatisticsLineChart(chart, points, totals = null) {
  if (!chart) return;
  const gradId = `pb-chart-grad-${++chartInstanceCounter}`;
  const isTotals = Boolean(totals);
  const values = isTotals ? [totals] : points;
  const peak = Math.max(4, ...values.flatMap(p => [Number(p.inbound || 0), Number(p.outbound || 0)]));
  const rawStep = peak / 4;
  const magnitude = Math.pow(10, Math.floor(Math.log10(rawStep)));
  const step = Math.max(1, Math.ceil(([1, 2, 2.5, 5, 10].find(n => n * magnitude >= rawStep) || 10) * magnitude));
  const ceiling = step * 4;
  const left = 44, right = 668, top = 16, bottom = 174;
  const y = n => bottom - Math.max(0, Math.min(ceiling, Number(n || 0))) / ceiling * (bottom - top);
  const x = i => values.length <= 1 ? (left + right) / 2 : left + i * (right - left) / (values.length - 1);
  const format = n => Math.round(Number(n || 0)).toLocaleString("id-ID");

  const grid = [0, 1, 2, 3, 4].map(i => {
    const value = step * i;
    const pos = y(value);
    const strokeOpacity = i === 0 ? "0.18" : "0.08";
    return `<line x1="${left}" y1="${pos}" x2="${right}" y2="${pos}" stroke="currentColor" stroke-opacity="${strokeOpacity}" stroke-width="1"/>
      <text x="${left - 10}" y="${pos + 4}" text-anchor="end" class="pb-chart-axis">${format(value)}</text>`;
  }).join("");

  const inbound = values.map((p, i) => [x(i), y(p.inbound)]);
  const outbound = values.map((p, i) => [x(i), y(p.outbound)]);
  const poly = coords => coords.map(([px, py], i) => `${i ? "L" : "M"}${px.toFixed(1)},${py.toFixed(1)}`).join(" ");

  let paths = "";
  if (isTotals) {
    const iy = inbound[0][1].toFixed(1);
    const oy = outbound[0][1].toFixed(1);
    paths = `
      <path d="M${left},${iy} L${right},${iy} L${right},${bottom} L${left},${bottom} Z" fill="url(#${gradId})"/>
      <line x1="${left}" y1="${iy}" x2="${right}" y2="${iy}" stroke="#0f764a" stroke-width="2"/>
      <line x1="${left}" y1="${oy}" x2="${right}" y2="${oy}" stroke="#64748b" stroke-width="1.5"/>
      <text x="${(left + right) / 2}" y="198" text-anchor="middle" class="pb-chart-axis">Total sejak awal</text>`;
  } else if (values.length) {
    if (values.length > 1) {
      paths = `
        <path d="${poly(inbound)} L${right},${bottom} L${left},${bottom} Z" fill="url(#${gradId})"/>
        <path d="${poly(outbound)}" fill="none" stroke="#64748b" stroke-width="1.5" stroke-linejoin="round" stroke-linecap="round"/>
        <path d="${poly(inbound)}" fill="none" stroke="#0f764a" stroke-width="2" stroke-linejoin="round" stroke-linecap="round"/>`;
    } else {
      paths = `
        <circle cx="${outbound[0][0]}" cy="${outbound[0][1]}" r="3" fill="#64748b"/>
        <circle cx="${inbound[0][0]}" cy="${inbound[0][1]}" r="3.5" fill="#0f764a"/>`;
    }
    const stride = Math.max(1, Math.ceil((values.length - 1) / 6));
    paths += inbound.map(([px], i) => {
      if (values.length > 12 && i % stride && i !== values.length - 1) return "";
      const date = new Date(values[i].key + "T00:00:00Z");
      const label = values.length <= 7
        ? date.toLocaleDateString("id-ID", { weekday: "short", timeZone: "UTC" })
        : date.toLocaleDateString("id-ID", { day: "numeric", month: "short", timeZone: "UTC" });
      return `<text x="${px.toFixed(1)}" y="198" text-anchor="middle" class="pb-chart-axis">${esc(label)}</text>`;
    }).join("");
  }

  const hoverLayer = !isTotals && values.length > 0 ? `
    <g class="pb-chart-hover" opacity="0" style="pointer-events:none">
      <line class="pb-chart-guide" x1="0" y1="${top}" x2="0" y2="${bottom}" stroke="currentColor" stroke-opacity="0.22" stroke-width="1"/>
      <circle class="pb-dot-out" cx="0" cy="0" r="3.5" fill="#64748b" stroke="#fff" stroke-width="1.5"/>
      <circle class="pb-dot-in" cx="0" cy="0" r="4" fill="#0f764a" stroke="#fff" stroke-width="1.5"/>
    </g>
    <rect class="pb-chart-hit" x="${left}" y="${top}" width="${right - left}" height="${bottom - top}" fill="transparent" style="cursor:crosshair"/>` : "";

  renderDashboardHtml(chart, `
    <div class="pb-chart-box">
      <svg class="statistics-line-chart" viewBox="0 0 680 212" role="img" aria-label="${isTotals ? "Total pesan sejak awal" : "Tren pesan harian"}">
        <defs>
          <linearGradient id="${gradId}" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stop-color="#0f764a" stop-opacity="0.11"/>
            <stop offset="100%" stop-color="#0f764a" stop-opacity="0"/>
          </linearGradient>
        </defs>
        ${grid}${paths}${hoverLayer}
      </svg>
      ${!isTotals && values.length > 0 ? `<div class="pb-chart-tooltip" hidden></div>` : ""}
    </div>`);

  if (isTotals || !values.length) return;
  const hit = chart.querySelector(".pb-chart-hit");
  const svg = chart.querySelector("svg");
  const hover = chart.querySelector(".pb-chart-hover");
  const guide = chart.querySelector(".pb-chart-guide");
  const dotIn = chart.querySelector(".pb-dot-in");
  const dotOut = chart.querySelector(".pb-dot-out");
  const tip = chart.querySelector(".pb-chart-tooltip");
  if (!hit || !svg || !hover || !guide || !dotIn || !dotOut || !tip) return;

  const hide = () => {
    hover.setAttribute("opacity", "0");
    tip.hidden = true;
  };
  const showAt = (clientX) => {
    const rect = svg.getBoundingClientRect();
    const vbX = ((clientX - rect.left) / Math.max(1, rect.width)) * 680;
    const ratio = Math.max(0, Math.min(1, (vbX - left) / Math.max(1, right - left)));
    const idx = values.length <= 1 ? 0 : Math.round(ratio * (values.length - 1));
    const px = inbound[idx][0];
    const pyIn = inbound[idx][1];
    const pyOut = outbound[idx][1];
    const item = values[idx];
    const inVal = Number(item.inbound || 0);
    const outVal = Number(item.outbound || 0);
    const date = new Date(item.key + "T00:00:00Z");
    const dateLabel = date.toLocaleDateString("id-ID", { weekday: "short", day: "numeric", month: "short", year: "numeric", timeZone: "UTC" });

    guide.setAttribute("x1", px);
    guide.setAttribute("x2", px);
    dotIn.setAttribute("cx", px);
    dotIn.setAttribute("cy", pyIn);
    dotOut.setAttribute("cx", px);
    dotOut.setAttribute("cy", pyOut);
    hover.setAttribute("opacity", "1");

    renderDashboardHtml(tip, `
      <div class="pb-tip-date">${esc(dateLabel)}</div>
      <div class="pb-tip-row"><i class="is-in"></i><span>Masuk</span><strong>${format(inVal)}</strong></div>
      <div class="pb-tip-row"><i class="is-out"></i><span>Keluar</span><strong>${format(outVal)}</strong></div>
      <div class="pb-tip-row pb-tip-total"><span>Total</span><strong>${format(inVal + outVal)}</strong></div>`);
    tip.hidden = false;

    const boxRect = chart.querySelector(".pb-chart-box").getBoundingClientRect();
    const xPx = (px / 680) * boxRect.width;
    const tipW = tip.offsetWidth || 140;
    const placeLeft = xPx > boxRect.width - tipW - 18;
    tip.style.left = `${Math.max(4, Math.min(boxRect.width - tipW - 4, placeLeft ? xPx - tipW - 12 : xPx + 12))}px`;
    tip.style.top = "10px";
  };

  hit.addEventListener("pointermove", (e) => showAt(e.clientX));
  hit.addEventListener("pointerdown", (e) => showAt(e.clientX));
  hit.addEventListener("pointerleave", hide);
}

function resetStatisticsView() {
  for (const selector of ["#statistics-chart", "#statistics-period-summary", "#statistics-features",
    "#statistics-members", "#statistics-groups", "#stats-kv"]) {
    $(selector)?.replaceChildren();
  }
  resetStatisticsInsights();
  const note = $("#statistics-history-note");
  if (note) note.textContent = "Memuat grafik profil…";
}

// Short-lived, per-profile report cache combines simultaneous refreshes.
const statisticsReports = new Map();
const statisticsRequests = new Map();

function getStatisticsData(action, days) {
  const sessionId = state.activeSessionId;
  const version = profileReadVersions.get(sessionId) || 0;
  const key = JSON.stringify([sessionId, version, action, days]);
  const cached = statisticsReports.get(key);
  if (cached && Date.now() - cached.at < 20000) return Promise.resolve(cached.data);
  if (statisticsRequests.has(key)) return statisticsRequests.get(key);
  const request = botAction(action, { days }, { silent: true }).then(data => {
    if (data.ok && version === (profileReadVersions.get(sessionId) || 0)) {
      statisticsReports.set(key, { data, at: Date.now() });
      if (statisticsReports.size > 80) statisticsReports.delete(statisticsReports.keys().next().value);
    }
    return data;
  }).finally(() => statisticsRequests.delete(key));
  statisticsRequests.set(key, request);
  return request;
}

function drawActivityReportChart(report, periodDays, note) {
  const chart = $("#statistics-chart");
  if (!chart) return;
  const days = Array.isArray(report.days) ? report.days : [];
  const allTime = periodDays === 0;
  const lifetime = report.lifetime || {};
  const inbound = allTime ? Number(lifetime.inbound || 0) : days.reduce((n, d) => n + Number(d.inbound || 0), 0);
  const outbound = allTime ? Number(lifetime.outbound || 0) : days.reduce((n, d) => n + Number(d.outbound || 0), 0);
  const count = allTime ? 90 : periodDays;
  const today = new Date();
  const end = Date.UTC(today.getUTCFullYear(), today.getUTCMonth(), today.getUTCDate());
  const first = report.firstDay ? Date.parse(report.firstDay + "T00:00:00Z") : NaN;
  const start = Math.max(first, end - (count - 1) * 86400000);
  const byDay = new Map(days.map(d => [d.day, d]));
  const points = [];
  for (let date = start; date <= end; date += 86400000) {
    const key = new Date(date).toISOString().slice(0, 10);
    points.push({ key, ...(byDay.get(key) || { inbound: 0, outbound: 0 }) });
  }
  const hasDailyActivity = points.some(d => Number(d.inbound) > 0 || Number(d.outbound) > 0);
  const showTotals = allTime && (!report.firstDay || !hasDailyActivity);
  renderStatisticsLineChart(chart, points, showTotals ? { inbound, outbound } : null);
  if (note) note.textContent = showTotals
    ? "Garis menunjukkan total sejak awal, tanpa riwayat harian."
    : report.firstDay
      ? `Pencatatan harian sejak ${report.firstDay} (UTC). Grafik menampilkan maksimal 90 hari.`
      : "Riwayat harian mulai terkumpul setelah ada aktivitas baru.";
}

async function loadActivityReport() {
  const period = $("#statistics-period");
  if (!period) return;
  const request = ++state.activityReportRequest;
  const session = state.activeSessionId;
  const note = $("#statistics-history-note");
  const chart = $("#statistics-chart");
  const summary = $("#statistics-period-summary");
  const tables = ["#statistics-features", "#statistics-members", "#statistics-groups"].map(sel => $(sel));
  const empty = (message) => {
    if (chart) chart.replaceChildren();
    if (summary) summary.replaceChildren();
    tables.forEach((body, i) => {
      if (body) renderDashboardHtml(body, i === 0
        ? `<li class="statistics-feature-empty">${esc(message)}</li>`
        : `<tr><td colspan="${i === 2 ? 2 : 3}">${esc(message)}</td></tr>`);
    });
    if (note) note.textContent = message;
  };
  if (!session) { empty("Pilih bot untuk melihat aktivitas."); return; }
  if (note) note.textContent = "Memuat riwayat aktivitas…";
  const periodDays = Number(period.value);
  let chartReady = false;
  try {
    const quick = await getStatisticsData("activity_chart", periodDays);
    if (request !== state.activityReportRequest || session !== state.activeSessionId) return;
    if (quick.ok && quick.chart) {
      drawActivityReportChart(quick.chart, quick.chart.firstDay ? periodDays : 0, note);
      chartReady = true;
    }
  } catch {}
  if (request !== state.activityReportRequest || session !== state.activeSessionId) return;
  let result;
  try {
    result = await getStatisticsData("activity_report", periodDays);
  } catch {
    result = { ok: false };
  }
  if (request !== state.activityReportRequest || session !== state.activeSessionId) return;
  if (!result.ok || !result.report) {
    if (!chartReady) empty("Riwayat aktivitas belum dapat dimuat.");
    else if (note) note.textContent += " Peringkat belum dapat dimuat.";
    return;
  }
  const report = result.report;
  const days = Array.isArray(report.days) ? report.days : [];
  const selectedWithoutHistory = Number(period.value) !== 0 && !report.firstDay;
  const allTime = Number(period.value) === 0 || selectedWithoutHistory;
  if (selectedWithoutHistory) period.value = "0";
  const featureTitle = $("#statistics-feature-title");
  const featureDescription = $("#statistics-feature-description");
  if (featureTitle) featureTitle.textContent = allTime ? "Perintah Terpopuler" : "Fitur Terpopuler";
  if (featureDescription) featureDescription.textContent = allTime
    ? "Jumlah penggunaan perintah sejak awal. Waktu proses lama belum tercatat."
    : "Waktu proses mencakup antrean. Kegagalan di dalam fitur belum seluruhnya tercatat.";
  const lifetime = report.lifetime || {};
  const inbound = allTime ? lifetime.inbound : days.reduce((n, d) => n + Number(d.inbound || 0), 0);
  const outbound = allTime ? lifetime.outbound : days.reduce((n, d) => n + Number(d.outbound || 0), 0);
  const fmt = (n) => Number(n || 0).toLocaleString("id-ID");
  if (summary) renderDashboardHtml(summary, [
    ["Pesan masuk", inbound], ["Pesan keluar", outbound], [allTime ? "Member tercatat" : "Member aktif", allTime ? lifetime.activeUsers : report.activeUsers],
  ].map(([label, value]) => `<div><span>${label}</span><strong>${fmt(value)}</strong></div>`).join(""));
  if (!chartReady) drawActivityReportChart(report, allTime ? 0 : periodDays, note);
  const renderRows = (body, items, cols, makeRow) => {
    if (!body) return;
    renderDashboardHtml(body, items?.length ? items.map(makeRow).join("") : `<tr><td colspan="${cols}">Belum ada aktivitas.</td></tr>`);
  };
  const features = (allTime ? lifetime.commands : report.features) || [];
  const featureList = tables[0];
  if (featureList) {
    const maxHits = Math.max(1, ...features.map(f => Number(f.hits) || 0));
    renderDashboardHtml(featureList, features.length ? features.map((f, index) => {
      const hits = Math.max(0, Number(f.hits) || 0);
      const width = Math.min(100, hits / maxHits * 100);
      const details = allTime ? "" : `<div class="statistics-feature-details">
        <span>Diproses <b>${fmt(f.successes)}</b></span>
        <span>Gagal antre <b>${fmt(Math.max(0, hits - Number(f.successes || 0)))}</b></span>
        <span>Rata-rata <b>${fmt(Number(f.avgMs || 0).toFixed(1))} ms</b></span>
      </div>`;
      return `<li class="statistics-feature-row">
        <span class="statistics-feature-rank" aria-label="Peringkat ${index + 1}">${index + 1}</span>
        <div class="statistics-feature-main">
          <div class="statistics-feature-name">${esc(f.name)}</div>
          <div class="statistics-feature-track" aria-hidden="true"><span style="width:${width.toFixed(2)}%"></span></div>
        </div>
        <div class="statistics-feature-count"><strong>${fmt(hits)}</strong><span>Dipakai</span></div>
        ${details}
      </li>`;
    }).join("") : '<li class="statistics-feature-empty">Belum ada aktivitas.</li>');
  }
  renderRows(tables[1], allTime ? lifetime.members : report.members, 3, m => `<tr><td>${esc(m.name)}</td><td>${fmt(m.messages)}</td><td>${fmt(m.commands)}</td></tr>`);
  renderStatisticsInsights(report, allTime, periodDays);
  renderRows(tables[2], getFilteredGroups(), 2, g => `<tr><td>${esc(g.name)}</td><td>${fmt(g.messages)}</td></tr>`);
}

function syncStatisticsReportSelection(mode) {
  $$("[data-autoreport]").forEach((button) => {
    button.setAttribute("aria-pressed", String(Boolean(mode) && button.dataset.autoreport === mode));
  });
}

async function loadStatistics() {
  const isCurrentProfile = captureProfileView();
  const sess = getActiveSessionObj();
  if (!state.activeSessionId || !isBotWaLinked(sess)) {
    syncStatisticsReportSelection("");
    const connInfo = formatBotStatus(sess?.status || "offline", false);
    if ($("#stats-kv")) {
      renderDashboardHtml($("#stats-kv"), kvCard("Status Koneksi", esc(connInfo.label)) +
        kvCard("Uptime", fmtUptime(0)) + kvCard("Member Tercatat", "0") + kvCard("Grup Aktif", "0"));
    }
    return;
  }
  const sessionId = state.activeSessionId;
  const res = await botAction("stats", {}, { silent: true });
  if (!isCurrentProfile() || !res.ok) return;
  syncStatisticsReportSelection(res.autoReport || "off");
  const connInfo = formatBotStatus(res.connectionStatus || sess?.status || "offline", isBotWaLinked(sess));
  sampleBotUptime(sessionId, res.uptimeSec, connInfo.isOnline);
  if ($("#stats-kv")) renderDashboardHtml($("#stats-kv"), kvCard("Status Koneksi", esc(connInfo.label)) +
    kvCard("Uptime", uptimeValueHtml()) +
    kvCard("Member Tercatat", Number(res.access?.activeUsers || 0).toLocaleString("id-ID")) +
    kvCard("Grup Aktif", Number(res.access?.activeGroups || 0).toLocaleString("id-ID")));
}

function bindStatistics() {
  // Modul 10: Monitoring & Backup
  on("[data-autoreport]", "click", async (_e, btn) => {
      const res = await botAction("autoreport", { mode: btn.dataset.autoreport });
      if (res.ok) { showToast(`Auto report: ${btn.dataset.autoreport}`); loadStatistics(); }
    });
  on("#btn-stats-export-csv", "click", () => exportStatisticsCsv());
  on("#btn-stats-export-json", "click", () => exportStatisticsJson());
  on("#statistics-group-filter", "change", () => {
    const body = $("#statistics-groups");
    if (!body) return;
    const fmt = (n) => Number(n || 0).toLocaleString("id-ID");
    const items = getFilteredGroups();
    renderDashboardHtml(body, items.length ? items.map(g => `<tr><td>${esc(g.name)}</td><td>${fmt(g.messages)}</td></tr>`).join("") : `<tr><td colspan="2">Belum ada aktivitas.</td></tr>`);
  });
  on("#btn-do-backup", "click", async (_e, _el) => {
    const res = await botAction("backup", {});
    if (res.ok && res.contentBase64) {
      downloadBase64File(res.contentBase64, res.filename || "backup.json", "application/json");
      showToast("Backup dibuat dan diunduh.");
      loadStatistics();
    }
  });
  on("[data-export]", "click", async (_e, btn) => {
      const res = await botAction("export", { kind: btn.dataset.export });
      if (res.ok && res.contentBase64) {
        downloadBase64File(res.contentBase64, res.filename || `export-${btn.dataset.export}.json`, "application/json");
        showToast(`Ekspor ${btn.dataset.export} diunduh.`);
      }
    });
  on("#form-autobackup", "submit", async (e, _el) => {
    e.preventDefault();
    const res = await botAction("autobackup", { interval: $("#autobackup-interval")?.value });
    if (res.ok) showToast("Jadwal auto-backup diperbarui.");
  });
  on("#backups-tbody", "click", async (e, _el) => {
    const btn = e.target.closest("[data-restore-file]");
    if (!btn) return;
    if (!(await confirmAction({ title: "Pulihkan Backup?", message: `Pulihkan sesi dari backup ${btn.dataset.restoreFile}?`, confirmText: "Pulihkan", danger: false }))) return;
    const res = await botAction("restore", { filename: btn.dataset.restoreFile });
    if (res.ok) showToast("Backup berhasil dipulihkan.");
  });
}

export { bindStatistics, getStatisticsData, loadActivityReport, loadStatistics, renderStatisticsLineChart, resetStatisticsView };
