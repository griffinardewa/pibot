import { apiFetch, botAction, captureProfileView } from "./api.js";
import { $, $$, esc, on } from "./ui.js";
import { state } from "./state.js";
import { loadWhatsAppStatus } from "./whatsapp.js";
import { fetchRecentActivity, renderSseFeed } from "./realtime.js";
import { getActiveSessionObj, getLinkedSessions, getSessionPhone, isBotWaLinked, statusBadgeHtml } from "./sessions.js";
import { renderDashboardHtml } from "./render.js";
import { getStatisticsData, renderStatisticsLineChart } from "./statistics.js";

let homeChartDays = 7;
let homeChartBound = false;

function drawHomeChart(report, periodDays) {
  const chart = $("#home-activity-chart");
  if (!chart) return;
  const days = Array.isArray(report?.days) ? report.days : [];
  const lifetime = report?.lifetime || {};
  const today = new Date();
  const end = Date.UTC(today.getUTCFullYear(), today.getUTCMonth(), today.getUTCDate());
  const start = end - (periodDays - 1) * 86400000;
  const byDay = new Map(days.map((d) => [d.day, d]));
  const points = [];
  for (let date = start; date <= end; date += 86400000) {
    const key = new Date(date).toISOString().slice(0, 10);
    points.push({ key, ...(byDay.get(key) || { inbound: 0, outbound: 0 }) });
  }
  const hasDaily = points.some((d) => Number(d.inbound) > 0 || Number(d.outbound) > 0);
  if (!hasDaily && !report?.firstDay && (Number(lifetime.inbound || 0) > 0 || Number(lifetime.outbound || 0) > 0)) {
    renderStatisticsLineChart(chart, points, {
      inbound: Number(lifetime.inbound || 0),
      outbound: Number(lifetime.outbound || 0),
    });
    return;
  }
  renderStatisticsLineChart(chart, points, null);
}

async function loadHomeActivityChart(days = homeChartDays) {
  homeChartDays = days === 30 ? 30 : 7;
  $$("[data-home-chart-days]").forEach((btn) => {
    const active = Number(btn.dataset.homeChartDays) === homeChartDays;
    btn.classList.toggle("is-active", active);
    btn.setAttribute("aria-pressed", String(active));
  });
  const chart = $("#home-activity-chart");
  if (!chart) return;
  if (!state.activeSessionId || !isBotWaLinked(getActiveSessionObj())) {
    drawHomeChart(null, homeChartDays);
    return;
  }
  const isCurrentProfile = captureProfileView();
  try {
    const res = await getStatisticsData("activity_chart", homeChartDays);
    if (!isCurrentProfile()) return;
    if (res?.ok && res.chart) drawHomeChart(res.chart, homeChartDays);
    else drawHomeChart(null, homeChartDays);
  } catch {
    if (isCurrentProfile()) drawHomeChart(null, homeChartDays);
  }
}

function bindHomeChartToggle() {
  if (homeChartBound) return;
  homeChartBound = true;
  on("[data-home-chart-days]", "click", (_e, btn) => {
    const days = Number(btn.dataset.homeChartDays) === 30 ? 30 : 7;
    if (days === homeChartDays) return;
    loadHomeActivityChart(days);
  });
}

function renderBusinessHomeOrders(orders = []) {
  const tbody = $("#biz-home-orders-tbody");
  if (!tbody) return;
  if (!orders.length) {
    renderDashboardHtml(tbody, `<tr><td colspan="3" class="um-empty">Belum ada pesanan masuk.</td></tr>`);
    return;
  }
  const statusMap = {
    new: ["Baru", "badge-muted"],
    awaiting_payment: ["Menunggu Bayar", "badge-muted"],
    paid: ["Perlu Dikirim", "badge-green"],
    shipped: ["Dikirim", "badge-green"],
    completed: ["Selesai", "badge-green"],
    cancelled: ["Batal", "badge-red"],
  };
  renderDashboardHtml(
    tbody,
    orders
      .slice(0, 5)
      .map((o) => {
        const [label, cls] = statusMap[o.status] || [o.status, "badge-muted"];
        const name = o.customer_name || o.customer_phone || o.invoice_no || "-";
        return `<tr class="um-row">
          <td class="um-name">${esc(name)}</td>
          <td class="tabular-nums whitespace-nowrap">Rp ${Number(o.total || 0).toLocaleString("id-ID")}</td>
          <td class="text-right"><span class="badge ${cls}">${esc(label)}</span></td>
        </tr>`;
      })
      .join("")
  );
}

async function loadBusinessHomeSummary(isCurrentProfile) {
  const sess = getActiveSessionObj();
  const linked = isBotWaLinked(sess);
  if ($("#biz-home-wa")) $("#biz-home-wa").textContent = linked ? "Terhubung" : "Offline";
  if ($("#biz-home-wa-sub")) $("#biz-home-wa-sub").textContent = linked ? (getSessionPhone(sess) || "Aktif") : "Belum tertaut";

  if (!state.activeSessionId) return;
  const [ordRes, inboxRes] = await Promise.all([
    apiFetch(`/api/bots/${encodeURIComponent(state.activeSessionId)}/orders?status=all`).catch(() => null),
    apiFetch(`/api/bots/${encodeURIComponent(state.activeSessionId)}/inbox?filter=handoff`).catch(() => null),
  ]);
  if (!isCurrentProfile()) return;

  if (ordRes?.data?.ok) {
    const orders = ordRes.data.orders || [];
    const rev = orders
      .filter((o) => o.status === "paid" || o.status === "shipped" || o.status === "completed")
      .reduce((sum, o) => sum + Number(o.total || 0), 0);
    const pending = orders.filter((o) => o.status === "new" || o.status === "awaiting_payment" || o.status === "paid").length;
    if ($("#biz-home-rev")) $("#biz-home-rev").textContent = `Rp ${rev.toLocaleString("id-ID")}`;
    if ($("#biz-home-orders")) $("#biz-home-orders").textContent = String(pending);
    if ($("#biz-home-orders-sub")) {
      $("#biz-home-orders-sub").textContent = pending > 0 ? "Menunggu bayar / kirim" : "Semua beres";
    }
    renderBusinessHomeOrders(orders);
  }
  if (inboxRes?.data?.ok) {
    const count = (inboxRes.data.threads || []).length;
    if ($("#biz-home-handoff")) $("#biz-home-handoff").textContent = String(count);
  }
}

/* ==================== SECTION 1: BERANDA ==================== */
async function loadHomeOverview() {
  bindHomeChartToggle();
  const isCurrentProfile = captureProfileView();
  if (document.documentElement.dataset.botMode === "business") {
    const stepGroupBtn = $("#step-group-btn");
    if (stepGroupBtn) stepGroupBtn.dataset.goto = "catalog";
    loadBusinessHomeSummary(isCurrentProfile).catch(() => {});
  } else {
    const stepGroupBtn = $("#step-group-btn");
    if (stepGroupBtn) stepGroupBtn.dataset.goto = "community:groups";
  }
  if ($("#home-tg-status")) {
    const linked = Boolean(state.user?.telegramId);
    $("#home-tg-status").textContent = linked ? "Terhubung" : "Belum tertaut";
    $("#home-tg-status").className = linked
      ? "font-semibold text-light-primary shrink-0"
      : "opacity-65 shrink-0";
  }

  const owner = state.activeSessionId;
  const overview = state.initialOverview?.sessionId === owner ? state.initialOverview : null;
  state.initialOverview = null;
  const statusLoad = loadWhatsAppStatus(overview?.status);
  fetchRecentActivity(15).then(() => {
    if (isCurrentProfile()) renderSseFeed();
  }).catch(() => {});

  if (!state.activeSessionId || !isBotWaLinked(getActiveSessionObj())) {
    await statusLoad;
    if (!isCurrentProfile()) return;
    if ($("#kpi-msg-total-pill")) $("#kpi-msg-total-pill").textContent = "0 pesan";
    if ($("#home-inbound-legend")) $("#home-inbound-legend").textContent = "Masuk: 0";
    if ($("#home-outbound-legend")) $("#home-outbound-legend").textContent = "Keluar: 0";
    drawHomeChart(null, homeChartDays);
    if ($("#home-groups-tbody")) {
      renderDashboardHtml($("#home-groups-tbody"), `<tr><td colspan="3" class="um-empty">Hubungkan WhatsApp untuk melihat grup aktif.</td></tr>`);
    }
    return;
  }

  const [, stRes, gRes] = await Promise.all([
    statusLoad,
    overview?.stats ?? botAction("stats", {}, { silent: true }),
    overview?.groups ?? botAction("groups", { page: 1, pageSize: 5, sync: false }, { silent: true }),
  ]);
  if (!isCurrentProfile()) return;

  if (stRes.ok) {
    const inbound = Number(stRes.metrics?.totalInbound ?? stRes.metrics?.inbound ?? 0);
    const outbound = Number(stRes.metrics?.totalOutbound ?? stRes.metrics?.outbound ?? 0);
    if ($("#kpi-msg-total-pill")) $("#kpi-msg-total-pill").textContent = `${(inbound + outbound).toLocaleString("id-ID")} pesan`;
    if ($("#home-inbound-legend")) $("#home-inbound-legend").textContent = `Masuk: ${inbound.toLocaleString("id-ID")}`;
    if ($("#home-outbound-legend")) $("#home-outbound-legend").textContent = `Keluar: ${outbound.toLocaleString("id-ID")}`;
    if (overview?.chart) {
      drawHomeChart(overview.chart, homeChartDays);
    } else if (overview) {
      const chart = $("#home-activity-chart");
      if (chart) renderStatisticsLineChart(chart, [], { inbound, outbound });
    } else {
      loadHomeActivityChart(homeChartDays);
    }
  } else if (overview?.chart) {
    drawHomeChart(overview.chart, homeChartDays);
  } else if (!overview) {
    loadHomeActivityChart(homeChartDays);
  }

  const tbody = $("#home-groups-tbody");
  if (tbody) {
    if (gRes.ok && gRes.items?.length) {
      renderDashboardHtml(tbody, gRes.items
        .slice(0, 5)
        .map(
          (g) => `
        <tr class="um-row">
          <td class="um-name" title="${esc(g.jid)}">${esc(g.subject || g.jid)}</td>
          <td class="text-right"><span class="um-status ${g.active ? "is-active" : "home-standby"}">${g.active ? "Aktif" : "Standby"}</span></td>
        </tr>`
        )
        .join(""));
    } else {
      renderDashboardHtml(tbody, `<tr><td colspan="2" class="um-empty">Belum ada grup terdeteksi.</td></tr>`);
    }
  }
}

/* ==================== MODUL: SEMUA BOT ==================== */
function loadBotsOverview() {
  const grid = $("#all-bots-grid");
  const countEl = $("#all-bots-count");
  const sessions = getLinkedSessions();
  if (countEl) countEl.textContent = `${sessions.length} bot`;
  if (!grid) return;

  if (!sessions.length) {
    renderDashboardHtml(grid, `
      <article class="md:col-span-2 xl:col-span-3 bg-light-surface-container-lowest border border-light-outline-variant rounded-xl p-5 flex flex-col items-start gap-3 max-w-xl">
        <div>
          <h3 class="font-title text-[14.5px] font-semibold text-light-on-surface">Belum ada profil bot</h3>
          <p class="gd-subtitle">Tambahkan bot pertama Anda untuk mulai mengelola grup.</p>
        </div>
        <button type="button" data-open-new-bot-modal="1" class="gd-btn gd-btn-primary">+ Tambah bot pertama</button>
      </article>`);
    return;
  }

  let totalActiveG = 0;
  let totalMaxG = 0;
  let onlineCount = 0;

  const cardsHtml = sessions
    .map((s) => {
      const isSelected = s.sessionId === state.activeSessionId;
      const title = s.label || "Bot WhatsApp";
      const linkedWa = isBotWaLinked(s);
      if (linkedWa) onlineCount++;
      const phone = getSessionPhone(s) || "Belum terhubung";
      const planRaw = String(s.planCode || "free").toLowerCase();
      const planKey = planRaw.startsWith("max") ? "max" : planRaw.startsWith("pro") ? "pro" : "free";
      const maxG = Number(s.maxGroups || (planKey === "max" ? 100 : planKey === "pro" ? 20 : 2));
      const activeG = Number(s.activeGroups ?? s.activeGroupsCount ?? 0);
      totalActiveG += activeG;
      totalMaxG += maxG;
      const pct = Math.min(100, Math.round((activeG / Math.max(1, maxG)) * 100));
      const isFull = maxG > 0 && activeG >= maxG;

      const isBusiness = s.botMode === "business";
      const modeLabel = isBusiness ? "Bot Bisnis" : "Bot Komunitas";
      const modeIcon = isBusiness ? "storefront" : "groups";
      const modeClass = isBusiness ? "is-business" : "is-community";
      const avatarUrl = linkedWa ? String(s.avatarUrl || "").trim() : "";
      const quotaLabel = isBusiness ? "Grup bisnis terpakai" : "Grup komunitas terpakai";
      const statusLabel = linkedWa ? "Terhubung" : "Offline";

      return `
      <article class="bot-card ${modeClass} ${isSelected ? "is-selected" : ""}" data-bot-mode="${isBusiness ? "business" : "community"}" data-bot-online="${linkedWa ? "1" : "0"}" data-bot-plan="${planKey}" data-bot-active-groups="${activeG}" data-bot-max-groups="${maxG}">
        <div class="bot-card-band">
          <span class="bot-card-mode-pill">
            <span class="material-symbols-outlined bot-card-mode-ico" aria-hidden="true">${modeIcon}</span>
            <span>${modeLabel}</span>
          </span>
          <span class="bot-card-status ${linkedWa ? "is-online" : ""}">
            <span class="bot-dot ${linkedWa ? "is-online" : ""}" aria-hidden="true"></span>
            <span>${statusLabel}</span>
          </span>
        </div>

        <div class="bot-card-body">
          <div class="bot-card-top">
            <div class="bot-card-identity">
              <div class="bot-card-avatar ${modeClass}${avatarUrl ? " has-photo" : ""}" aria-hidden="true">
                ${avatarUrl ? `<img src="${esc(avatarUrl)}" alt="" class="pb-bot-avatar-img" decoding="async" data-fallback-icon="${modeIcon}" />` : `<span class="material-symbols-outlined">${modeIcon}</span>`}
              </div>
              <div class="bot-card-id">
                <strong class="bot-card-name" title="${esc(title)}">${esc(title)}</strong>
                <span class="bot-card-phone" title="${esc(phone)}">${esc(phone)}</span>
              </div>
            </div>
            <details class="group-more bot-card-menu">
              <summary class="gd-icon-btn" aria-label="Opsi bot ${esc(title)}" title="Opsi lainnya">
                <svg width="16" height="16" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
                  <circle cx="12" cy="5" r="2" />
                  <circle cx="12" cy="12" r="2" />
                  <circle cx="12" cy="19" r="2" />
                </svg>
              </summary>
              <div class="gd-menu-popover">
                <button type="button" class="bot-menu-item" data-rename-bot="${esc(s.sessionId)}">Ubah nama</button>
                <button type="button" class="bot-menu-item" data-config-bot="${esc(s.sessionId)}">Koneksi WA</button>
                <button type="button" class="bot-menu-item" data-upgrade-bot="${esc(s.sessionId)}">Upgrade paket</button>
                <div class="bot-menu-sep"></div>
                <button type="button" class="gd-menu-danger" data-delete-bot="${esc(s.sessionId)}">Hapus bot</button>
              </div>
            </details>
          </div>

          <div class="bot-quota">
            <div class="bot-quota-row">
              <span>${quotaLabel}</span>
              <strong class="${isFull ? "is-full" : ""}">${activeG} / ${maxG}</strong>
            </div>
            <div class="bot-quota-track" aria-hidden="true">
              <div class="bot-quota-fill ${modeClass} ${isFull ? "is-full" : ""}" style="width:${pct}%"></div>
            </div>
          </div>

          <div class="bot-card-foot">
            <div class="bot-card-foot-meta">
              <span class="bot-card-plan">${planKey.toUpperCase()}</span>
              <span class="bot-card-type-text">${isBusiness ? "WA · Bisnis" : "WA · Komunitas"}</span>
            </div>
            <button type="button" data-select-bot="${esc(s.sessionId)}" class="gd-btn ${linkedWa ? "gd-btn-primary" : "gd-btn-secondary"} um-btn-sm">
              ${isSelected ? "Buka" : "Pilih"}
            </button>
          </div>
        </div>
      </article>`;
    })
    .join("");

  const addCardHtml = `
    <button type="button" data-open-new-bot-modal="1" class="bot-add-card">
      <span class="bot-add-plus" aria-hidden="true">+</span>
      <span class="bot-add-title">Tambah bot baru</span>
      <span class="bot-add-sub">Hubungkan nomor WhatsApp lain</span>
    </button>`;

  renderDashboardHtml(grid, cardsHtml + addCardHtml);

  if ($("#bots-kpi-slots")) $("#bots-kpi-slots").textContent = `${totalActiveG} / ${totalMaxG}`;
  if ($("#bots-acc-online")) $("#bots-acc-online").textContent = `${onlineCount} terhubung`;
  if ($("#bots-acc-tg")) {
    const linkedTg = Boolean(state.user?.telegramId);
    $("#bots-acc-tg").textContent = linkedTg ? "Terhubung" : "Belum tertaut";
    $("#bots-acc-tg").className = linkedTg ? "text-[.84rem] font-semibold text-light-primary" : "text-[.84rem] font-semibold opacity-65";
  }
  if ($("#bots-kpi-tg")) {
    const linkedTg = Boolean(state.user?.telegramId);
    $("#bots-kpi-tg").textContent = linkedTg ? "Terhubung" : "Belum tertaut";
    $("#bots-kpi-tg").classList.toggle("is-accent", linkedTg);
    $("#bots-kpi-tg").classList.toggle("opacity-65", !linkedTg);
  }
}

// Close bot card 3-dot popovers on outside click, Escape, menu action click, or opening another menu
if (!window.__pibotBotMenuBound) {
  window.__pibotBotMenuBound = true;
  document.addEventListener("click", (event) => {
    const clickedMenu = event.target.closest?.(".bot-card-menu");
    const clickedAction = event.target.closest?.(".bot-card-menu .gd-menu-popover button");
    document.querySelectorAll(".bot-card-menu[open]").forEach((menu) => {
      if (menu !== clickedMenu || clickedAction) {
        menu.removeAttribute("open");
      }
    });
  });
  document.addEventListener("keydown", (event) => {
    if (event.key !== "Escape") return;
    document.querySelectorAll(".bot-card-menu[open]").forEach((menu) => {
      menu.removeAttribute("open");
    });
  });
  document.addEventListener("error", (event) => {
    const img = event.target;
    if (!(img instanceof HTMLImageElement)) return;
    const fallbackIcon = img.dataset.fallbackIcon;
    if (!fallbackIcon) return;
    const box = img.closest(".bot-card-avatar");
    if (!box) return;
    box.classList.remove("has-photo");
    const span = document.createElement("span");
    span.className = "material-symbols-outlined";
    span.textContent = fallbackIcon;
    box.replaceChildren(span);
  }, true);
}

export { loadBotsOverview, loadHomeOverview };
