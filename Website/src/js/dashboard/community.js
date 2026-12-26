import { chooseOption, getPendingChoice, pendingSwitches, toggleSwitch } from "./switches.js";
import { apiFetch, botAction, captureProfileView } from "./api.js";
import { $, $$, confirmAction, esc, hasRenderedDashboardView, kvCard, on, openInfoModal, showToast } from "./ui.js";
import { GUARD_KEYS, state } from "./state.js";
import { getActiveSessionObj, isBotWaLinked } from "./sessions.js";
import { renderDashboardHtml } from "./render.js";

const GROUP_MESSAGE_FIELDS = ["gd-welcome-text", "gd-goodbye-text", "gd-rules-text"];
const groupMessageDirty = new Map();
let nativeMembers = [];
const actionLabels = { open:"Buka grup", close:"Tutup grup", invite:"Tautan undangan", reset_invite:"Reset undangan", join_requests:"Permintaan masuk", approval:"Persetujuan", approve:"Setujui", reject:"Tolak", members:"Anggota" };
const actionStatuses = { queued:"Menunggu", sending:"Diproses", sent:"Berhasil", failed:"Gagal", unknown:"Hasil belum diketahui", canceled:"Dibatalkan" };

function groupPath(groupJid = state.selectedGroupJid) {
  return `/api/bots/${encodeURIComponent(state.activeSessionId)}/groups/${encodeURIComponent(groupJid)}`;
}

function renderNativeMembers() {
  const target=$("#gd-member-list");
  if(!target) return;
  const query=($("#gd-member-search")?.value || "").toLowerCase();
  const members=nativeMembers.filter(m => `${m.jid} ${m.name || ""} ${m.role}`.toLowerCase().includes(query));
  renderDashboardHtml(target,members.map(m => `<div class="pw-row"><div class="min-w-0"><span class="truncate">${esc(m.name || m.jid)} · ${esc(m.role)}${m.active===false?" · keluar":""}</span><p class="text-[11px] opacity-70">${Number(m.messages || 0)} pesan · ${Number(m.commands || 0)} perintah · ${m.lastSeen ? esc(new Date(m.lastSeen).toLocaleString("id-ID")):"belum diamati"}</p></div><button type="button" class="um-link-btn" data-native-member="${esc(m.jid)}">Atur</button></div>`).join("") || '<p class="um-empty">Belum ada anggota yang ditampilkan.</p>');
}

function renderGroupActionResult(item) {
  const output=$("#gd-action-result");
  if(!output || item.status!=="sent") return;
  const result=item.result || {};
  if(result.link) renderDashboardHtml(output,`<label class="um-field"><span>Tautan undangan</span><input readonly class="um-input" value="${esc(result.link)}" /></label>`);
  if(Array.isArray(result.requests)) renderDashboardHtml(output,result.requests.map(r => `<div class="pw-row"><span>${esc(r.jid)}</span><div class="flex gap-1"><button type="button" class="gd-btn gd-btn-primary um-btn-sm" data-native-group-action="approve" data-native-group-arg="${esc(r.jid)}">Setujui</button><button type="button" class="gd-btn gd-btn-secondary um-btn-sm" data-native-group-action="reject" data-native-group-arg="${esc(r.jid)}">Tolak</button></div></div>`).join("") || '<p class="um-empty">Tidak ada permintaan masuk.</p>');
  if(Array.isArray(result.members)) {nativeMembers=result.members; renderNativeMembers();}
  if(result.approvalRequired != null && $("#gd-approval-mode")) $("#gd-approval-mode").value=result.approvalRequired ? "on" : "off";
}

async function loadGroupOperations(groupJid=state.selectedGroupJid) {
  if(!groupJid || !$("#gd-operations-list")) return;
  const current=captureProfileView();
  const path=groupPath(groupJid);
  const [a,s,m,reports]=await Promise.all([apiFetch(path+"/actions"),apiFetch(path+"/schedules"),apiFetch(path+"/members?limit=100&days=30"),apiFetch(path+"/reports")]);
  if(!current() || state.selectedGroupJid!==groupJid) return;
  if(a.data.ok){
    const items=a.data.actions || [];
    renderDashboardHtml($("#gd-operations-list"),items.map(i => `<div class="pw-row"><div class="min-w-0"><span>${esc(actionLabels[i.action] || i.action)}</span><p class="text-[11px] opacity-65 truncate">${esc(i.error || new Date(i.createdAt).toLocaleString("id-ID"))}</p></div><button type="button" class="gd-btn gd-btn-secondary um-btn-sm" data-group-result="${esc(i.id)}">${esc(actionStatuses[i.status] || i.status)}</button></div>`).join("") || '<p class="um-empty">Belum ada operasi.</p>');
    const memberList=items.find(i=>i.action==="members"&&i.status==="sent");
    if(memberList && !m.data.ok) {nativeMembers=memberList.result?.members || [];renderNativeMembers();}
  }
  if(m.data.ok){nativeMembers=m.data.members || [];renderNativeMembers();}
  else if($("#gd-member-list") && !nativeMembers.length){
    const errMsg = (typeof m.data.error === "string" ? m.data.error : m.data.error?.message) || m.data.message || "Gagal memuat anggota grup.";
    renderDashboardHtml($("#gd-member-list"),`<p class="um-empty">${esc(errMsg)}</p>`);
  }
  if(reports.data.ok) renderDashboardHtml($("#gd-reports-list"),(reports.data.reports || []).map(i=>`<div class="pw-row"><div class="min-w-0"><span>#${i.id} · ${esc(i.target)}</span><p class="text-[12px]">${esc(i.reason)} · ${esc(i.status)}</p></div>${i.status==="open"?`<div class="flex gap-1 flex-wrap"><button type="button" class="gd-btn gd-btn-secondary um-btn-sm" data-report-id="${i.id}" data-report-decision="warn">Warning</button><button type="button" class="gd-btn gd-btn-secondary um-btn-sm" data-report-id="${i.id}" data-report-decision="resolve">Selesai</button><button type="button" class="gd-btn gd-btn-secondary um-btn-sm" data-report-id="${i.id}" data-report-decision="dismiss">Tolak</button></div>`:""}</div>`).join("") || '<p class="um-empty">Belum ada laporan.</p>');
  if(s.data.ok) renderDashboardHtml($("#gd-schedule-list"),(s.data.schedules || []).map(i=>`<div class="pw-row"><div><span>${esc(actionLabels[i.action])} · ${esc(i.frequency)}</span><p class="text-[11px]">${esc(new Date(i.nextRunAt).toLocaleString("id-ID",{timeZone:i.timezone}))} · ${esc(i.status)}</p></div>${i.status==="active"?`<button type="button" class="gd-btn gd-btn-secondary um-btn-sm" data-cancel-group-schedule="${esc(i.id)}">Batal</button>`:""}</div>`).join("") || '<p class="um-empty">Belum ada jadwal.</p>');
}

async function submitNativeGroupAction(action, argument="") {
  const groupJid=state.selectedGroupJid,sessionId=state.activeSessionId;
  if(!groupJid) return;
  if(["reset_invite","close","approve","reject"].includes(action) && !(await confirmAction({title:actionLabels[action],message:"Terapkan perubahan ini pada grup WhatsApp?",confirmText:"Terapkan"}))) return;
  const current=captureProfileView();
  const {data}=await apiFetch(groupPath(groupJid)+"/actions",{method:"POST",body:JSON.stringify({action,argument,idempotencyKey:crypto.randomUUID()})});
  if(!data.ok) {showToast(data.message || data.error || "Gagal mengantrekan tindakan.",true);return;}
  if(!current() || state.selectedGroupJid!==groupJid) return;
  const status=$("#gd-action-status");
  if(status) status.textContent="Operasi masuk antrean WhatsApp.";
  showToast("Operasi masuk antrean.");
  await loadGroupOperations(groupJid);
  if(!data.id) return;
  for(let i=0;i<20;i++){
    await new Promise(resolve=>setTimeout(resolve,1000));
    if(!current()||state.selectedGroupJid!==groupJid) return;
    const response=await apiFetch(`/api/bots/${encodeURIComponent(sessionId)}/group-actions/${encodeURIComponent(data.id)}`);
    const item=response.data.action;
    if(!item||["queued","sending"].includes(item.status)) continue;
    if(status) status.textContent=`${actionStatuses[item.status]} ${item.error || ""}`;
    if(item.status==="sent") {renderGroupActionResult(item);showToast("Operasi berhasil di WhatsApp.");}
    else showToast(item.error || "Operasi belum berhasil.",true);
    await loadGroupOperations(groupJid);return;
  }
}

function getDirtyMessageFields(groupJid) {
  let set = groupMessageDirty.get(groupJid);
  if (!set) {
    set = new Set();
    groupMessageDirty.set(groupJid, set);
  }
  return set;
}

function shouldSyncMessageField(groupJid, input, changed) {
  if (!input) return false;
  if (changed) return true;
  if (document.activeElement === input) return false;
  return !groupMessageDirty.get(groupJid)?.has(input.id);
}

/* ==================== MODUL 2: USERS ==================== */
async function loadUsers() {
  const isCurrentProfile = captureProfileView();
  const tbody = $("#users-tbody");
  if (!tbody) return;
  if (!state.activeSessionId || !isBotWaLinked(getActiveSessionObj())) {
    renderDashboardHtml(tbody, `<tr><td colspan="7" class="um-empty">Hubungkan WhatsApp untuk melihat daftar member.</td></tr>`);
    if ($("#users-page-info")) $("#users-page-info").textContent = "0 member";
    if ($("#ban-tbody")) {
      renderDashboardHtml($("#ban-tbody"), `<tr><td colspan="4" class="um-empty">Hubungkan WhatsApp untuk melihat daftar blokir.</td></tr>`);
    }
    return;
  }
  const [uRes, bRes] = await Promise.all([
    botAction("users", { page: state.usersPage, pageSize: 10, query: state.usersQuery }, { silent: true }),
    botAction("listban", {}, { silent: true }),
  ]);

  if (!isCurrentProfile()) return;
  if (!uRes.ok) {
    if (hasRenderedDashboardView(tbody)) return;
    renderDashboardHtml(tbody, `<tr><td colspan="7" class="um-empty">${esc(uRes.error || "Gagal memuat member.")}</td></tr>`);
  } else if (!uRes.items?.length) {
    renderDashboardHtml(tbody, `<tr><td colspan="7" class="um-empty">Belum ada member terdaftar.</td></tr>`);
    if ($("#users-page-info")) $("#users-page-info").textContent = "0 member";
  } else {
    if ($("#users-page-info")) $("#users-page-info").textContent = `Halaman ${uRes.page} / ${uRes.totalPages} · ${uRes.total} member`;
    const formatMemberJid = (raw) => {
      const s = String(raw || "").trim();
      const base = s.split("@")[0].split(":")[0].replace(/[^\d+]/g, "");
      if (s.includes("@s.whatsapp.net") && base) return base.startsWith("+") ? base : `+${base}`;
      return s || "-";
    };
    renderDashboardHtml(tbody, uRes.items
      .map(
        (u) => `
      <tr class="um-row">
        <td>
          <span class="um-name">${esc(u.display)}</span>
          <small class="um-jid font-mono">${esc(formatMemberJid(u.jid))}</small>
        </td>
        <td class="um-tier">${esc(u.tier)}</td>
        <td><span class="um-status ${u.active ? "is-active" : "is-expired"}">${u.active ? "Aktif" : "Habis"}</span></td>
        <td class="um-muted">${esc(u.remaining)}</td>
        <td class="um-num">${Number(u.used || 0)} / ${Number(u.limit || 0)}</td>
        <td class="um-muted">${esc(u.note || "-")}</td>
        <td class="text-right">
          <div class="um-row-actions">
            <button type="button" class="um-link-btn" data-u-manage="${esc(u.jid)}" data-u-tier="${esc(String(u.tier || "free").toLowerCase())}" data-u-limit="${Number(u.limit || 0)}">Atur</button>
            <button type="button" class="um-link-btn" data-u-info="${esc(u.jid)}">Info</button>
            <button type="button" class="um-link-btn is-danger" data-u-del="${esc(u.jid)}">Hapus</button>
          </div>
        </td>
      </tr>`
      )
      .join(""));
  }

  const banTbody = $("#ban-tbody");
  if (banTbody) {
    if (bRes.ok && bRes.items?.length) {
      renderDashboardHtml(banTbody, bRes.items
        .map(
          (b) => `
        <tr class="um-row">
          <td><span class="um-name">${esc(b.display)}</span></td>
          <td class="um-muted">${esc(b.reason)}</td>
          <td class="um-muted">${esc(b.bannedAtText)}</td>
          <td class="text-right"><button type="button" class="um-link-btn" data-u-unban="${esc(b.jid)}">Buka blokir</button></td>
        </tr>`
        )
        .join(""));
    } else {
      renderDashboardHtml(banTbody, `<tr><td colspan="4" class="um-empty">Belum ada nomor diblokir.</td></tr>`);
    }
  }
}

async function inspectUser(target) {
  const res = await botAction("user_info", { target });
  if (!res.ok) return;
  openInfoModal(
    `Profil User: ${res.display}`,
    `<div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
      ${kvCard("JID", esc(res.jid))}
      ${kvCard("Status", `${res.active ? "Aktif" : "Nonaktif"} ${res.blacklisted ? "(BLACKLIST)" : ""}`)}
      ${kvCard("Tier", esc(res.tierLabel || res.tier))}
      ${kvCard("Sisa Aktif", esc(res.remaining))}
      ${kvCard("Kuota Harian", `${res.used} / ${res.limit}`)}
      ${kvCard("Pesan / Perintah", `${res.messagesCount} / ${res.commandsCount}`)}
    </div>
    <h4 class="font-label text-label-lg text-light-on-surface mt-2">Data Belajar Adaptif</h4>
    <pre class="p-3 rounded-md bg-light-inverse-surface text-light-inverse-on-surface font-mono text-mono-md overflow-x-auto max-h-60">${esc(JSON.stringify(res.learning || {}, null, 2))}</pre>`
  );
}

function populateGroupPickers(groups = []) {
  if (Array.isArray(groups) && groups.length) {
    state.knownGroups = groups;
  }
  const list = state.knownGroups || [];
  const optionsHtml = list.length
    ? `<option value="">-- Pilih Grup WhatsApp (${list.length}) --</option>` +
      list
        .map(
          (g) =>
            `<option value="${esc(g.jid)}">${esc(g.subject)}${g.participantCount ? ` (${g.participantCount} anggota)` : ""}${g.active ? " ✓" : ""}</option>`
        )
        .join("")
    : `<option value="">Belum ada grup terdeteksi (Sinkronkan di menu Grup)</option>`;

  $$(".group-picker, .group-picker-fill").forEach((sel) => {
    const prev = sel.value;
    renderDashboardHtml(sel, optionsHtml);
    if (prev && list.some((g) => g.jid === prev)) sel.value = prev;
  });
}

async function ensureGroupsLoaded({ forceSync = false, forceReload = false } = {}) {
  const isCurrentProfile = captureProfileView();
  if (!state.activeSessionId || !isBotWaLinked(getActiveSessionObj())) {
    state.knownGroups = [];
    populateGroupPickers([]);
    return;
  }
  if (!forceReload && state.knownGroups.length > 0) {
    populateGroupPickers();
    return;
  }
  const res = await botAction("groups", { page: 1, pageSize: 100, sync: forceSync }, { silent: true });
  if (!isCurrentProfile()) return;
  if (res.ok && Array.isArray(res.items)) {
    populateGroupPickers(res.items);
  }
}

/* ==================== MODUL 3: GROUPS ==================== */

function clearGroupDetail(message = "Pilih grup aktif untuk melihat pengaturannya.") {
  state.groupDetailRequest += 1;
  state.selectedGroupJid = "";
  const card = $("#group-detail-card");
  const empty = $("#group-detail-empty");
  if (card) card.hidden = true;
  if (empty) {
    empty.hidden = false;
    empty.querySelector("p").textContent = message;
  }
}

function markSelectedGroupRow() {
  $$("#groups-tbody [data-group-row]").forEach((row) => {
    const selected = row.dataset.groupRow === state.selectedGroupJid;
    row.classList.toggle("is-selected", selected);
    row.querySelector("[data-g-inspect]")?.setAttribute("aria-pressed", String(selected));
  });
}

async function loadGroups({ forceSync = false } = {}) {
  const request = ++state.groupListRequest;
  const tbody = $("#groups-tbody");
  if (!tbody) return;
  const sess = getActiveSessionObj();
  const maxG = Number(sess?.maxGroups || 2);

  if (!state.activeSessionId || !isBotWaLinked(sess)) {
    clearGroupDetail("Hubungkan WhatsApp untuk melihat detail grup.");
    state.knownGroups = [];
    populateGroupPickers([]);
    if ($("#group-quota-text")) $("#group-quota-text").textContent = `0 / ${maxG}`;
    if ($("#group-quota-bar")) $("#group-quota-bar").style.width = "0%";
    renderDashboardHtml(tbody, `<p class="group-list-message">Hubungkan WhatsApp untuk melihat daftar grup.</p>`);
    return;
  }

  const res = await botAction(
    "groups",
    { page: state.groupsPage, pageSize: 20, query: state.groupsQuery, sync: forceSync },
    { silent: true }
  );
  if (request !== state.groupListRequest) return;
  if (!res.ok) {
    if (hasRenderedDashboardView(tbody)) return;
    clearGroupDetail("Daftar grup belum dapat dimuat.");
    renderDashboardHtml(tbody, `<p class="group-list-message">${esc(res.error || "Gagal memuat daftar grup.")}</p>`);
    return;
  }

  if (Array.isArray(res.items) && !state.groupsQuery) {
    populateGroupPickers(res.items);
  }

  if (res.quotaEnforced > 0) {
    showToast(`${res.quotaEnforced} grup berlebih otomatis dinonaktifkan agar sesuai batas paket (${res.maxGroups} grup).`, false);
  }

  const activeCount = Number(res.activeGroupsCount ?? (res.items || []).filter((g) => g.active).length);
  const maxGroups = Number(res.maxGroups || maxG);
  const quotaFull = activeCount >= maxGroups && state.user?.role !== "admin";
  if ($("#group-quota-text")) $("#group-quota-text").textContent = `${activeCount} / ${maxGroups}`;
  const pct = Math.min(100, Math.round((activeCount / Math.max(1, maxGroups)) * 100));
  const bar = $("#group-quota-bar");
  if (bar) {
    bar.style.width = `${pct}%`;
    bar.classList.toggle("is-full", activeCount >= maxGroups);
  }

  if (!res.items?.length) {
    clearGroupDetail("Belum ada grup yang dapat dipilih.");
    renderDashboardHtml(tbody, state.groupsQuery
      ? '<p class="group-list-message">Tidak ada grup yang cocok dengan pencarian.</p>'
      : '<p class="group-list-message">Belum ada grup terdeteksi. Undang bot ke grup WhatsApp, lalu sinkronkan.</p>');
    if ($(".group-pagination")) $(".group-pagination").hidden = true;
    if ($("#groups-page-info")) $("#groups-page-info").textContent = "Total 0 grup";
    return;
  }

  const pagination = $(".group-pagination");
  if (pagination) pagination.hidden = Number(res.totalPages || 1) <= 1;
  if ($("#groups-page-info")) $("#groups-page-info").textContent = `${res.page} / ${res.totalPages}`;
  if ($("#btn-groups-prev")) $("#btn-groups-prev").disabled = Number(res.page) <= 1;
  if ($("#btn-groups-next")) $("#btn-groups-next").disabled = Number(res.page) >= Number(res.totalPages);
  const registered = res.items.filter((g) => g.registered);
  const activeGroups = registered.filter((g) => g.active);
  const inactiveGroups = registered.filter((g) => !g.active);
  const available = res.items.filter((g) => !g.registered);
  const renderRegisteredRow = (g) => `<div class="group-list-item" data-group-row="${esc(g.jid)}">
    <button type="button" class="group-select" data-g-inspect="${esc(g.jid)}" aria-pressed="false">
      <span class="group-name">${esc(g.subject || g.jid)}</span>
      <span class="group-meta">${Number(g.participantCount || 0)} anggota · sisa ${esc(g.remaining)}</span>
      <span class="material-symbols-outlined group-row-chevron" aria-hidden="true">chevron_right</span>
    </button>
  </div>`;
  const selectedRows = activeGroups.map(renderRegisteredRow).join("");
  const availableRows = [...inactiveGroups, ...available].map((g) => `<div class="group-available-row" ${g.registered ? `data-group-row="${esc(g.jid)}"` : ""}>
    ${g.registered
      ? `<button type="button" class="group-name" data-g-inspect="${esc(g.jid)}" aria-pressed="false">${esc(g.subject || g.jid)}</button>`
      : `<span class="group-name">${esc(g.subject || g.jid)}</span>`}
    <span class="group-meta">${Number(g.participantCount || 0)} anggota</span>
    ${quotaFull ? "" : `<button type="button" class="group-list-action" ${g.registered ? "data-g-reactivate" : "data-g-quickadd"}="${esc(g.jid)}">Aktifkan</button>`}
  </div>`).join("");
  const inactiveCount = inactiveGroups.length + available.length;
  const showInactive = !activeGroups.length || state.groupsQuery ||
    inactiveGroups.some((g) => g.jid === state.selectedGroupJid);
  const availableSection = inactiveCount ? `<details class="group-available" ${showInactive ? "open" : ""}>
    <summary>Belum aktif <span>${inactiveCount}</span></summary>
    ${quotaFull ? '<div class="group-quota-notice">Kuota penuh <button type="button" data-goto="billing:paket">Lihat paket</button></div>' : ""}
    <div class="group-available-list">${availableRows}</div>
  </details>` : "";
  renderDashboardHtml(tbody, selectedRows + availableSection);
  const selectable = res.items.filter((g) => g.registered);
  let previousGroup = state.selectedGroupJid;
  if (!previousGroup) {
    try { previousGroup = sessionStorage.getItem(`pibot:selected-group:${state.activeSessionId}`) || ""; } catch {}
  }
  const selected = selectable.find((g) => g.jid === previousGroup) ||
    selectable.find((g) => g.active) || selectable[0];
  if (selected) {
    markSelectedGroupRow();
    await openGroupDetail(selected.jid);
  } else {
    clearGroupDetail("Aktifkan grup untuk melihat pengaturan moderasinya.");
  }
}

const GROUP_MODE_LABELS = {
  aktif: "Aktif",
  moderasi: "Moderasi",
  hiburan: "Hiburan",
  admin: "Khusus Admin",
  adminonly: "Khusus Admin",
  senyap: "Hening",
  hening: "Hening",
  off: "Off",
  kustom: "Kustom",
  tag: "Wajib Tag",
};

const GROUP_MODE_PRESETS = {
  aktif: { welcome: true, goodbye: false, antilink: true, antispam: true, antitoxic: false, antivirtex: true, antisticker: false, autokick: false },
  moderasi: { welcome: true, goodbye: true, antilink: true, antispam: true, antitoxic: true, antivirtex: true, antisticker: true, autokick: false },
  hiburan: { welcome: true, goodbye: false, antilink: false, antispam: false, antitoxic: false, antivirtex: true, antisticker: false, autokick: false },
  off: { welcome: false, goodbye: false, antilink: false, antispam: false, antitoxic: false, antivirtex: false, antisticker: false, autokick: false },
};

function normalizeGroupMode(mode) {
  const m = String(mode || "aktif").toLowerCase();
  if (m === "adminonly") return "admin";
  if (m === "hening" || m === "silent") return "senyap";
  return m;
}

function detectModeFromGuardButtons() {
  const current = {};
  for (const sw of $$("#gd-guards [data-guard-key]")) {
    current[sw.dataset.guardKey] = sw.getAttribute("aria-checked") === "true";
  }
  for (const [mode, preset] of Object.entries(GROUP_MODE_PRESETS)) {
    if (Object.keys(preset).every((k) => Boolean(current[k]) === preset[k])) return mode;
  }
  return "kustom";
}

function syncGroupModeUi(mode) {
  const normalized = normalizeGroupMode(mode);
  const sel = $("#gd-mode-select");
  if (!sel) return;
  const optionValue = normalized === "admin" ? "adminonly" : normalized === "senyap" ? "hening" : normalized;
  sel.value = ["aktif", "moderasi", "hiburan", "adminonly", "hening", "off", "kustom"].includes(optionValue)
    ? optionValue
    : "kustom";
}

async function loadGroupAutoReplies(groupJid) {
  const listEl = $("#gd-notes-list");
  if (!listEl || !groupJid) return;
  const res = await botAction("groupnotes_list", { groupJid }, { silent: true });
  if (state.selectedGroupJid !== groupJid) return;
  const items = res?.ok && Array.isArray(res.items) ? res.items : [];
  if (!items.length) {
    renderDashboardHtml(listEl, `<div class="um-empty">Belum ada balasan otomatis di grup ini.</div>`);
    return;
  }
  renderDashboardHtml(
    listEl,
    items
      .map(
        (n) => `
      <div class="pw-row">
        <div class="flex flex-col min-w-0">
          <div class="flex items-center gap-2">
            <code class="font-mono text-[12px] font-semibold text-light-primary">${esc(n.keyword)}</code>
            <span class="pw-role-tag">${esc(n.matchType || "exact")} · ${esc(n.minRole || "all")}${n.mediaId ? " · " + esc(n.mediaType) : ""}</span>
          </div>
          <span class="text-[12px] opacity-75 truncate">${esc(n.replyText)}</span>
        </div>
        <button type="button" data-gd-note-del="${esc(n.keyword)}" class="um-link-btn is-danger shrink-0">Hapus</button>
      </div>`
      )
      .join("")
  );
}

async function loadGroupModLogs(groupJid) {
  const listEl = $("#gd-modlog-list");
  if (!listEl || !groupJid) return;
  const res = await botAction("groupmodlogs", { groupJid }, { silent: true });
  if (state.selectedGroupJid !== groupJid) return;
  const items = res?.ok && Array.isArray(res.logs) ? res.logs : [];
  if (!items.length) {
    renderDashboardHtml(listEl, `<div class="um-empty">Belum ada aktivitas moderasi tercatat.</div>`);
    return;
  }
  const labels = {
    delete: "Pesan dihapus",
    warn: "Peringatan",
    kick: "Dikeluarkan",
    foreign_kick: "Tolak non +62",
    lockdown: "Mode darurat",
  };
  renderDashboardHtml(
    listEl,
    items
      .map((l) => {
        const who = l.user_jid ? l.user_jid.split("@")[0] : "-";
        const dt = l.created_at
          ? new Date(l.created_at).toLocaleString("id-ID", { day: "2-digit", month: "short", hour: "2-digit", minute: "2-digit" })
          : "-";
        return `
      <div class="pw-row">
        <div class="flex flex-col min-w-0">
          <div class="flex items-center gap-2">
            <span class="text-[12px] font-semibold">${esc(labels[l.action] || l.action)}</span>
            <span class="font-mono text-[11px] opacity-65 truncate">${esc(who)}</span>
          </div>
          ${l.reason ? `<span class="text-[11.5px] opacity-65 truncate">${esc(l.reason)}</span>` : ""}
        </div>
        <span class="text-[11px] opacity-55 tabular-nums whitespace-nowrap shrink-0">${esc(dt)}</span>
      </div>`;
      })
      .join("")
  );
}

async function openGroupDetail(groupJid, { scroll = false } = {}) {
  const isCurrentProfile = captureProfileView();
  const request = ++state.groupDetailRequest;
  const changed = state.selectedGroupJid !== groupJid;
  if(changed){nativeMembers=[];if($("#gd-action-result"))renderDashboardHtml($("#gd-action-result"),"");renderNativeMembers();}
  state.selectedGroupJid = groupJid;
  try { sessionStorage.setItem(`pibot:selected-group:${state.activeSessionId}`, groupJid); } catch {}
  markSelectedGroupRow();
  const card = $("#group-detail-card");
  const empty = $("#group-detail-empty");
  if (scroll && card?.closest(".group-workspace")?.getBoundingClientRect().width < 880) {
    card.closest(".group-workspace").classList.add("is-detail-open");
  }
  if (changed || card?.hidden) {
    if (card) card.hidden = true;
    if (empty) {
      empty.hidden = false;
      empty.querySelector("p").textContent = "Memuat detail grup…";
    }
  }
  const pending = pendingSwitches("groupguard", groupJid);
  const res = await botAction("groupinfo", { groupJid });
  if (!isCurrentProfile() || request !== state.groupDetailRequest || state.selectedGroupJid !== groupJid) return;
  if (!res.ok) {
    if (!changed && card && !card.hidden) return;
    if (card) card.hidden = true;
    if (empty) {
      empty.hidden = false;
      empty.querySelector("p").textContent = "Detail grup gagal dimuat. Pilih grup untuk mencoba lagi.";
    }
    return;
  }

  if (!card) return;
  if (empty) empty.hidden = true;
  card.hidden = false;
  $("#gd-title").textContent = res.subject || groupJid;
  const adminCount = (res.admins || []).length;
  $("#gd-subtitle").textContent = `${res.participantCount || 0} anggota · ${adminCount} admin · Sisa ${res.remaining}`;
  $("#gd-subtitle").title = res.jid;
  const warnSel = $("#warn-group");
  if (warnSel) {
    if (![...warnSel.options].some((o) => o.value === groupJid)) {
      const opt = document.createElement("option");
      opt.value = groupJid;
      opt.textContent = res.subject || groupJid;
      warnSel.appendChild(opt);
    }
    warnSel.value = groupJid;
    warnSel.dispatchEvent(new Event("change", { bubbles: true }));
  }
  const pendingActive = getPendingChoice("active", groupJid);
  const effectiveActive = pendingActive ? pendingActive.action === "groupon" : Boolean(res.active);
  $("#btn-gd-on").hidden = effectiveActive;
  $("#btn-gd-off").hidden = !effectiveActive;
  const moreMenu = card.querySelector(".group-more");
  if (moreMenu) moreMenu.open = false;
  const settings = res.settings || {};
  const welcomeInput = $("#gd-welcome-text");
  const goodbyeInput = $("#gd-goodbye-text");
  if (changed) groupMessageDirty.get(groupJid)?.clear();
  if (shouldSyncMessageField(groupJid, welcomeInput, changed)) {
    welcomeInput.value = settings.welcomeText || "";
  }
  if (shouldSyncMessageField(groupJid, goodbyeInput, changed)) {
    goodbyeInput.value = settings.goodbyeText || "";
  }
  const mc = settings.modConfig || {};
  if ($("#gd-mod-link-mode")) $("#gd-mod-link-mode").value = mc.linkMode === "group_only" ? "group_only" : "all";
  if ($("#gd-mod-action")) $("#gd-mod-action").value = mc.actions?.default || "warn";
  if ($("#gd-mod-whitelist")) $("#gd-mod-whitelist").value = Array.isArray(mc.linkWhitelist) ? mc.linkWhitelist.join(", ") : "";
  if ($("#gd-mod-badwords")) $("#gd-mod-badwords").value = Array.isArray(mc.badWords) ? mc.badWords.join(", ") : "";
  if ($("#gd-mod-exempt")) $("#gd-mod-exempt").value = Array.isArray(mc.exemptUsers) ? mc.exemptUsers.join(", ") : "";
  if ($("#gd-mod-spam-max")) $("#gd-mod-spam-max").value = mc.spamMax || 5;
  if ($("#gd-mod-spam-win")) $("#gd-mod-spam-win").value = mc.spamWindowSec || 6;
  if ($("#gd-mod-sticker-max")) $("#gd-mod-sticker-max").value = mc.stickerMax || 5;
  if ($("#gd-mod-virtex-len")) $("#gd-mod-virtex-len").value = mc.virtexMaxLen || 3500;
  if ($("#gd-mod-forward")) $("#gd-mod-forward").checked = Boolean(mc.antiForward);
  if ($("#gd-mod-channel")) $("#gd-mod-channel").checked = Boolean(mc.antiChannelLink);
  if ($("#gd-mod-caps")) $("#gd-mod-caps").checked = Boolean(mc.antiCaps);
  if ($("#gd-mod-foreign")) $("#gd-mod-foreign").checked = Boolean(mc.antiForeignJoin);
  $$("[data-gd-media]").forEach(input=>input.checked=(mc.antiMedia || []).includes(input.dataset.gdMedia));
  if($("#gd-warning-expiry"))$("#gd-warning-expiry").value=Number(mc.warningExpiryDays || 0);
  botAction("grouprules", { groupJid }, { silent: true }).then((rulesRes) => {
    if (!rulesRes?.ok || state.selectedGroupJid !== groupJid) return;
    const rulesInput = $("#gd-rules-text");
    if (shouldSyncMessageField(groupJid, rulesInput, changed)) {
      rulesInput.value = rulesRes.rulesText || "";
    }
    const maxInput = $("#warn-max");
    if (maxInput && document.activeElement !== maxInput && rulesRes.maxWarnings) {
      maxInput.value = rulesRes.maxWarnings;
    }
  }).catch(() => {});
  loadGroupAutoReplies(groupJid);
  loadGroupModLogs(groupJid);
  const pendingMode = getPendingChoice("mode", groupJid);
  const pendingMention = getPendingChoice("mention", groupJid);
  const activeMode = normalizeGroupMode(pendingMode?.params?.mode || settings.mode || "aktif");
  const requireMention = pendingMention ? pendingMention.params?.mode !== "bebas" : settings.requireMention !== false;

  $$("[data-gmode]").forEach((button) => {
    const mode = button.dataset.gmode;
    if (mode !== "tag" && mode !== "bebas") return;
    const selected = mode === "tag" ? requireMention : !requireMention;
    button.setAttribute("aria-pressed", String(selected));
    button.classList.toggle("is-active", selected);
  });
  syncGroupModeUi(activeMode);

  const guardLabels = {
    welcome: "Sambutan",
    goodbye: "Pesan keluar",
    antilink: "Anti link",
    antispam: "Anti spam",
    antitoxic: "Anti kata kasar",
    antivirtex: "Anti virtex",
    antisticker: "Anti stiker",
    autokick: "Kick otomatis",
  };
  renderDashboardHtml(
    $("#gd-guards"),
    GUARD_KEYS.map(([paramKey, propKey, desc]) => {
      const change = pending.get(paramKey);
      const on = change?.wanted ?? Boolean(settings[propKey]);
      const label = guardLabels[paramKey] || desc;
      return `
      <div class="gd-guard-row">
        <span class="gd-guard-label" title="${esc(desc)}">${esc(label)}</span>
        <button type="button" class="setting-switch ${on ? "is-on" : ""}" role="switch" aria-label="${esc(desc)}" aria-checked="${on}" data-guard-key="${esc(paramKey)}"><i></i></button>
      </div>`;
    }).join("")
  );
  if (scroll && card.closest(".group-workspace")?.classList.contains("is-detail-open"))
    card.scrollIntoView({ behavior: "smooth", block: "start" });
  if($('[data-gd-tab="operations"].is-active')) loadGroupOperations(groupJid).catch(()=>{});
}

function bindCommunity() {
  on("[data-native-group-action]","click",(_e,btn)=>submitNativeGroupAction(btn.dataset.nativeGroupAction,btn.dataset.nativeGroupArg || (btn.dataset.nativeGroupAction==="approval"?$("#gd-approval-mode").value:"")));
  on("#gd-member-search","input",renderNativeMembers);
  on("#gd-operation-refresh","click",()=>loadGroupOperations());
  on("#gd-report-refresh","click",()=>loadGroupOperations());
  on("[data-native-member]","click",(_e,btn)=>{$("#gd-member-target").value=btn.dataset.nativeMember;});
  on("#gd-member-mute-save","click",async()=>{
    const target=$("#gd-member-target").value.trim(),minutes=Number($("#gd-member-mute").value);
    if(!target||!Number.isInteger(minutes)||minutes<0)return showToast("Nomor dan durasi wajib valid.",true);
    const {data}=await apiFetch(groupPath()+"/members/"+encodeURIComponent(target)+"/mute",{method:"PATCH",body:JSON.stringify({minutes,reason:"Kontrol dashboard"})});
    showToast(data.ok?"Mute akses bot diperbarui.":data.message || data.error || "Gagal mengubah mute.",!data.ok);
  });
  on("[data-report-decision]","click",async(_e,btn)=>{
    const {data}=await apiFetch(groupPath()+"/reports/"+encodeURIComponent(btn.dataset.reportId),{method:"PATCH",body:JSON.stringify({decision:btn.dataset.reportDecision})});
    if(data.ok){showToast("Keputusan laporan tersimpan.");loadGroupOperations();}else showToast(data.message || data.error || "Gagal memproses laporan.",true);
  });
  on("[data-group-result]","click",async(_e,btn)=>{
    const {data}=await apiFetch(`/api/bots/${encodeURIComponent(state.activeSessionId)}/group-actions/${encodeURIComponent(btn.dataset.groupResult)}`);
    if(data.ok) {renderGroupActionResult(data.action);$("#gd-action-status").textContent=`${actionStatuses[data.action.status]} ${data.action.error || ""}`;}
  });
  on("#gd-action-schedule","submit",async(e)=>{
    e.preventDefault();
    const {data}=await apiFetch(groupPath()+"/schedules",{method:"POST",body:JSON.stringify({action:$("#gd-schedule-action").value,time:$("#gd-schedule-time").value,timezone:$("#gd-schedule-timezone").value,frequency:$("#gd-schedule-frequency").value})});
    if(data.ok){showToast("Jadwal grup tersimpan.");loadGroupOperations();}else showToast(data.message || data.error || "Gagal menyimpan jadwal.",true);
  });
  on("[data-cancel-group-schedule]","click",async(_e,btn)=>{
    const {data}=await apiFetch(groupPath()+"/schedules/"+encodeURIComponent(btn.dataset.cancelGroupSchedule),{method:"DELETE"});
    if(data.ok)loadGroupOperations();
  });
  // Modul 2: Users
  const setUmTab = (tab) => {
    $$("[data-um-tab]").forEach((btn) => {
      const active = btn.dataset.umTab === tab;
      btn.classList.toggle("is-active", active);
      btn.setAttribute("aria-selected", String(active));
    });
    $$("[data-um-panel]").forEach((panel) => {
      panel.hidden = panel.dataset.umPanel !== tab;
    });
  };
  on("[data-um-tab]", "click", (_e, btn) => setUmTab(btn.dataset.umTab));

  on("#form-adduser", "submit", async (e, _el) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    const res = await botAction("adduser", Object.fromEntries(fd.entries()));
    if (res.ok) {
      showToast(`User ${res.display} berhasil ditambahkan (${res.tier}).`);
      e.target.reset();
      setUmTab("list");
      loadUsers();
    }
  });

  on("#btn-uq-info", "click", (_e, _el) => {
    const t = $("#uq-target")?.value.trim();
    if (t) inspectUser(t);
  });
  on("#btn-uq-level", "click", async (_e, _el) => {
    const res = await botAction("setlevel", { target: $("#uq-target")?.value.trim(), level: $("#uq-level")?.value });
    if (res.ok) { showToast(`Level diubah ke ${res.tier}.`); loadUsers(); }
  });
  on("#btn-uq-limit", "click", async (_e, _el) => {
    const res = await botAction("setlimit", { target: $("#uq-target")?.value.trim(), limit: Number($("#uq-limit")?.value) });
    if (res.ok) { showToast(`Limit harian diatur ke ${res.limit}.`); loadUsers(); }
  });
  on("#btn-uq-reset", "click", async (_e, _el) => {
    const res = await botAction("resetlimit", { target: $("#uq-target")?.value.trim() });
    if (res.ok) { showToast("Kuota pemakaian user direset."); loadUsers(); }
  });
  on("#btn-uq-reset-all", "click", async (_e, _el) => {
    if (!(await confirmAction({ title: "Reset Kuota Harian?", message: "Reset kuota harian seluruh user pada sesi ini?", confirmText: "Reset Semua", danger: true }))) return;
    const res = await botAction("resetlimit", { target: "all" });
    if (res.ok) { showToast(`Kuota ${res.count || 0} user direset.`); loadUsers(); }
  });
  on("#btn-uq-ban", "click", async (_e, _el) => {
    const res = await botAction("ban", { target: $("#uq-target")?.value.trim(), reason: $("#uq-reason")?.value.trim() });
    if (res.ok) { showToast(`User ${res.display} diblokir.`); loadUsers(); }
  });
  on("#btn-uq-unban", "click", async (_e, _el) => {
    const res = await botAction("unban", { target: $("#uq-target")?.value.trim() });
    if (res.ok) { showToast(`User ${res.display} dibuka blokirnya.`); loadUsers(); }
  });

  on("#btn-users-search", "click", (_e, _el) => {
    state.usersQuery = $("#users-search")?.value.trim() || "";
    state.usersPage = 1;
    loadUsers();
  });
  on("#btn-users-prev", "click", (_e, _el) => {
    if (state.usersPage > 1) { state.usersPage -= 1; loadUsers(); }
  });
  on("#btn-users-next", "click", (_e, _el) => { state.usersPage += 1; loadUsers(); });
  on("#btn-refresh-ban", "click", () => loadUsers());

  on("#users-tbody", "click", async (e, _el) => {
    const manageBtn = e.target.closest("[data-u-manage]");
    if (manageBtn) {
      if ($("#uq-target")) $("#uq-target").value = manageBtn.dataset.uManage;
      if ($("#uq-level") && ["free", "pro", "max"].includes(manageBtn.dataset.uTier)) {
        $("#uq-level").value = manageBtn.dataset.uTier;
      }
      if ($("#uq-limit") && manageBtn.dataset.uLimit !== undefined) {
        $("#uq-limit").value = manageBtn.dataset.uLimit;
      }
      setUmTab("manage");
      $("#uq-target")?.focus();
      return;
    }
    const infoBtn = e.target.closest("[data-u-info]");
    if (infoBtn) return inspectUser(infoBtn.dataset.uInfo);
    const delBtn = e.target.closest("[data-u-del]");
    if (delBtn && (await confirmAction({ title: "Hapus dari direktori?", message: `Sembunyikan kontak ${delBtn.dataset.uDel} dari direktori bot?`, confirmText: "Hapus", danger: true }))) {
      const res = await botAction("deluser", { target: delBtn.dataset.uDel });
      if (res.ok) { showToast("User dihapus."); loadUsers(); }
    }
  });
  on("#ban-tbody", "click", async (e, _el) => {
    const btn = e.target.closest("[data-u-unban]");
    if (btn) {
      const res = await botAction("unban", { target: btn.dataset.uUnban });
      if (res.ok) { showToast("User di-unban."); loadUsers(); }
    }
  });

  // Modul 3: Groups
  on("#btn-sync-wa-groups", "click", async (e, _el) => {
    const btn = _el;
    btn.disabled = true;
    btn.classList.add("is-syncing");
    try {
      await loadGroups({ forceSync: true });
      showToast("Daftar grup berhasil disinkronkan dari WhatsApp.");
    } finally {
      btn.classList.remove("is-syncing");
      btn.disabled = false;
    }
  });
  on(".group-picker-fill", "change", (_e, sel) => {
      if (!sel.value) return;
      const targetInput = $(sel.dataset.fillTarget);
      if (targetInput) targetInput.value = sel.value;
    });
  on("#send-kind", "change", (_e, _el) => {
    const isGroup = $("#send-kind").value === "sendgroup";
    if ($("#send-target-phone-wrap")) $("#send-target-phone-wrap").hidden = isGroup;
    if ($("#send-target-group-wrap")) $("#send-target-group-wrap").hidden = !isGroup;
    if (isGroup) ensureGroupsLoaded();
  });
  let groupSearchTimer;
  const searchGroups = () => {
    clearTimeout(groupSearchTimer);
    const query = $("#groups-search")?.value.trim() || "";
    if (query === state.groupsQuery) return;
    state.groupsQuery = query;
    state.groupsPage = 1;
    loadGroups();
  };
  on("#groups-search", "input", () => {
    clearTimeout(groupSearchTimer);
    groupSearchTimer = setTimeout(searchGroups, 350);
  });
  on("#groups-search", "keydown", (e) => {
    if (e.key === "Enter") { e.preventDefault(); searchGroups(); }
  });
  on("#btn-groups-prev", "click", (_e, _el) => { if (state.groupsPage > 1) { state.groupsPage -= 1; loadGroups(); } });
  on("#btn-groups-next", "click", (_e, _el) => { state.groupsPage += 1; loadGroups(); });

  on("#groups-tbody", "click", async (e, _el) => {
    const ins = e.target.closest("[data-g-inspect]");
    if (ins) return openGroupDetail(ins.dataset.gInspect, { scroll: true });
    const row = e.target.closest("[data-group-row]");
    if (row && !e.target.closest("button, a, input, select")) {
      return openGroupDetail(row.dataset.groupRow, { scroll: true });
    }
    const del = e.target.closest("[data-g-del]");
    if (del && (await confirmAction({ title: "Cabut Akses Grup?", message: "Akses bot untuk grup ini akan dicabut.", confirmText: "Cabut Akses", danger: true }))) {
      const res = await botAction("delgroup", { groupJid: del.dataset.gDel });
      if (res.ok) { showToast("Akses grup dicabut."); loadGroups(); }
    }
    const reactivate = e.target.closest("[data-g-reactivate]");
    if (reactivate) {
      const res = await botAction("groupon", { groupJid: reactivate.dataset.gReactivate });
      if (res.ok) { showToast("Bot diaktifkan di grup."); loadGroups(); }
      return;
    }
    const qadd = e.target.closest("[data-g-quickadd]");
    if (qadd) {
      const res = await botAction("addgroup", { groupJid: qadd.dataset.gQuickadd, duration: "30d" });
      if (res.ok) { showToast("Grup diaktifkan (30 hari)."); loadGroups(); }
    }
  });
  on("[data-group-back]", "click", (_e, btn) => {
    const workspace = btn.closest(".group-workspace");
    workspace?.classList.remove("is-detail-open");
    workspace?.querySelector(".is-selected [data-g-inspect]")?.focus();
  });

  on("[data-gd-tab]", "click", (_e, btn) => {
    const tab = btn.dataset.gdTab;
    $$("[data-gd-tab]").forEach((b) => {
      const active = b.dataset.gdTab === tab;
      b.classList.toggle("is-active", active);
      b.setAttribute("aria-selected", String(active));
    });
    $$("[data-gd-panel]").forEach((panel) => {
      panel.hidden = panel.dataset.gdPanel !== tab;
    });
    if (tab === "warns" && state.selectedGroupJid) {
      const warnSel = $("#warn-group");
      if (warnSel) {
        warnSel.value = state.selectedGroupJid;
        warnSel.dispatchEvent(new Event("change", { bubbles: true }));
      }
    }
    if(tab==="operations") loadGroupOperations();
  });
  on("#btn-gd-on, #btn-gd-off", "click", (_e, button) => {
    const active = button.id === "btn-gd-on";
    state.groupDetailRequest++;
    $("#btn-gd-on").hidden = active;
    $("#btn-gd-off").hidden = !active;
    chooseOption("active", active ? "groupon" : "groupoff", { groupJid: state.selectedGroupJid }, res => {
      if (res.ok) showToast(active ? "Bot diaktifkan di grup." : "Bot dinonaktifkan di grup.");
      loadGroups({ forceSync: false });
    });
  });
  on("#btn-gd-clone", "click", () => {
    const src = state.selectedGroupJid;
    const bar = $("#gd-clone-bar");
    const sel = $("#gd-clone-target");
    const moreMenu = $("#group-detail-card")?.querySelector(".group-more");
    if (moreMenu) moreMenu.open = false;
    if (!bar || !sel || !src) return;
    const others = (state.knownGroups || []).filter((g) => g.jid && g.jid !== src);
    if (!others.length) return showToast("Belum ada grup lain untuk disalin.", true);
    renderDashboardHtml(
      sel,
      others.map((g) => `<option value="${esc(g.jid)}">${esc(g.subject || g.jid)}</option>`).join("")
    );
    bar.hidden = false;
  });
  on("#btn-gd-clone-cancel", "click", () => {
    if ($("#gd-clone-bar")) $("#gd-clone-bar").hidden = true;
  });
  on("#btn-gd-clone-confirm", "click", async () => {
    const sourceJid = state.selectedGroupJid;
    const targetJid = $("#gd-clone-target")?.value;
    if (!sourceJid || !targetJid) return;
    const res = await botAction("groupclone", { sourceJid, targetJid });
    if (res.ok) {
      showToast("Pengaturan berhasil disalin ke grup tujuan.");
      if ($("#gd-clone-bar")) $("#gd-clone-bar").hidden = true;
      loadGroups({ forceSync: false });
    } else {
      showToast(res.error || "Gagal menyalin pengaturan.", true);
    }
  });
  on("#btn-gd-lockdown", "click", async () => {
    const groupJid = state.selectedGroupJid;
    const moreMenu = $("#group-detail-card")?.querySelector(".group-more");
    if (moreMenu) moreMenu.open = false;
    if (!groupJid) return;
    if (!(await confirmAction({ title: "Aktifkan Mode Darurat?", message: "Grup akan langsung ditutup (khusus admin) dan mode bot diubah ke Khusus Admin.", confirmText: "Lockdown", danger: true }))) return;
    const res = await botAction("grouplockdown", { groupJid });
    if (res.ok) {
      showToast("Mode darurat diaktifkan.");
      openGroupDetail(groupJid);
    } else {
      showToast(res.error || "Gagal mengaktifkan mode darurat.", true);
    }
  });
  on("#btn-gd-note-add", "click", async () => {
    const groupJid = state.selectedGroupJid;
    const keyword = $("#gd-note-kw")?.value?.trim();
    const replyText = $("#gd-note-reply")?.value?.trim();
    const matchType = $("#gd-note-match")?.value || "exact";
    const file=$("#gd-note-media")?.files?.[0];
    if (!groupJid || !keyword || (!replyText && !file)) return showToast("Isi kata kunci dan balasan atau media.", true);
    let mediaId="",mediaType="";
    if(file){
      const form=new FormData();form.append("file",file);
      const {data}=await apiFetch(`/api/bots/${encodeURIComponent(state.activeSessionId)}/media`,{method:"POST",body:form});
      if(!data.ok)return showToast(data.message || data.error || "Gagal mengunggah media.",true);
      mediaId=data.mediaId;
      const mime=String(data.mimeType || "").split("/")[0];
      mediaType=["image","video","audio"].includes(mime)?mime:"document";
    }
    const res = await botAction("groupnotes_save", { groupJid, keyword, replyText:replyText || "", matchType,mediaId,mediaType,minRole:$("#gd-note-role").value,cooldownSec:Number($("#gd-note-cooldown").value || 0) });
    if (res.ok) {
      showToast("Balasan otomatis disimpan.");
      if ($("#gd-note-kw")) $("#gd-note-kw").value = "";
      if ($("#gd-note-reply")) $("#gd-note-reply").value = "";
      if ($("#gd-note-media")) $("#gd-note-media").value = "";
      const mediaLabel = $("#gd-note-media-name");
      if (mediaLabel) {
        mediaLabel.textContent = "Pilih file dari perangkat";
        mediaLabel.classList.remove("has-file");
      }
      loadGroupAutoReplies(groupJid);
  loadGroupModLogs(groupJid);
    } else {
      showToast(res.error || "Gagal menyimpan balasan.", true);
    }
  });
  on("#gd-note-media", "change", (_e, input) => {
    const label = $("#gd-note-media-name");
    if (!label) return;
    const f = input.files?.[0];
    if (!f) {
      label.textContent = "Pilih file dari perangkat";
      label.classList.remove("has-file");
      return;
    }
    const mb = f.size >= 1024 * 1024 ? `${(f.size / (1024 * 1024)).toFixed(1)} MB` : `${Math.max(1, Math.round(f.size / 1024))} KB`;
    label.textContent = `${f.name} · ${mb}`;
    label.classList.add("has-file");
  });
  on("[data-gd-note-del]", "click", async (_e, btn) => {
    const groupJid = state.selectedGroupJid;
    const keyword = btn.dataset.gdNoteDel;
    if (!groupJid || !keyword) return;
    const res = await botAction("groupnotes_delete", { groupJid, keyword });
    if (res.ok) {
      showToast("Balasan otomatis dihapus.");
      loadGroupAutoReplies(groupJid);
  loadGroupModLogs(groupJid);
    }
  });
  on("#btn-gd-close-group", "click", async () => {
    const groupJid = state.selectedGroupJid;
    if (!groupJid) return;
    submitNativeGroupAction("close");
    const moreMenu = $("#group-detail-card")?.querySelector(".group-more");
    if (moreMenu) moreMenu.open = false;
  });
  on("#btn-gd-open-group", "click", async () => {
    const groupJid = state.selectedGroupJid;
    if (!groupJid) return;
    submitNativeGroupAction("open");
    const moreMenu = $("#group-detail-card")?.querySelector(".group-more");
    if (moreMenu) moreMenu.open = false;
  });
  on("#btn-gd-modlog-refresh", "click", () => {
    if (state.selectedGroupJid) loadGroupModLogs(state.selectedGroupJid);
  });
  on("#btn-gd-save-mod", "click", async () => {
    const groupJid = state.selectedGroupJid;
    if (!groupJid) return;
    const splitCsv = (id) =>
      String($(id)?.value || "")
        .split(",")
        .map((s) => s.trim())
        .filter(Boolean);
    const modConfig = {
      linkMode: $("#gd-mod-link-mode")?.value === "group_only" ? "group_only" : "all",
      linkWhitelist: splitCsv("#gd-mod-whitelist"),
      badWords: splitCsv("#gd-mod-badwords"),
      exemptUsers: splitCsv("#gd-mod-exempt"),
      spamMax: Number($("#gd-mod-spam-max")?.value) || 5,
      spamWindowSec: Number($("#gd-mod-spam-win")?.value) || 6,
      stickerMax: Number($("#gd-mod-sticker-max")?.value) || 5,
      virtexMaxLen: Number($("#gd-mod-virtex-len")?.value) || 3500,
      actions: { default: $("#gd-mod-action")?.value || "warn" },
      antiForward: Boolean($("#gd-mod-forward")?.checked),
      antiChannelLink: Boolean($("#gd-mod-channel")?.checked),
      antiCaps: Boolean($("#gd-mod-caps")?.checked),
      antiForeignJoin: Boolean($("#gd-mod-foreign")?.checked),
      antiMedia:$$("[data-gd-media]:checked").map(input=>input.dataset.gdMedia),
      warningExpiryDays:Number($("#gd-warning-expiry")?.value || 0),
    };
    const btn = $("#btn-gd-save-mod");
    if (btn) btn.disabled = true;
    const res = await botAction("groupmodconfig", { groupJid, modConfig });
    if (btn) btn.disabled = false;
    if (res.ok) showToast("Filter lanjutan grup tersimpan.");
    else showToast(res.error || "Gagal menyimpan filter lanjutan.", true);
  });
  for (const id of GROUP_MESSAGE_FIELDS) {
    on(`#${id}`, "input", () => {
      if (state.selectedGroupJid) getDirtyMessageFields(state.selectedGroupJid).add(id);
    });
  }
  on("#btn-gd-save-messages", "click", async () => {
    const groupJid = state.selectedGroupJid;
    if (!groupJid) return;
    const welcomeInput = $("#gd-welcome-text");
    const goodbyeInput = $("#gd-goodbye-text");
    const rulesInput = $("#gd-rules-text");
    const welcomeText = welcomeInput?.value ?? "";
    const goodbyeText = goodbyeInput?.value ?? "";
    const rulesText = rulesInput?.value ?? "";
    const btn = $("#btn-gd-save-messages");
    if (btn) btn.disabled = true;
    const [msgRes, rulesRes] = await Promise.all([
      botAction("groupmessages", { groupJid, welcomeText, goodbyeText }),
      botAction("grouprules", { groupJid, rulesText }),
    ]);
    if (btn) btn.disabled = false;
    const dirty = groupMessageDirty.get(groupJid);
    if (msgRes.ok) {
      if (welcomeInput && welcomeInput.value === welcomeText) {
        dirty?.delete("gd-welcome-text");
        welcomeInput.value = msgRes.welcomeText ?? welcomeText.trim();
      }
      if (goodbyeInput && goodbyeInput.value === goodbyeText) {
        dirty?.delete("gd-goodbye-text");
        goodbyeInput.value = msgRes.goodbyeText ?? goodbyeText.trim();
      }
    }
    if (rulesRes.ok) {
      if (rulesInput && rulesInput.value === rulesText) {
        dirty?.delete("gd-rules-text");
        rulesInput.value = rulesRes.rulesText ?? rulesText.trim();
      }
    }
    if (msgRes.ok && rulesRes.ok) {
      showToast("Pesan & aturan grup tersimpan.");
    } else {
      showToast(msgRes.error || rulesRes.error || "Gagal menyimpan pesan & aturan.", true);
    }
  });
  on("#btn-gd-leave", "click", async (_e, _el) => {
    if (!(await confirmAction({ title: "Keluarkan Bot dari Grup?", message: "Bot akan keluar dari grup ini.", confirmText: "Keluarkan", danger: true }))) return;
    const res = await botAction("leavegroup", { groupJid: state.selectedGroupJid });
    if (res.ok) { showToast("Bot keluar dari grup."); $("#group-detail-card").hidden = true; loadGroups({ forceSync: false }); }
  });
  on("#gd-mode-select", "change", (_e, sel) => {
    const mode = sel.value;
    if (!mode || mode === "kustom") return;
    state.groupDetailRequest++;
    chooseOption("mode", "groupmode", { groupJid: state.selectedGroupJid, mode }, res => {
      if (res.ok) showToast("Mode grup diubah: " + (res.label || res.mode));
      openGroupDetail(state.selectedGroupJid);
    });
  });
  on("[data-gmode]", "click", (_e, btn) => {
    const mode = btn.dataset.gmode;
    const mention = value => value === "tag" || value === "bebas";
    state.groupDetailRequest++;
    for (const button of $$("[data-gmode]")) {
      if (mention(button.dataset.gmode) !== mention(mode)) continue;
      button.classList.toggle("is-active", button === btn);
      button.setAttribute("aria-pressed", String(button === btn));
    }
    if (!mention(mode)) syncGroupModeUi(mode);
    chooseOption(mention(mode) ? "mention" : "mode", "groupmode", { groupJid: state.selectedGroupJid, mode }, res => {
      if (res.ok) showToast("Mode grup diubah: " + (res.label || res.mode));
      openGroupDetail(state.selectedGroupJid);
    });
  });
  on("#gd-guards", "click", (e) => {
    const sw = e.target.closest("[data-guard-key]");
    if (!sw) return;
    toggleSwitch(sw, "groupguard", sw.dataset.guardKey, state.selectedGroupJid, (res) => {
      syncGroupModeUi(res?.group?.settings?.mode || res?.group?.mode || detectModeFromGuardButtons());
    });
    const norm = normalizeGroupMode($("#gd-mode-select")?.value);
    if (norm !== "admin" && norm !== "tag") {
      syncGroupModeUi(detectModeFromGuardButtons());
    }
  });
}

export { bindCommunity, ensureGroupsLoaded, loadGroups, loadUsers, openGroupDetail };
