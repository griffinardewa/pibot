// Mobile-only horizontal swipeable pricing carousel (centered on Pro so Free peeks on the left)
(() => {
  const mq = window.matchMedia("(max-width: 640px)");
  const section = document.querySelector("#paket");
  const grid = section?.querySelector(".pricing-grid");
  const cards = grid ? Array.from(grid.querySelectorAll(".price-card")) : [];
  const dots = Array.from(document.querySelectorAll("[data-plan-dot]"));
  if (!section || !grid || cards.length < 2) return;

  let raf = 0;
  let initializedMobile = false;
  let hasNudged = false;

  function setActive(index) {
    cards.forEach((c, i) => c.classList.toggle("is-mob-active", i === index));
    dots.forEach((d, i) => d.classList.toggle("is-active", i === index));
  }

  function getCardCenterLeft(card) {
    return card.offsetLeft - (grid.clientWidth - card.offsetWidth) / 2;
  }

  function scrollToCard(index, behavior = "smooth") {
    const clamped = Math.max(0, Math.min(cards.length - 1, index));
    const targetLeft = Math.max(0, getCardCenterLeft(cards[clamped]));
    grid.scrollTo({ left: targetLeft, behavior });
    setActive(clamped);
  }

  function syncActiveFromScroll() {
    raf = 0;
    if (!mq.matches) return;
    const centerX = grid.scrollLeft + grid.clientWidth / 2;
    let bestIdx = 0;
    let bestDist = Infinity;
    cards.forEach((card, i) => {
      const cardCenter = card.offsetLeft + card.offsetWidth / 2;
      const dist = Math.abs(cardCenter - centerX);
      if (dist < bestDist) {
        bestDist = dist;
        bestIdx = i;
      }
    });
    setActive(bestIdx);
  }

  function scheduleSync() {
    if (!raf) raf = window.requestAnimationFrame(syncActiveFromScroll);
  }

  function handleModeChange() {
    if (!mq.matches) {
      initializedMobile = false;
      grid.classList.remove("is-peek-nudge");
      cards.forEach((c) => c.classList.remove("is-mob-active"));
      return;
    }
    if (!initializedMobile) {
      initializedMobile = true;
      const featuredIdx = Math.max(0, cards.findIndex((c) => c.classList.contains("price-card-featured")));
      requestAnimationFrame(() => scrollToCard(featuredIdx, "auto"));
    } else {
      scheduleSync();
    }
  }

  function stopNudge() {
    grid.classList.remove("is-peek-nudge");
  }

  grid.addEventListener("scroll", () => {
    if (!mq.matches) return;
    scheduleSync();
  }, { passive: true });
  grid.addEventListener("touchstart", stopNudge, { passive: true });
  grid.addEventListener("pointerdown", stopNudge, { passive: true });
  grid.addEventListener("animationend", stopNudge);

  window.addEventListener("resize", scheduleSync, { passive: true });
  mq.addEventListener?.("change", handleModeChange);

  dots.forEach((dot) => {
    dot.addEventListener("click", () => {
      if (!mq.matches) return;
      stopNudge();
      const idx = Number(dot.dataset.planDot);
      scrollToCard(idx, "smooth");
    });
  });

  if ("IntersectionObserver" in window) {
    const obs = new IntersectionObserver((entries) => {
      if (!mq.matches || hasNudged) return;
      if (entries.some((e) => e.isIntersecting)) {
        hasNudged = true;
        grid.classList.add("is-peek-nudge");
        obs.disconnect();
      }
    }, { threshold: 0.35 });
    obs.observe(section);
  }

  handleModeChange();
})();
