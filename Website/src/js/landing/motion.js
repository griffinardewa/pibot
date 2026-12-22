const motionPreference = { matches: false, addEventListener() {}, addListener() {} }; // animasi selalu aktif
const parallaxItems = Array.from(document.querySelectorAll("[data-parallax]"));
// [selector, animation variant, stagger siblings]
const revealConfig = [
  [".hero-copy > *", "up", true],
  [".feature-section .section-heading", "up", false],
  [".feature-card", "up", true],
  [".comparison-copy", "left", false],
  [".capacity-panel", "right", false],
  [".pricing-heading", "up", false],
  [".pricing-footnote", "fade", false],
  [".steps-heading", "right", false],
  [".reseller-header", "up", false],
  [".reseller-matrix", "up", false],
  [".faq-heading", "left", false],
  [".closing-card", "scale", false],
];
const revealItems = [];
const revealMeta = new Map();
revealConfig.forEach(([selector, variant, stagger]) => {
  document.querySelectorAll(selector).forEach((el) => {
    if (revealMeta.has(el)) return;
    revealMeta.set(el, { variant, stagger, selector });
    revealItems.push(el);
  });
});
const scrollBar = document.querySelector(".scroll-progress");
const siteHeader = document.querySelector(".site-header");
const countTargets = Array.from(document.querySelectorAll(".price-amount, .capacity-value strong"));
const pointerParallaxArea = document.querySelector(".hero-visual");
let motionFrame = 0;
let revealObserver = null;
let motionListenersAttached = false;
let pointerOffset = { x: 0, y: 0 };

function scheduleMotionFrame() {
  if (motionPreference.matches || document.hidden || motionFrame || window.innerWidth <= 740) return;
  motionFrame = window.requestAnimationFrame(updateParallax);
}

function updateParallax() {
  motionFrame = 0;
  if (motionPreference.matches || document.hidden) return;

  const viewportHeight = Math.max(window.innerHeight, 1);
  parallaxItems.forEach((item) => {
    const scope = item.closest(".hero-section, .steps-section, .closing-card");
    if (!scope) return;

    const bounds = scope.getBoundingClientRect();
    if (bounds.bottom < 0 || bounds.top > viewportHeight) {
      item.style.removeProperty("--parallax-x");
      item.style.removeProperty("--parallax-y");
      return;
    }

    const depth = Number.parseFloat(item.dataset.parallax) || 0;
    const progress = Math.max(-0.8, Math.min(0.8, (viewportHeight / 2 - (bounds.top + bounds.height / 2)) / viewportHeight));
    const pointerX = scope.matches(".hero-section") ? pointerOffset.x : 0;
    const pointerY = scope.matches(".hero-section") ? pointerOffset.y : 0;
    const x = pointerX * 12 * depth;
    const y = progress * 28 * depth + pointerY * 8 * depth;

    item.style.setProperty("--parallax-x", `${x.toFixed(2)}px`);
    item.style.setProperty("--parallax-y", `${y.toFixed(2)}px`);
  });
}

function revealDelay(item) {
  const meta = revealMeta.get(item);
  if (!meta || !meta.stagger || !item.parentElement) return 0;
  const peers = Array.from(item.parentElement.children).filter((peer) => peer.matches(meta.selector.split(">").pop().trim()));
  const index = Math.max(0, peers.indexOf(item));
  return Math.min(index * 90, 450);
}

function animateCount(el) {
  if (el.dataset.counted) return;
  el.dataset.counted = "1";
  const match = el.textContent.match(/^(\D*)([\d.]+)(.*)$/);
  if (!match) return;
  const [, prefix, digits, suffix] = match;
  const target = Number.parseInt(digits.replace(/\./g, ""), 10);
  if (!Number.isFinite(target)) return;
  const duration = 1300;
  const start = performance.now();
  const tick = (now) => {
    const t = Math.min((now - start) / duration, 1);
    const eased = 1 - Math.pow(1 - t, 3);
    el.textContent = `${prefix}${Math.round(target * eased).toLocaleString("id-ID")}${suffix}`;
    if (t < 1) requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
}

let lastScrollY = window.scrollY;
let cachedMaxScroll = Math.max(0, document.documentElement.scrollHeight - window.innerHeight);
let scrollUiRaf = 0;

function refreshMaxScroll() {
  cachedMaxScroll = Math.max(0, document.documentElement.scrollHeight - window.innerHeight);
}

function updateScrollUi() {
  scrollUiRaf = 0;
  const y = window.scrollY;
  if (Math.abs(y - lastScrollY) > 2) {
    document.body.dataset.scrollDir = y > lastScrollY ? "down" : "up";
    lastScrollY = y;
  }
  const max = cachedMaxScroll;
  const progress = max > 0 ? Math.min(y / max, 1) : 0;
  if (scrollBar) scrollBar.style.transform = `scaleX(${progress.toFixed(4)})`;
  if (siteHeader) siteHeader.classList.toggle("is-scrolled", y > 8);
  if (max > 0 && max - y < 12) {
    document.querySelector(".site-footer")?.classList.add("in-view");
  }
}
window.addEventListener("scroll", () => {
  if (!scrollUiRaf) scrollUiRaf = window.requestAnimationFrame(updateScrollUi);
}, { passive: true });
window.addEventListener("resize", () => {
  refreshMaxScroll();
  if (!scrollUiRaf) scrollUiRaf = window.requestAnimationFrame(updateScrollUi);
}, { passive: true });
window.addEventListener("load", refreshMaxScroll, { passive: true });
if ("ResizeObserver" in window && document.body) {
  new ResizeObserver(refreshMaxScroll).observe(document.body);
}
updateScrollUi();

// in-view triggers for nested animations (bars, counters, chat, icons)
const viewTargets = Array.from(document.querySelectorAll(".hero-visual, .feature-card, .capacity-panel, .pricing-grid, .step-list, .faq-list, .closing-card, .site-footer"));
let viewObserver = null;
function startViewObserver() {
  if (!("IntersectionObserver" in window) || viewObserver) return;
  viewObserver = new IntersectionObserver((entries) => {
    entries.forEach((entry) => {
      const el = entry.target;
      if (entry.isIntersecting && entry.intersectionRatio >= 0.12) {
        el.classList.add("in-view");
      } else if (!entry.isIntersecting) {
        el.classList.remove("in-view");
      }
    });
  }, { threshold: [0, 0.12] });
  viewTargets.forEach((el) => viewObserver.observe(el));
}

function startRevealObserver() {
  if (!("IntersectionObserver" in window) || revealObserver || !revealItems.length) return;

  const observer = new IntersectionObserver((entries) => {
    entries.forEach((entry) => {
      const target = entry.target;
      if (entry.isIntersecting && entry.intersectionRatio >= 0.05) {
        target.classList.add("is-revealed");
      } else if (!entry.isIntersecting) {
        target.classList.remove("is-revealed");
      }
    });
  }, { threshold: [0, 0.05] });

  revealItems.forEach((item) => {
    item.classList.add("motion-reveal");
    item.dataset.anim = revealMeta.get(item).variant;
    item.style.setProperty("--reveal-delay", `${revealDelay(item)}ms`);
    observer.observe(item);
  });
  document.body.classList.add("motion-ready");
  revealObserver = observer;
}

function stopMotion() {
  if (motionFrame) window.cancelAnimationFrame(motionFrame);
  motionFrame = 0;
  if (revealObserver) revealObserver.disconnect();
  revealObserver = null;
  document.body.classList.remove("motion-ready");
  revealItems.forEach((item) => {
    item.classList.remove("motion-reveal", "is-revealed");
    item.style.removeProperty("--reveal-delay");
    delete item.dataset.anim;
  });
  if (viewObserver) viewObserver.disconnect();
  viewObserver = null;
  viewTargets.forEach((el) => el.classList.remove("in-view"));
  parallaxItems.forEach((item) => {
    item.style.removeProperty("--parallax-x");
    item.style.removeProperty("--parallax-y");
  });
  pointerOffset = { x: 0, y: 0 };
}

function startMotion() {
  if (motionPreference.matches) return;

  if (!motionListenersAttached) {
    window.addEventListener("scroll", scheduleMotionFrame, { passive: true });
    window.addEventListener("resize", scheduleMotionFrame, { passive: true });
    document.addEventListener("visibilitychange", () => {
      if (document.hidden) {
        if (motionFrame) window.cancelAnimationFrame(motionFrame);
        motionFrame = 0;
        return;
      }
      scheduleMotionFrame();
    });
    pointerParallaxArea.addEventListener("pointermove", (event) => {
      if (motionPreference.matches || event.pointerType === "touch") return;
      const bounds = pointerParallaxArea.getBoundingClientRect();
      pointerOffset = {
        x: (event.clientX - bounds.left - bounds.width / 2) / Math.max(bounds.width, 1),
        y: (event.clientY - bounds.top - bounds.height / 2) / Math.max(bounds.height, 1),
      };
      scheduleMotionFrame();
    }, { passive: true });
    pointerParallaxArea.addEventListener("pointerleave", () => {
      pointerOffset = { x: 0, y: 0 };
      scheduleMotionFrame();
    }, { passive: true });
    motionListenersAttached = true;
  }

  startRevealObserver();
  startViewObserver();
  scheduleMotionFrame();
}

const handleMotionPreference = () => {
  if (motionPreference.matches) stopMotion();
  else startMotion();
};

if (false) {
  motionPreference.addEventListener("change", handleMotionPreference);
} else {
  motionPreference.addListener(handleMotionPreference);
}

startMotion();
