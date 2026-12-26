import { syncWaStageMode } from "./whatsapp.js";
import { watchBotCards } from "./bots.js";

const panels = {
  account: () => import("../../panels/account.html"),
  api: () => import("../../panels/api.html"),
  automation: () => import("../../panels/automation.html"),
  billing: () => import("../../panels/billing.html"),
  bizgroups: () => import("../../panels/bizgroups.html"),
  bots: () => import("../../panels/bots.html"),
  catalog: () => import("../../panels/catalog.html"),
  channels: () => import("../../panels/channels.html"),
  community: () => import("../../panels/community.html"),
  customers: () => import("../../panels/customers.html"),
  guide: () => import("../../panels/guide.html"),
  inbox: () => import("../../panels/inbox.html"),
  logs: () => import("../../panels/logs.html"),
  messaging: () => import("../../panels/messaging.html"),
  orders: () => import("../../panels/orders.html"),
  settings: () => import("../../panels/settings.html"),
  workspace: () => import("../../panels/workspace.html"),
};

const pending = new Map();

function template(section) {
  if (!pending.has(section)) {
    const request = panels[section]().catch(error => {
      pending.delete(section);
      throw error;
    });
    pending.set(section, request);
  }
  return pending.get(section);
}

export async function mountPanel(section) {
  if (section === "home") return;
  const { default: html } = await template(section);
  const host = document.querySelector("#workspace-host");
  if (host.querySelector('[data-section="' + section + '"]')) return;
  const fragment = document.createElement("template");
  fragment.innerHTML = html.trim();
  const panel = fragment.content.querySelector(".workspace-section");
  if (panel?.dataset.section !== section) throw new Error("Panel tidak tersedia.");
  panel.hidden = true;
  host.appendChild(panel);
  if (section === "bots") watchBotCards();
  if (section === "channels") syncWaStageMode(document.querySelector("#add-mode")?.value || "qr");
}

// Fetch only a panel the user is about to visit, without rendering it or querying its data.
export function enablePrefetch(sections) {
  if (navigator.connection?.saveData || /2g$/.test(navigator.connection?.effectiveType)) return;
  function warm(event) {
    const link = event.target.closest?.("[data-section-link],[data-goto]");
    const section = (link?.dataset.sectionLink || link?.dataset.goto || "").split(":")[0];
    if (section !== "home" && Object.hasOwn(sections, section)) template(section).catch(() => {});
  }
  document.addEventListener("pointerover", warm);
  document.addEventListener("focusin", warm);
}
