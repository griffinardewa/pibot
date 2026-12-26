(() => {
  const root = document.documentElement;
  const layout = document.querySelector(".dashboard-layout");
  const themeBtn = document.getElementById("btn-theme-toggle");
  const themeIcon = document.getElementById("theme-toggle-icon");
  const sidebarBtn = document.getElementById("btn-sidebar-toggle");

  function applyTheme(dark) {
    root.classList.toggle("dark", dark);
    if (themeIcon) themeIcon.textContent = dark ? "light_mode" : "dark_mode";
    try { localStorage.setItem("pibot_theme", dark ? "dark" : "light"); } catch (_) {}
  }

  try {
    if (localStorage.getItem("pibot_theme") === "dark") applyTheme(true);
    if (localStorage.getItem("pibot_sidebar_collapsed") === "1" && layout) {
      layout.classList.add("sidebar-collapsed");
    }
  } catch (_) {}

  let themeSwitchSeq = 0;
  themeBtn?.addEventListener("click", () => {
    const seq = ++themeSwitchSeq;
    const nextDark = !root.classList.contains("dark");
    const reduceMotion = window.matchMedia?.("(prefers-reduced-motion: reduce)")?.matches;
    root.classList.add("theme-switching");
    const clear = () => {
      if (seq === themeSwitchSeq) root.classList.remove("theme-switching");
    };
    if (typeof document.startViewTransition === "function" && !reduceMotion) {
      const vt = document.startViewTransition(() => applyTheme(nextDark));
      vt.finished.finally(clear);
    } else {
      applyTheme(nextDark);
      void root.offsetHeight;
      requestAnimationFrame(clear);
    }
  });
  sidebarBtn?.addEventListener("click", () => {
    if (!layout) return;
    const collapsed = layout.classList.toggle("sidebar-collapsed");
    try { localStorage.setItem("pibot_sidebar_collapsed", collapsed ? "1" : "0"); } catch (_) {}
  });

  /* Mobile Slide-Over Navigation Drawer (botku.id style) */
  const mobileSidebar = document.getElementById("pb-sidebar");
  const mobileNavBackdrop = document.getElementById("pb-mobile-nav-backdrop");
  const mobileNavOpenBtn = document.getElementById("btn-mobile-nav-open");
  const mobileNavCloseBtn = document.getElementById("btn-mobile-nav-close");
  const bottomNavMoreBtn = document.getElementById("btn-bottom-nav-more");
  function setMobileNavOpen(open) {
    if (!mobileSidebar) return;
    mobileSidebar.classList.toggle("is-mobile-open", open);
    if (mobileNavBackdrop) mobileNavBackdrop.hidden = !open;
    mobileNavOpenBtn?.setAttribute("aria-expanded", String(open));
    bottomNavMoreBtn?.setAttribute("aria-expanded", String(open));
    document.body.classList.toggle("overflow-hidden", open);
  }
  mobileNavOpenBtn?.addEventListener("click", () => setMobileNavOpen(true));
  bottomNavMoreBtn?.addEventListener("click", () => setMobileNavOpen(true));
  mobileNavCloseBtn?.addEventListener("click", () => setMobileNavOpen(false));
  mobileNavBackdrop?.addEventListener("click", () => setMobileNavOpen(false));
  mobileSidebar?.querySelectorAll(".nav-item, [data-logout]").forEach((el) => {
    if (!el.getAttribute("title")) {
      const labelSpan = el.querySelector("span:not(.material-symbols-outlined)");
      if (labelSpan?.textContent) el.setAttribute("title", labelSpan.textContent.trim());
    }
    el.addEventListener("click", () => {
      if (window.innerWidth < 1024) setMobileNavOpen(false);
    });
  });
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && mobileSidebar?.classList.contains("is-mobile-open")) {
      setMobileNavOpen(false);
    }
  });
  window.addEventListener("resize", () => {
    if (window.innerWidth >= 1024 && mobileSidebar?.classList.contains("is-mobile-open")) {
      setMobileNavOpen(false);
    }
  }, { passive: true });

  /* Sidebar Bot Switcher Sync */
  const sideSwitcherBtn = document.getElementById("pb-side-switcher-btn");
  const wsPickerTrigger = document.getElementById("ws-picker-trigger");
  sideSwitcherBtn?.addEventListener("click", () => {
    if (wsPickerTrigger) wsPickerTrigger.click();
  });

  function syncSideSwitcher() {
    const labelEl = document.getElementById("ws-picker-label");
    const statusEl = document.getElementById("session-status-badge");
    const sel = document.getElementById("active-session-select");
    const nameOut = document.getElementById("pb-side-switcher-name");
    const avatarOut = document.getElementById("pb-side-switcher-avatar");
    const metaOut = document.getElementById("pb-side-switcher-meta");
    const name = (labelEl?.textContent || "Bot").trim();
    const initial = (name[0] || "P").toUpperCase();
    if (labelEl && nameOut) {
      nameOut.textContent = name;
    }
    if (avatarOut) {
      const selectedOpt = sel?.options?.[sel.selectedIndex];
      const avatarUrl = (selectedOpt?.value ? selectedOpt.dataset.avatarUrl || "" : "").trim();
      if (avatarUrl) {
        if (avatarOut.dataset.avatarUrl !== avatarUrl || !avatarOut.querySelector("img")) {
          avatarOut.dataset.avatarUrl = avatarUrl;
          avatarOut.classList.add("has-photo");
          avatarOut.textContent = "";
          const img = document.createElement("img");
          img.src = avatarUrl;
          img.alt = "";
          img.className = "pb-bot-avatar-img";
          img.decoding = "async";
          img.addEventListener("error", () => {
            avatarOut.classList.remove("has-photo");
            delete avatarOut.dataset.avatarUrl;
            avatarOut.textContent = initial;
          }, { once: true });
          avatarOut.appendChild(img);
        }
      } else {
        avatarOut.classList.remove("has-photo");
        delete avatarOut.dataset.avatarUrl;
        avatarOut.textContent = initial;
      }
    }
    if (statusEl && metaOut) {
      const st = (statusEl.textContent || "Offline").trim();
      const span = metaOut.querySelector("span");
      if (span) span.textContent = st;
    }
  }
  const wsLabelNode = document.getElementById("ws-picker-label");
  const statusNode = document.getElementById("session-status-badge");
  const sessionSelectNode = document.getElementById("active-session-select");
  if (wsLabelNode) new MutationObserver(syncSideSwitcher).observe(wsLabelNode, { childList: true, characterData: true, subtree: true });
  if (statusNode) new MutationObserver(syncSideSwitcher).observe(statusNode, { childList: true, characterData: true, subtree: true });
  if (sessionSelectNode) {
    new MutationObserver(syncSideSwitcher).observe(sessionSelectNode, { childList: true, subtree: true, attributes: true, attributeFilter: ["data-avatar-url", "selected"] });
    sessionSelectNode.addEventListener("change", syncSideSwitcher);
  }
  syncSideSwitcher();

  /* Interactive Visual Card-Radio Groups (delegated for lazy-loaded pages) */
  document.addEventListener("click", (e) => {
    const card = e.target.closest("[data-radio-group] .pb-radio-card");
    if (!card) return;
    const group = card.closest("[data-radio-group]");
    if (!group) return;
    group.querySelectorAll(".pb-radio-card").forEach((c) => c.classList.remove("is-selected"));
    card.classList.add("is-selected");
  });
})();
