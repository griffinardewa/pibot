import { restoreRouteFromHash } from "./navigation.js";
import { SECTION_META, state } from "./state.js";
import { connectSse, refreshBootstrap, startAutoSync } from "./realtime.js";
import { bindEvents } from "./bindings.js";
import { enablePrefetch } from "./panels.js";

import "./layout.js";
import "./picker.js";
import "../shared/pivko-select.js";
import "../shared/no-zoom.js";

function setDashboardEntryState(stateName, err) {
  if (stateName === "error" && err) {
    const titleEl = document.getElementById("entry-error-title");
    const msgEl = document.getElementById("entry-error-message");
    if (titleEl && err.title) titleEl.textContent = err.title;
    if (msgEl && err.detail) msgEl.textContent = err.detail;
  }
  document.documentElement.dataset.dashboardEntry = stateName;
}

async function loadInitialDashboard(auth) {
  let timeout;
  const prepare = async () => {
    await restoreRouteFromHash({ load: false, skipHash: true });
    try {
      const sec = state.currentSection || "home";
      const sub = state.activeSubtabs[sec] || "";
      const initRoute = sub ? `${sec}:${sub}` : sec;
      if (!history.state || !history.state.pibotRoute) {
        history.replaceState({ pibotGuard: "sentinel", pibotRoute: initRoute }, "", `#${initRoute}`);
        history.pushState({ pibotRoute: initRoute }, "", `#${initRoute}`);
      }
    } catch {}
    await refreshBootstrap({ initialAuthData: auth });
  };
  try {
    await Promise.race([
      prepare(),
      new Promise((_, reject) => {
        timeout = setTimeout(() => reject(new Error("Dashboard terlalu lama dimuat.")), 25000);
      }),
    ]);
  } finally {
    clearTimeout(timeout);
  }
}

async function initializeDashboard() {
  try {
    const auth = await window.pibotEntry;
    delete window.pibotEntry;
    if (auth?.error) throw auth.error;
    if (!auth) {
      setDashboardEntryState("guest");
      return;
    }
    setDashboardEntryState("loading");
    bindEvents();
    await loadInitialDashboard(auth);
    setDashboardEntryState("ready");
    connectSse();
    startAutoSync();
    enablePrefetch(SECTION_META);
  } catch (err) {
    if (err?.message !== "Sesi berakhir.") {
      console.error("[Pibot] Gagal memuat dashboard:", err);
      setDashboardEntryState("error", err);
    }
  }
}

initializeDashboard();
