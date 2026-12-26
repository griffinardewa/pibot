import { apiFetch, captureProfileView } from "./api.js";
import { state } from "./state.js";
import { $, esc, showToast } from "./ui.js";
import { renderDashboardHtml } from "./render.js";

let productsCache = [];
let activeFilter = "all";
let bound = false;

function fmtRp(n) {
  return "Rp " + Number(n || 0).toLocaleString("id-ID");
}

function setFormOpen(open) {
  const wrap = $("#biz-prod-form-wrap");
  if (wrap) wrap.hidden = !open;
}

function resetForm() {
  if ($("#biz-prod-id")) $("#biz-prod-id").value = "";
  if ($("#biz-prod-form-title")) $("#biz-prod-form-title").textContent = "Tambah Produk Baru";
  if ($("#biz-prod-name")) $("#biz-prod-name").value = "";
  if ($("#biz-prod-sku")) $("#biz-prod-sku").value = "";
  if ($("#biz-prod-price")) $("#biz-prod-price").value = "0";
  if ($("#biz-prod-stock")) $("#biz-prod-stock").value = "10";
  if ($("#biz-prod-category")) $("#biz-prod-category").value = "";
  if ($("#biz-prod-desc")) $("#biz-prod-desc").value = "";
  if ($("#biz-prod-preorder")) $("#biz-prod-preorder").checked = false;
  if ($("#biz-prod-active")) $("#biz-prod-active").checked = true;
  if ($("#btn-biz-prod-submit")) $("#btn-biz-prod-submit").textContent = "Simpan Produk";
}

function syncPendingOrdersBadge(count) {
  const n = Math.max(0, Number(count || 0));
  document.querySelectorAll("[data-orders-pending-badge]").forEach((el) => {
    el.textContent = String(n);
    el.hidden = n === 0;
  });
}

function updateStats() {
  const total = productsCache.length;
  const active = productsCache.filter((p) => p.active).length;
  const po = productsCache.filter((p) => p.is_preorder).length;
  const empty = productsCache.filter((p) => !p.is_preorder && Number(p.stock || 0) <= 0).length;
  if ($("#biz-prod-stat-total")) $("#biz-prod-stat-total").textContent = String(total);
  if ($("#biz-prod-stat-active")) $("#biz-prod-stat-active").textContent = String(active);
  if ($("#biz-prod-stat-po")) $("#biz-prod-stat-po").textContent = String(po);
  if ($("#biz-prod-stat-empty")) $("#biz-prod-stat-empty").textContent = String(empty);

  document.querySelectorAll("[data-prod-pill]").forEach((el) => {
    el.classList.toggle("is-active", el.dataset.prodPill === activeFilter);
  });
}

function renderProducts() {
  updateStats();
  const tbody = $("#biz-prod-tbody");
  if (!tbody) return;
  const list =
    activeFilter === "active"
      ? productsCache.filter((p) => p.active)
      : activeFilter === "preorder"
      ? productsCache.filter((p) => p.is_preorder)
      : activeFilter === "empty"
      ? productsCache.filter((p) => !p.is_preorder && Number(p.stock || 0) <= 0)
      : productsCache;
  if (!list.length) {
    const isEmptyAll = !productsCache.length;
    renderDashboardHtml(
      tbody,
      `<tr><td colspan="6"><div class="biz-empty-box"><strong>${isEmptyAll ? "Belum ada produk di katalog" : "Tidak ada produk di filter ini"}</strong><p>${isEmptyAll ? "Klik tombol + Tambah Produk di kanan atas untuk mulai mengisi katalog." : "Coba pilih filter lain atau ubah kata kunci pencarian."}</p></div></td></tr>`
    );
    return;
  }
  renderDashboardHtml(
    tbody,
    list
      .map(
        (p) => `
      <tr>
        <td class="font-mono font-semibold whitespace-nowrap">${esc(p.sku || "-")}</td>
        <td>
          <strong class="block">${esc(p.name)}</strong>
          ${p.category ? `<small class="opacity-70">${esc(p.category)}</small>` : ""}
        </td>
        <td class="tabular-nums whitespace-nowrap font-medium">${esc(fmtRp(p.price))}</td>
        <td class="tabular-nums">${p.is_preorder ? "PO" : Number(p.stock || 0)}</td>
        <td><span class="badge ${p.active ? "badge-green" : "badge-muted"}">${p.active ? "Aktif" : "Nonaktif"}</span></td>
        <td class="text-right whitespace-nowrap">
          <button type="button" class="gd-btn gd-btn-secondary um-btn-sm" data-prod-edit="${p.id}">Edit</button>
          <button type="button" class="gd-btn gd-btn-secondary um-btn-sm text-light-error" data-prod-del="${p.id}">Hapus</button>
        </td>
      </tr>`
      )
      .join("")
  );
}

function bindEvents() {
  if (bound) return;
  bound = true;

  document.addEventListener("submit", async (e) => {
    if (e.target?.id !== "form-biz-product" || !state.activeSessionId) return;
    e.preventDefault();
    const id = $("#biz-prod-id")?.value.trim() || "";
    const submitBtn = $("#btn-biz-prod-submit");
    if (submitBtn) {
      submitBtn.disabled = true;
      submitBtn.textContent = "Menyimpan...";
    }
    try {
      const payload = {
        name: $("#biz-prod-name")?.value.trim() || "",
        sku: $("#biz-prod-sku")?.value.trim() || "",
        price: Number($("#biz-prod-price")?.value || 0),
        stock: Number($("#biz-prod-stock")?.value || 0),
        category: $("#biz-prod-category")?.value.trim() || "",
        description: $("#biz-prod-desc")?.value.trim() || "",
        is_preorder: Boolean($("#biz-prod-preorder")?.checked),
        active: Boolean($("#biz-prod-active")?.checked),
      };
      const url = id
        ? `/api/bots/${encodeURIComponent(state.activeSessionId)}/products/${encodeURIComponent(id)}`
        : `/api/bots/${encodeURIComponent(state.activeSessionId)}/products`;
      const method = id ? "PATCH" : "POST";
      const { data } = await apiFetch(url, { method, body: JSON.stringify(payload) });
      if (!data.ok) {
        showToast(data.error?.message || data.error || "Gagal menyimpan produk.", true);
        return;
      }
      resetForm();
      setFormOpen(false);
      showToast(id ? "Produk diperbarui." : "Produk ditambahkan ke katalog.");
      loadCatalogSection();
    } finally {
      if (submitBtn) {
        submitBtn.disabled = false;
        submitBtn.textContent = id ? "Perbarui Produk" : "Simpan Produk";
      }
    }
  });

  document.addEventListener("click", async (e) => {
    const pill = e.target.closest?.("[data-prod-pill]");
    if (pill) {
      activeFilter = pill.dataset.prodPill || "all";
      renderProducts();
      return;
    }
    if (e.target.closest?.("#btn-biz-prod-refresh")) return loadCatalogSection();
    if (e.target.closest?.("#btn-biz-prod-toggle-form") || e.target.closest?.("#btn-biz-prod-empty-add")) {
      resetForm();
      setFormOpen(true);
      $("#biz-prod-name")?.focus();
      return;
    }
    if (
      e.target.closest?.("#btn-biz-prod-cancel") ||
      e.target.closest?.("[data-prod-modal-close]") ||
      e.target?.id === "biz-prod-form-wrap"
    ) {
      resetForm();
      setFormOpen(false);
      return;
    }
    const editBtn = e.target.closest?.("[data-prod-edit]");
    if (editBtn) {
      const p = productsCache.find((x) => x.id === Number(editBtn.dataset.prodEdit));
      if (!p) return;
      $("#biz-prod-id").value = String(p.id);
      if ($("#biz-prod-form-title")) $("#biz-prod-form-title").textContent = `Edit Produk: ${p.name}`;
      $("#biz-prod-name").value = p.name || "";
      $("#biz-prod-sku").value = p.sku || "";
      $("#biz-prod-price").value = String(p.price || 0);
      $("#biz-prod-stock").value = String(p.stock || 0);
      $("#biz-prod-category").value = p.category || "";
      $("#biz-prod-desc").value = p.description || "";
      $("#biz-prod-preorder").checked = Boolean(p.is_preorder);
      $("#biz-prod-active").checked = Boolean(p.active);
      $("#btn-biz-prod-submit").textContent = "Perbarui Produk";
      setFormOpen(true);
      $("#biz-prod-name")?.focus();
      return;
    }
    const delBtn = e.target.closest?.("[data-prod-del]");
    if (delBtn && state.activeSessionId) {
      if (!window.confirm("Hapus produk ini dari katalog?")) return;
      delBtn.disabled = true;
      try {
        const { data } = await apiFetch(
          `/api/bots/${encodeURIComponent(state.activeSessionId)}/products/${Number(delBtn.dataset.prodDel)}`,
          { method: "DELETE" }
        );
        if (data.ok) {
          showToast("Produk dihapus.");
          loadCatalogSection();
        } else {
          showToast(data.error || "Gagal menghapus produk.", true);
        }
      } finally {
        delBtn.disabled = false;
      }
    }
  });

  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && $("#biz-prod-form-wrap") && !$("#biz-prod-form-wrap").hidden) {
      resetForm();
      setFormOpen(false);
    }
  });

  let searchTimer;
  document.addEventListener("input", (e) => {
    if (e.target?.id !== "biz-prod-search") return;
    clearTimeout(searchTimer);
    searchTimer = setTimeout(loadCatalogSection, 250);
  });
}

export async function loadCatalogSection() {
  bindEvents();
  if (!state.activeSessionId) return;
  const isCurrent = captureProfileView();
  const q = encodeURIComponent($("#biz-prod-search")?.value.trim() || "");
  const [prodRes, ordRes] = await Promise.all([
    apiFetch(`/api/bots/${encodeURIComponent(state.activeSessionId)}/products?q=${q}`),
    apiFetch(`/api/bots/${encodeURIComponent(state.activeSessionId)}/orders?status=all`).catch(() => null),
  ]);
  if (!isCurrent()) return;
  if (prodRes?.data?.ok) {
    productsCache = prodRes.data.products || [];
    renderProducts();
  }
  if (ordRes?.data?.ok) {
    const orders = ordRes.data.orders || [];
    const pending = orders.filter((o) => o.status === "new" || o.status === "awaiting_payment" || o.status === "paid").length;
    syncPendingOrdersBadge(pending);
  }
}
