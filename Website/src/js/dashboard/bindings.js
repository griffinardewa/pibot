import { loadBotsOverview } from "./home.js";
import { $, beginDashboardProgress, closeInfoModal, confirmAction, esc, on, openInfoModal, showToast } from "./ui.js";
import { bindStatistics, loadActivityReport } from "./statistics.js";
import { applySubtab, closeQuickSearch, isDashboardViewReady, loadCurrentModule, openQuickSearch, renderQuickSearchResults, switchSection } from "./navigation.js";
import { state } from "./state.js";
import { apiFetch, getCsrfToken } from "./api.js";
import { refreshSessions, selectActiveBotProfile } from "./sessions.js";
import { bindWhatsapp, loadWhatsAppStatus } from "./whatsapp.js";
import { bindAccount, updateOrderSummary } from "./account.js";
import { refreshBootstrap } from "./realtime.js";
import { bindCommunity, openGroupDetail } from "./community.js";
import { bindSettings } from "./settings.js";
import { bindMessaging } from "./messaging.js";

function bindEvents() {
  // Navigation
  on("#statistics-period", "change", () => loadActivityReport());
  on("[data-section-link]", "click", (e, el) => {
      e.preventDefault();
      switchSection(el.dataset.sectionLink);
    });

  document.addEventListener("click", async (e) => {
    const btn = e.target.closest(".subtabs-bar .subtab-btn");
    if (!btn || !btn.dataset.subtab) return;
    const bar = btn.closest(".subtabs-bar");
    const sec = bar?.dataset?.subtabs;
    if (!sec) return;
    const cached = isDashboardViewReady(sec, btn.dataset.subtab);
    applySubtab(sec, btn.dataset.subtab);
    const finish = cached ? () => {} : beginDashboardProgress(btn);
    try {
      await loadCurrentModule({ background: cached });
    } catch (err) {
      showToast(err?.message || "Gagal memuat bagian ini.", true);
    } finally {
      finish();
    }
  });

  function openNewBotModal() {
    const modal = $("#new-bot-modal");
    const desc = $("#new-bot-modal-desc");
    const input = $("#new-bot-name-input");
    if (desc) {
      desc.textContent =
        state.sessions.length === 0
          ? "Pilih mode sesuai kebutuhan Anda. Paket Free langsung aktif."
          : "Tentukan mode dan nama profil bot baru Anda. Paket Free langsung aktif.";
    }
    const defaultBiz = $('input[name="new-bot-mode"][value="business"]');
    if (defaultBiz) defaultBiz.checked = true;
    const nameLabel = $("#new-bot-name-label");
    if (nameLabel) nameLabel.textContent = "Nama toko atau profil bot";
    if (input) {
      input.value = "";
      input.placeholder = "Misalnya: Toko Kopi Senja";
    }
    if (modal) modal.hidden = false;
    setTimeout(() => input?.focus(), 40);
  }

  function closeNewBotModal() {
    if ($("#new-bot-modal")) $("#new-bot-modal").hidden = true;
  }

  function openEditBotModal(botId) {
    const sess = state.sessions.find((s) => s.sessionId === botId);
    if (!sess) return;
    const modal = $("#edit-bot-modal");
    const idInput = $("#edit-bot-id-input");
    const nameInput = $("#edit-bot-name-input");
    if (idInput) idInput.value = botId;
    if (nameInput) nameInput.value = sess.label || "";
    if (modal) modal.hidden = false;
    setTimeout(() => {
      nameInput?.focus();
      nameInput?.select();
    }, 40);
  }

  function closeEditBotModal() {
    if ($("#edit-bot-modal")) $("#edit-bot-modal").hidden = true;
  }

  document.addEventListener("pibot:open-new-bot-modal", openNewBotModal);
  on("#new-bot-modal-close", "click", closeNewBotModal);
  on("#new-bot-modal-cancel", "click", closeNewBotModal);
  on("#new-bot-modal", "click", (e, _el) => {
    if (e.target?.id === "new-bot-modal") closeNewBotModal();
  });

  on("#edit-bot-modal-close", "click", closeEditBotModal);
  on("#edit-bot-modal-cancel", "click", closeEditBotModal);
  on("#edit-bot-modal", "click", (e, _el) => {
    if (e.target?.id === "edit-bot-modal") closeEditBotModal();
  });

  on("#form-edit-bot", "submit", async (e, _el) => {
    e.preventDefault();
    const botId = $("#edit-bot-id-input")?.value.trim() || "";
    const label = $("#edit-bot-name-input")?.value.trim() || "";
    if (!botId) return;
    if (!label) {
      showToast("Masukkan nama profil bot terlebih dahulu.", true);
      return;
    }
    if (label.length > 50) {
      showToast("Nama profil bot maksimal 50 karakter.", true);
      return;
    }
    const submitBtn = $("#btn-edit-bot-submit");
    if (submitBtn) {
      submitBtn.disabled = true;
      submitBtn.textContent = "Menyimpan...";
    }
    try {
      const { data } = await apiFetch(`/api/bots/${encodeURIComponent(botId)}`, {
        method: "PATCH",
        body: JSON.stringify({ label }),
      });
      if (!data.ok) {
        const errMsg = typeof data.error === "string" ? data.error : data.error?.message;
        showToast(errMsg || "Gagal mengubah nama profil bot.", true);
        return;
      }
      closeEditBotModal();
      await refreshSessions(state.activeSessionId);
      loadBotsOverview();
      if (state.activeSessionId === botId) {
        loadWhatsAppStatus();
      }
      showToast(`Nama profil bot diubah menjadi "${data.bot?.label || label}".`);
    } catch (err) {
      showToast(err?.message || "Gagal mengubah nama profil bot.", true);
    } finally {
      if (submitBtn) {
        submitBtn.disabled = false;
        submitBtn.textContent = "Simpan";
      }
    }
  });

  on("#form-new-bot", "change", (e) => {
    const radio = e.target?.closest?.('input[name="new-bot-mode"]');
    if (!radio) return;
    const isBiz = radio.value === "business";
    const nameLabel = $("#new-bot-name-label");
    const nameInput = $("#new-bot-name-input");
    if (nameLabel) nameLabel.textContent = isBiz ? "Nama toko atau profil bot" : "Nama profil bot";
    if (nameInput) nameInput.placeholder = isBiz ? "Misalnya: Toko Kopi Senja" : "Misalnya: Bot Admin Grup";
  });

  on("#form-new-bot", "submit", async (e, _el) => {
    e.preventDefault();
    const label = $("#new-bot-name-input")?.value.trim() || "";
    const botMode = $('input[name="new-bot-mode"]:checked')?.value === "business" ? "business" : "community";
    if (!label) {
      showToast("Masukkan nama bot terlebih dahulu.", true);
      return;
    }
    const submitBtn = $("#btn-create-bot-submit");
    if (submitBtn) {
      submitBtn.disabled = true;
      submitBtn.textContent = "Membuat Bot...";
    }
    try {
      const { data } = await apiFetch("/api/bots", {
        method: "POST",
        body: JSON.stringify({ label, bot_mode: botMode, public_features: true, group_enabled: true }),
      });
      if (!data.ok || !data.bot?.id) {
        showToast(data.error || "Gagal membuat profil bot baru.", true);
        return;
      }
      closeNewBotModal();
      state.activeBotOwners = [];
      state.activeBotOwnersLoaded = false;
      await refreshSessions(data.bot.id);
      switchSection("home");
      const modeText = botMode === "business" ? "Mode Bisnis" : "Mode Komunitas";
      showToast(`Bot "${label}" (${modeText}) berhasil dibuat.`);
    } finally {
      if (submitBtn) {
        submitBtn.disabled = false;
        submitBtn.textContent = "Buat Bot";
      }
    }
  });

  document.addEventListener("click", (e) => {
    const openNewBot = e.target.closest("[data-open-new-bot-modal]");
    if (openNewBot) {
      e.preventDefault();
      openNewBotModal();
      return;
    }
    const gotoEl = e.target.closest("[data-goto]");
    if (gotoEl) {
      e.preventDefault();
      const [sec, sub] = String(gotoEl.dataset.goto || "").split(":");
      if (sec) switchSection(sec, sub || "");
      return;
    }

    const unsup = e.target.closest("[data-unsupported]");
    if (unsup) {
      e.preventDefault();
      showToast(unsup.dataset.unsupported || "Fitur ini belum tersedia di bot/backend.", false);
      return;
    }

    const pickPlan = e.target.closest("[data-pick-plan]");
    if (pickPlan) {
      const code = pickPlan.dataset.pickPlan;
      if ($("#order-plan-select")) {
        $("#order-plan-select").value = code;
        updateOrderSummary();
        $("#form-create-order")?.scrollIntoView({ behavior: "smooth", block: "center" });
        showToast(`Paket dipilih. Lengkapi catatan lalu klik Buat Order.`);
      }
      return;
    }

    const customPlanBtn = e.target.closest("[data-custom-plan]");
    if (customPlanBtn) {
      openInfoModal(
        "Ajukan Paket Custom",
        `<div class="flex flex-col gap-3">
          <p class="font-body text-body-md text-light-on-surface-variant leading-relaxed">
            Butuh kapasitas grup lebih besar, API Key WhatsApp resmi, atau alur bot khusus? Hubungi tim Pibot untuk diskusi rancangan dan estimasi biaya.
          </p>
          <ul class="flex flex-col gap-1.5 font-body text-body-md text-light-on-surface">
            <li>✓ Bisa request API Key WA resmi</li>
            <li>✓ Sistem &amp; alur bot bebas request</li>
            <li>✓ Kapasitas grup &amp; server khusus</li>
          </ul>
          <a href="https://wa.me/6281234567890?text=Halo%20Pibot%2C%20saya%20ingin%20konsultasi%20Paket%20Custom" target="_blank" rel="noopener noreferrer" class="inline-flex items-center justify-center h-10 px-4 rounded-lg bg-light-primary text-light-on-primary font-label text-label-lg hover:bg-light-primary-container">
            Lanjut Chat WhatsApp
          </a>
        </div>`
      );
    }
  });

  document.addEventListener("click", (e) => {
    const refreshBtn = e.target.closest?.('button[aria-label="Segarkan"], button[aria-label="Segarkan tampilan"], button[aria-label="Muat ulang QR"], button[id*="refresh"], #btn-sync-wa-groups');
    if (!refreshBtn) return;
    const icon = refreshBtn.querySelector("svg, .material-symbols-outlined");
    if (refreshBtn._spinTimer) clearTimeout(refreshBtn._spinTimer);
    refreshBtn.classList.remove("is-refreshing");
    void refreshBtn.offsetWidth;
    refreshBtn.classList.add("is-refreshing");
    if (icon && typeof icon.animate === "function") {
      icon.getAnimations?.().forEach((anim) => anim.cancel());
      icon.animate(
        [{ transform: "rotate(0deg)" }, { transform: "rotate(360deg)" }],
        { duration: 650, easing: "cubic-bezier(0.4, 0, 0.2, 1)", iterations: 1 }
      );
    }
    refreshBtn._spinTimer = setTimeout(() => {
      refreshBtn.classList.remove("is-refreshing");
      refreshBtn._spinTimer = null;
    }, 650);
  }, true);

  on("#btn-refresh-view", "click", async (_e, _el) => {
    const finish = beginDashboardProgress(_el);
    try {
      await refreshBootstrap({ silent: true });
      showToast("Data terbaru berhasil disinkronkan.");
    } catch (err) {
      showToast(err?.message || "Gagal menyinkronkan data.", true);
    } finally {
      finish();
    }
  });
  $("#btn-retry-bridge")?.addEventListener("click", () => refreshBootstrap());
  on("#info-modal-close", "click", closeInfoModal);
  on("#info-modal", "click", (e, _el) => {
    if (e.target.id === "info-modal") closeInfoModal();
  });

  // Topbar Notifications
  on("#btn-topbar-notif", "click", (_e, _el) => {
    if ($("#topbar-notif-dot")) $("#topbar-notif-dot").hidden = true;
    const html = state.liveEvents.length
      ? `<div class="flex flex-col divide-y divide-light-outline-variant">
          ${state.liveEvents
            .slice(0, 12)
            .map(
              (ev) => `<div class="py-2.5 flex flex-col gap-0.5">
                <div class="flex items-center justify-between gap-2">
                  <strong class="font-label text-label-lg text-light-on-surface">${esc(ev.type)}</strong>
                  <span class="font-mono text-label-sm text-light-on-surface-variant">${esc(ev.createdAt || new Date(ev.ts || Date.now()).toLocaleTimeString("id-ID"))}</span>
                </div>
                <span class="font-mono text-label-sm text-light-on-surface-variant break-all">${esc(ev.sessionId || "-")} · ${esc(JSON.stringify(ev.data || {}))}</span>
              </div>`
            )
            .join("")}
        </div>`
      : `<p class="font-body text-body-md text-light-on-surface-variant">Belum ada notifikasi event realtime.</p>`;
    openInfoModal("Notifikasi & Event Terbaru", html);
  });

  // Quick Search
  on("#btn-quick-search", "click", openQuickSearch);
  on("#search-modal-close", "click", closeQuickSearch);
  on("#search-modal", "click", (e, _el) => {
    if (e.target.id === "search-modal") closeQuickSearch();
  });
  $("#quick-search-input")?.addEventListener("input", (e) => renderQuickSearchResults(e.target.value));
  on("#quick-search-results", "click", (e, _el) => {
    const g = e.target.closest("[data-qs-goto]");
    if (g) {
      closeQuickSearch();
      const [sec, sub] = String(g.dataset.qsGoto).split(":");
      switchSection(sec, sub || "");
      return;
    }
    const grp = e.target.closest("[data-qs-group]");
    if (grp) {
      closeQuickSearch();
      switchSection("community", "groups");
      setTimeout(() => openGroupDetail(grp.dataset.qsGroup), 200);
    }
  });
  document.addEventListener("keydown", (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
      e.preventDefault();
      openQuickSearch();
    } else if (e.key === "Escape") {
      closeQuickSearch();
      closeInfoModal();
      closeNewBotModal();
      closeEditBotModal();
    }
  });

  document.addEventListener("click", async (e) => {
    if (!e.target.closest("#all-bots-grid")) return;
    const renameBtn = e.target.closest("[data-rename-bot]");
    if (renameBtn) {
      const renameSid = renameBtn.getAttribute("data-rename-bot") || "";
      if (renameSid) openEditBotModal(renameSid);
      return;
    }

    const deleteBtn = e.target.closest("[data-delete-bot]");
    if (deleteBtn) {
      const delSid = deleteBtn.getAttribute("data-delete-bot") || "";
      if (!delSid) return;
      const targetSess = state.sessions.find((s) => s.sessionId === delSid);
      const label = targetSess?.label || delSid;
      const ok = await confirmAction({
        title: "Hapus Profil Bot?",
        message: `Profil bot "${label}" akan dihapus permanen beserta seluruh pengaturannya.`,
        confirmText: "Hapus Profil",
        danger: true,
      });
      if (!ok) return;
      try {
        const { data } = await apiFetch(`/api/bots/${encodeURIComponent(delSid)}`, { method: "DELETE" });
        if (!data.ok) {
          showToast(data.error || "Gagal menghapus profil bot.", true);
          return;
        }
        if (state.activeSessionId === delSid) {
          state.activeSessionId = "";
          try { sessionStorage.removeItem("pibot_active_session"); } catch {}
          state.knownGroups = [];
          state.activeBotOwners = [];
          state.activeBotOwnersLoaded = false;
        }
        showToast(`Profil bot "${label}" berhasil dihapus.`);
        await refreshSessions();
        loadBotsOverview();
        loadWhatsAppStatus();
      } catch (err) {
        showToast(err?.message || "Gagal menghapus profil bot.", true);
      }
      return;
    }

    const selectBtn = e.target.closest("[data-select-bot]");
    const configBtn = e.target.closest("[data-config-bot]");
    const upgradeBtn = e.target.closest("[data-upgrade-bot]");
    const sid =
      selectBtn?.getAttribute("data-select-bot") ||
      configBtn?.getAttribute("data-config-bot") ||
      upgradeBtn?.getAttribute("data-upgrade-bot") ||
      "";
    if (!sid) return;
    if (state.activeSessionId !== sid) {
      selectActiveBotProfile(sid);
    }
    if (configBtn) switchSection("channels", "wa", { preferCached: true });
    else if (upgradeBtn) switchSection("billing", "paket", { preferCached: true });
    else switchSection("home", "", { preferCached: true });
  });

  on("#active-session-select", "change", (e, _el) => {
    if (state.activeSessionId === e.target.value) return;
    selectActiveBotProfile(e.target.value);
    loadCurrentModule({ background: true, preferCached: true }).catch(() => {});
  });

  on("[data-logout]", "click", async (_e, btn) => {
      try { localStorage.removeItem("pibot_boot_cache"); } catch {}
      const csrfToken = getCsrfToken();
      await fetch("/api/auth/logout", {
        method: "POST",
        credentials: "same-origin",
        headers: csrfToken ? { "X-CSRF-Token": csrfToken } : {},
      }).catch(() => {});
      window.location.assign("login.html");
    });

  // Replace default browser validation popups with clean toast + focus.
  let invalidLock = false;
  document.addEventListener("invalid", (e) => {
    const field = e.target;
    if (!(field instanceof HTMLElement)) return;
    e.preventDefault();
    if (invalidLock) return;
    invalidLock = true;
    const label = field.closest("label")?.querySelector("span")?.textContent?.trim()
      || field.getAttribute("aria-label")
      || field.getAttribute("placeholder")
      || "kolom ini";
    showToast(`Lengkapi ${label} terlebih dahulu.`, true);
    field.focus();
    setTimeout(() => { invalidLock = false; }, 100);
  }, true);

  bindWhatsapp();
  bindCommunity();
  bindSettings();
  bindMessaging();
  bindStatistics();
  bindAccount();
}

export { bindEvents };
