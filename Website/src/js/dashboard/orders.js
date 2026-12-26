import { apiFetch, captureProfileView } from "./api.js";
import { state } from "./state.js";
import { $, $$, esc, showToast } from "./ui.js";
import { renderDashboardHtml } from "./render.js";

const STATUS_META = {
  new: ["Baru", "badge-muted"],
  awaiting_payment: ["Menunggu Bayar", "badge-muted"],
  paid: ["Perlu Dikirim", "badge-green"],
  shipped: ["Dikirim", "badge-green"],
  completed: ["Selesai", "badge-green"],
  cancelled: ["Batal", "badge-red"],
};

let allOrders = [];
let activeFilter = "all";
let searchQuery = "";
let bound = false;

function fmtRp(n) {
  return "Rp " + Number(n || 0).toLocaleString("id-ID");
}

function updateStatsAndPills() {
  const unpaid = allOrders.filter((o) => o.status === "new" || o.status === "awaiting_payment").length;
  const toShip = allOrders.filter((o) => o.status === "paid").length;
  const shipped = allOrders.filter((o) => o.status === "shipped").length;
  const completed = allOrders.filter((o) => o.status === "completed").length;
  const cancelled = allOrders.filter((o) => o.status === "cancelled").length;
  const pending = unpaid + toShip;
  const rev = allOrders
    .filter((o) => o.status === "paid" || o.status === "shipped" || o.status === "completed")
    .reduce((sum, o) => sum + Number(o.total || 0), 0);
  if ($("#biz-ord-stat-all")) $("#biz-ord-stat-all").textContent = String(allOrders.length);
  if ($("#biz-ord-stat-unpaid")) $("#biz-ord-stat-unpaid").textContent = String(unpaid);
  if ($("#biz-ord-stat-toship")) $("#biz-ord-stat-toship").textContent = String(toShip);
  if ($("#biz-ord-stat-shipped")) $("#biz-ord-stat-shipped").textContent = String(shipped);
  if ($("#biz-ord-stat-completed")) $("#biz-ord-stat-completed").textContent = String(completed);
  if ($("#biz-ord-stat-cancelled")) $("#biz-ord-stat-cancelled").textContent = String(cancelled);
  if ($("#biz-ord-stat-rev")) $("#biz-ord-stat-rev").textContent = fmtRp(rev);

  $$("[data-orders-pending-badge]").forEach((el) => {
    el.textContent = String(pending);
    el.hidden = pending === 0;
  });

  $$("[data-order-pill]").forEach((el) => {
    el.classList.toggle("is-active", el.dataset.orderPill === activeFilter);
  });
}

function renderOrders() {
  updateStatsAndPills();
  const tbody = $("#biz-orders-tbody");
  if (!tbody) return;
  const q = searchQuery.trim().toLowerCase();
  const byStatus =
    activeFilter === "all"
      ? allOrders
      : activeFilter === "awaiting_payment"
      ? allOrders.filter((o) => o.status === "new" || o.status === "awaiting_payment")
      : allOrders.filter((o) => o.status === activeFilter);
  const list = !q
    ? byStatus
    : byStatus.filter((o) => {
        const itemsTxt = (o.items || []).map((i) => i.name).join(" ").toLowerCase();
        return (
          String(o.invoice_no || "").toLowerCase().includes(q) ||
          String(o.customer_name || "").toLowerCase().includes(q) ||
          String(o.customer_phone || "").toLowerCase().includes(q) ||
          itemsTxt.includes(q)
        );
      });

  if (!list.length) {
    renderDashboardHtml(
      tbody,
      `<tr><td colspan="7"><div class="biz-empty-box"><strong>Belum ada pesanan di filter ini</strong><p>${q ? "Coba ubah kata kunci pencarian pesanan." : "Pesanan otomatis masuk saat pelanggan mengetik <code>order KODE jumlah</code> di chat pribadi WhatsApp."}</p></div></td></tr>`
    );
    return;
  }
  renderDashboardHtml(
    tbody,
    list
      .map((o) => {
        const [label, cls] = STATUS_META[o.status] || [o.status, "badge-muted"];
        const itemsTxt = (o.items || []).map((i) => `${i.name} x${i.qty}`).join(", ");
        const resiTxt = o.tracking_no ? `${o.courier ? o.courier + " " : ""}${o.tracking_no}` : "-";
        return `
        <tr>
          <td class="font-mono font-semibold whitespace-nowrap">${esc(o.invoice_no)}</td>
          <td>
            <strong class="block">${esc(o.customer_name || o.customer_phone || "-")}</strong>
            <small class="opacity-70 font-mono">${esc(o.customer_phone || "")}</small>
          </td>
          <td class="max-w-[200px] truncate" title="${esc(itemsTxt)}">${esc(itemsTxt || "-")}</td>
          <td class="tabular-nums whitespace-nowrap font-semibold">${esc(fmtRp(o.total))}</td>
          <td><span class="badge ${cls}">${esc(label)}</span></td>
          <td class="font-mono text-[12px] whitespace-nowrap">${esc(resiTxt)}</td>
          <td class="text-right whitespace-nowrap">
            ${o.status === "new" || o.status === "awaiting_payment" ? `<button type="button" class="gd-btn gd-btn-primary um-btn-sm" data-order-status="${o.id}" data-next="paid">Konfirmasi Bayar</button>` : ""}
            ${o.status === "paid" ? `<button type="button" class="gd-btn gd-btn-secondary um-btn-sm" data-order-ship="${o.id}">Input Resi</button>` : ""}
            ${o.status === "shipped" ? `<button type="button" class="gd-btn gd-btn-secondary um-btn-sm" data-order-status="${o.id}" data-next="completed">Selesai</button>` : ""}
            ${o.status === "new" || o.status === "awaiting_payment" || o.status === "paid" ? `<button type="button" class="gd-btn um-btn-danger um-btn-sm" data-order-status="${o.id}" data-next="cancelled">Batal</button>` : ""}
            <button type="button" class="gd-btn gd-btn-secondary um-btn-sm" data-order-chat="${esc(o.customer_phone || "")}" data-goto="inbox" title="Buka Inbox CS">Chat</button>
          </td>
        </tr>`;
      })
      .join("")
  );
}

function bindEvents() {
  if (bound) return;
  bound = true;

  document.addEventListener("click", async (e) => {
    if (e.target.closest?.("#btn-biz-orders-refresh")) return loadOrdersSection();

    const pill = e.target.closest?.("[data-order-pill]");
    if (pill) {
      activeFilter = pill.dataset.orderPill || "all";
      renderOrders();
      return;
    }

    if (
      e.target.closest?.("#btn-biz-ship-cancel") ||
      e.target.closest?.("[data-ship-modal-close]") ||
      e.target?.id === "biz-ship-panel"
    ) {
      if ($("#biz-ship-panel")) $("#biz-ship-panel").hidden = true;
      return;
    }

    const chatBtn = e.target.closest?.("[data-order-chat]");
    if (chatBtn) {
      const phone = chatBtn.dataset.orderChat || "";
      if (phone) {
        try { sessionStorage.setItem("pibot_open_inbox_jid", phone); } catch {}
      }
      return;
    }

    const statusBtn = e.target.closest?.("[data-order-status]");
    if (statusBtn && state.activeSessionId) {
      const id = Number(statusBtn.dataset.orderStatus);
      const o = allOrders.find((x) => x.id === id);
      if (!o) return;
      const next = statusBtn.dataset.next;
      if (next === "cancelled" && !window.confirm(`Batalkan pesanan ${o.invoice_no}? Stok produk akan dikembalikan.`)) {
        return;
      }
      statusBtn.disabled = true;
      try {
        const { data } = await apiFetch(
          `/api/bots/${encodeURIComponent(state.activeSessionId)}/orders/${id}`,
          {
            method: "PATCH",
            body: JSON.stringify({ status: next, courier: o.courier, tracking_no: o.tracking_no, notes: o.notes }),
          }
        );
        if (data.ok) {
          showToast(data.notified ? "Status diperbarui & notifikasi WA dikirim." : "Status pesanan diperbarui.");
          loadOrdersSection();
        } else {
          showToast(data.error || "Gagal memperbarui pesanan.", true);
        }
      } finally {
        statusBtn.disabled = false;
      }
      return;
    }

    const shipBtn = e.target.closest?.("[data-order-ship]");
    if (shipBtn) {
      const o = allOrders.find((x) => x.id === Number(shipBtn.dataset.orderShip));
      if (!o) return;
      $("#biz-ship-order-id").value = String(o.id);
      if ($("#biz-ship-inv")) $("#biz-ship-inv").textContent = o.invoice_no;
      if ($("#biz-ship-courier")) $("#biz-ship-courier").value = o.courier || "JNE";
      if ($("#biz-ship-tracking")) $("#biz-ship-tracking").value = o.tracking_no || "";
      if ($("#biz-ship-panel")) $("#biz-ship-panel").hidden = false;
      $("#biz-ship-tracking")?.focus();
    }
  });

  document.addEventListener("input", (e) => {
    if (e.target?.id !== "biz-orders-search") return;
    searchQuery = e.target.value || "";
    renderOrders();
  });

  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && $("#biz-ship-panel") && !$("#biz-ship-panel").hidden) {
      $("#biz-ship-panel").hidden = true;
    }
  });

  document.addEventListener("submit", async (e) => {
    if (e.target?.id !== "form-biz-ship" || !state.activeSessionId) return;
    e.preventDefault();
    const id = Number($("#biz-ship-order-id")?.value || 0);
    const o = allOrders.find((x) => x.id === id);
    if (!o) return;
    const courier = $("#biz-ship-courier")?.value || "JNE";
    const tracking = $("#biz-ship-tracking")?.value.trim() || "";
    if (!tracking) return;
    const saveBtn = $("#btn-biz-ship-save");
    if (saveBtn) saveBtn.disabled = true;
    try {
      const { data } = await apiFetch(
        `/api/bots/${encodeURIComponent(state.activeSessionId)}/orders/${id}`,
        {
          method: "PATCH",
          body: JSON.stringify({ status: "shipped", courier, tracking_no: tracking, notes: o.notes }),
        }
      );
      if (data.ok) {
        if ($("#biz-ship-panel")) $("#biz-ship-panel").hidden = true;
        showToast("Resi disimpan & status diubah ke Dikirim.");
        loadOrdersSection();
      } else {
        showToast(data.error || "Gagal menyimpan resi.", true);
      }
    } finally {
      if (saveBtn) saveBtn.disabled = false;
    }
  });
}

export async function loadOrdersSection() {
  bindEvents();
  if (!state.activeSessionId) return;
  const isCurrent = captureProfileView();
  const { data } = await apiFetch(`/api/bots/${encodeURIComponent(state.activeSessionId)}/orders?status=all`);
  if (!isCurrent()) return;
  if (data.ok) {
    allOrders = data.orders || [];
    renderOrders();
  }
}
