import { apiFetch } from "./api.js";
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
        const badges = (c.tags || [])
          .map((t) => `<span class="inline-block px-2 py-0.5 rounded-full text-[11px] font-semibold mr-1" style="background:${esc(t.color)}20;color:${esc(t.color)}">${esc(t.name)}</span>`)
          .join("");
        return `
        <tr>
          <td>
            <strong class="block">${esc(c.name || c.phone || c.jid)}</strong>
            <small class="opacity-70 font-mono">${esc(c.phone || "")}</small>
          </td>
          <td>${badges || `<span class="opacity-50">-</span>`}</td>
          <td>
            <span class="badge ${c.handoff_active ? "badge-muted" : "badge-green"}">
              ${c.handoff_active ? "Mode Admin" : "Bot Aktif"}
            </span>
          </td>
          <td class="max-w-[200px] truncate">${esc(c.notes || "-")}</td>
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

  document.addEventListener("change", (e) => {
    if (e.target?.id === "biz-customer-tag-filter") {
      loadCustomersOnly();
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
  const q = encodeURIComponent($("#biz-customer-search")?.value.trim() || "");
  const tagId = encodeURIComponent($("#biz-customer-tag-filter")?.value || "0");
  const { data } = await apiFetch(
    `/api/bots/${encodeURIComponent(state.activeSessionId)}/customers?q=${q}&tag_id=${tagId}`
  );
  if (data.ok) {
    customersCache = data.customers || [];
    renderCustomers();
  }
}

export async function loadCustomersSection() {
  bindEvents();
  if (!state.activeSessionId) return;
  const { data: tagData } = await apiFetch(`/api/bots/${encodeURIComponent(state.activeSessionId)}/tags`);
  if (tagData.ok) {
    tagsCache = tagData.tags || [];
    renderTags();
  }
  await loadCustomersOnly();
}
