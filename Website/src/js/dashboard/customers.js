import { apiFetch, captureProfileView } from "./api.js";
import { state } from "./state.js";
import { $, esc, fmtDate, showToast } from "./ui.js";
import { renderDashboardHtml } from "./render.js";

let tagsCache = [];
let customersCache = [];
let bound = false;

function renderTags() {
  const host = $("#biz-tags-list");
  const filter = $("#biz-customer-tag-filter");
  if (host) {
    if (!tagsCache.length) {
      renderDashboardHtml(host, `<span class="gd-subtitle">Belum ada label.</span>`);
    } else {
      renderDashboardHtml(
        host,
        tagsCache
          .map(
            (t) => `
          <span class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full text-[12px] font-semibold" style="background:${esc(t.color)}20;color:${esc(t.color)}">
            <span>${esc(t.name)}</span>
            <button type="button" data-del-tag="${t.id}" aria-label="Hapus label ${esc(t.name)}" class="opacity-70 hover:opacity-100">&times;</button>
          </span>`
          )
          .join("")
      );
    }
  }
  if (filter) {
    const prev = filter.value || "0";
    renderDashboardHtml(
      filter,
      `<option value="0">Semua label</option>` +
        tagsCache.map((t) => `<option value="${t.id}">${esc(t.name)}</option>`).join("")
    );
    filter.value = prev;
  }
}

function renderCustomers() {
  const total = customersCache.length;
  const adminCount = customersCache.filter((c) => c.handoff_active).length;
  const botCount = total - adminCount;
  if ($("#biz-cust-stat-total")) $("#biz-cust-stat-total").textContent = String(total);
  if ($("#biz-cust-stat-bot")) $("#biz-cust-stat-bot").textContent = String(botCount);
  if ($("#biz-cust-stat-admin")) $("#biz-cust-stat-admin").textContent = String(adminCount);

  const tbody = $("#biz-customers-tbody");
  if (!tbody) return;
  if (!customersCache.length) {
    renderDashboardHtml(
      tbody,
      `<tr><td colspan="6"><div class="biz-empty-box"><strong>Belum ada pelanggan tercatat</strong><p>Saat pelanggan mengirim pesan ke WhatsApp bisnis Anda, kontak mereka otomatis masuk ke sini.</p></div></td></tr>`
    );
    return;
  }
  renderDashboardHtml(
    tbody,
    customersCache
      .map((c) => {
        const currentTagIds = new Set((c.tags || []).map((t) => t.id));
        const badges = (c.tags || [])
          .map(
            (t) =>
              `<span class="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] font-semibold mr-1 mb-1" style="background:${esc(t.color)}20;color:${esc(t.color)}">${esc(t.name)}<button type="button" data-unassign-tag="${c.id}:${t.id}" aria-label="Hapus ${esc(t.name)}" class="opacity-70 hover:opacity-100">&times;</button></span>`
          )
          .join("");
        const addOptions = tagsCache.filter((t) => !currentTagIds.has(t.id));
        const tagAssign = addOptions.length
          ? `<select class="h-6 px-1 rounded border border-light-outline-variant text-[11px]" data-assign-tag="${c.id}" aria-label="Tambah label"><option value="">+ Label</option>${addOptions.map((t) => `<option value="${t.id}">${esc(t.name)}</option>`).join("")}</select>`
          : "";
        const spent = Number(c.total_spent || 0);
        const orderInfo = `${Number(c.total_orders || 0)} order · Rp ${spent.toLocaleString("id-ID")}`;
        return `
        <tr>
          <td>
            <strong class="block">${esc(c.name || c.phone || c.jid)}</strong>
            <small class="opacity-70 font-mono">${esc(c.phone || "")}</small>
          </td>
          <td>${badges}${tagAssign || (!badges ? `<span class="opacity-50">-</span>` : "")}</td>
          <td>
            <span class="badge ${c.handoff_active ? "badge-muted" : "badge-green"}">
              ${c.handoff_active ? "Mode Admin" : "Bot Aktif"}
            </span>
          </td>
          <td class="max-w-[200px]">
            <div class="truncate">${esc(c.notes || "-")}</div>
            <small class="opacity-65 tabular-nums">${esc(orderInfo)}</small>
          </td>
          <td class="whitespace-nowrap">${c.last_message_at ? esc(fmtDate(c.last_message_at)) : "-"}</td>
          <td class="text-right whitespace-nowrap">
            <button type="button" class="gd-btn gd-btn-secondary um-btn-sm" data-toggle-handoff="${c.id}" data-handoff-next="${c.handoff_active ? "0" : "1"}">
              ${c.handoff_active ? "Aktifkan Bot" : "Ambil Alih"}
            </button>
          </td>
        </tr>`;
      })
      .join("")
  );
}

function bindEvents() {
  if (bound) return;
  bound = true;

  document.addEventListener("submit", async (e) => {
    if (e.target?.id !== "form-biz-tag" || !state.activeSessionId) return;
    e.preventDefault();
    const name = $("#biz-tag-name")?.value.trim() || "";
    const color = $("#biz-tag-color")?.value || "#16a34a";
    if (!name) return;
    const { data } = await apiFetch(`/api/bots/${encodeURIComponent(state.activeSessionId)}/tags`, {
      method: "POST",
      body: JSON.stringify({ name, color }),
    });
    if (!data.ok) {
      showToast(data.error?.message || data.error || "Gagal menambah label.", true);
      return;
    }
    if ($("#biz-tag-name")) $("#biz-tag-name").value = "";
    showToast(`Label "${name}" ditambahkan.`);
    await loadCustomersSection();
  });

  document.addEventListener("click", async (e) => {
    if (e.target.closest?.("#btn-biz-tag-toggle")) {
      const panel = $("#biz-tag-panel");
      if (panel) panel.hidden = !panel.hidden;
      return;
    }
    if (e.target.closest?.("#btn-biz-tag-close")) {
      if ($("#biz-tag-panel")) $("#biz-tag-panel").hidden = true;
      return;
    }
    if (e.target.closest?.("#btn-biz-customers-refresh")) {
      return loadCustomersSection();
    }
    const delTag = e.target.closest?.("[data-del-tag]");
    if (delTag && state.activeSessionId) {
      if (!window.confirm("Hapus label ini?")) return;
      const id = Number(delTag.dataset.delTag);
      const { data } = await apiFetch(`/api/bots/${encodeURIComponent(state.activeSessionId)}/tags/${id}`, {
        method: "DELETE",
      });
      if (data.ok) {
        showToast("Label dihapus.");
        await loadCustomersSection();
      }
      return;
    }
    const unassign = e.target.closest?.("[data-unassign-tag]");
    if (unassign && state.activeSessionId) {
      const [cid, tid] = String(unassign.dataset.unassignTag).split(":").map(Number);
      const c = customersCache.find((x) => x.id === cid);
      if (!c) return;
      const nextIds = (c.tags || []).map((t) => t.id).filter((id) => id !== tid);
      const { data } = await apiFetch(
        `/api/bots/${encodeURIComponent(state.activeSessionId)}/customers/${cid}/tags`,
        { method: "POST", body: JSON.stringify({ tag_ids: nextIds }) }
      );
      if (data.ok) {
        showToast("Label dilepas dari pelanggan.");
        await loadCustomersOnly();
      }
      return;
    }
    const toggleBtn = e.target.closest?.("[data-toggle-handoff]");
    if (toggleBtn && state.activeSessionId) {
      const cid = Number(toggleBtn.dataset.toggleHandoff);
      const c = customersCache.find((x) => x.id === cid);
      if (!c) return;
      const next = toggleBtn.dataset.handoffNext === "1";
      const { data } = await apiFetch(`/api/bots/${encodeURIComponent(state.activeSessionId)}/customers/${cid}`, {
        method: "PATCH",
        body: JSON.stringify({ name: c.name, address: c.address, notes: c.notes, handoff_active: next }),
      });
      if (data.ok) {
        showToast(next ? "Bot dijeda untuk pelanggan ini (Mode Admin)." : "Bot diaktifkan kembali untuk pelanggan ini.");
        await loadCustomersOnly();
      }
    }
  });

  document.addEventListener("change", async (e) => {
    if (e.target?.id === "biz-customer-tag-filter") {
      loadCustomersOnly();
      return;
    }
    const assignSel = e.target.closest?.("[data-assign-tag]");
    if (assignSel && state.activeSessionId) {
      const cid = Number(assignSel.dataset.assignTag);
      const tid = Number(assignSel.value);
      assignSel.value = "";
      if (!tid) return;
      const c = customersCache.find((x) => x.id === cid);
      if (!c) return;
      const nextIds = Array.from(new Set([...(c.tags || []).map((t) => t.id), tid]));
      const { data } = await apiFetch(
        `/api/bots/${encodeURIComponent(state.activeSessionId)}/customers/${cid}/tags`,
        { method: "POST", body: JSON.stringify({ tag_ids: nextIds }) }
      );
      if (data.ok) {
        showToast("Label ditambahkan ke pelanggan.");
        await loadCustomersOnly();
      }
    }
  });

  let searchTimer;
  document.addEventListener("input", (e) => {
    if (e.target?.id !== "biz-customer-search") return;
    clearTimeout(searchTimer);
    searchTimer = setTimeout(loadCustomersOnly, 250);
  });
}

async function loadCustomersOnly() {
  if (!state.activeSessionId) return;
  const isCurrent = captureProfileView();
  const q = encodeURIComponent($("#biz-customer-search")?.value.trim() || "");
  const tagId = encodeURIComponent($("#biz-customer-tag-filter")?.value || "0");
  const { data } = await apiFetch(
    `/api/bots/${encodeURIComponent(state.activeSessionId)}/customers?q=${q}&tag_id=${tagId}`
  );
  if (!isCurrent()) return;
  if (data.ok) {
    customersCache = data.customers || [];
    renderCustomers();
  }
}

export async function loadCustomersSection() {
  bindEvents();
  if (!state.activeSessionId) return;
  const isCurrent = captureProfileView();
  const { data: tagData } = await apiFetch(`/api/bots/${encodeURIComponent(state.activeSessionId)}/tags`);
  if (!isCurrent()) return;
  if (tagData.ok) {
    tagsCache = tagData.tags || [];
    renderTags();
  }
  await loadCustomersOnly();
}
