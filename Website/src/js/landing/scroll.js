// Silky-smooth inertia scrolling for mouse wheel & anchor links (60Hz/120Hz+ normalized)
(() => {
  if (window.matchMedia("(pointer: coarse)").matches) return;
  let currentY = window.scrollY;
  let targetY = window.scrollY;
  let rafId = 0;
  let lastTime = 0;

  const maxScroll = () => Math.max(0, document.documentElement.scrollHeight - window.innerHeight);
  const clamp = (v) => Math.max(0, Math.min(maxScroll(), v));

  function step(now) {
    if (document.body.classList.contains("dialog-open")) {
      rafId = 0;
      lastTime = 0;
      return;
    }
    const dt = lastTime ? Math.min((now - lastTime) / 16.667, 2.5) : 1;
    lastTime = now;
    const ease = 1 - Math.pow(1 - 0.095, dt);
    const diff = targetY - currentY;

    if (Math.abs(diff) < 0.35) {
      currentY = targetY;
      window.scrollTo(0, currentY);
      rafId = 0;
      lastTime = 0;
      return;
    }

    currentY += diff * ease;
    window.scrollTo(0, currentY);
    rafId = window.requestAnimationFrame(step);
  }

  function kick() {
    if (!rafId) {
      lastTime = 0;
      rafId = window.requestAnimationFrame(step);
    }
  }

  window.addEventListener("wheel", (event) => {
    if (document.body.classList.contains("dialog-open")) {
      const dialog = event.target.closest?.(".plan-modal-dialog");
      const canDialogScroll = dialog && dialog.scrollHeight > dialog.clientHeight + 2;
      if (!canDialogScroll) event.preventDefault();
      return;
    }
    if (event.ctrlKey || event.defaultPrevented) return;
    event.preventDefault();
    if (!rafId) {
      currentY = window.scrollY;
      targetY = window.scrollY;
    }
    const scale = event.deltaMode === 1 ? 32 : event.deltaMode === 2 ? window.innerHeight : 1;
    targetY = clamp(targetY + event.deltaY * scale * 0.92);
    kick();
  }, { passive: false });

  // Sync only when user externally scrolls (scrollbar drag / keyboard)
  window.addEventListener("scroll", () => {
    if (rafId && Math.abs(window.scrollY - currentY) <= 2) return;
    currentY = window.scrollY;
    targetY = window.scrollY;
    if (rafId) {
      window.cancelAnimationFrame(rafId);
      rafId = 0;
    }
  }, { passive: true });

  // Smooth anchor links (#fitur, #paket, #cara-kerja, #faq, #beranda)
  document.querySelectorAll('a[href^="#"]').forEach((anchor) => {
    anchor.addEventListener("click", (event) => {
      const id = anchor.getAttribute("href");
      if (!id || id === "#") return;
      const dest = document.querySelector(id);
      if (!dest) return;
      event.preventDefault();
      currentY = window.scrollY;
      targetY = id === "#beranda" ? 0 : clamp(dest.getBoundingClientRect().top + window.scrollY - 76);
      kick();
    });
  });
})();
