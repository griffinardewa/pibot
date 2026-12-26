// ===== Unified 60FPS Lerp Scroll-Driven Engine (Hero + Scrollytelling + Horizontal + Stacking Deck) =====
(function initScrollDrivenStages() {
  const heroSection = document.querySelector(".hero-section");
  const heroLayout = document.querySelector(".hero-layout");

  const storySection = document.querySelector('[data-scroll-stage="story"]');
  const storyChapters = storySection ? Array.from(storySection.querySelectorAll(".story-chapter")) : [];
  const storyMobTabs = storySection ? Array.from(storySection.querySelectorAll(".story-mob-tab")) : [];
  const storyScenes = storySection ? Array.from(storySection.querySelectorAll(".story-scene")) : [];
  const storyCounter = document.getElementById("storyCounter");

  const hscrollSection = document.querySelector('[data-scroll-stage="hscroll"]');
  const stepNodes = hscrollSection ? Array.from(hscrollSection.querySelectorAll("[data-step-node]")) : [];
  const stepCards = hscrollSection ? Array.from(hscrollSection.querySelectorAll("[data-step-card]")) : [];

  const stackCards = Array.from(document.querySelectorAll(".stack-card"));

  let activeStoryIndex = 0;
  let storyTargetP = 0;
  let storyCurrentP = 0;
  let storyAnimFromP = 0;
  let storyAnimStartMs = 0;
  let storyAnimDurationMs = 0;
  let storyAnimating = false;
  let hscrollTargetP = 0;
  let hscrollCurrentP = 0;
  let heroTargetP = 0;
  let heroCurrentP = 0;
  let rafId = 0;

  // Cached layout geometry — read ONLY on load/resize, NEVER during scroll/tick (eliminates forced reflows!)
  const trioEl = hscrollSection ? hscrollSection.querySelector(".steps-trio") : null;
  const stepSurfaces = stepCards.map((c) => c.querySelector(".step-card-clean"));
  const metrics = {
    vw: window.innerWidth,
    vh: Math.max(window.innerHeight, 1),
    isDesktop: window.innerWidth > 740,
    heroTop: 0,
    heroSpan: 1,
    storyTop: 0,
    storySpan: 1,
    hscrollTop: 0,
    hscrollSpan: 1,
    slotPitch: 390,
    stackTops: [],
    stackHeight: 280,
  };

  function measureMetrics() {
    const sy = window.scrollY;
    metrics.vw = window.innerWidth;
    metrics.vh = Math.max(window.innerHeight, 1);
    metrics.isDesktop = metrics.vw > 740;

    if (heroSection) {
      const r = heroSection.getBoundingClientRect();
      metrics.heroTop = r.top + sy;
      metrics.heroSpan = Math.max(r.height * 0.85, 1);
    }
    if (storySection) {
      const r = storySection.getBoundingClientRect();
      metrics.storyTop = r.top + sy;
      metrics.storySpan = Math.max(storySection.offsetHeight - metrics.vh, 1);
    }
    if (hscrollSection) {
      const r = hscrollSection.getBoundingClientRect();
      metrics.hscrollTop = r.top + sy;
      metrics.hscrollSpan = Math.max(hscrollSection.offsetHeight - metrics.vh, 1);
    }
    if (trioEl && stepCards[0]) {
      const cs = getComputedStyle(trioEl);
      const gap = Number.parseFloat(cs.columnGap || cs.gap || "20") || 20;
      metrics.slotPitch = stepCards[0].offsetWidth + gap;
    }
    if (stackCards.length > 1) {
      metrics.stackHeight = Math.max(stackCards[0].offsetHeight, 1);
      metrics.stackTops = stackCards.map((c) => {
        const topPx = Number.parseFloat(getComputedStyle(c).top) || 96;
        // Natural (unpinned) document Y of each card before sticky pinning
        const prevT = c.style.transform;
        c.style.transform = "none";
        const r = c.getBoundingClientRect();
        c.style.transform = prevT;
        return { docTop: r.top + sy, stickyTop: topPx };
      });
    }
  }

  function clamp01(v) {
    return Math.max(0, Math.min(1, v));
  }

  function setActiveChapter(index) {
    const clamped = Math.max(0, Math.min(storyScenes.length - 1, index));
    if (clamped === activeStoryIndex && storyChapters[clamped]?.classList.contains("is-active")) return;
    activeStoryIndex = clamped;
    storyChapters.forEach((btn, i) => {
      const active = i === clamped;
      btn.classList.toggle("is-active", active);
      btn.setAttribute("aria-selected", String(active));
    });
    storyMobTabs.forEach((tab, i) => {
      tab.classList.toggle("is-active", i === clamped);
    });
    if (storyCounter) {
      storyCounter.textContent = `0${clamped + 1} / 0${storyScenes.length}`;
    }
  }

  function applyStoryProgress(p) {
    if (!storySection || !storyScenes.length) return;
    const segments = Math.max(1, storyScenes.length - 1);
    const pos = clamp01(p) * segments;

    storySection.style.setProperty("--story-p", Math.max(0.06, clamp01(p)).toFixed(4));
    const activeIdx = Math.round(pos);
    setActiveChapter(activeIdx);

    // Live per-chapter progress hairline
    storyChapters.forEach((btn, i) => {
      let cp = 0;
      if (i < activeIdx) cp = 1;
      else if (i === activeIdx) {
        if (i === 0) cp = clamp01(pos / 0.5);
        else if (i === storyChapters.length - 1) cp = clamp01((pos - (segments - 0.5)) / 0.5);
        else cp = clamp01((pos - (i - 0.5)));
        cp = Math.max(0.12, cp);
      }
      btn.style.setProperty("--chapter-p", cp.toFixed(4));
    });

    // Original Jitter Gravity Drop stack animation (now driven by hover/click!)
    const count = storyScenes.length;
    const base = Math.min(count - 2, Math.floor(pos));
    const frac = clamp01(pos - base);
    const t = clamp01((frac - 0.08) / 0.84);

    const slotY = [0, -16, -32, -46];
    const slotScale = [1, 0.948, 0.896, 0.844];

    storyScenes.forEach((scene, i) => {
      const slot = (i - base + count) % count;

      if (slot === 0) {
        if (t < 0.68) {
          const k = t / 0.68;
          const grav = Math.pow(k, 2.15);
          const y = grav * 720;
          const x = grav * 26;
          const rot = -grav * 14;
          const sc = 1 + grav * 0.07;
          scene.style.zIndex = "10";
          scene.style.transform = `translate3d(${x.toFixed(2)}px, ${y.toFixed(2)}px, 0) scale(${sc.toFixed(4)}) rotate(${rot.toFixed(2)}deg)`;
          scene.style.opacity = "1";
          scene.style.filter = "none";
          scene.style.pointerEvents = k < 0.12 ? "auto" : "none";
        } else {
          const k = (t - 0.68) / 0.32;
          const easeOut = 1 - Math.pow(1 - k, 3);
          const y = slotY[2] + (slotY[3] - slotY[2]) * easeOut;
          scene.style.zIndex = "1";
          scene.style.transform = `translate3d(0, ${y.toFixed(2)}px, 0) scale(${slotScale[3]})`;
          scene.style.opacity = "1";
          scene.style.filter = "none";
          scene.style.pointerEvents = "none";
        }
        return;
      }

      const fromSlot = Math.min(3, slot);
      const toSlot = Math.max(0, fromSlot - 1);
      const stepT = clamp01(t / 0.68);
      const easeStep = 1 - Math.pow(1 - stepT, 3);
      const y = slotY[fromSlot] + (slotY[toSlot] - slotY[fromSlot]) * easeStep;
      const sc = slotScale[fromSlot] + (slotScale[toSlot] - slotScale[fromSlot]) * easeStep;
      const z = toSlot === 0 && t >= 0.68 ? 10 : count - fromSlot + 2;

      scene.style.zIndex = String(z);
      scene.style.transform = `translate3d(0, ${y.toFixed(2)}px, 0) scale(${sc.toFixed(4)})`;
      scene.style.opacity = "1";
      scene.style.filter = "none";
      scene.style.pointerEvents = toSlot === 0 && t >= 0.5 ? "auto" : "none";
    });
  }

  function goToStoryScene(index) {
    if (!storyScenes.length) return;
    const clamped = Math.max(0, Math.min(storyScenes.length - 1, index));
    const segments = Math.max(1, storyScenes.length - 1);
    const nextTargetP = clamped / segments;
    if (Math.abs(nextTargetP - storyTargetP) < 0.0001 && storyAnimating) return;
    if (Math.abs(nextTargetP - storyCurrentP) < 0.0005) {
      storyTargetP = nextTargetP;
      storyAnimating = false;
      return;
    }
    const steps = Math.abs(nextTargetP - storyCurrentP) * segments;
    storyAnimFromP = storyCurrentP;
    storyTargetP = nextTargetP;
    storyAnimStartMs = performance.now();
    // Smooth, unhurried pace (~740ms for 1 card, scales gently when jumping multiple cards)
    storyAnimDurationMs = Math.round(480 + steps * 260);
    storyAnimating = true;
    startLoop();
  }

  [...storyChapters, ...storyMobTabs].forEach((btn) => {
    const idx = Number.parseInt(btn.dataset.storyIndex ?? btn.dataset.storyTab ?? "0", 10);
    btn.addEventListener("pointerenter", (e) => {
      if (e.pointerType === "mouse") goToStoryScene(idx);
    });
    btn.addEventListener("focus", () => goToStoryScene(idx));
    btn.addEventListener("click", () => goToStoryScene(idx));
  });

  // Mobile/touch interaction: tap or swipe on Stage 1 card deck to shuffle cards smoothly
  const storyViewportEl = storySection ? storySection.querySelector(".story-viewport") : null;
  if (storyViewportEl && storyScenes.length > 1) {
    let touchStartX = 0;
    let touchStartY = 0;
    storyViewportEl.addEventListener("touchstart", (e) => {
      if (window.innerWidth > 740 || !e.touches[0]) return;
      touchStartX = e.touches[0].clientX;
      touchStartY = e.touches[0].clientY;
    }, { passive: true });

    storyViewportEl.addEventListener("touchend", (e) => {
      if (window.innerWidth > 740 || !e.changedTouches[0]) return;
      const dx = e.changedTouches[0].clientX - touchStartX;
      const dy = e.changedTouches[0].clientY - touchStartY;
      if (Math.abs(dx) > 36 && Math.abs(dx) > Math.abs(dy)) {
        const nextIdx = dx < 0
          ? (activeStoryIndex + 1) % storyScenes.length
          : (activeStoryIndex - 1 + storyScenes.length) % storyScenes.length;
        goToStoryScene(nextIdx);
      }
    }, { passive: true });

    storyViewportEl.addEventListener("click", () => {
      if (window.innerWidth > 740) return;
      goToStoryScene((activeStoryIndex + 1) % storyScenes.length);
    });
  }

  // Initialize stacked deck at scene 0
  storyTargetP = 0;
  storyCurrentP = 0;
  applyStoryProgress(0);

  let stackWasActive = false;
  function readScrollTargets() {
    // Pure arithmetic from window.scrollY using cached metrics -> ZERO layout thrashing on scroll!
    const sy = window.scrollY;

    if (heroSection && heroLayout && metrics.isDesktop) {
      heroTargetP = clamp01((sy - metrics.heroTop) / metrics.heroSpan);
    } else {
      heroTargetP = 0;
    }

    // Story section is now hover/click-driven (no scroll hijacking)

    if (hscrollSection) {
      hscrollTargetP = clamp01((sy - metrics.hscrollTop) / metrics.hscrollSpan);
    }

    if (stackCards.length > 1 && metrics.isDesktop && metrics.stackTops.length === stackCards.length) {
      const firstTop = metrics.stackTops[0].docTop;
      const lastBottom = metrics.stackTops[stackCards.length - 1].docTop + metrics.stackHeight;
      const inRange = sy + metrics.vh >= firstTop && sy <= lastBottom;

      if (inRange || stackWasActive) {
        stackWasActive = inRange;
        for (let i = 0; i < stackCards.length; i++) {
          const card = stackCards[i];
          const nextMeta = metrics.stackTops[i + 1];
          if (!nextMeta) {
            card.style.setProperty("--stack-scale", "1");
            card.style.setProperty("--stack-y", "0px");
            card.style.setProperty("--stack-content-op", "1");
            continue;
          }
          const currMeta = metrics.stackTops[i];
          const currPinnedY = Math.max(currMeta.docTop - sy, currMeta.stickyTop);
          const nextPinnedY = Math.max(nextMeta.docTop - sy, nextMeta.stickyTop);
          const currBottom = currPinnedY + metrics.stackHeight;
          const rawOverlap = clamp01((currBottom - nextPinnedY) / metrics.stackHeight);
          const overlap = rawOverlap * rawOverlap * (3 - 2 * rawOverlap);
          const scale = 1 - overlap * 0.055;
          const liftY = -overlap * 10;
          const contentOp = 1 - overlap * 0.42;
          card.style.setProperty("--stack-scale", scale.toFixed(4));
          card.style.setProperty("--stack-y", `${liftY.toFixed(2)}px`);
          card.style.setProperty("--stack-content-op", contentOp.toFixed(3));
        }
      }
    }
  }

  const coarseMq = window.matchMedia("(pointer: coarse)");
  let isCoarsePointer = coarseMq.matches;
  coarseMq.addEventListener?.("change", (e) => { isCoarsePointer = e.matches; });

  let lastAppliedHeroP = -1;
  let lastAppliedStoryP = -1;
  let lastAppliedHscrollP = -1;
  let lastAppliedDesktop = null;

  let lastTickTime = 0;
  function tick(now) {
    rafId = 0;
    const isDesktop = metrics.isDesktop;
    const modeChanged = lastAppliedDesktop !== isDesktop;
    lastAppliedDesktop = isDesktop;

    const dt = lastTickTime && now ? Math.min((now - lastTickTime) / 16.667, 2.5) : 1;
    lastTickTime = now || performance.now();

    // Frame-rate independent (60Hz/120Hz/budget) lerp:
    // Desktop wheel already has its own inertia, so stages track cleanly without double-lag
    const baseEase = isCoarsePointer ? 0.28 : isDesktop ? 0.22 : 0.24;
    const ease = 1 - Math.pow(1 - baseEase, dt);

    heroCurrentP += (heroTargetP - heroCurrentP) * ease;
    hscrollCurrentP += (hscrollTargetP - hscrollCurrentP) * ease;

    if (storyAnimating) {
      const elapsed = Math.max(0, (now || performance.now()) - storyAnimStartMs);
      const u = clamp01(elapsed / Math.max(1, storyAnimDurationMs));
      // Smooth ease-in-out cubic so gravity-drop tilt & rise feel deliberate and crisp
      const eased = u < 0.5 ? 4 * u * u * u : 1 - Math.pow(-2 * u + 2, 3) / 2;
      storyCurrentP = storyAnimFromP + (storyTargetP - storyAnimFromP) * eased;
      if (u >= 1) {
        storyCurrentP = storyTargetP;
        storyAnimating = false;
      }
    }

    if (heroLayout && (modeChanged || Math.abs(heroCurrentP - lastAppliedHeroP) > 0.0002)) {
      lastAppliedHeroP = heroCurrentP;
      heroLayout.style.setProperty("--hero-p", isDesktop ? heroCurrentP.toFixed(4) : "0");
    }

    if (modeChanged || Math.abs(storyCurrentP - lastAppliedStoryP) > 0.0002) {
      lastAppliedStoryP = storyCurrentP;
      applyStoryProgress(storyCurrentP);
    }

    if (hscrollSection && isDesktop && (modeChanged || Math.abs(hscrollCurrentP - lastAppliedHscrollP) > 0.0002)) {
      lastAppliedHscrollP = hscrollCurrentP;
      const p = clamp01(hscrollCurrentP);
      hscrollSection.style.setProperty("--hscroll-p", p.toFixed(4));

      if (trioEl) trioEl.style.removeProperty("transform");
      const slotPitch = metrics.slotPitch;

      const travel = p * 2;
      const shiftPx = (2 - travel) * slotPitch;

      const easeOutCubic = (x) => 1 - Math.pow(1 - x, 3);
      const link1 = easeOutCubic(clamp01((travel - 0.45) / 0.48));
      const link2 = easeOutCubic(clamp01((travel - 1.45) / 0.48));
      hscrollSection.style.setProperty("--link-1", link1.toFixed(4));
      hscrollSection.style.setProperty("--link-2", link2.toFixed(4));
      hscrollSection.style.setProperty("--link-1-op", clamp01(link1 * 4).toFixed(4));
      hscrollSection.style.setProperty("--link-2-op", clamp01(link2 * 4).toFixed(4));

      stepCards.forEach((card, i) => {
        let vis = 1;
        if (i === 1) vis = easeOutCubic(clamp01((travel - 0.04) / 0.56));
        else if (i === 2) vis = easeOutCubic(clamp01((travel - 1.04) / 0.56));

        card.style.transform = `translate3d(${shiftPx.toFixed(2)}px, 0, 0)`;
        card.style.opacity = vis.toFixed(4);
        card.style.pointerEvents = vis > 0.55 ? "auto" : "none";

        const surface = stepSurfaces[i];
        if (surface) {
          const yLift = (1 - vis) * 10;
          surface.style.transform = `translate3d(0, ${yLift.toFixed(2)}px, 0)`;
        }
      });
    } else if (hscrollSection && !isDesktop && modeChanged) {
      // Mobile (<= 740px): Vertical 3-step timeline (clear any desktop inline transforms/opacity)
      if (trioEl && trioEl.style.transform) trioEl.style.transform = "";
      stepCards.forEach((card, i) => {
        if (card.style.opacity) card.style.opacity = "";
        const surface = stepSurfaces[i];
        if (surface && surface.style.transform) surface.style.transform = "";
      });
    }

    const stillMoving =
      storyAnimating ||
      Math.abs(heroTargetP - heroCurrentP) > 0.001 ||
      Math.abs(hscrollTargetP - hscrollCurrentP) > 0.001;

    if (stillMoving) {
      rafId = window.requestAnimationFrame(tick);
    } else {
      lastTickTime = 0;
    }
  }

  function startLoop() {
    if (!rafId) {
      lastTickTime = 0;
      rafId = window.requestAnimationFrame(tick);
    }
  }

  function onScroll() {
    readScrollTargets();
    startLoop();
  }

  function onResize() {
    measureMetrics();
    readScrollTargets();
    startLoop();
  }

  window.addEventListener("scroll", onScroll, { passive: true });
  window.addEventListener("resize", onResize, { passive: true });
  window.addEventListener("load", onResize, { passive: true });
  measureMetrics();
  readScrollTargets();
  heroCurrentP = heroTargetP;
  storyCurrentP = storyTargetP;
  hscrollCurrentP = hscrollTargetP;
  tick();
})();
