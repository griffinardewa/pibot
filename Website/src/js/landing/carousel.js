// Horizontal swipeable pricing carousel for mobile & tablet (<= 1099px)
(() => {
  const mq = window.matchMedia("(max-width: 1099px)");
  const mqMobile = window.matchMedia("(max-width: 640px)");
  const section = document.querySelector("#paket");
  const grid = section?.querySelector(".pricing-grid");
  const cards = grid ? Array.from(grid.querySelectorAll(".price-card")) : [];
  const dots = Array.from(document.querySelectorAll("[data-plan-dot]"));
  if (!section || !grid || cards.length < 2) return;

  let raf = 0;
  let initializedMobile = false;
  let currentActiveIdx = -1;

  function setActive(index) {
    if (index === currentActiveIdx) return;
    currentActiveIdx = index;
    cards.forEach((c, i) => c.classList.toggle("is-mob-active", i === index));
    dots.forEach((d, i) => d.classList.toggle("is-active", i === index));
  }

  function getCardCenterLeft(card) {
    return card.offsetLeft - (grid.clientWidth - card.offsetWidth) / 2;
  }

  function findNearestIndex() {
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
    return bestIdx;
  }

  function scrollToCard(index, behavior = "smooth") {
    const clamped = Math.max(0, Math.min(cards.length - 1, index));
    const targetLeft = Math.max(0, Math.min(grid.scrollWidth - grid.clientWidth, getCardCenterLeft(cards[clamped])));
    grid.scrollTo({ left: targetLeft, behavior });
    setActive(clamped);
  }

  function syncActiveFromScroll() {
    raf = 0;
    if (!mq.matches) return;
    setActive(findNearestIndex());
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
      if (mqMobile.matches) {
        const featuredIdx = Math.max(0, cards.findIndex((c) => c.classList.contains("price-card-featured")));
        requestAnimationFrame(() => scrollToCard(featuredIdx, "auto"));
      } else {
        setActive(0);
      }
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

  // Smooth mouse click-and-drag with inertia glide & card snap on release
  let isDragging = false;
  let dragStartX = 0;
  let dragStartScroll = 0;
  let dragMoved = false;
  let lastX = 0;
  let lastTime = 0;
  let velocityX = 0;
  let inertiaRaf = 0;

  function cancelInertia() {
    if (inertiaRaf) {
      window.cancelAnimationFrame(inertiaRaf);
      inertiaRaf = 0;
    }
  }

  function glideToLeft(targetLeft, durationMs = 420) {
    cancelInertia();
    const startLeft = grid.scrollLeft;
    const maxLeft = Math.max(0, grid.scrollWidth - grid.clientWidth);
    const clampedTarget = Math.max(0, Math.min(maxLeft, targetLeft));
    const delta = clampedTarget - startLeft;
    if (Math.abs(delta) < 1) {
      grid.classList.remove("is-dragging");
      return;
    }
    const startTime = performance.now();
    const step = (now) => {
      const u = Math.min(1, (now - startTime) / durationMs);
      const eased = 1 - Math.pow(1 - u, 3);
      grid.scrollLeft = startLeft + delta * eased;
      if (u < 1) {
        inertiaRaf = window.requestAnimationFrame(step);
      } else {
        inertiaRaf = 0;
        grid.classList.remove("is-dragging");
        scheduleSync();
      }
    };
    inertiaRaf = window.requestAnimationFrame(step);
  }

  grid.addEventListener("pointerdown", (e) => {
    if (!mq.matches || e.pointerType !== "mouse" || e.button !== 0) return;
    if (e.target.closest("button, a")) return;
    cancelInertia();
    isDragging = true;
    dragMoved = false;
    dragStartX = e.clientX;
    lastX = e.clientX;
    lastTime = performance.now();
    velocityX = 0;
    dragStartScroll = grid.scrollLeft;
    grid.classList.add("is-dragging");
  });
  window.addEventListener("pointermove", (e) => {
    if (!isDragging) return;
    const now = performance.now();
    const dt = Math.max(1, now - lastTime);
    const dxStep = e.clientX - lastX;
    velocityX = (dxStep / dt) * 16.67; // px per 60fps frame
    lastX = e.clientX;
    lastTime = now;

    const dx = e.clientX - dragStartX;
    if (Math.abs(dx) > 4) {
      dragMoved = true;
      window.getSelection?.()?.removeAllRanges?.();
    }
    grid.scrollLeft = dragStartScroll - dx;
  });
  window.addEventListener("pointerup", () => {
    if (!isDragging) return;
    isDragging = false;
    const projectedLeft = grid.scrollLeft - velocityX * 10;
    const centerX = projectedLeft + grid.clientWidth / 2;
    let targetIdx = 0;
    let bestDist = Infinity;
    cards.forEach((card, i) => {
      const cardCenter = card.offsetLeft + card.offsetWidth / 2;
      const dist = Math.abs(cardCenter - centerX);
      if (dist < bestDist) {
        bestDist = dist;
        targetIdx = i;
      }
    });
    if (Math.abs(velocityX) > 2.2 || dragMoved) {
      glideToLeft(getCardCenterLeft(cards[targetIdx]), 420);
    } else {
      grid.classList.remove("is-dragging");
    }
  });
  grid.addEventListener("touchstart", cancelInertia, { passive: true });
  grid.addEventListener("click", (e) => {
    if (dragMoved) {
      e.preventDefault();
      e.stopPropagation();
      dragMoved = false;
    }
  }, true);

  window.addEventListener("resize", scheduleSync, { passive: true });
  mq.addEventListener?.("change", handleModeChange);

  dots.forEach((dot) => {
    dot.addEventListener("click", () => {
      if (!mq.matches) return;
      stopNudge();
      const idx = Number(dot.dataset.planDot);
      grid.classList.add("is-dragging");
      glideToLeft(getCardCenterLeft(cards[idx]), 440);
      setActive(idx);
    });
  });

  handleModeChange();
})();
