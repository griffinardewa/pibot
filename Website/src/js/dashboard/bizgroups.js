import { apiFetch, botAction, captureProfileView } from "./api.js";
import { state } from "./state.js";
import { $, esc, showToast } from "./ui.js";
import { renderDashboardHtml } from "./render.js";

let groupsCache = [];
let selectedJid = "";
let currentGroupGoodbyeText = "";
let searchQuery = "";
let bound = false;

function renderList() {
  const host = $("#bizg-list");
  if (!host) return;
  if (!groupsCache.length) {
    renderDashboardHtml(
      host,
      `<p class="group-list-message">Belum ada grup terdeteksi. Undang bot ke grup WhatsApp, lalu sinkronkan.</p>`
    );
    return;
  }
  const q = searchQuery.trim().toLowerCase();
  const filtered = !q
    ? groupsCache
    : groupsCache.filter((g) => String(g.subject || g.jid || "").toLowerCase().includes(q));
  if (!filtered.length) {
    renderDashboardHtml(host, `<p class="group-list-message">Tidak ada grup yang cocok dengan pencarian.</p>`);
    return;
  }
  const active = filtered.filter((g) => g.active);
  const inactive = filtered.filter((g) => !g.active);
  const renderRow = (g) => `<div class="group-list-item ${g.jid === selectedJid ? "is-selected" : ""}">
    <button type="button" class="group-select" data-bizg-select="${esc(g.jid)}" aria-pressed="${g.jid === selectedJid ? "true" : "false"}">
      <span class="group-name">${esc(g.subject || g.jid)}</span>
      <span class="group-meta">${Number(g.participantCount || 0)} anggota · ${g.antiLink ? "Anti-link aktif" : "Anti-link mati"}</span>
      <span class="material-symbols-outlined group-row-chevron" aria-hidden="true">chevron_right</span>
    </button>
  </div>`;
  let html = "";
  if (active.length) html += active.map(renderRow).join("");
  if (inactive.length) {
    html += inactive.map((g) => `<div class="group-available-row ${g.jid === selectedJid ? "is-selected" : ""}">
      <button type="button" class="group-name" data-bizg-select="${esc(g.jid)}" aria-pressed="${g.jid === selectedJid ? "true" : "false"}">${esc(g.subject || g.jid)}</button>
      <span class="group-meta">${Number(g.participantCount || 0)} anggota</span>
      <span class="badge badge-muted shrink-0">Nonaktif</span>
    </div>`).join("");
  }
  renderDashboardHtml(host, html);
}

async function openGroupDetail(groupJid) {
  selectedJid = groupJid;
  renderList();
  const empty = $("#bizg-detail-empty");
  const card = $("#bizg-detail");
  if (empty) empty.hidden = true;
  if (!card) return;
  card.hidden = false;
  const g = groupsCache.find((x) => x.jid === groupJid);
  if ($("#bizg-detail-title")) $("#bizg-detail-title").textContent = g?.subject || groupJid;
  if ($("#bizg-detail-sub")) {
    $("#bizg-detail-sub").textContent = `${Number(g?.participantCount || 0)} anggota · ${g?.active ? "Bot aktif di grup ini" : "Bot belum diaktifkan"}`;
  }
  const isCurrent = captureProfileView();
  const res = await botAction("groupinfo", { groupJid }, { silent: true });
  if (!isCurrent() || selectedJid !== groupJid) return;
  const s = res?.settings || g || {};
  const isActive = Boolean(s.active ?? g?.active);
  if ($("#bizg-chk-antilink")) $("#bizg-chk-antilink").checked = Boolean(s.antiLink);
  if ($("#bizg-chk-antispam")) $("#bizg-chk-antispam").checked = Boolean(s.antiSpam);
  if ($("#bizg-chk-welcome")) $("#bizg-chk-welcome").checked = Boolean(s.welcome);
  if ($("#bizg-welcome-text")) $("#bizg-welcome-text").value = s.welcomeText || "";
  currentGroupGoodbyeText = s.goodbyeText || "";
  const toggleBtn = $("#btn-bizg-toggle-active");
  if (toggleBtn) {
    toggleBtn.textContent = isActive ? "Nonaktifkan" : "Aktifkan";
    toggleBtn.dataset.nextActive = isActive ? "0" : "1";
  }
}

async function submitGroupAction(action) {
  if (!state.activeSessionId || !selectedJid) return;
  const { data } = await apiFetch(
    `/api/bots/${encodeURIComponent(state.activeSessionId)}/groups/${encodeURIComponent(selectedJid)}/actions`,
    { method: "POST", body: JSON.stringify({ action, args: {} }) }
  );
  if (data?.ok) {
    showToast(action === "open" ? "Perintah buka grup PO dikirim." : "Perintah tutup grup PO dikirim.");
  } else {
    showToast(data?.error?.message || data?.error || "Gagal menjalankan aksi grup.", true);
  }
}

function bindEvents() {
  if (bound) return;
  bound = true;

  document.addEventListener("input", (e) => {
    if (e.target?.id !== "bizg-search") return;
    searchQuery = e.target.value || "";
    renderList();
  });

  document.addEventListener("click", async (e) => {
    if (e.target.closest?.("#btn-bizg-sync") || e.target.closest?.("[data-bizg-sync-trigger]")) {
      return loadBizGroupsSection({ sync: true });
    }
    const selBtn = e.target.closest?.("[data-bizg-select]");
    if (selBtn) {
      return openGroupDetail(selBtn.dataset.bizgSelect);
    }
    if (e.target.closest?.("#btn-bizg-open-po")) return submitGroupAction("open");
    if (e.target.closest?.("#btn-bizg-close-po")) return submitGroupAction("close");

    const toggleBtn = e.target.closest?.("#btn-bizg-toggle-active");
    if (toggleBtn && selectedJid) {
      const next = toggleBtn.dataset.nextActive === "1";
      const res = await botAction(next ? "groupon" : "groupoff", { groupJid: selectedJid });
      if (res?.ok) {
        showToast(next ? "Bot diaktifkan di grup ini." : "Bot dinonaktifkan di grup ini.");
        await loadBizGroupsSection({ sync: false });
        await openGroupDetail(selectedJid);
      }
    }
  });

  document.addEventListener("change", async (e) => {
    if (!selectedJid) return;
    const map = {
      "bizg-chk-antilink": ["antilink", "Anti-link kompetitor"],
      "bizg-chk-antispam": ["antispam", "Anti-spam"],
      "bizg-chk-welcome": ["welcome", "Sambutan reseller"],
    };
    const item = map[e.target?.id];
    if (!item) return;
    const [setting, label] = item;
    const enabled = Boolean(e.target.checked);
    const res = await botAction("groupguard", { groupJid: selectedJid, setting, enabled }, { silent: true });
    if (res?.ok) {
      showToast(`${label} ${enabled ? "diaktifkan" : "dimatikan"}.`);
    } else {
      e.target.checked = !enabled;
      showToast(res?.error || `Gagal mengubah ${label}.`, true);
    }
  });

  document.addEventListener("submit", async (e) => {
    if (!selectedJid) return;
    if (e.target?.id === "form-bizg-welcome") {
      e.preventDefault();
      const welcomeText = $("#bizg-welcome-text")?.value.trim() || "";
      const res = await botAction("groupmessages", { groupJid: selectedJid, welcomeText, goodbyeText: currentGroupGoodbyeText });
      if (res?.ok) showToast("Pesan sambutan reseller disimpan.");
      return;
    }
    if (e.target?.id === "form-bizg-announce") {
      e.preventDefault();
      const text = $("#bizg-announce-text")?.value.trim() || "";
      if (!text) return;
      const res = await botAction("sendgroup", { groupJid: selectedJid, text });
      if (res?.ok) {
        if ($("#bizg-announce-text")) $("#bizg-announce-text").value = "";
        showToast("Pengumuman dikirim ke grup bisnis.");
      } else {
        showToast(res?.error || "Gagal mengirim pengumuman.", true);
      }
    }
  });
}

export async function loadBizGroupsSection({ sync = false } = {}) {
  bindEvents();
  if (!state.activeSessionId) return;
  const isCurrent = captureProfileView();
  const res = await botAction("groups", { page: 1, pageSize: 50, sync }, { silent: true });
  if (!isCurrent()) return;
  if (!res?.ok) {
    renderDashboardHtml($("#bizg-list"), `<p class="group-list-message">${esc(res?.error || "Hubungkan WhatsApp untuk melihat daftar grup.")}</p>`);
    if ($("#bizg-detail-empty")) $("#bizg-detail-empty").hidden = false;
    if ($("#bizg-detail")) $("#bizg-detail").hidden = true;
    return;
  }
  groupsCache = res.items || [];
  const activeCount = Number(res.activeGroupsCount ?? groupsCache.filter((g) => g.active).length);
  const maxGroups = Number(res.maxGroups || 0);
  if ($("#bizg-quota")) $("#bizg-quota").textContent = `${activeCount} / ${maxGroups}`;
  const pct = maxGroups > 0 ? Math.min(100, Math.round((activeCount / maxGroups) * 100)) : 0;
  const bar = $("#bizg-quota-bar");
  if (bar) {
    bar.style.width = `${pct}%`;
    bar.classList.toggle("is-full", maxGroups > 0 && activeCount >= maxGroups);
  }
  renderList();
  if (selectedJid && groupsCache.some((g) => g.jid === selectedJid)) {
    openGroupDetail(selectedJid);
  } else {
    selectedJid = "";
    if ($("#bizg-detail-empty")) $("#bizg-detail-empty").hidden = false;
    if ($("#bizg-detail")) $("#bizg-detail").hidden = true;
  }
}
