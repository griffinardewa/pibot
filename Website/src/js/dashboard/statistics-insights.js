import { $, esc, showToast } from "./ui.js";
import { renderDashboardHtml } from "./render.js";

const CATEGORY_MAP = {
  sticker: "Stiker & Media", stickeraudio: "Stiker & Media", addaudio: "Stiker & Media",
  toimg: "Stiker & Media", tovid: "Stiker & Media", toaudio: "Stiker & Media",
  meme: "Stiker & Media", smeme: "Stiker & Media", brat: "Stiker & Media",
  bratvid: "Stiker & Media", qc: "Stiker & Media", s: "Stiker & Media",
  twitter: "Downloader", x: "Downloader", tiktok: "Downloader", tt: "Downloader",
  youtube: "Downloader", yt: "Downloader", threads: "Downloader", facebook: "Downloader",
  fb: "Downloader", instagram: "Downloader", ig: "Downloader", spotify: "Downloader",
  mediafire: "Downloader",
  qr: "Utilitas & Grup", scanqr: "Utilitas & Grup", resi: "Utilitas & Grup",
  hidetag: "Utilitas & Grup", tagall: "Utilitas & Grup", ping: "Utilitas & Grup",
  menu: "Utilitas & Grup", help: "Utilitas & Grup", info: "Utilitas & Grup",
};

let lastSnapshot = null;

function classifyFeature(name) {
  const clean = String(name || "").toLowerCase().replace(/^[.!/]+/, "").trim();
  return CATEGORY_MAP[clean] || "Lainnya";
}

function fmtNum(n, digits = 0) {
  return Number(n || 0).toLocaleString("id-ID", { maximumFractionDigits: digits });
}

function calcDelta(current, previous) {
  const c = Number(current || 0);
  const p = Number(previous || 0);
  if (p <= 0 && c <= 0) return { text: "0%", tone: "" };
  if (p <= 0) return { text: "Baru", tone: "is-up" };
  const pct = Math.round(((c - p) / p) * 100);
  if (pct > 0) return { text: `+${pct}%`, tone: "is-up" };
  if (pct < 0) return { text: `${pct}%`, tone: "is-down" };
  return { text: "0%", tone: "" };
}

function renderStatisticsInsights(report, allTime, periodDays) {
  const metricsEl = $("#statistics-metrics-grid");
  const catsEl = $("#statistics-category-bars");
  const groupSel = $("#statistics-group-filter");
  if (!report) return;

  const days = Array.isArray(report.days) ? report.days : [];
  const lifetime = report.lifetime || {};
  const features = (allTime ? lifetime.commands : report.features) || [];
  const members = (allTime ? lifetime.members : report.members) || [];
  const groups = Array.isArray(report.groups) ? report.groups : [];

  const inbound = allTime
    ? Number(lifetime.inbound || 0)
    : days.reduce((n, d) => n + Number(d.inbound || 0), 0);
  const outbound = allTime
    ? Number(lifetime.outbound || 0)
    : days.reduce((n, d) => n + Number(d.outbound || 0), 0);
  const totalMsg = inbound + outbound;
  const activeDayCount = Math.max(1, allTime ? Math.max(1, days.length) : periodDays || days.length || 1);
  const avgPerDay = totalMsg / activeDayCount;
  const outRatio = totalMsg > 0 ? Math.round((outbound / totalMsg) * 100) : 0;

  // Trend delta: split available daily points into two halves.
  let delta = { text: "-", tone: "" };
  if (!allTime && days.length >= 2) {
    const mid = Math.floor(days.length / 2);
    const prevSum = days.slice(0, mid).reduce((n, d) => n + Number(d.inbound || 0) + Number(d.outbound || 0), 0);
    const currSum = days.slice(mid).reduce((n, d) => n + Number(d.inbound || 0) + Number(d.outbound || 0), 0);
    delta = calcDelta(currSum, prevSum);
  }

  // Real command success rate & weighted avgMs when period report has them.
  const totalHits = features.reduce((n, f) => n + Number(f.hits || 0), 0);
  const hasSuccessData = !allTime && features.some((f) => f.successes !== undefined);
  const totalSuccess = hasSuccessData ? features.reduce((n, f) => n + Number(f.successes || 0), 0) : 0;
  const successRate = hasSuccessData && totalHits > 0 ? `${Math.round((totalSuccess / totalHits) * 100)}%` : "Belum tercatat";
  const hasLatencyData = !allTime && features.some((f) => Number(f.avgMs || 0) > 0);
  const weightedLatency = hasLatencyData && totalHits > 0
    ? `${fmtNum(features.reduce((n, f) => n + Number(f.avgMs || 0) * Number(f.hits || 0), 0) / totalHits, 1)} ms`
    : "Belum tercatat";

  if (metricsEl) {
    const cells = [
      ["Total pesan", fmtNum(totalMsg), delta.text !== "-" ? `Tren ${delta.text}` : "Masuk + keluar", delta.tone, false],
      ["Rata-rata / hari", fmtNum(avgPerDay, 1), `${activeDayCount} hari periode`, "", false],
      ["Rasio balasan", `${outRatio}%`, `${fmtNum(inbound)} masuk · ${fmtNum(outbound)} keluar`, "", false],
      ["Total perintah", fmtNum(totalHits), `Keberhasilan: ${successRate}`, "", false],
      ["Respons rata-rata", weightedLatency, hasLatencyData ? "Termasuk antrean" : "Aktif di periode harian", "", !hasLatencyData],
    ];
    renderDashboardHtml(
      metricsEl,
      cells
        .map(
          ([label, val, sub, tone, isEmpty]) => `
        <div class="stat-metric-cell">
          <span class="stat-metric-label">${esc(label)}</span>
          <strong class="stat-metric-value${isEmpty ? " is-empty" : ""}">${esc(val)}</strong>
          <span class="stat-metric-sub ${tone}">${esc(sub)}</span>
        </div>`
        )
        .join("")
    );
  }

  // Category distribution bars.
  if (catsEl) {
    const totals = new Map([
      ["Stiker & Media", 0],
      ["Downloader", 0],
      ["Utilitas & Grup", 0],
      ["Lainnya", 0],
    ]);
    for (const f of features) {
      const cat = classifyFeature(f.name);
      totals.set(cat, (totals.get(cat) || 0) + Math.max(0, Number(f.hits || 0)));
    }
    const entries = [...totals.entries()].sort((a, b) => b[1] - a[1]);
    const sum = Math.max(1, totalHits);
    if (!totalHits) {
      renderDashboardHtml(catsEl, `<p class="um-empty !py-4">Belum ada pemakaian fitur pada periode ini.</p>`);
    } else {
      renderDashboardHtml(
        catsEl,
        entries
          .filter(([, count]) => count > 0)
          .map(([label, count]) => {
            const pct = Math.round((count / sum) * 100);
            return `
            <div class="stat-cat-row">
              <div class="stat-cat-head">
                <span>${esc(label)}</span>
                <strong>${fmtNum(count)} <small>(${pct}%)</small></strong>
              </div>
              <div class="bot-quota-track" aria-hidden="true">
                <div class="bot-quota-fill" style="width:${pct}%"></div>
              </div>
            </div>`;
          })
          .join("")
      );
    }
  }

  // Populate group filter dropdown without wiping current choice if still present.
  if (groupSel) {
    const prev = groupSel.value;
    const opts = [`<option value="">Semua grup</option>`].concat(
      groups.map((g) => `<option value="${esc(g.name || g.jid || "")}">${esc(g.name || g.jid || "Grup")}</option>`)
    );
    renderDashboardHtml(groupSel, opts.join(""));
    if (prev && groups.some((g) => (g.name || g.jid || "") === prev)) {
      groupSel.value = prev;
    }
  }

  lastSnapshot = { report, allTime, periodDays, inbound, outbound, totalHits, features, members, groups, days };
}

function resetStatisticsInsights() {
  lastSnapshot = null;
  $("#statistics-metrics-grid")?.replaceChildren();
  $("#statistics-category-bars")?.replaceChildren();
}

function getFilteredGroups() {
  if (!lastSnapshot) return [];
  const selected = $("#statistics-group-filter")?.value || "";
  if (!selected) return lastSnapshot.groups;
  return lastSnapshot.groups.filter((g) => (g.name || g.jid || "") === selected);
}

function triggerDownload(content, filename, mime) {
  const blob = new Blob([content], { type: mime });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

function csvCell(v) {
  const s = String(v ?? "");
  return /[",\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
}

function exportStatisticsCsv() {
  if (!lastSnapshot) return showToast("Belum ada data statistik untuk diekspor.", true);
  const { allTime, periodDays, inbound, outbound, totalHits, features, members, groups, days } = lastSnapshot;
  const label = allTime ? "sejak-awal" : `${periodDays}-hari`;
  const lines = [
    "Bagian,Label,Nilai 1,Nilai 2",
    `Ringkasan,Periode,${csvCell(label)},`,
    `Ringkasan,Pesan masuk,${inbound},`,
    `Ringkasan,Pesan keluar,${outbound},`,
    `Ringkasan,Total perintah,${totalHits},`,
  ];
  for (const d of days) lines.push(`Harian,${csvCell(d.day)},${Number(d.inbound || 0)},${Number(d.outbound || 0)}`);
  for (const f of features) lines.push(`Fitur,${csvCell(f.name)},${Number(f.hits || 0)},${Number(f.avgMs || 0)}`);
  for (const m of members) lines.push(`Member,${csvCell(m.name)},${Number(m.messages || 0)},${Number(m.commands || 0)}`);
  for (const g of groups) lines.push(`Grup,${csvCell(g.name)},${Number(g.messages || 0)},`);
  triggerDownload("\uFEFF" + lines.join("\n"), `statistik-pibot-${label}.csv`, "text/csv;charset=utf-8");
  showToast("Laporan CSV diunduh.");
}

function exportStatisticsJson() {
  if (!lastSnapshot) return showToast("Belum ada data statistik untuk diekspor.", true);
  const label = lastSnapshot.allTime ? "sejak-awal" : `${lastSnapshot.periodDays}-hari`;
  triggerDownload(JSON.stringify(lastSnapshot.report, null, 2), `statistik-pibot-${label}.json`, "application/json");
  showToast("Laporan JSON diunduh.");
}

export { exportStatisticsCsv, exportStatisticsJson, getFilteredGroups, renderStatisticsInsights, resetStatisticsInsights };
