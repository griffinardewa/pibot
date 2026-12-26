import { chooseOption, getPendingChoice, pendingSwitches, toggleSwitch, toggleOption } from "./switches.js";
import { botAction, captureProfileView } from "./api.js";
import { $, $$, confirmAction, downloadBase64File, editedDashboardFields, esc, hasRenderedDashboardView, kvCard, on, setInputIfNotFocused, showToast } from "./ui.js";
import { renderDashboardHtml } from "./render.js";
import { FEATURE_KEYS, state } from "./state.js";
import { loadWhatsAppStatus } from "./whatsapp.js";

/* ==================== MODUL 4: FITUR & RUNTIME ==================== */
const FEATURE_CAT_MAP = {
  sticker: "sticker", stickeraudio: "sticker", addaudio: "sticker", toimg: "sticker",
  tovid: "sticker", toaudio: "sticker", meme: "sticker", smeme: "sticker",
  brat: "sticker", bratvid: "sticker", qc: "sticker",
  twitter: "downloader", tiktok: "downloader", youtube: "downloader", threads: "downloader",
  facebook: "downloader", instagram: "downloader", spotify: "downloader", mediafire: "downloader",
  topdf: "pdf", pdftoimg: "pdf", pdfmerge: "pdf", pdfsplit: "pdf", pdfhapus: "pdf",
  qr: "util", scanqr: "util", resi: "util", hidetag: "util", tagall: "util", ping: "util",
};
let activeFeatureTab = "all";
let featFilterBound = false;
let lastFeatureItems = [];
let lastFeaturePrefix = ".";
let lastFeatureMaint = false;
let activePreviewRole = "member";

const ADMIN_FEATURE_KEYS = new Set([
  "kick", "hidetag", "tagall", "open", "close", "promote", "demote", "delete",
  "warn", "unwarn", "linkgroup", "resetlink", "joinrequests", "joinapproval",
  "approve", "reject", "members", "groupschedule", "topmember", "inactive",
  "memberinfo", "mute", "unmute", "noteadd", "notedel", "setrules",
]);
const OWNER_FEATURE_KEYS = new Set(["ban", "unban"]);

const FEATURE_PREVIEW_CAT_LABELS = {
  sticker: "Media",
  downloader: "Downloader",
  pdf: "PDF",
  util: "Utilitas",
};

function renderMenuPreview() {
  const menuEl = $("#wa-preview-menu");
  const cmdEl = $("#wa-preview-cmd");
  const statusEl = $("#wa-preview-status");
  if (!menuEl) return;

  const prefix = lastFeaturePrefix || ".";
  if (cmdEl) {
    cmdEl.textContent = activePreviewRole === "admin"
      ? `${prefix}menu admin`
      : activePreviewRole === "owner"
      ? `${prefix}menu owner`
      : `${prefix}menu`;
  }
  if (statusEl) {
    statusEl.textContent = lastFeatureMaint ? "mode perawatan" : "online";
    statusEl.classList.toggle("is-maint", Boolean(lastFeatureMaint));
  }

  // Read live switch state from DOM so toggling updates immediately
  const switchState = {};
  $$("#global-features-grid [data-feat-global]").forEach((btn) => {
    switchState[btn.dataset.featGlobal] = btn.classList.contains("is-on");
  });

  const activeItems = lastFeatureItems.filter((item) => {
    const enabled = Object.prototype.hasOwnProperty.call(switchState, item.key)
      ? switchState[item.key]
      : item.enabled !== false;
    if (!enabled) return false;
    const key = String(item.key || "").toLowerCase();
    const isOwner = OWNER_FEATURE_KEYS.has(key);
    const isAdmin = ADMIN_FEATURE_KEYS.has(key);
    if (activePreviewRole === "owner") return isOwner;
    if (activePreviewRole === "admin") return isAdmin;
    return !isOwner && !isAdmin;
  });

  if (lastFeatureMaint) {
    renderDashboardHtml(
      menuEl,
      `<div class="wa-menu-title">Bot sedang dalam perawatan</div>
       <div class="wa-menu-sub">Sementara perintah belum dapat diproses. Ubah Status bot ke <strong>Normal</strong> untuk mengaktifkan kembali.</div>`
    );
    return;
  }

  const menuTitle = activePreviewRole === "admin"
    ? "Menu Admin Grup"
    : activePreviewRole === "owner"
    ? "Menu Pemilik Bot"
    : "Menu Bot Pibot";

  if (!activeItems.length) {
    const emptyMsg = activePreviewRole === "owner"
      ? "Perintah pemilik (.ban, .unban, .bot) disembunyikan dari member."
      : activePreviewRole === "admin"
      ? "Tidak ada perintah admin yang aktif."
      : "Semua fitur member sedang dinonaktifkan.";
    renderDashboardHtml(
      menuEl,
      `<div class="wa-menu-title">${esc(menuTitle)}</div>
       <div class="wa-menu-sub">${esc(emptyMsg)}</div>`
    );
    return;
  }

  const order = ["Media", "Downloader", "PDF", "Utilitas", "Grup", "Umum"];
  const grouped = {};
  for (const item of activeItems) {
    const rawCat = String(item.category || "").trim();
    const catKey = FEATURE_CAT_MAP[String(item.key || "").toLowerCase()] || "util";
    const cat = rawCat && rawCat !== "Fitur" ? rawCat : (FEATURE_PREVIEW_CAT_LABELS[catKey] || "Utilitas");
    if (!grouped[cat]) grouped[cat] = [];
    grouped[cat].push(item);
  }
  const categories = [...order.filter((c) => grouped[c]?.length), ...Object.keys(grouped).filter((c) => !order.includes(c))];

  const sectionsHtml = categories.map((cat) => {
    const rows = grouped[cat].map((item) => {
      const cmd = `${prefix}${String(item.key || "").replace(/^[./!#]+/, "")}`;
      return `<div class="wa-menu-item">- <span class="font-mono">${esc(cmd)}</span> : ${esc(item.label)}</div>`;
    }).join("");
    return `<div class="wa-menu-cat"><div class="wa-menu-cat-title">${esc(cat)}</div>${rows}</div>`;
  }).join("");

  renderDashboardHtml(
    menuEl,
    `<div class="wa-menu-title">${esc(menuTitle)}</div>
     <div class="wa-menu-sub">Ketik <code>${esc(prefix)}help &lt;perintah&gt;</code> untuk detail penggunaan.</div>
     ${sectionsHtml}`
  );
}

function applyFeatureFilter() {
  const term = ($("#feat-search")?.value || "").trim().toLowerCase();
  let visible = 0;
  let total = 0;
  let active = 0;
  $$("#global-features-grid [data-feat-cat]").forEach((row) => {
    total += 1;
    if (row.querySelector(".setting-switch")?.classList.contains("is-on")) active += 1;
    const matchTab = activeFeatureTab === "all" || row.dataset.featCat === activeFeatureTab;
    const matchSearch = !term || (row.dataset.featText || "").includes(term);
    row.hidden = !(matchTab && matchSearch);
    if (!row.hidden) visible += 1;
  });
  const emptyEl = $("#feat-empty");
  if (emptyEl) emptyEl.hidden = visible > 0 || total === 0;
  const countEl = $("#feat-count");
  if (countEl) countEl.textContent = total ? `${active}/${total} aktif` : "";
}

function bindFeatureFilter() {
  if (featFilterBound) return;
  featFilterBound = true;
  on("[data-feat-tab]", "click", (_e, btn) => {
    activeFeatureTab = btn.dataset.featTab || "all";
    $$("[data-feat-tab]").forEach((b) => {
      const active = b.dataset.featTab === activeFeatureTab;
      b.classList.toggle("is-active", active);
      b.setAttribute("aria-selected", String(active));
    });
    const labelEl = $("#feat-active-label");
    if (labelEl) labelEl.textContent = btn.textContent.trim();
    btn.closest("details.feat-menu-wrap")?.removeAttribute("open");
    applyFeatureFilter();
  });
  document.addEventListener("click", (e) => {
    const openMenu = document.querySelector("details.feat-menu-wrap[open]");
    if (openMenu && !openMenu.contains(e.target)) {
      openMenu.removeAttribute("open");
    }
  });
  const closeWaPreview = () => {
    const wrap = document.querySelector(".wa-preview-wrap");
    const backdrop = document.querySelector(".wa-preview-backdrop");
    const fab = $("#btn-wa-preview-fab");
    wrap?.classList.remove("is-open");
    if (backdrop) backdrop.hidden = true;
    if (fab) fab.setAttribute("aria-expanded", "false");
  };
  on("#btn-wa-preview-fab", "click", (_e, fab) => {
    const wrap = document.querySelector(".wa-preview-wrap");
    const backdrop = document.querySelector(".wa-preview-backdrop");
    const open = !wrap?.classList.contains("is-open");
    wrap?.classList.toggle("is-open", open);
    if (backdrop) backdrop.hidden = !open;
    fab.setAttribute("aria-expanded", String(open));
  });
  on("[data-wa-preview-close]", "click", closeWaPreview);
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape") closeWaPreview();
  });
  on("#feat-search", "input", () => applyFeatureFilter());
  on("[data-wa-role]", "click", (_e, btn) => {
    activePreviewRole = btn.dataset.waRole || "member";
    $$("[data-wa-role]").forEach((b) => {
      const active = b.dataset.waRole === activePreviewRole;
      b.classList.toggle("is-active", active);
      b.setAttribute("aria-selected", String(active));
    });
    renderMenuPreview();
  });
}

let featureVersion = 0;
async function loadFeatures() {
  bindFeatureFilter();
  const version = ++featureVersion;
  const pending = pendingSwitches("feat_global");
  const isCurrentProfile = captureProfileView();
  const featureList = Array.isArray(state.capabilities?.features) && state.capabilities.features.length
    ? state.capabilities.features.map((f) => [f.key, f.label || f.key])
    : FEATURE_KEYS;
  $$(".feature-select").forEach((sel) => {
    const prev = sel.value;
    if (!sel.options.length || sel.options.length !== featureList.length) {
      renderDashboardHtml(sel, featureList.map(([k, label]) => `<option value="${esc(k)}">${esc(label)} (${esc(k)})</option>`).join(""));
      if (prev) sel.value = prev;
    }
  });

  const grid = $("#global-features-grid");
  if (!grid) return;
  const res = await botAction("features", {}, { silent: true });
  if (!isCurrentProfile() || version !== featureVersion) return;
  if (!res.ok) {
    if (hasRenderedDashboardView(grid)) return;
    renderDashboardHtml(grid, `<div class="col-span-full py-6 text-center text-light-on-surface-variant">${esc(res.error || "Gagal memuat fitur.")}</div>`);
    return;
  }

  const pendingPrefix = getPendingChoice("setprefix");
  const activePrefix = pendingPrefix ? String(pendingPrefix.params?.prefix || ".") : String(res.prefix || ".");
  $$("[data-rt-prefix]").forEach((btn) => {
    const active = btn.dataset.rtPrefix === activePrefix;
    btn.classList.toggle("is-active", active);
    btn.setAttribute("aria-pressed", String(active));
  });

  const pendingScope = getPendingChoice("scope");
  const activeScope = pendingScope ? String(pendingScope.params?.scope || "semua") : String(res.scope || "semua");
  $$("[data-rt-scope]").forEach((btn) => {
    const active = btn.dataset.rtScope === activeScope;
    btn.classList.toggle("is-active", active);
    btn.setAttribute("aria-pressed", String(active));
  });

  const pendingPublic = getPendingChoice("public");
  const publicOn = pendingPublic ? Boolean(pendingPublic.params?.enabled) : Boolean(res.publicFeatures);
  $("#btn-rt-public-on")?.classList.toggle("is-active", publicOn);
  $("#btn-rt-public-on")?.setAttribute("aria-pressed", String(publicOn));
  $("#btn-rt-public-off")?.classList.toggle("is-active", !publicOn);
  $("#btn-rt-public-off")?.setAttribute("aria-pressed", String(!publicOn));

  const pendingMaint = getPendingChoice("maintenance");
  const maintOn = pendingMaint ? Boolean(pendingMaint.params?.enabled) : Boolean(res.maintenance);
  $("#btn-rt-maint-on")?.classList.toggle("is-active", maintOn);
  $("#btn-rt-maint-on")?.setAttribute("aria-pressed", String(maintOn));
  $("#btn-rt-maint-off")?.classList.toggle("is-active", !maintOn);
  $("#btn-rt-maint-off")?.setAttribute("aria-pressed", String(!maintOn));

  const featMap = {};
  if (Array.isArray(res.features)) {
    for (const f of res.features) featMap[f.key || f.name] = Boolean(f.enabled);
  } else if (res.features && typeof res.features === "object") {
    Object.assign(featMap, res.features);
  }

  const featureItems = Array.isArray(res.features) && res.features.length
    ? res.features.map((f) => ({
        key: f.key || f.name,
        label: f.label || f.key || f.name,
        command: f.command || `${res.prefix || "."}${f.key || f.name}`,
        category: f.category || "Fitur",
        enabled: pending.get(f.key || f.name)?.wanted ?? (f.enabled !== false),
      }))
    : FEATURE_KEYS.map(([key, label]) => ({
        key,
        label,
        command: `${res.prefix || "."}${key}`,
        category: "Fitur",
        enabled: pending.get(key)?.wanted ?? (featMap[key] !== false),
      }));

  lastFeatureItems = featureItems;
  lastFeaturePrefix = activePrefix || ".";
  lastFeatureMaint = Boolean(maintOn);

  renderDashboardHtml(grid, featureItems.map(({ key, label, command, enabled }) => {
    const cat = FEATURE_CAT_MAP[String(key || "").toLowerCase()] || "util";
    const searchText = `${label} ${command} ${key}`.toLowerCase();
    return `
      <div class="gd-guard-row feat-row" data-feat-cat="${cat}" data-feat-text="${esc(searchText)}">
        <div class="feat-info min-w-0">
          <span class="gd-guard-label truncate" title="${esc(label)}">${esc(label)}</span>
          <span class="feat-cmd font-mono">${esc(command)}</span>
        </div>
        <button type="button" class="setting-switch ${enabled ? "is-on" : ""} shrink-0" role="switch" aria-label="${esc(label)}" aria-checked="${enabled}" data-feat-global="${esc(key)}"><i></i></button>
      </div>`;
  }).join(""));
  applyFeatureFilter();
  renderMenuPreview();
}

/* ==================== MODUL 5: LEARNING ==================== */
async function loadLearning() {
  const isCurrentProfile = captureProfileView();
  const kv = $("#learning-status-kv");
  if (!kv) return;
  const [lRes, sRes] = await Promise.all([
    botAction("learning", {}, { silent: true }),
    botAction("learn_stats", {}, { silent: true }),
  ]);
  if (!isCurrentProfile()) return;
  if (!lRes.ok) {
    renderDashboardHtml(kv, kvCard("Info", esc(lRes.error || "Gagal memuat modul belajar."), "sm:col-span-2"));
    return;
  }
  renderDashboardHtml(kv, kvCard("Status Belajar", lRes.enabled !== false ? "Aktif" : "Nonaktif") +
    kvCard("Level Adaptasi", esc(lRes.adaptLevel || lRes.level || "sedang")) +
    kvCard("Profil User", String(Number(sRes.userCount ?? sRes.totalUsers ?? 0))) +
    kvCard("Profil Grup", String(Number(sRes.groupCount ?? sRes.totalGroups ?? 0))));
}

/* ==================== MODUL 6: RESPONSES ==================== */
async function loadResponses() {
  const isCurrentProfile = captureProfileView();
  const res = await botAction("responses", {}, { silent: true });
  if (!isCurrentProfile() || !res.ok) return;
  if ($("#resp-active-meta")) $("#resp-active-meta").textContent = `Gaya: ${res.style || "ramah"} · Bahasa: ${res.language || "id"}`;
  state.templatesMap = {};
  if (Array.isArray(res.templates)) {
    for (const t of res.templates) state.templatesMap[t.key] = t.text ?? t.value ?? "";
  } else if (res.templates && typeof res.templates === "object") {
    state.templatesMap = { ...res.templates };
  }
  const curKey = $("#resp-key")?.value;
  if (curKey) setInputIfNotFocused($("#resp-text"), state.templatesMap[curKey] || "");
}

/* ==================== MODUL 9: NOTIFICATIONS ==================== */
async function loadNotifications() {
  const isCurrentProfile = captureProfileView();
  const res = await botAction("notif_status", {}, { silent: true });
  if (!isCurrentProfile() || !res.ok) return;

  if ($("#notif-status-kv")) {
    renderDashboardHtml($("#notif-status-kv"), kvCard("Mode Forward", esc(res.forwardMode || "off")) +
      kvCard("Status Mute", res.isMuted ? `Senyap (${res.muteRemainingMin} mnt lagi)` : "Aktif (Tidak mute)"));
  }

  const toggles = [
    ["mention", "Mention Alert", "Notifikasi saat bot di-mention di grup", Boolean(res.mentionAlert)],
    ["new_entity", "Entitas Baru", "Notifikasi saat ada user/grup baru", Boolean(res.newEntityAlert)],
    ["alert", "Error Kritis", "Notifikasi error kritis runtime", Boolean(res.criticalErrorAlert)],
  ];
  if ($("#notif-toggles")) {
    renderDashboardHtml($("#notif-toggles"), toggles
      .map(
        ([act, title, desc, on]) => `
      <div class="flex items-center justify-between gap-3 p-3.5 rounded bg-light-surface-container-low border border-light-outline-variant">
        <div>
          <strong class="block font-label text-label-lg text-light-on-surface">${title}</strong>
          <small class="block font-body text-body-md text-light-on-surface-variant">${desc}</small>
        </div>
        <button type="button" class="setting-switch ${on ? "is-on" : ""}" role="switch" aria-checked="${on}" data-notif-toggle="${act}"><i></i></button>
      </div>`
      )
      .join(""));
  }

  const kws = res.keywords || [];
  if ($("#keywords-list")) {
    renderDashboardHtml($("#keywords-list"), kws.length
      ? kws.map((k) => `<span class="chip">${esc(k)} <button type="button" data-del-kw="${esc(k)}">×</button></span>`).join("")
      : `<span class="font-body text-body-md text-light-on-surface-variant">Belum ada kata kunci.</span>`);
  }

  const vips = res.vipNumbers || [];
  if ($("#vip-list")) {
    renderDashboardHtml($("#vip-list"), vips.length
      ? vips.map((v) => `<span class="chip">${esc(v)} <button type="button" data-del-vip="${esc(v)}">×</button></span>`).join("")
      : `<span class="font-body text-body-md text-light-on-surface-variant">Belum ada nomor VIP.</span>`);
  }
}

function bindSettings() {
  const bindInnerTabs = (tabAttr, panelAttr, onSwitch) => {
    on(`[data-${tabAttr}]`, "click", (_e, btn) => {
      const value = btn.getAttribute(`data-${tabAttr}`);
      $$(`[data-${tabAttr}]`).forEach((b) => {
        const active = b.getAttribute(`data-${tabAttr}`) === value;
        b.classList.toggle("is-active", active);
        b.setAttribute("aria-selected", String(active));
      });
      $$(`[data-${panelAttr}]`).forEach((panel) => {
        panel.hidden = panel.getAttribute(`data-${panelAttr}`) !== value;
      });
      if (typeof onSwitch === "function") onSwitch(value);
    });
  };
  bindInnerTabs("set-resp-tab", "set-resp-panel", (tab) => {
    if (tab === "learning") loadLearning();
  });
  bindInnerTabs("set-sec-tab", "set-sec-panel");
  bindInnerTabs("set-notif-tab", "set-notif-panel");

  // Modul 4: Features & Runtime
  const syncSegGroup = (selector, attr, activeValue) => {
    $$(selector).forEach((b) => {
      const active = b.dataset[attr] === activeValue;
      b.classList.toggle("is-active", active);
      b.setAttribute("aria-pressed", String(active));
    });
  };
  on("[data-rt-prefix]", "click", (_e, btn) => {
    const prefix = btn.dataset.rtPrefix || ".";
    lastFeaturePrefix = prefix;
    syncSegGroup("[data-rt-prefix]", "rtPrefix", prefix);
    renderMenuPreview();
    chooseOption("setprefix", "setprefix", { prefix }, (res) => {
      if (res.ok) showToast(`Prefix diubah ke ${prefix}`);
      Promise.all([loadFeatures(), loadWhatsAppStatus()]);
    });
  });
  on("[data-rt-scope]", "click", (_e, btn) => {
    const scope = btn.dataset.rtScope || "semua";
    syncSegGroup("[data-rt-scope]", "rtScope", scope);
    chooseOption("scope", "scope", { scope }, (res) => {
      if (res.ok) showToast("Jangkauan balasan diperbarui.");
      Promise.all([loadFeatures(), loadWhatsAppStatus()]);
    });
  });
  on("#btn-rt-public-on, #btn-rt-public-off", "click", (_e, button) => {
    const enabled = button.id === "btn-rt-public-on";
    $("#btn-rt-public-on")?.classList.toggle("is-active", enabled);
    $("#btn-rt-public-on")?.setAttribute("aria-pressed", String(enabled));
    $("#btn-rt-public-off")?.classList.toggle("is-active", !enabled);
    $("#btn-rt-public-off")?.setAttribute("aria-pressed", String(!enabled));
    chooseOption("public", "public", { enabled }, (res) => {
      if (res.ok) showToast(enabled ? "Akses publik diaktifkan." : "Akses dibatasi ke member terdaftar.");
      loadFeatures();
    });
  });
  on("#btn-rt-maint-on, #btn-rt-maint-off", "click", (_e, button) => {
    const enabled = button.id === "btn-rt-maint-on";
    featureVersion++;
    lastFeatureMaint = enabled;
    $("#btn-rt-maint-on")?.classList.toggle("is-active", enabled);
    $("#btn-rt-maint-on")?.setAttribute("aria-pressed", String(enabled));
    $("#btn-rt-maint-off")?.classList.toggle("is-active", !enabled);
    $("#btn-rt-maint-off")?.setAttribute("aria-pressed", String(!enabled));
    renderMenuPreview();
    chooseOption("maintenance", "maintenance", { enabled }, (res) => {
      if (res.ok) showToast(enabled ? "Status bot: Perawatan." : "Status bot: Normal.");
      loadFeatures();
      if (res.ok) loadWhatsAppStatus();
    });
  });
  on("#global-features-grid", "click", (e) => {
    const sw = e.target.closest("[data-feat-global]");
    if (!sw) return;
    featureVersion++;
    toggleSwitch(sw, "feat_global", sw.dataset.featGlobal);
    queueMicrotask(() => {
      applyFeatureFilter();
      renderMenuPreview();
    });
  });
  on("#form-feat-group", "submit", async (e, _el) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    const res = await botAction("feat_group", {
      feature: fd.get("feature"),
      groupJid: fd.get("groupJid"),
      enabled: fd.get("enabled") === "true",
    });
    if (res.ok) showToast("Override fitur grup diterapkan.");
  });
  on("#form-feat-user", "submit", async (e, _el) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    const res = await botAction("feat_user", {
      feature: fd.get("feature"),
      user: fd.get("user"),
      enabled: fd.get("enabled") === "true",
    });
    if (res.ok) showToast("Override fitur user diterapkan.");
  });

  // Modul 5: Learning
  on("[data-adapt]", "click", async (_e, btn) => {
      const res = await botAction("adaptlevel", { level: btn.dataset.adapt });
      if (res.ok) { showToast(`Level adaptasi: ${btn.dataset.adapt}`); loadLearning(); }
    });
  on("#btn-learn-user", "click", async (_e, _el) => {
    const res = await botAction("learn_user", { target: $("#learn-target")?.value.trim() });
    if ($("#learn-output")) $("#learn-output").textContent = JSON.stringify(res, null, 2);
  });
  on("#btn-learn-group", "click", async (_e, _el) => {
    const res = await botAction("learn_group", { groupJid: $("#learn-target")?.value.trim() });
    if ($("#learn-output")) $("#learn-output").textContent = JSON.stringify(res, null, 2);
  });
  on("#btn-learn-reset", "click", async (_e, _el) => {
    const target = $("#learn-target")?.value.trim();
    if (!target) return;
    if (!(await confirmAction({ title: "Reset Data Belajar?", message: `Reset data belajar untuk "${target}"?`, confirmText: "Reset", danger: true }))) return;
    const res = await botAction("learn_reset", { target });
    if (res.ok) { showToast("Data belajar direset."); loadLearning(); }
  });
  on("#btn-learn-reset-all", "click", async (_e, _el) => {
    if (!(await confirmAction({ title: "Reset Semua Data Belajar?", message: "Reset SEMUA data belajar sesi ini?", confirmText: "Reset Semua", danger: true }))) return;
    const res = await botAction("learn_reset", { target: "all" });
    if (res.ok) { showToast("Semua data belajar direset."); loadLearning(); }
  });
  on("#btn-learn-export", "click", async (_e, _el) => {
    const res = await botAction("learn_export", {});
    if (res.ok && res.contentBase64) {
      downloadBase64File(res.contentBase64, res.filename || "learning.json", "application/json");
      showToast("File JSON belajar diunduh.");
    }
  });

  // Modul 6: Responses
  on("[data-style]", "click", async (_e, btn) => {
      const res = await botAction("setstyle", { style: btn.dataset.style });
      if (res.ok) { showToast(`Gaya bahasa: ${btn.dataset.style}`); loadResponses(); }
    });
  on("[data-lang]", "click", async (_e, btn) => {
      const res = await botAction("setlang", { language: btn.dataset.lang });
      if (res.ok) { showToast(`Bahasa bot: ${btn.dataset.lang}`); loadResponses(); }
    });
  on("#resp-key", "change", (_e, _el) => {
    if ($("#resp-text")) {
      editedDashboardFields.delete($("#resp-text"));
      $("#resp-text").value = state.templatesMap[$("#resp-key").value] || "";
    }
  });
  on("#btn-resp-save", "click", async (_e, _el) => {
    const key = $("#resp-key")?.value;
    const text = $("#resp-text")?.value;
    const res = await botAction("setresponse", { key, text });
    if (res.ok) { showToast(`Template ${key} disimpan.`); loadResponses(); }
  });
  on("#btn-resp-preview", "click", async (_e, _el) => {
    const res = await botAction("preview", { key: $("#resp-key")?.value });
    if (res.ok && $("#resp-preview-box")) $("#resp-preview-box").textContent = res.preview || "";
  });
  on("#btn-resp-reset", "click", async (_e, _el) => {
    const key = $("#resp-key")?.value;
    const res = await botAction("resetresp", { key });
    if (res.ok) {
      editedDashboardFields.delete($("#resp-text"));
      showToast(`Template ${key} dikembalikan ke default.`);
      loadResponses();
    }
  });

  // Modul 9: Notifications
  on("[data-forward]", "click", async (_e, btn) => {
      const res = await botAction("forward", { mode: btn.dataset.forward });
      if (res.ok) { showToast(`Mode forward: ${btn.dataset.forward}`); loadNotifications(); }
    });
  on("#notif-toggles", "click", async (e, _el) => {
    const sw = e.target.closest("[data-notif-toggle]");
    if (!sw) return;
    toggleOption(sw, sw.dataset.notifToggle, {}, () => showToast("Pengaturan notifikasi diperbarui."));
  });
  on("#form-mute", "submit", async (e, _el) => {
    e.preventDefault();
    const res = await botAction("mute", { minutes: Number($("#mute-minutes")?.value) });
    if (res.ok) { showToast("Pengaturan mute diterapkan."); loadNotifications(); }
  });
  on("#btn-unmute", "click", async (_e, _el) => {
    const res = await botAction("mute", { minutes: 0 });
    if (res.ok) { showToast("Notifikasi aktif kembali (unmute)."); loadNotifications(); }
  });
  on("#form-add-keyword", "submit", async (e, _el) => {
    e.preventDefault();
    const res = await botAction("addkeyword", { keyword: $("#kw-input")?.value.trim() });
    if (res.ok) { if ($("#kw-input")) $("#kw-input").value = ""; loadNotifications(); }
  });
  on("#keywords-list", "click", async (e, _el) => {
    const btn = e.target.closest("[data-del-kw]");
    if (btn) { const res = await botAction("delkeyword", { keyword: btn.dataset.delKw }); if (res.ok) loadNotifications(); }
  });
  on("#form-add-vip", "submit", async (e, _el) => {
    e.preventDefault();
    const res = await botAction("vip_number", { op: "add", number: $("#vip-input")?.value.trim() });
    if (res.ok) { if ($("#vip-input")) $("#vip-input").value = ""; loadNotifications(); }
  });
  on("#vip-list", "click", async (e, _el) => {
    const btn = e.target.closest("[data-del-vip]");
    if (btn) { const res = await botAction("vip_number", { op: "del", number: btn.dataset.delVip }); if (res.ok) loadNotifications(); }
  });
}

export { bindSettings, loadFeatures, loadLearning, loadNotifications, loadResponses };
