const menuToggle = document.querySelector(".menu-toggle");
const navLinks = document.querySelector("#site-navigation");

function closeMobileMenu({ restoreFocus = false } = {}) {
  if (menuToggle.getAttribute("aria-expanded") !== "true") return;
  menuToggle.setAttribute("aria-expanded", "false");
  menuToggle.setAttribute("aria-label", "Buka menu");
  navLinks.classList.remove("is-open");
  if (restoreFocus) menuToggle.focus();
}

const PLAN_CATALOG = {
  free: {
    pill: "Free",
    tone: "free",
    headingHtml: "Mulai dengan<br />Pibot Free",
    summaryName: "Pibot Free",
    lead: "Untuk uji coba di 1 grup.",
    desc: "Coba fitur dasar, moderasi, dan alat reseller di satu grup WhatsApp tanpa biaya.",
    hasCycle: false,
    staticLabel: "Selamanya",
    price7: "Rp0",
    unit7: "/ selamanya",
    calc7: "Hingga 1 grup · kuota standar harian",
    total7: "Rp0",
    price30: "Rp0",
    unit30: "/ selamanya",
    calc30: "Hingga 1 grup · kuota standar harian",
    total30: "Rp0",
    features: [
      "Hingga 1 grup",
      "Moderasi & fitur dasar",
      "Termasuk alat ganti nama & sewa",
    ],
    ctaLabel: "Mulai gratis",
    ctaHref7: "daftar.html?paket=free",
    ctaHref30: "daftar.html?paket=free",
    loginHref7: "login.html?paket=free",
    loginHref30: "login.html?paket=free",
  },
  pro30: {
    pill: "Pro",
    tone: "pro",
    featured: true,
    headingHtml: "Upgrade ke<br />Pibot Pro",
    summaryName: "Pibot Pro",
    lead: "Untuk komunitas aktif.",
    desc: "Untuk komunitas aktif dengan seluruh fitur moderasi, media, dan kontrol Telegram.",
    hasCycle: true,
    price7: "Rp10.000",
    unit7: "/ 7 hari",
    calc7: "7 hari · hingga 20 grup",
    total7: "Rp10.000",
    price30: "Rp25.000",
    unit30: "/ 30 hari",
    calc30: "30 hari · hingga 20 grup",
    total30: "Rp25.000",
    features: [
      "Hingga 20 grup",
      "Kuota 25.000 / 30 hari",
      "Moderasi, media & kontrol Telegram",
    ],
    ctaLabel: "Pilih Pro",
    ctaHref7: "daftar.html?paket=pro7",
    ctaHref30: "daftar.html?paket=pro30",
    loginHref7: "login.html?paket=pro7",
    loginHref30: "login.html?paket=pro30",
  },
  max30: {
    pill: "Max",
    tone: "max",
    headingHtml: "Upgrade ke<br />Pibot Max",
    summaryName: "Pibot Max",
    lead: "Untuk jaringan komunitas besar.",
    desc: "Untuk jaringan grup besar atau reseller aktif dengan kuota besar dan respon prioritas.",
    hasCycle: true,
    price7: "Rp20.000",
    unit7: "/ 7 hari",
    calc7: "7 hari · hingga 100 grup",
    total7: "Rp20.000",
    price30: "Rp50.000",
    unit30: "/ 30 hari",
    calc30: "30 hari · hingga 100 grup",
    total30: "Rp50.000",
    features: [
      "Hingga 100 grup",
      "Kuota 60.000 / 30 hari",
      "Respon bot & dukungan prioritas",
    ],
    ctaLabel: "Pilih Max",
    ctaHref7: "daftar.html?paket=max7",
    ctaHref30: "daftar.html?paket=max30",
    loginHref7: "login.html?paket=max7",
    loginHref30: "login.html?paket=max30",
  },
  custom: {
    pill: "Custom",
    tone: "custom",
    headingHtml: "Rancang<br />Pibot Custom",
    summaryName: "Pibot Custom",
    lead: "Dibangun penuh sesuai permintaan.",
    desc: "Untuk bisnis atau komunitas yang ingin sistem bot dan koneksi dibangun penuh sesuai keinginan.",
    hasCycle: false,
    staticLabel: "Sesuai kebutuhan",
    price7: "Custom",
    unit7: "/ sesuai kebutuhan",
    calc7: "API resmi & fitur bebas request",
    total7: "Diskusi",
    price30: "Custom",
    unit30: "/ sesuai kebutuhan",
    calc30: "API resmi & fitur bebas request",
    total30: "Diskusi",
    features: [
      "Bisa request API Key WA resmi",
      "Sistem & alur bot bebas request",
      "Kapasitas grup & server khusus",
    ],
    ctaLabel: "Ajukan Custom",
    ctaHref7: "#paket-custom-form",
    ctaHref30: "#paket-custom-form",
    loginHref7: "daftar.html?paket=custom",
    loginHref30: "daftar.html?paket=custom",
  },
};

const PLAN_ORDER = ["free", "pro30", "max30", "custom"];
const planModal = document.querySelector("#plan-modal");
const planModalStage = document.querySelector("#plan-modal-stage");
const planDeck = document.querySelector("#plan-deck");
const planDeckCards = Array.from(document.querySelectorAll("[data-deck-card]"));
const planModalTabsWrap = document.querySelector("#plan-modal-tabs");
const planModalTitle = document.querySelector("#plan-modal-title");
const planCycleLabel = document.querySelector("#plan-cycle-label");
const planCycleSwitch = document.querySelector("#plan-cycle-switch");
const planCycleStatic = document.querySelector("#plan-cycle-static");
const planSummaryName = document.querySelector("#plan-summary-name");
const planSummaryCalc = document.querySelector("#plan-summary-calc");
const planSummaryTotal = document.querySelector("#plan-summary-total");
const planModalPrimary = document.querySelector("#plan-modal-primary");
const planModalLogin = document.querySelector("#plan-modal-login");
const planModalTriggers = Array.from(document.querySelectorAll("[data-modal-plan]"));
const planCycleButtons = Array.from(document.querySelectorAll("[data-billing-cycle]"));

let activeModalPlan = "pro30";
let activeBillingCycle = "30";
let renderedDeckCycle = null;
let lastModalTrigger = null;
let deckWheelLock = 0;
let titleSwapTimer = 0;

function buildDeckCardHtml(planKey, is7) {
  const plan = PLAN_CATALOG[planKey];
  const price = is7 ? plan.price7 : plan.price30;
  const unit = is7 ? plan.unit7 : plan.unit30;
  const featuresHtml = plan.features
    .map((item) => `<li><span aria-hidden="true">✓</span> ${item}</li>`)
    .join("");

  return `
    <h3 class="plan-deck-title">${plan.pill}</h3>
    <p class="plan-card-desc">${plan.desc}</p>
    <div class="plan-card-price-row">
      <strong class="plan-card-price">${price}</strong>
      <span class="plan-card-unit">${unit}</span>
    </div>
    <div class="plan-deck-divider"></div>
    <ul class="plan-modal-list">${featuresHtml}</ul>
  `;
}

function hydrateDeckCards(is7) {
  const cycleKey = is7 ? "7" : "30";
  if (renderedDeckCycle === cycleKey) return;
  renderedDeckCycle = cycleKey;
  planDeckCards.forEach((card) => {
    const planKey = card.dataset.deckCard;
    const plan = PLAN_CATALOG[planKey];
    card.dataset.featured = plan?.featured ? "true" : "false";
    card.dataset.planTier = plan?.tone || "free";
    card.innerHTML = buildDeckCardHtml(planKey, is7);
  });
}

function getDeckPosition(cardIndex, activeIndex) {
  const diff = cardIndex - activeIndex;
  if (diff === 0) return "active";
  if (diff === -1) return "prev";
  if (diff === 1) return "next";
  return diff < -1 ? "far-prev" : "far-next";
}

function stepModalPlan(delta) {
  const currentIndex = PLAN_ORDER.indexOf(activeModalPlan);
  const nextIndex = Math.max(0, Math.min(PLAN_ORDER.length - 1, currentIndex + delta));
  if (nextIndex !== currentIndex) {
    renderPlanModal(PLAN_ORDER[nextIndex], true);
  }
}

function renderPlanModal(planKey, animateCopy = false) {
  const key = PLAN_CATALOG[planKey] ? planKey : "pro30";
  const planChanged = key !== activeModalPlan;
  activeModalPlan = key;
  const plan = PLAN_CATALOG[key];
  const is7 = activeBillingCycle === "7";
  const activeIndex = PLAN_ORDER.indexOf(key);

  hydrateDeckCards(is7);

  if (planModalTabsWrap) {
    planModalTabsWrap.style.setProperty("--tab-index", String(activeIndex));
  }

  planModalTriggers.forEach((el) => {
    const isSelected = el.dataset.modalPlan === key;
    el.classList.toggle("is-active", isSelected);
    if (el.getAttribute("role") === "tab") {
      el.setAttribute("aria-selected", String(isSelected));
    }
  });

  planCycleButtons.forEach((btn) => {
    btn.classList.toggle("is-active", btn.dataset.billingCycle === activeBillingCycle);
  });

  planDeckCards.forEach((card) => {
    const cardKey = card.dataset.deckCard;
    const cardIndex = PLAN_ORDER.indexOf(cardKey);
    card.dataset.pos = getDeckPosition(cardIndex, activeIndex);
  });

  const applyRightCopy = () => {
    if (planModalTitle) planModalTitle.innerHTML = plan.headingHtml;
    if (planCycleLabel) planCycleLabel.textContent = plan.hasCycle ? "Durasi" : "Masa aktif";
    if (planCycleSwitch) planCycleSwitch.hidden = !plan.hasCycle;
    if (planCycleStatic) {
      planCycleStatic.hidden = plan.hasCycle;
      planCycleStatic.textContent = plan.staticLabel || "Selamanya";
    }
    if (planSummaryName) planSummaryName.textContent = plan.summaryName;
    if (planSummaryCalc) planSummaryCalc.textContent = is7 ? plan.calc7 : plan.calc30;
    if (planSummaryTotal) planSummaryTotal.textContent = is7 ? plan.total7 : plan.total30;
    if (planModalPrimary) {
      planModalPrimary.textContent = plan.ctaLabel;
      planModalPrimary.href = is7 ? plan.ctaHref7 : plan.ctaHref30;
      planModalPrimary.dataset.customTrigger = key === "custom" ? "1" : "";
    }
    if (planModalLogin) {
      planModalLogin.href = is7 ? plan.loginHref7 : plan.loginHref30;
    }
  };

  window.clearTimeout(titleSwapTimer);
  if (animateCopy && planChanged && planModalTitle) {
    planModalTitle.classList.add("is-updating");
    titleSwapTimer = window.setTimeout(() => {
      applyRightCopy();
      planModalTitle.classList.remove("is-updating");
    }, 110);
  } else {
    planModalTitle?.classList.remove("is-updating");
    applyRightCopy();
  }
}

function openPlanModal(planKey, triggerEl = null) {
  if (!planModal) return;
  lastModalTrigger = triggerEl;
  renderPlanModal(planKey, false);
  planModal.hidden = false;
  document.documentElement.classList.add("dialog-open");
  document.body.classList.add("dialog-open");
  requestAnimationFrame(() => planModal.classList.add("is-open"));
  planModal.querySelector(".plan-modal-close")?.focus();
}

function closePlanModal() {
  if (!planModal || planModal.hidden) return;
  planModal.classList.remove("is-open");
  document.documentElement.classList.remove("dialog-open");
  document.body.classList.remove("dialog-open");
  window.setTimeout(() => {
    if (!planModal.classList.contains("is-open")) planModal.hidden = true;
  }, 220);
  lastModalTrigger?.focus();
}

planModalTriggers.forEach((el) => {
  el.addEventListener("click", () => {
    if (el.dataset.modalPlan === activeModalPlan) return;
    renderPlanModal(el.dataset.modalPlan, true);
  });
});

planDeckCards.forEach((card) => {
  card.addEventListener("click", () => {
    const cardKey = card.dataset.deckCard;
    if (cardKey && cardKey !== activeModalPlan) {
      renderPlanModal(cardKey, true);
    }
  });
});

planModal?.querySelector(".plan-modal-dialog")?.addEventListener(
  "wheel",
  (event) => {
    if (planModal.hidden) return;
    const isHorizontal = Math.abs(event.deltaX) > Math.abs(event.deltaY);
    if (window.innerWidth <= 860 && !isHorizontal) return;
    event.preventDefault();
    event.stopPropagation();
    const dominantDelta = isHorizontal ? event.deltaX : event.deltaY;
    if (Math.abs(dominantDelta) < 4) return;
    const now = Date.now();
    if (now - deckWheelLock < 240) return;
    deckWheelLock = now;
    stepModalPlan(dominantDelta > 0 ? 1 : -1);
  },
  { passive: false }
);

let deckDragStartX = null;
let deckDragStartY = null;
let deckDragMoved = false;
let activeDragCard = null;
function resetDeckDrag() {
  if (activeDragCard) {
    activeDragCard.style.removeProperty("--drag-x");
    activeDragCard.style.removeProperty("--drag-tilt");
    activeDragCard = null;
  }
  planDeck?.classList.remove("is-dragging");
  deckDragStartX = null;
  deckDragStartY = null;
}
function startDeckDrag(clientX, clientY) {
  const card = planDeck?.querySelector('.plan-deck-card[data-pos="active"]');
  if (!card) return;
  deckDragStartX = clientX;
  deckDragStartY = clientY;
  deckDragMoved = false;
  activeDragCard = card;
  planDeck.classList.add("is-dragging");
}
function moveDeckDrag(clientX, clientY) {
  if (deckDragStartX === null || !activeDragCard) return;
  const rawDx = clientX - deckDragStartX;
  const rawDy = clientY - (deckDragStartY ?? clientY);
  if (Math.abs(rawDx) > 6 && Math.abs(rawDx) >= Math.abs(rawDy)) {
    deckDragMoved = true;
    window.getSelection?.()?.removeAllRanges?.();
  }
  const deltaX = Math.max(-96, Math.min(96, rawDx));
  activeDragCard.style.setProperty("--drag-x", `${deltaX * 0.55}px`);
  activeDragCard.style.setProperty("--drag-tilt", `${(deltaX / 96) * -4}`);
}
function endDeckDrag(clientX) {
  if (deckDragStartX === null) return;
  const deltaX = clientX - deckDragStartX;
  const wasMoved = deckDragMoved;
  const card = activeDragCard;
  activeDragCard = null;
  deckDragStartX = null;
  deckDragStartY = null;
  // Re-enable CSS transition BEFORE changing data-pos / clearing --drag-x so the card glides smoothly from release point
  planDeck?.classList.remove("is-dragging");
  if (planDeck) void planDeck.offsetWidth;
  if (card) {
    card.style.removeProperty("--drag-x");
    card.style.removeProperty("--drag-tilt");
  }
  if (wasMoved && Math.abs(deltaX) >= 28) {
    stepModalPlan(deltaX < 0 ? 1 : -1);
  }
}

// Mouse drag (via window listeners so drifting outside the card won't cancel the swipe)
planDeck?.addEventListener("pointerdown", (event) => {
  if (event.pointerType === "touch" || event.button !== 0) return;
  startDeckDrag(event.clientX, event.clientY);
});
window.addEventListener("pointermove", (event) => {
  if (event.pointerType === "touch" || deckDragStartX === null) return;
  moveDeckDrag(event.clientX, event.clientY);
});
window.addEventListener("pointerup", (event) => {
  if (event.pointerType === "touch" || deckDragStartX === null) return;
  endDeckDrag(event.clientX);
});
window.addEventListener("pointercancel", (event) => {
  if (event.pointerType === "touch") return;
  resetDeckDrag();
});

// Dedicated touch swipe for mobile & tablet (never cancelled by vertical scroll detection)
planDeck?.addEventListener("touchstart", (event) => {
  const t = event.touches[0];
  if (!t) return;
  startDeckDrag(t.clientX, t.clientY);
}, { passive: true });
planDeck?.addEventListener("touchmove", (event) => {
  const t = event.touches[0];
  if (!t || deckDragStartX === null) return;
  const dx = Math.abs(t.clientX - deckDragStartX);
  const dy = Math.abs(t.clientY - (deckDragStartY ?? t.clientY));
  if (dx > 8 && dx > dy) {
    event.preventDefault();
  }
  moveDeckDrag(t.clientX, t.clientY);
}, { passive: false });
planDeck?.addEventListener("touchend", (event) => {
  const t = event.changedTouches[0];
  if (!t) {
    resetDeckDrag();
    return;
  }
  endDeckDrag(t.clientX);
}, { passive: true });
planDeck?.addEventListener("touchcancel", resetDeckDrag, { passive: true });

// Suppress accidental click-to-switch when user just dragged
planDeck?.addEventListener("click", (event) => {
  if (deckDragMoved) {
    event.preventDefault();
    event.stopPropagation();
    deckDragMoved = false;
  }
}, true);

planCycleButtons.forEach((btn) => {
  btn.addEventListener("click", () => {
    if (btn.dataset.billingCycle === activeBillingCycle) return;
    activeBillingCycle = btn.dataset.billingCycle;
    renderPlanModal(activeModalPlan, false);
  });
});
planModal?.querySelectorAll("[data-modal-close]").forEach((el) => {
  el.addEventListener("click", closePlanModal);
});

document.querySelectorAll("[data-order]").forEach((button) => {
  button.addEventListener("click", () => {
    const selectedPlan = button.dataset.order || "pro30";
    const isLoggedIn = sessionStorage.getItem("pibot-demo-session") === "active";

    if (isLoggedIn) {
      window.location.href = `dashboard.html?paket=${encodeURIComponent(selectedPlan)}`;
      return;
    }

    openPlanModal(selectedPlan, button);
  });
});

menuToggle.addEventListener("click", () => {
  const isOpen = menuToggle.getAttribute("aria-expanded") === "true";
  menuToggle.setAttribute("aria-expanded", String(!isOpen));
  menuToggle.setAttribute("aria-label", isOpen ? "Buka menu" : "Tutup menu");
  navLinks.classList.toggle("is-open", !isOpen);
});

navLinks.addEventListener("click", (event) => {
  if (event.target.closest("a, [data-order]")) closeMobileMenu();
});

document.addEventListener("click", (event) => {
  if (!event.target.closest(".site-header")) closeMobileMenu();
});

window.addEventListener("resize", () => {
  if (window.innerWidth > 860) closeMobileMenu();
}, { passive: true });

const navSectionLinks = Array.from(navLinks.querySelectorAll('a[href^="#"]'));
const navSections = navSectionLinks
  .map((link) => ({ link, section: document.querySelector(link.getAttribute("href")) }))
  .filter((entry) => entry.section);

if (navSections.length && "IntersectionObserver" in window) {
  const visibleSections = new Set();
  const navObserver = new IntersectionObserver((entries) => {
    entries.forEach((entry) => {
      if (entry.isIntersecting) visibleSections.add(entry.target);
      else visibleSections.delete(entry.target);
    });
    const activeEntry = navSections.find((item) => visibleSections.has(item.section));
    navSectionLinks.forEach((link) => link.classList.toggle("is-active", Boolean(activeEntry && activeEntry.link === link)));
  }, { rootMargin: "-25% 0px -60% 0px", threshold: 0 });
  navSections.forEach(({ section }) => navObserver.observe(section));
}

document.addEventListener("keydown", (event) => {
  if (planModal && !planModal.hidden) {
    if (event.key === "Escape") {
      closePlanModal();
      return;
    }
    if (event.key === "ArrowRight") {
      stepModalPlan(1);
      return;
    }
    if (event.key === "ArrowLeft") {
      stepModalPlan(-1);
      return;
    }
  }
  if (event.key === "Escape") {
    closeMobileMenu({ restoreFocus: true });
  }
});

document.querySelector("#current-year").textContent = String(new Date().getFullYear());

const faqItems = Array.from(document.querySelectorAll(".faq-item"));
faqItems.forEach((item) => {
  item.querySelector("summary").addEventListener("click", () => {
    if (item.open) return;
    faqItems.forEach((other) => {
      if (other !== item && other.open) other.open = false;
    });
  });
});

// ===== Custom Plan Request Modal =====
(function initCustomPlanModal() {
  const modal = document.getElementById('custom-plan-modal');
  const form = document.getElementById('custom-plan-form');
  const feedback = document.getElementById('custom-plan-feedback');
  const submitBtn = document.getElementById('cp-submit-btn');
  const waLink = document.getElementById('cp-wa-link');
  if (!modal || !form) return;

  function openModal() {
    modal.hidden = false;
    document.body.style.overflow = 'hidden';
    const firstInput = form.querySelector('input');
    if (firstInput) firstInput.focus();
  }

  function closeModal() {
    modal.hidden = true;
    document.body.style.overflow = '';
  }

  document.querySelectorAll('[data-custom-plan-open]').forEach((btn) => {
    btn.addEventListener('click', openModal);
  });

  const modalPrimary = document.getElementById('plan-modal-primary');
  if (modalPrimary) {
    modalPrimary.addEventListener('click', (e) => {
      if (modalPrimary.dataset.customTrigger === '1') {
        e.preventDefault();
        if (typeof closePlanModal === 'function') closePlanModal();
        setTimeout(openModal, 180);
      }
    });
  }

  modal.querySelectorAll('[data-custom-modal-close]').forEach((el) => {
    el.addEventListener('click', closeModal);
  });

  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && !modal.hidden) closeModal();
  });

  function updateWaHref() {
    if (!waLink) return;
    const name = (document.getElementById('cp-name')?.value || '').trim();
    const conn = document.getElementById('cp-connection')?.selectedOptions?.[0]?.textContent || '';
    const req = (document.getElementById('cp-requirements')?.value || '').trim();
    const msg = `Halo Pibot, saya ingin konsultasi Paket Custom.\nNama: ${name || '-'}\nKoneksi: ${conn}\nKebutuhan: ${req || '-'}`;
    waLink.href = 'https://wa.me/6281234567890?text=' + encodeURIComponent(msg);
  }

  form.addEventListener('input', updateWaHref);
  updateWaHref();

  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    if (!feedback || !submitBtn) return;
    feedback.hidden = true;
    submitBtn.disabled = true;
    submitBtn.textContent = 'Mengirim...';

    const payload = {
      name: (document.getElementById('cp-name')?.value || '').trim(),
      phone: (document.getElementById('cp-phone')?.value || '').trim(),
      connectionType: document.getElementById('cp-connection')?.value || 'official_api',
      requirements: (document.getElementById('cp-requirements')?.value || '').trim(),
    };

    try {
      const resp = await fetch('/api/custom-request', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      });
      const data = await resp.json().catch(() => ({}));
      if (!resp.ok || !data.ok) {
        throw new Error(data.error || 'Gagal mengirim pengajuan.');
      }
      feedback.className = 'custom-modal-feedback is-ok';
      feedback.textContent = data.message || 'Pengajuan Paket Custom berhasil dikirim! Tim kami akan segera menghubungi Anda.';
      feedback.hidden = false;
      updateWaHref();
      form.reset();
    } catch (err) {
      feedback.className = 'custom-modal-feedback is-err';
      feedback.textContent = err instanceof Error ? err.message : 'Gagal mengirim pengajuan.';
      feedback.hidden = false;
    } finally {
      submitBtn.disabled = false;
      submitBtn.textContent = 'Kirim Pengajuan';
    }
  });
})();
