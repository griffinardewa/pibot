/* =========================================================
   Pibot — Kontrol Lanjutan (dashboard-control.js)
   Kontrak aksi baru yang harus didukung bot-whatsapp
   (semua lewat POST /api/bot/action, params dikirim apa adanya):

   commands            -> { ok, items:[{ name, description, enabled, minRole }] }
   command_toggle      { name, enabled }
   command_role        { name, minRole }            // all | admin | owner
   officehours         -> { ok, config:{ enabled, days:[1-7], start, end, tz, outside, awayMessage } }
   setofficehours      { enabled, days, start, end, tz, outside, awayMessage }
   warn_config         { groupJid } -> { ok, config:{ max, action, muteMinutes, expireDays } }
   set_warn_config     { groupJid, max, action, muteMinutes, expireDays }
   warn_list           { groupJid } -> { ok, items:[{ jid, name, count, last }] }
   warn_reset          { groupJid, jid }
   modlog              { type, limit } -> { ok, items:[{ at, type, group, target, actor, reason }] }
   broadcast_history   { limit } -> { ok, items:[{ at, message, total, sent, failed, status }] }

   Selama aksi belum ada di bot, panel menampilkan catatan
   "Belum di Bot" dan tidak merusak bagian lain dashboard.
   ========================================================= */
import { toggleOption } from "./switches.js";
import { apiFetch, captureProfileView } from "./api.js";

export function initControls({ botAction, showToast, esc, fmtDate, state, ensureGroupsLoaded, QUICK_ITEMS }) {


  const q = (s, r = document) => r.querySelector(s);
  const qa = (s, r = document) => Array.from(r.querySelectorAll(s));
  const text = (v) => (typeof esc === "function" ? esc(v) : String(v ?? ""));
  const toast = (m, err = false) => (typeof showToast === "function" ? showToast(m, err) : console.log(m));

  async function call(action, params = {}) {
    try {
      return await botAction(action, params, { silent: true });
    } catch (err) {
      return { ok: false, error: err.message || "Gagal menghubungi server." };
    }
  }

  function pane(key) { return q(`[data-pane="${key}"]`); }

  function setNote(key, message) {
    const note = q("[data-note]", pane(key));
    if (!note) return;
    note.textContent = message || "";
    note.hidden = !message;
  }

  function markReady(key, ok) {
    qa("[data-need-backend]", pane(key)).forEach((b) => { b.hidden = ok; });
  }

  // Pesan jelas: sesi belum dipilih vs. fitur belum tersedia
  function failMessage(res, what) {
    if (!state.activeSessionId) return "Pilih atau tambahkan nomor WhatsApp terlebih dahulu di menu Koneksi & Kanal.";
    return `${what} akan segera tersedia pada pembaruan layanan berikutnya.`;
  }

  function emptyRow(cols, msg) {
    return `<tr><td colspan="${cols}" class="px-4 py-6 text-center font-body text-body-md text-light-on-surface-variant">${text(msg)}</td></tr>`;
  }

  const switchBtn = (on, attrs) =>
    `<button type="button" role="switch" aria-checked="${on}" class="setting-switch${on ? " is-on" : ""}" ${attrs}><i></i></button>`;

  const TD = "px-4 py-3 font-body text-body-md text-light-on-surface";

  /* ---------------- Manajer Perintah ---------------- */
  let commands = [];

  function renderCommands() {
    const tbody = q("#cmd-tbody");
    const countEl = q("#cmd-count");
    const term = (q("#cmd-search")?.value || "").trim().toLowerCase();
    const rows = commands.filter((c) => !term || `${c.name} ${c.description}`.toLowerCase().includes(term));
    if (countEl) {
      countEl.textContent = commands.length
        ? (term ? `${rows.length} / ${commands.length}` : `${commands.length} perintah`)
        : "";
    }
    if (!rows.length) {
      tbody.innerHTML = `<tr><td colspan="4" class="um-empty">${commands.length ? "Tidak ada perintah yang cocok." : "Belum ada data perintah."}</td></tr>`;
      return;
    }
    tbody.innerHTML = rows.map((c) => `
      <tr class="um-row">
        <td><code class="font-mono text-[12.5px] font-semibold text-light-primary">${text(c.name)}</code></td>
        <td class="cmd-desc">${text(c.description || "-")}${c.enabled !== false && c.effectiveEnabled === false ? ' <span class="pb-badge-unimplemented">Dibatasi kebijakan fitur</span>' : ''}</td>
        <td>
          <select data-cmd-role="${text(c.name)}" aria-label="Akses ${text(c.name)}" class="um-input cmd-role-select">
            ${[["all", "Semua member"], ["admin", "Admin grup"], ["owner", "Pemilik bot"]]
              .map(([v, l], index) => `<option value="${v}"${c.minRole === v ? " selected" : ""}${index < ["all", "admin", "owner"].indexOf(c.minRoleFloor) ? " disabled" : ""}>${l}</option>`).join("")}
          </select>
        </td>
        <td class="text-right">${switchBtn(c.enabled !== false, `data-cmd-toggle="${text(c.name)}" aria-label="Aktifkan ${text(c.name)}"`)}</td>
      </tr>`).join("");
  }

  async function loadCommands() {
    const res = await call("commands");
    markReady("settings:cmds", Boolean(res.ok));
    if (!res.ok) {
      commands = [];
      setNote("settings:cmds", failMessage(res, "Manajer perintah"));
      renderCommands();
      return;
    }
    setNote("settings:cmds", "");
    commands = res.items || [];
    renderCommands();
  }

  /* ---------------- Jam Operasional ---------------- */
  function fillHours(c = {}) {
    const on = Boolean(c.enabled);
    const sw = q("#oh-enabled");
    sw.classList.toggle("is-on", on);
    sw.setAttribute("aria-checked", String(on));
    const days = c.days || [1, 2, 3, 4, 5];
    qa("[data-oh-day]").forEach((b) => {
      const active = days.includes(Number(b.dataset.ohDay));
      b.classList.toggle("btn-chip-active", active);
      b.setAttribute("aria-pressed", String(active));
    });
    q("#oh-start").value = c.start || "08:00";
    q("#oh-end").value = c.end || "17:00";
    q("#oh-tz").value = c.tz || "Asia/Jakarta";
    q("#oh-outside").value = c.outside || "away";
    q("#oh-away").value = c.awayMessage || "";
    q("#oh-away-wrap").hidden = q("#oh-outside").value !== "away";
  }

  async function loadHours() {
    const res = await call("officehours");
    markReady("settings:hours", Boolean(res.ok));
    setNote("settings:hours", res.ok ? "" : failMessage(res, "Jam operasional"));
    fillHours(res.ok ? res.config : {});
  }

  async function saveHours() {
    const cfg = {
      enabled: q("#oh-enabled").classList.contains("is-on"),
      days: qa("[data-oh-day].btn-chip-active").map((b) => Number(b.dataset.ohDay)),
      start: q("#oh-start").value,
      end: q("#oh-end").value,
      tz: q("#oh-tz").value,
      outside: q("#oh-outside").value,
      awayMessage: q("#oh-away").value.trim(),
    };
    if (cfg.enabled && !cfg.days.length) return toast("Pilih minimal satu hari operasional.", true);
    if (cfg.enabled && cfg.start >= cfg.end) return toast("Jam selesai harus setelah jam mulai.", true);
    if (cfg.enabled && cfg.outside === "away" && !cfg.awayMessage) return toast("Isi pesan otomatis untuk di luar jam operasional.", true);
    const res = await call("setofficehours", cfg);
    if (res.ok) { toast("Jam operasional disimpan."); markReady("settings:hours", true); setNote("settings:hours", ""); }
    else toast(failMessage(res, "Jam operasional"), true);
  }

  /* ---------------- Peringatan & Sanksi ---------------- */
  const groupJid = () => q("#warn-group")?.value || state.selectedGroupJid || "";

  async function loadWarns() {
    if (typeof ensureGroupsLoaded === "function") {
      await ensureGroupsLoaded();
    }
    const jid = groupJid();
    const tbody = q("#warn-tbody");
    if (!jid) {
      tbody.innerHTML = emptyRow(4, "Pilih grup untuk melihat peringatan member.");
      markReady("community:warns", false);
      setNote("community:warns", state.activeSessionId ? "" : failMessage({}, "Peringatan"));
      return;
    }
    const [cfg, list] = await Promise.all([
      call("grouprules", { groupJid: jid }),
      call("groupwarns", { groupJid: jid }),
    ]);
    markReady("community:warns", Boolean(cfg.ok));
    if (!cfg.ok) {
      setNote("community:warns", failMessage(cfg, "Sistem peringatan"));
      tbody.innerHTML = emptyRow(4, "Belum ada data.");
      return;
    }
    setNote("community:warns", "");
    const maxW = Number(cfg.maxWarnings || 3);
    if (q("#warn-max")) q("#warn-max").value = maxW;
    const raw = list.ok && Array.isArray(list.warnings) ? list.warnings : [];
    const grouped = new Map();
    for (const w of raw) {
      if(w.expires_at && new Date(w.expires_at).getTime()<=Date.now()) continue;
      const uid = w.user_jid || "";
      if (!uid) continue;
      const cur = grouped.get(uid) || { jid: uid, count: 0, last: w.created_at, reason: w.reason || "" };
      cur.count += 1;
      if (!cur.last || (w.created_at && w.created_at > cur.last)) {
        cur.last = w.created_at;
        cur.reason = w.reason || cur.reason;
      }
      grouped.set(uid, cur);
    }
    const items = [...grouped.values()];
    tbody.innerHTML = items.length
      ? items.map((m) => `
        <tr class="um-row">
          <td><span class="um-name">${text(m.jid.split("@")[0])}</span><small class="um-jid">${text(m.reason || m.jid)}</small></td>
          <td class="um-num">${text(m.count)} / ${text(maxW)}</td>
          <td class="um-muted">${m.last ? text(fmtDate(m.last)) : "-"}</td>
          <td class="text-right"><button type="button" data-warn-reset="${text(m.jid)}" class="um-link-btn">Reset</button></td>
        </tr>`).join("")
      : `<tr><td colspan="4" class="um-empty">Belum ada member dengan peringatan di grup ini.</td></tr>`;
  }

  async function saveWarns() {
    const jid = groupJid();
    if (!jid) return toast("Pilih grup terlebih dahulu.", true);
    const max = Number(q("#warn-max").value);
    if (!Number.isInteger(max) || max < 1 || max > 20) return toast("Batas peringatan harus 1–20.", true);
    const res = await call("grouprules", {
      groupJid: jid,
      maxWarnings: max,
    });
    if (res.ok) { toast("Batas peringatan disimpan."); loadWarns(); }
    else toast(failMessage(res, "Sistem peringatan"), true);
  }

  /* ---------------- Riwayat Moderasi ---------------- */
  const MOD_LABEL = { warn: ["Peringatan", "badge-amber"], kick: ["Dikeluarkan", "badge-red"], mute: ["Dibisukan", "badge-sky"], ban: ["Diblokir", "badge-red"], delete: ["Pesan dihapus", "badge-muted"] };

  async function loadModLog() {
    const tbody = q("#ml-tbody");
    if (!tbody) return;
    if (!state.activeSessionId) {
      tbody.innerHTML = emptyRow(5, "Pilih bot terlebih dahulu.");
      return;
    }
    const action = encodeURIComponent(q("#ml-type")?.value || "");
    const { data } = await apiFetch(
      `/api/bots/${encodeURIComponent(state.activeSessionId)}/moderation/logs?action=${action}&limit=50`
    );
    const ok = Boolean(data?.ok);
    markReady("logs:modlog", ok);
    if (!ok) {
      setNote("logs:modlog", failMessage({ error: data?.error?.message || data?.error }, "Riwayat moderasi"));
      tbody.innerHTML = emptyRow(5, "Belum ada data.");
      return;
    }
    setNote("logs:modlog", "");
    const items = data.logs || data.items || [];
    tbody.innerHTML = items.length
      ? items.map((r) => {
          const kind = r.action || r.type || "";
          const [label, cls] = MOD_LABEL[kind] || [kind || "-", "badge-muted"];
          return `<tr>
            <td class="${TD} whitespace-nowrap text-light-on-surface-variant">${r.created_at || r.at ? text(fmtDate(r.created_at || r.at)) : "-"}</td>
            <td class="${TD}"><span class="badge ${cls}">${text(label)}</span></td>
            <td class="${TD}">${text(r.user_jid || r.target || "-")}</td>
            <td class="${TD} text-light-on-surface-variant">${text(r.group_jid || r.group || "-")}</td>
            <td class="${TD} text-light-on-surface-variant">${text(r.reason || r.actor || "-")}</td>
          </tr>`;
        }).join("")
      : emptyRow(5, "Belum ada tindakan moderasi tercatat.");
  }

  /* ---------------- Riwayat Siaran ---------------- */
  const BH_STATUS = { done: ["Selesai", "badge-green"], completed: ["Selesai", "badge-green"], running: ["Berjalan", "badge-sky"], queued: ["Dalam antrean", "badge-sky"], scheduled: ["Terjadwal", "badge-sky"], canceled: ["Dibatalkan", "badge-muted"], partial: ["Perlu ditinjau", "badge-amber"], failed: ["Gagal", "badge-red"] };

  async function loadBroadcastHistory() {
    const tbody = q("#bh-tbody");
    if (!tbody) return;
    const current = captureProfileView();
    const res = await call("broadcast_history", { limit: 30 });
    if (!current()) return;
    markReady("messaging:broadcast", Boolean(res.ok));
    if (!res.ok) { setNote("messaging:broadcast", failMessage(res, "Riwayat siaran")); tbody.innerHTML = `<tr><td colspan="6" class="um-empty">Belum ada data.</td></tr>`; return; }
    setNote("messaging:broadcast", "");
    const items = res.items || [];
    tbody.innerHTML = items.length
      ? items.map((b) => {
          const [label, badgeClass] = BH_STATUS[b.status] || [b.status || "-", "badge-muted"];
          const total = Number(b.total) || 0, sent = Number(b.sent) || 0, failed = Number(b.failed) || 0;
          const pct = total ? Math.round((sent / total) * 100) : 0;
          const actions = [
            `<button type="button" class="um-link-btn" data-broadcast-id="${text(b.id)}" data-broadcast-action="detail">Detail</button>`,
            b.pending ? `<button type="button" class="um-link-btn is-danger" data-broadcast-id="${text(b.id)}" data-broadcast-action="cancel">Batalkan</button>` : "",
            b.failed ? `<button type="button" class="um-link-btn" data-broadcast-id="${text(b.id)}" data-broadcast-action="retry">Coba lagi</button>` : "",
          ].filter(Boolean).join(" ");
          return `<tr class="um-row">
            <td class="um-muted whitespace-nowrap tabular-nums">${b.at ? text(fmtDate(b.at)) : "-"}</td>
            <td class="max-w-[260px] truncate" title="${text(b.message)}">${text(b.message || "-")}</td>
            <td class="text-right whitespace-nowrap tabular-nums">${sent}/${total} <span class="opacity-55">(${pct}%)</span></td>
            <td class="text-right whitespace-nowrap tabular-nums ${failed ? "text-red-600 font-semibold" : "um-muted"}">${text(failed)}${b.unknown ? `<div class="text-[11px] font-normal opacity-70">${text(b.unknown)} belum pasti</div>` : ""}</td>
            <td class="whitespace-nowrap"><span class="badge ${badgeClass}">${text(label)}</span></td>
            <td class="text-right whitespace-nowrap"><span class="inline-flex items-center gap-2">${actions}</span></td>
          </tr>`;
        }).join("")
      : `<tr><td colspan="6" class="um-empty">Belum ada siaran terkirim.</td></tr>`;
  }

  /* ---------------- Event & routing ---------------- */
  const LOADERS = {
    "settings:cmds": loadCommands,
    "settings:hours": loadHours,
    "community:warns": loadWarns,
    "logs:modlog": loadModLog,
    "messaging:bhist": loadBroadcastHistory,
  };

  document.addEventListener("click", async (e) => {
    if (e.target.closest("#bh-detail-close")) {
      const detail = q("#bh-detail");
      if (detail) detail.hidden = true;
      return;
    }
    const campaign = e.target.closest("[data-broadcast-action]");
    if (campaign && state.activeSessionId) {
      const current = captureProfileView();
      const action = campaign.dataset.broadcastAction;
      const path = `/api/bots/${encodeURIComponent(state.activeSessionId)}/broadcasts/${encodeURIComponent(campaign.dataset.broadcastId)}`;
      const { data } = await apiFetch(action === "detail" ? path : `${path}/${action}`, { method: action === "detail" ? "GET" : "POST" });
      if (!current()) return;
      if (!data.ok) { toast(data.error?.message || "Aksi broadcast gagal.", true); return; }
      if (action === "detail") {
        const detail = q("#bh-detail");
        const formatJid = (raw) => {
          const s = String(raw || "").trim();
          if (s.endsWith("@s.whatsapp.net")) return "+" + s.replace(/@s\.whatsapp\.net$/i, "");
          if (s.endsWith("@g.us")) return s.replace(/@g\.us$/i, "") + " (Grup)";
          if (s.endsWith("@lid")) return s.replace(/@lid$/i, "");
          return s || "-";
        };
        const rStatus = { sent: ["Terkirim", "badge-green"], delivered: ["Diterima", "badge-green"], read: ["Dibaca", "badge-green"], queued: ["Menunggu", "badge-muted"], sending: ["Mengirim", "badge-sky"], retrying: ["Ulang", "badge-sky"], failed: ["Gagal", "badge-red"], canceled: ["Batal", "badge-muted"], unknown: ["Belum pasti", "badge-amber"] };
        const rows = (data.recipients || []).map((item) => {
          const [lbl, cls] = rStatus[item.status] || [item.status || "-", "badge-muted"];
          return `<tr class="um-row"><td class="tabular-nums whitespace-nowrap">${text(formatJid(item.jid))}</td><td class="whitespace-nowrap"><span class="badge ${cls}">${text(lbl)}</span></td><td class="um-muted">${text(item.error || "-")}</td></tr>`;
        }).join("") || `<tr><td colspan="3" class="um-empty">Tidak ada data penerima.</td></tr>`;
        detail.hidden = false;
        detail.innerHTML = `<div class="flex items-center justify-between gap-2"><strong class="font-label text-[12.5px]">Detail penerima</strong><button type="button" id="bh-detail-close" class="um-link-btn">Tutup</button></div><div class="um-table-wrap overflow-x-auto"><table class="um-table w-full border-collapse text-left"><thead><tr><th>Tujuan</th><th>Status</th><th>Catatan</th></tr></thead><tbody>${rows}</tbody></table></div>`;
      } else { toast("Antrean broadcast diperbarui."); loadBroadcastHistory(); }
      return;
    }
    const tog = e.target.closest("[data-cmd-toggle]");
    if (tog) {
      const name = tog.dataset.cmdToggle;
      toggleOption(tog, "command_toggle", { name }, enabled => {
        const command = commands.find(c => c.name === name);
        if (command) command.enabled = enabled;
        toast(name + (enabled ? " diaktifkan." : " dinonaktifkan."));
      });
      return;
    }

    const day = e.target.closest("[data-oh-day]");
    if (day) {
      const active = !day.classList.contains("btn-chip-active");
      day.classList.toggle("btn-chip-active", active);
      day.setAttribute("aria-pressed", String(active));
      return;
    }

    if (e.target.closest("#oh-enabled")) {
      const sw = q("#oh-enabled");
      const on = !sw.classList.contains("is-on");
      sw.classList.toggle("is-on", on);
      sw.setAttribute("aria-checked", String(on));
      return;
    }

    const reset = e.target.closest("[data-warn-reset]");
    if (reset) {
      const res = await call("groupwarns_clear", { groupJid: groupJid(), userJid: reset.dataset.warnReset });
      if (res.ok) { toast("Peringatan member direset."); loadWarns(); }
      else toast(failMessage(res, "Reset peringatan"), true);
      return;
    }

    if (e.target.closest("#oh-save")) return saveHours();
    if (e.target.closest("#warn-save")) return saveWarns();
    if (e.target.closest("#cmd-refresh")) return loadCommands();
    if (e.target.closest("#ml-refresh")) return loadModLog();
    if (e.target.closest("#bh-refresh")) return loadBroadcastHistory();
  });

  document.addEventListener("change", async (e) => {
    const role = e.target.closest("[data-cmd-role]");
    if (role) {
      const res = await call("command_role", { name: role.dataset.cmdRole, minRole: role.value });
      if (res.ok) {
        const c = commands.find((x) => x.name === role.dataset.cmdRole);
        if (c) c.minRole = role.value;
        toast("Akses perintah diperbarui.");
      } else { toast(failMessage(res, "Pengaturan perintah"), true); loadCommands(); }
      return;
    }
    if (e.target.id === "oh-outside") q("#oh-away-wrap").hidden = e.target.value !== "away";
    if (e.target.id === "warn-action") q("#warn-mute-wrap").hidden = e.target.value !== "mute";
    if (e.target.id === "warn-group") loadWarns();
    if (e.target.id === "ml-type") loadModLog();
  });

  document.addEventListener("input", (e) => { if (e.target.id === "cmd-search") renderCommands(); });

  // Pencarian cepat (Ctrl K)
  if (typeof QUICK_ITEMS !== "undefined") {
    QUICK_ITEMS.push(
      { label: "Pengaturan Bot — Manajer Perintah", goto: "settings:cmds" },
      { label: "Pengaturan Bot — Jam Operasional & Pesan Otomatis", goto: "settings:hours" },
      { label: "Log & Antrean — Riwayat Moderasi", goto: "logs:modlog" },
    );
  }
  return LOADERS;
}
