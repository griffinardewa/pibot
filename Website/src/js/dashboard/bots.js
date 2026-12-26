import { state } from "./state.js";

export function syncBotsOverviewKpis() {
  const grid = document.getElementById("all-bots-grid");
  const totalEl = document.getElementById("bots-kpi-total");
  const onlineEl = document.getElementById("bots-kpi-online");
  const accOnlineEl = document.getElementById("bots-acc-online");
  const slotsEl = document.getElementById("bots-kpi-slots");
  const paidEl = document.getElementById("bots-kpi-paid");
  if (!grid || !totalEl) return;
  const cards = Array.from(grid.querySelectorAll("article.bot-card"));
  const total = cards.length;
  let online = 0;
  let paid = 0;
  let activeG = 0;
  let maxG = 0;
  cards.forEach((c) => {
    if (c.dataset.botOnline === "1") online += 1;
    if (c.dataset.botPlan === "pro" || c.dataset.botPlan === "max") paid += 1;
    activeG += Number(c.dataset.botActiveGroups || 0);
    maxG += Number(c.dataset.botMaxGroups || 0);
  });
  totalEl.textContent = String(total);
  if (onlineEl) onlineEl.textContent = `${online} dari ${total}`;
  if (accOnlineEl) accOnlineEl.textContent = `${online} terhubung`;
  if (slotsEl) slotsEl.textContent = `${activeG} / ${maxG}`;
  if (paidEl) paidEl.textContent = `${paid} dari ${total}`;
  const tgEl = document.getElementById("bots-kpi-tg");
  if (tgEl) {
    const linkedTg = Boolean(state.user?.telegramId);
    tgEl.textContent = linkedTg ? "Terhubung" : "Belum tertaut";
    tgEl.classList.toggle("is-accent", linkedTg);
    tgEl.classList.toggle("opacity-65", !linkedTg);
  }
}

export function watchBotCards() {
  const gridNode = document.getElementById("all-bots-grid");
  const bridgeNode = document.getElementById("bridge-status-badge");
  if (gridNode) {
    new MutationObserver(syncBotsOverviewKpis).observe(gridNode, { childList: true, subtree: true });
  }
  if (bridgeNode) {
    new MutationObserver(syncBotsOverviewKpis).observe(bridgeNode, {
      childList: true,
      characterData: true,
      subtree: true,
    });
  }
}
