export function syncBotsOverviewKpis() {
  const grid = document.getElementById("all-bots-grid");
  const totalEl = document.getElementById("bots-kpi-total");
  const onlineEl = document.getElementById("bots-kpi-online");
  const paidEl = document.getElementById("bots-kpi-paid");
  const bridgeEl = document.getElementById("bots-kpi-bridge");
  const bridgeBadge = document.getElementById("bridge-status-badge");
  if (bridgeEl && bridgeBadge) {
    bridgeEl.textContent = bridgeBadge.textContent.trim() || "Memeriksa...";
  }
  if (!grid || !totalEl) return;
  const cards = Array.from(grid.querySelectorAll("article"));
  const isEmpty = cards.length === 1 && /Belum Ada Profil Bot/i.test(cards[0].textContent || "");
  const total = isEmpty ? 0 : cards.length;
  let online = 0;
  let paid = 0;
  if (!isEmpty) {
    cards.forEach((c) => {
      const txt = c.textContent || "";
      if (/\b(Online|Terhubung)\b/i.test(txt)) online += 1;
      if (/\b(PRO|MAX)\b/.test(txt)) paid += 1;
    });
  }
  totalEl.textContent = String(total);
  if (onlineEl) onlineEl.textContent = `${online} dari ${total}`;
  if (paidEl) paidEl.textContent = `${paid} dari ${total}`;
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
