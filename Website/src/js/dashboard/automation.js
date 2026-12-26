import { apiFetch, captureProfileView } from "./api.js";
import { state } from "./state.js";
import { $, esc, showToast } from "./ui.js";
import { renderDashboardHtml } from "./render.js";

const DAYS = [
  ["mon", "Senin"],
  ["tue", "Selasa"],
  ["wed", "Rabu"],
  ["thu", "Kamis"],
  ["fri", "Jumat"],
  ["sat", "Sabtu"],
  ["sun", "Minggu"],
];

const FAQ_TEMPLATES = {
  harga: {
    keywords: "harga, pricelist, daftar harga",
    reply: "Halo kak! Untuk melihat daftar harga & produk terbaru kami, silakan ketik `katalog` ya.",
  },
  order: {
    keywords: "cara order, pesan, beli, checkout",
    reply: "Cara order gampang banget kak:\n1. Ketik `katalog` untuk lihat kode produk\n2. Ketik `order <KODE> <jumlah>`\n3. Tim kami akan kirim total & info pembayaran.",
  },
  ongkir: {
    keywords: "ongkir, kirim, ekspedisi, kurir",
    reply: "Kami melayani pengiriman ke seluruh Indonesia via JNE, J&T, SiCepat, dan Anteraja. Kirim kecamatan tujuan kakak ya untuk cek ongkir.",
  },
  alamat: {
    keywords: "alamat, lokasi, toko, maps",
    reply: "Alamat toko kami ada di: [isi alamat toko Anda]. Buka setiap hari sesuai jam operasional.",
  },
};

let faqsCache = [];
let faqFilter = "all";
let faqQuery = "";
let hoursMode = "24h";
let bound = false;

function hasCustomHours(hours = {}) {
  return DAYS.some(([key]) => {
    const d = hours?.[key];
    return d && (d.closed || (d.open && d.close));
  });
}

function defaultWeekdaysHours() {
  const out = {};
  DAYS.forEach(([key]) => {
    const isWeekend = key === "sat" || key === "sun";
    out[key] = isWeekend
      ? { open: "", close: "", closed: true }
      : { open: "09:00", close: "17:00", closed: false };
  });
  return out;
}

function setHoursMode(mode) {
  hoursMode = mode === "custom" ? "custom" : "24h";
  document.querySelectorAll("[data-hours-mode]").forEach((btn) => {
    const active = btn.dataset.hoursMode === hoursMode;
    btn.classList.toggle("is-active", active);
    btn.setAttribute("aria-pressed", String(active));
  });
  const note = $("#biz-hours-24h-note");
  const customWrap = $("#biz-hours-custom-wrap");
  if (note) note.hidden = hoursMode !== "24h";
  if (customWrap) customWrap.hidden = hoursMode !== "custom";
}

function setFaqFormOpen(open) {
  const wrap = $("#biz-faq-form-wrap");
  if (wrap) wrap.hidden = !open;
}

function renderHoursGrid(hours = {}) {
  const host = $("#biz-hours-grid");
  if (!host) return;
  const html = DAYS.map(([key, label]) => {
    const d = hours?.[key] || {};
    const closed = Boolean(d.closed);
    const open = d.open || "";
    const close = d.close || "";
    return `
      <div class="biz-hours-row ${closed ? "is-closed" : ""}" data-day="${key}">
        <strong class="biz-hours-day">${label}</strong>
        <label class="biz-day-toggle" title="Tutup hari ${label}">
          <input type="checkbox" class="biz-day-closed sr-only" ${closed ? "checked" : ""} aria-label="Tutup hari ${label}" />
          <span class="biz-day-toggle-track" aria-hidden="true"></span>
          <span class="biz-day-toggle-label">${closed ? "Tutup" : "Buka"}</span>
        </label>
        <div class="biz-hours-times" ${closed ? "hidden" : ""}>
          <input type="time" class="um-input biz-day-open" value="${esc(open)}" aria-label="Jam buka ${label}" ${closed ? "disabled" : ""} />
          <span class="opacity-50 text-[12px]" aria-hidden="true">–</span>
          <input type="time" class="um-input biz-day-close" value="${esc(close)}" aria-label="Jam tutup ${label}" ${closed ? "disabled" : ""} />
        </div>
        <span class="biz-hours-closed-label" ${closed ? "" : "hidden"}>Tutup seharian</span>
      </div>`;
  }).join("");
  renderDashboardHtml(host, html);
}

function applyHoursPreset(preset) {
  if (preset === "24h") {
    setHoursMode("24h");
    return;
  }
  setHoursMode("custom");
  const next = {};
  if (preset === "weekdays") {
    DAYS.forEach(([key]) => {
      const isWeekend = key === "sat" || key === "sun";
      next[key] = isWeekend
        ? { open: "", close: "", closed: true }
        : { open: "09:00", close: "17:00", closed: false };
    });
  } else if (preset === "everyday") {
    DAYS.forEach(([key]) => {
      next[key] = { open: "08:00", close: "21:00", closed: false };
    });
  }
  renderHoursGrid(next);
}

function collectHours() {
  if (hoursMode === "24h") return {};
  const out = {};
  document.querySelectorAll("#biz-hours-grid .biz-hours-row").forEach((row) => {
    const day = row.dataset.day;
    const closed = Boolean(row.querySelector(".biz-day-closed")?.checked);
    const open = row.querySelector(".biz-day-open")?.value || "";
    const close = row.querySelector(".biz-day-close")?.value || "";
    if (closed || (open && close)) {
      out[day] = { open, close, closed };
    }
  });
  return out;
}

function resetFaqForm() {
  if ($("#biz-faq-id")) $("#biz-faq-id").value = "";
  if ($("#biz-faq-form-title")) $("#biz-faq-form-title").textContent = "Aturan Balasan Baru";
  if ($("#biz-faq-keywords")) $("#biz-faq-keywords").value = "";
  if ($("#biz-faq-match")) $("#biz-faq-match").value = "contains";
  if ($("#biz-faq-priority")) $("#biz-faq-priority").value = "0";
  if ($("#biz-faq-enabled")) $("#biz-faq-enabled").checked = true;
  if ($("#biz-faq-reply")) $("#biz-faq-reply").value = "";
  if ($("#btn-biz-faq-submit")) $("#btn-biz-faq-submit").textContent = "Simpan Aturan";
}

function updateFaqStats() {
  const active = faqsCache.filter((r) => r.enabled).length;
  const inactive = faqsCache.length - active;
  if ($("#biz-faq-stat-all")) $("#biz-faq-stat-all").textContent = String(faqsCache.length);
  if ($("#biz-faq-stat-active")) $("#biz-faq-stat-active").textContent = String(active);
  if ($("#biz-faq-stat-inactive")) $("#biz-faq-stat-inactive").textContent = String(inactive);
  document.querySelectorAll("[data-faq-pill]").forEach((btn) => {
    btn.classList.toggle("is-active", btn.dataset.faqPill === faqFilter);
  });
}

function renderKeywordChips(keywords = []) {
  const list = Array.isArray(keywords) ? keywords.filter(Boolean) : [];
  if (!list.length) return `<span class="opacity-50">-</span>`;
  const shown = list.slice(0, 3).map((kw) => `<span class="biz-kw-chip">${esc(kw)}</span>`).join("");
  const extra = list.length > 3 ? `<span class="biz-kw-chip is-more" title="${esc(list.slice(3).join(", "))}">+${list.length - 3}</span>` : "";
  return `<div class="biz-kw-list">${shown}${extra}</div>`;
}

function renderFaqs(list = faqsCache) {
  faqsCache = list;
  updateFaqStats();
  const tbody = $("#biz-faq-tbody");
  if (!tbody) return;
  if (!list.length) {
    renderDashboardHtml(
      tbody,
      `<tr><td colspan="6"><div class="biz-empty-box">
        <strong>Belum ada balasan otomatis</strong>
        <p>Pilih template cepat untuk mulai, atau buat aturan baru sesuai kebutuhan toko.</p>
        <div class="flex flex-wrap justify-center gap-1.5 mt-1">
          <button type="button" class="biz-template-chip" data-faq-quick-add="harga">+ Harga</button>
          <button type="button" class="biz-template-chip" data-faq-quick-add="order">+ Cara Order</button>
          <button type="button" class="biz-template-chip" data-faq-quick-add="ongkir">+ Ongkir</button>
          <button type="button" class="biz-template-chip" data-faq-quick-add="alamat">+ Alamat</button>
          <button type="button" id="btn-biz-faq-empty-add" class="gd-btn gd-btn-primary um-btn-sm">+ Buat Manual</button>
        </div>
      </div></td></tr>`
    );
    return;
  }
  const q = faqQuery.trim().toLowerCase();
  const filtered = list.filter((r) => {
    if (faqFilter === "active" && !r.enabled) return false;
    if (faqFilter === "inactive" && r.enabled) return false;
    if (!q) return true;
    const kws = (r.keywords || []).join(" ").toLowerCase();
    return kws.includes(q) || String(r.reply_text || "").toLowerCase().includes(q);
  });
  if (!filtered.length) {
    renderDashboardHtml(
      tbody,
      `<tr><td colspan="6"><div class="biz-empty-box"><strong>Tidak ada FAQ yang cocok</strong><p>Coba ubah filter status atau kata kunci pencarian.</p></div></td></tr>`
    );
    return;
  }
  const matchLabel = { contains: "Mengandung", starts_with: "Diawali", exact: "Persis" };
  renderDashboardHtml(
    tbody,
    filtered
      .map(
        (r) => `
      <tr class="${r.enabled ? "" : "opacity-60"}">
        <td>
          ${renderKeywordChips(r.keywords)}
          <span class="biz-match-hint">${esc(matchLabel[r.match_type] || r.match_type)}</span>
        </td>
        <td>
          <div class="biz-reply-preview" title="${esc(r.reply_text)}">${esc(r.reply_text)}</div>
        </td>
        <td class="text-center tabular-nums text-[12.5px]">${Number(r.priority || 0)}</td>
        <td class="text-right tabular-nums text-[12.5px] ${Number(r.hit_count || 0) > 0 ? "font-semibold" : "opacity-50"}">${Number(r.hit_count || 0)}</td>
        <td class="text-center">
          <label class="biz-faq-switch" title="${r.enabled ? "Nonaktifkan aturan" : "Aktifkan aturan"}">
            <input type="checkbox" class="sr-only biz-faq-toggle-chk" data-faq-toggle-enabled="${r.id}" ${r.enabled ? "checked" : ""} aria-label="${r.enabled ? "Nonaktifkan" : "Aktifkan"} FAQ" />
            <span class="biz-faq-switch-track" aria-hidden="true"></span>
          </label>
        </td>
        <td class="text-right whitespace-nowrap">
          <button type="button" class="gd-btn gd-btn-secondary um-btn-sm" data-faq-edit="${r.id}">Edit</button>
          <button type="button" class="gd-btn gd-btn-secondary um-btn-sm text-light-error" data-faq-del="${r.id}">Hapus</button>
        </td>
      </tr>`
      )
      .join("")
  );
}

function bindEvents() {
  if (bound) return;
  bound = true;

  document.addEventListener("change", async (e) => {
    const faqChk = e.target.closest?.(".biz-faq-toggle-chk");
    if (faqChk && state.activeSessionId) {
      const id = Number(faqChk.dataset.faqToggleEnabled);
      const r = faqsCache.find((x) => x.id === id);
      if (!r) return;
      const nextEnabled = faqChk.checked;
      faqChk.disabled = true;
      try {
        const { data } = await apiFetch(
          `/api/bots/${encodeURIComponent(state.activeSessionId)}/faqs/${id}`,
          {
            method: "PATCH",
            body: JSON.stringify({
              keywords_raw: (r.keywords || []).join(", "),
              match_type: r.match_type || "contains",
              priority: Number(r.priority || 0),
              enabled: nextEnabled,
              reply_text: r.reply_text || "",
            }),
          }
        );
        if (!data.ok) {
          faqChk.checked = !nextEnabled;
          showToast(data.error?.message || data.error || "Gagal mengubah status FAQ.", true);
          return;
        }
        r.enabled = nextEnabled;
        renderFaqs(faqsCache);
        showToast(nextEnabled ? "Aturan FAQ diaktifkan." : "Aturan FAQ dinonaktifkan.");
      } finally {
        faqChk.disabled = false;
      }
      return;
    }

    const chk = e.target.closest?.(".biz-day-closed");
    if (!chk) return;
    const row = chk.closest(".biz-hours-row");
    if (!row) return;
    const closed = chk.checked;
    row.classList.toggle("is-closed", closed);
    const openEl = row.querySelector(".biz-day-open");
    const closeEl = row.querySelector(".biz-day-close");
    const timesWrap = row.querySelector(".biz-hours-times");
    const closedLbl = row.querySelector(".biz-hours-closed-label");
    const toggleLbl = row.querySelector(".biz-day-toggle-label");
    if (openEl) openEl.disabled = closed;
    if (closeEl) closeEl.disabled = closed;
    if (timesWrap) timesWrap.hidden = closed;
    if (closedLbl) closedLbl.hidden = !closed;
    if (toggleLbl) toggleLbl.textContent = closed ? "Tutup" : "Buka";
  });

  document.addEventListener("click", async (e) => {
    const modeBtn = e.target.closest?.("[data-hours-mode]");
    if (modeBtn) {
      const nextMode = modeBtn.dataset.hoursMode;
      setHoursMode(nextMode);
      if (nextMode === "custom" && !hasCustomHours(collectHours())) {
        renderHoursGrid(defaultWeekdaysHours());
      }
      return;
    }
    const presetBtn = e.target.closest?.("[data-hours-preset]");
    if (presetBtn) {
      applyHoursPreset(presetBtn.dataset.hoursPreset);
      return;
    }
    const faqPill = e.target.closest?.("[data-faq-pill]");
    if (faqPill) {
      faqFilter = faqPill.dataset.faqPill || "all";
      renderFaqs(faqsCache);
      return;
    }
    const quickAdd = e.target.closest?.("[data-faq-quick-add]");
    if (quickAdd) {
      const tpl = FAQ_TEMPLATES[quickAdd.dataset.faqQuickAdd];
      resetFaqForm();
      if (tpl) {
        if ($("#biz-faq-keywords")) $("#biz-faq-keywords").value = tpl.keywords;
        if ($("#biz-faq-reply")) $("#biz-faq-reply").value = tpl.reply;
      }
      setFaqFormOpen(true);
      $("#biz-faq-reply")?.focus();
      return;
    }
    if (e.target.closest?.("#btn-biz-faq-refresh")) return loadAutomationFaqs();
    if (e.target.closest?.("#btn-biz-faq-toggle-form") || e.target.closest?.("#btn-biz-faq-empty-add")) {
      resetFaqForm();
      setFaqFormOpen(true);
      $("#biz-faq-keywords")?.focus();
      return;
    }
    if (
      e.target.closest?.("#btn-biz-faq-cancel") ||
      e.target.closest?.("[data-faq-modal-close]") ||
      e.target?.id === "biz-faq-form-wrap"
    ) {
      resetFaqForm();
      setFaqFormOpen(false);
      return;
    }
    const tplBtn = e.target.closest?.("[data-faq-tpl]");
    if (tplBtn) {
      const tpl = FAQ_TEMPLATES[tplBtn.dataset.faqTpl];
      if (!tpl) return;
      if ($("#biz-faq-keywords")) $("#biz-faq-keywords").value = tpl.keywords;
      if ($("#biz-faq-reply")) $("#biz-faq-reply").value = tpl.reply;
      $("#biz-faq-reply")?.focus();
      return;
    }
    const editBtn = e.target.closest?.("[data-faq-edit]");
    if (editBtn) {
      const r = faqsCache.find((x) => x.id === Number(editBtn.dataset.faqEdit));
      if (!r) return;
      $("#biz-faq-id").value = String(r.id);
      if ($("#biz-faq-form-title")) $("#biz-faq-form-title").textContent = "Edit Aturan FAQ";
      $("#biz-faq-keywords").value = (r.keywords || []).join(", ");
      $("#biz-faq-match").value = r.match_type || "contains";
      $("#biz-faq-priority").value = String(r.priority || 0);
      $("#biz-faq-enabled").checked = Boolean(r.enabled);
      $("#biz-faq-reply").value = r.reply_text || "";
      $("#btn-biz-faq-submit").textContent = "Perbarui Aturan";
      setFaqFormOpen(true);
      $("#biz-faq-keywords")?.focus();
      return;
    }
    const delBtn = e.target.closest?.("[data-faq-del]");
    if (delBtn && state.activeSessionId) {
      if (!window.confirm("Hapus aturan FAQ ini?")) return;
      delBtn.disabled = true;
      try {
        const { data } = await apiFetch(
          `/api/bots/${encodeURIComponent(state.activeSessionId)}/faqs/${Number(delBtn.dataset.faqDel)}`,
          { method: "DELETE" }
        );
        if (data.ok) {
          showToast("Aturan FAQ dihapus.");
          loadAutomationFaqs();
        } else {
          showToast(data.error || "Gagal menghapus FAQ.", true);
        }
      } finally {
        delBtn.disabled = false;
      }
    }
  });

  document.addEventListener("input", (e) => {
    if (e.target?.id !== "biz-faq-search") return;
    faqQuery = e.target.value || "";
    renderFaqs(faqsCache);
  });

  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && $("#biz-faq-form-wrap") && !$("#biz-faq-form-wrap").hidden) {
      resetFaqForm();
      setFaqFormOpen(false);
    }
  });

  document.addEventListener("submit", async (e) => {
    if (e.target?.id === "form-biz-faq" && state.activeSessionId) {
      e.preventDefault();
      const id = $("#biz-faq-id")?.value.trim() || "";
      const btn = $("#btn-biz-faq-submit");
      if (btn) {
        btn.disabled = true;
        btn.textContent = "Menyimpan...";
      }
      try {
        const payload = {
          keywords_raw: $("#biz-faq-keywords")?.value.trim() || "",
          match_type: $("#biz-faq-match")?.value || "contains",
          priority: Number($("#biz-faq-priority")?.value || 0),
          enabled: Boolean($("#biz-faq-enabled")?.checked),
          reply_text: $("#biz-faq-reply")?.value.trim() || "",
        };
        const url = id
          ? `/api/bots/${encodeURIComponent(state.activeSessionId)}/faqs/${encodeURIComponent(id)}`
          : `/api/bots/${encodeURIComponent(state.activeSessionId)}/faqs`;
        const method = id ? "PATCH" : "POST";
        const { data } = await apiFetch(url, { method, body: JSON.stringify(payload) });
        if (!data.ok) {
          showToast(data.error?.message || data.error || "Gagal menyimpan aturan FAQ.", true);
          return;
        }
        resetFaqForm();
        setFaqFormOpen(false);
        showToast(id ? "Aturan FAQ diperbarui." : "Aturan FAQ ditambahkan.");
        loadAutomationFaqs();
      } finally {
        if (btn) {
          btn.disabled = false;
          btn.textContent = id ? "Perbarui Aturan" : "Simpan Aturan";
        }
      }
    }

    if (e.target?.id === "form-biz-profile" && state.activeSessionId) {
      e.preventDefault();
      const btn = $("#btn-biz-profile-save");
      if (btn) {
        btn.disabled = true;
        btn.textContent = "Menyimpan...";
      }
      try {
        const payload = {
          business_name: $("#biz-name")?.value.trim() || "",
          category: $("#biz-category")?.value.trim() || "",
          timezone: $("#biz-timezone")?.value || "Asia/Jakarta",
          auto_pause_minutes: Number($("#biz-pause-min")?.value || 30),
          address: $("#biz-address")?.value.trim() || "",
          greeting_message: $("#biz-greeting")?.value.trim() || "",
          away_message: $("#biz-away")?.value.trim() || "",
          operating_hours: collectHours(),
        };
        const { data } = await apiFetch(`/api/bots/${encodeURIComponent(state.activeSessionId)}/business-profile`, {
          method: "PUT",
          body: JSON.stringify(payload),
        });
        if (!data.ok) {
          showToast(data.error?.message || data.error || "Gagal menyimpan profil bisnis.", true);
          return;
        }
        showToast("Profil bisnis & jam operasional disimpan.");
      } finally {
        if (btn) {
          btn.disabled = false;
          btn.textContent = "Simpan Profil";
        }
      }
    }
  });
}

export async function loadAutomationFaqs() {
  bindEvents();
  if (!state.activeSessionId) return;
  const isCurrent = captureProfileView();
  const { data } = await apiFetch(`/api/bots/${encodeURIComponent(state.activeSessionId)}/faqs`);
  if (!isCurrent()) return;
  if (data.ok) renderFaqs(data.faqs || []);
}

export async function loadBusinessProfile() {
  bindEvents();
  if (!state.activeSessionId) return;
  const isCurrent = captureProfileView();
  const { data } = await apiFetch(`/api/bots/${encodeURIComponent(state.activeSessionId)}/business-profile`);
  if (!isCurrent()) return;
  if (!data.ok || !data.profile) {
    renderHoursGrid(defaultWeekdaysHours());
    setHoursMode("24h");
    return;
  }
  const p = data.profile;
  if ($("#biz-name")) $("#biz-name").value = p.business_name || "";
  if ($("#biz-category")) $("#biz-category").value = p.category || "";
  if ($("#biz-timezone")) $("#biz-timezone").value = p.timezone || "Asia/Jakarta";
  if ($("#biz-pause-min")) $("#biz-pause-min").value = String(p.auto_pause_minutes || 30);
  if ($("#biz-address")) $("#biz-address").value = p.address || "";
  if ($("#biz-greeting")) $("#biz-greeting").value = p.greeting_message || "";
  if ($("#biz-away")) $("#biz-away").value = p.away_message || "";
  if (hasCustomHours(p.operating_hours)) {
    renderHoursGrid(p.operating_hours);
    setHoursMode("custom");
  } else {
    renderHoursGrid(defaultWeekdaysHours());
    setHoursMode("24h");
  }
}
