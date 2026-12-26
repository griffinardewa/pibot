import { state } from "./state.js";
import { $, confirmAction, esc, fmtDate, fmtRupiah, kvCard, on, setInputIfNotFocused, showToast } from "./ui.js";
import { renderDashboardHtml } from "./render.js";
import { getActiveSessionObj, getSessionPhone } from "./sessions.js";
import { apiFetch } from "./api.js";

/* ==================== MODUL 11: TELEGRAM & LANGGANAN ==================== */
async function loadTelegramAndPlans() {
  const u = state.user;
  const linked = Boolean(u?.telegramId);
  const tgPill = $("#tg-status-pill");
  if (tgPill) {
    tgPill.textContent = linked ? "Terhubung" : "Belum terhubung";
    tgPill.className = linked ? "pw-status-pill is-active" : "pw-status-pill";
  }
  const tgGenBtn = $("#btn-tg-generate");
  if (tgGenBtn) {
    tgGenBtn.className = linked ? "gd-btn gd-btn-secondary um-btn-sm" : "gd-btn gd-btn-primary um-btn-sm";
  }
  const tgGenLabel = $("#btn-tg-generate-label");
  if (tgGenLabel) {
    tgGenLabel.textContent = linked ? "Tautkan ulang" : "Hubungkan Telegram";
  }
  if ($("#telegram-status-kv")) {
    if (linked) {
      const tgHandle = u?.telegramUsername ? "@" + esc(u.telegramUsername) : "Akun Telegram";
      renderDashboardHtml($("#telegram-status-kv"), `
        <div class="pw-tg-account">
          <div class="flex items-center gap-2.5 min-w-0">
            <span class="pw-row-icon" aria-hidden="true">
              <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m21 3-7.2 18-4.1-7.7L2 9.2 21 3Zm0 0L9.7 13.3"/></svg>
            </span>
            <div class="flex flex-col min-w-0">
              <strong class="truncate">${tgHandle}</strong>
              <small>ID: ${esc(u?.telegramId || "-")}</small>
            </div>
          </div>
          <a href="https://t.me/ID_Pibot" target="_blank" rel="noopener noreferrer" class="gd-btn gd-btn-secondary um-btn-sm no-underline">Buka @ID_Pibot</a>
        </div>`);
    } else {
      renderDashboardHtml($("#telegram-status-kv"), `
        <div class="pw-empty-state">
          <span class="pw-empty-icon" aria-hidden="true">
            <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="m21 3-7.2 18-4.1-7.7L2 9.2 21 3Zm0 0L9.7 13.3"/></svg>
          </span>
          <div class="flex flex-col gap-0.5 min-w-0">
            <strong>Akun Telegram belum terhubung</strong>
            <span>Klik <strong>Hubungkan Telegram</strong> untuk menerima tautan aktivasi sekali pakai ke @ID_Pibot.</span>
          </div>
        </div>`);
    }
  }
  if ($("#btn-tg-unlink")) $("#btn-tg-unlink").hidden = !linked;

  const sess = getActiveSessionObj();
  if ($("#sub-status-kv")) {
    const activePlanCode = String(sess?.planCode || "free").toLowerCase();
    const botPhone = sess ? getSessionPhone(sess) : "";
    const botDisplay = sess
      ? `${esc(sess.label || "Bot WhatsApp")}${botPhone ? `<span class="block font-mono text-[12px] text-light-on-surface-variant font-normal mt-0.5">${esc(botPhone)}</span>` : ""}`
      : "Belum ada";
    const expiryDisplay = sess
      ? sess.expiresAt
        ? fmtDate(sess.expiresAt)
        : activePlanCode === "free"
          ? "Selamanya"
          : "-"
      : "-";
    renderDashboardHtml($("#sub-status-kv"), kvCard("Bot Terpilih", botDisplay) +
      kvCard("Paket Aktif", esc(activePlanCode.toUpperCase())) +
      kvCard("Kuota Grup", `${Number(sess?.maxGroups || 2)} grup`) +
      kvCard("Berlaku Hingga", esc(expiryDisplay)) +
      '<div id="subscription-quota" class="contents"></div>');
    if (sess) {
      const { data } = await apiFetch(`/api/bots/${encodeURIComponent(sess.sessionId)}/quota`);
      const slot = $("#subscription-quota");
      const display = (q) => q.limit === 0 ? `${q.used} / tanpa batas` : `${q.used} / ${q.limit}`;
      if (slot && getActiveSessionObj()?.sessionId === sess.sessionId && data.ok && data.quota) {
        renderDashboardHtml(slot, kvCard("Kuota bot hari ini", esc(display(data.quota.bot))) +
          kvCard("Kuota akun hari ini", esc(display(data.quota.tenant))));
      }
    }
  }

  // Render dynamic Plan Cards (matching landing page tier cards)
  const cardsGrid = $("#plans-cards-grid");
  if (cardsGrid) {
    const activeCode = (sess?.planCode || "free").toLowerCase();
    const PLAN_META = {
      free: {
        tier: "free",
        title: "Free",
        desc: "Coba fitur dasar, moderasi, dan alat reseller di satu grup WhatsApp tanpa biaya.",
        durationLabel: "/ selamanya",
        features: [
          "Hingga 1 grup",
          "Moderasi & fitur dasar",
          "Termasuk alat ganti nama & sewa",
        ],
        cta: "Paket Gratis",
      },
      pro: {
        tier: "pro",
        featured: true,
        title: "Pro",
        desc: "Untuk komunitas aktif dengan seluruh fitur moderasi, media, dan kontrol Telegram.",
        durationLabel: "/ 30 hari",
        features: [
          "Hingga 20 grup",
          "Kuota 25.000 / 30 hari",
          "Moderasi, media & kontrol Telegram",
        ],
        cta: "Pilih Pro",
      },
      max: {
        tier: "max",
        title: "Max",
        desc: "Untuk jaringan grup besar atau reseller aktif dengan kuota besar dan respon prioritas.",
        durationLabel: "/ 30 hari",
        features: [
          "Hingga 100 grup",
          "Kuota 60.000 / 30 hari",
          "Respon bot & dukungan prioritas",
        ],
        cta: "Pilih Max",
      },
    };

    const catalogCards = state.plans.map((p) => {
      const code = String(p.code || "").toLowerCase();
      const tier = code.startsWith("max") ? "max" : code === "free" ? "free" : "pro";
      const meta = PLAN_META[tier];
      const maxG = Number(p.maxGroups ?? p.max_groups ?? (tier === "max" ? 100 : tier === "pro" ? 20 : 2));
      const durDays = Number(p.duration_days ?? (tier === "free" ? 0 : 30));
      const durLabel = durDays === 0 ? "/ selamanya" : `/ ${durDays} hari`;
      const isCurrent = code === activeCode;
      const isPopular = tier === "pro";
      const dailyPrice = durDays > 0 && Number(p.price) > 0 ? Math.round(Number(p.price) / durDays) : 0;
      const features = [`Hingga ${maxG} grup`];
      if (p.maxBots != null) features.push(`Hingga ${p.maxBots} bot`);
      if (p.dailyQuota != null) features.push(p.dailyQuota === 0 ? "Kuota tanpa batas" : `Kuota ${p.dailyQuota} per hari`);
      if (p.allowedFeatures?.length) features.push(`Fitur ${p.allowedFeatures.join(", ")}`);

      return `
        <article class="price-card${meta.featured ? " price-card-featured" : ""}" data-plan-tier="${tier}">
          ${isPopular ? '<span class="plan-top-badge">Paling Populer</span>' : ""}
          <div class="plan-card-head">
            <h3>${esc(p.name || meta.title)}</h3>
            ${isCurrent ? '<span class="plan-active-pill">Aktif</span>' : ""}
          </div>
          ${meta.desc ? `<p class="plan-description">${esc(meta.desc)}</p>` : ""}
          <div class="price-line">
            <span class="price-amount">${fmtRupiah(p.price || 0)}</span>
            <span class="price-duration">${esc(durLabel)}</span>
          </div>
          ${dailyPrice > 0 ? `<p class="price-daily">≈ ${fmtRupiah(dailyPrice)} / hari</p>` : ""}
          <div class="plan-divider"></div>
          <ul class="plan-list">
            ${features.map((f) => `<li><span aria-hidden="true">✓</span>${esc(f)}</li>`).join("")}
          </ul>
          ${
            code === "free"
              ? `<button type="button" disabled class="pb-plan-btn">${isCurrent ? "Paket Saat Ini" : meta.cta}</button>`
              : `<button type="button" data-pick-plan="${esc(p.code)}" class="pb-plan-btn">${isCurrent ? "Perpanjang paket" : "Pilih paket"}</button>`
          }
        </article>`;
    });

    const customCard = `
      <article class="price-card" data-plan-tier="custom">
        <div class="plan-card-head">
          <h3>Custom</h3>
        </div>
        <p class="plan-description">Untuk bisnis atau komunitas yang ingin sistem bot dan koneksi dibangun penuh sesuai keinginan.</p>
        <div class="price-line">
          <span class="price-amount">Custom</span>
          <span class="price-duration">/ sesuai kebutuhan</span>
        </div>
        <div class="plan-divider"></div>
        <ul class="plan-list">
          <li><span aria-hidden="true">✓</span>Bisa request API Key WA resmi</li>
          <li><span aria-hidden="true">✓</span>Sistem &amp; alur bot bebas request</li>
          <li><span aria-hidden="true">✓</span>Kapasitas grup &amp; server khusus</li>
        </ul>
        <button type="button" data-custom-plan="1" class="pb-plan-btn">Ajukan Custom</button>
      </article>`;

    renderDashboardHtml(cardsGrid, [...catalogCards, customCard].join(""));

    // Smooth click-and-drag with inertia glide on tablet/narrow horizontal carousel
    if (!cardsGrid.dataset.dragBound) {
      cardsGrid.dataset.dragBound = "1";
      let isDragging = false;
      let dragStartX = 0;
      let dragStartScroll = 0;
      let dragMoved = false;
      let lastX = 0;
      let lastTime = 0;
      let velocityX = 0;
      let inertiaRaf = 0;

      const cancelInertia = () => {
        if (inertiaRaf) {
          window.cancelAnimationFrame(inertiaRaf);
          inertiaRaf = 0;
        }
      };

      const glideTo = (targetLeft, durationMs = 420) => {
        cancelInertia();
        const startLeft = cardsGrid.scrollLeft;
        const maxLeft = Math.max(0, cardsGrid.scrollWidth - cardsGrid.clientWidth);
        const clamped = Math.max(0, Math.min(maxLeft, targetLeft));
        const delta = clamped - startLeft;
        if (Math.abs(delta) < 1) {
          cardsGrid.classList.remove("is-dragging");
          return;
        }
        const startTime = performance.now();
        const step = (now) => {
          const u = Math.min(1, (now - startTime) / durationMs);
          const eased = 1 - Math.pow(1 - u, 3);
          cardsGrid.scrollLeft = startLeft + delta * eased;
          if (u < 1) {
            inertiaRaf = window.requestAnimationFrame(step);
          } else {
            inertiaRaf = 0;
            cardsGrid.classList.remove("is-dragging");
          }
        };
        inertiaRaf = window.requestAnimationFrame(step);
      };

      cardsGrid.addEventListener("pointerdown", (e) => {
        if (e.pointerType !== "mouse" || e.button !== 0) return;
        if (cardsGrid.scrollWidth <= cardsGrid.clientWidth + 2) return;
        if (e.target.closest("button, a")) return;
        cancelInertia();
        isDragging = true;
        dragMoved = false;
        dragStartX = e.clientX;
        lastX = e.clientX;
        lastTime = performance.now();
        velocityX = 0;
        dragStartScroll = cardsGrid.scrollLeft;
        cardsGrid.classList.add("is-dragging");
      });
      window.addEventListener("pointermove", (e) => {
        if (!isDragging) return;
        const now = performance.now();
        const dt = Math.max(1, now - lastTime);
        velocityX = ((e.clientX - lastX) / dt) * 16.67;
        lastX = e.clientX;
        lastTime = now;
        const dx = e.clientX - dragStartX;
        if (Math.abs(dx) > 4) {
          dragMoved = true;
          window.getSelection?.()?.removeAllRanges?.();
        }
        cardsGrid.scrollLeft = dragStartScroll - dx;
      });
      window.addEventListener("pointerup", () => {
        if (!isDragging) return;
        isDragging = false;
        if (Math.abs(velocityX) > 1.2 || dragMoved) {
          glideTo(cardsGrid.scrollLeft - velocityX * 12, 420);
        } else {
          cardsGrid.classList.remove("is-dragging");
        }
      });
      cardsGrid.addEventListener("touchstart", cancelInertia, { passive: true });
      cardsGrid.addEventListener("click", (e) => {
        if (dragMoved) {
          e.preventDefault();
          e.stopPropagation();
          dragMoved = false;
        }
      }, true);
    }
  }

  const planSel = $("#order-plan-select");
  if (planSel) {
    renderDashboardHtml(planSel, state.plans
      .filter((p) => p.code !== "free")
      .map((p) => {
        const maxG = Number(p.maxGroups ?? p.max_groups ?? 20);
        return `<option value="${esc(p.code)}">${esc(p.name)} — ${fmtRupiah(p.price)} (${maxG} grup)</option>`;
      })
      .join(""));
  }
  updateOrderSummary();

  const tbody = $("#orders-tbody");
  if (!tbody) return;
  const { data } = await apiFetch("/api/orders");
  if (!data.ok || !data.orders?.length) {
    renderDashboardHtml(tbody, `<tr><td colspan="6" class="px-4 py-6 text-center text-light-on-surface-variant">Belum ada riwayat order.</td></tr>`);
    return;
  }
  renderDashboardHtml(tbody, data.orders
    .map((o) => {
      const orderBot = state.sessions.find((s) => s.sessionId === o.session_id);
      const botLabel = orderBot
        ? orderBot.label || getSessionPhone(orderBot) || "Bot WhatsApp"
        : o.session_id
          ? "Bot Terdaftar"
          : "-";
      return `
    <tr class="hover:bg-light-surface-container-low">
      <td class="px-4 py-3 font-mono text-mono-md">#${esc(o.id)}</td>
      <td class="px-4 py-3 font-label text-label-lg">${esc(o.plan_name || o.plan_code)}</td>
      <td class="px-4 py-3 font-label text-label-md">${esc(botLabel)}</td>
      <td class="px-4 py-3 tabular-nums">${fmtRupiah(o.amount)}</td>
      <td class="px-4 py-3">${
        o.status === "paid"
          ? '<span class="badge badge-green">Lunas</span>'
          : o.status === "expired"
          ? '<span class="badge badge-red">Kedaluwarsa</span>'
          : o.status === "canceled"
          ? '<span class="badge badge-red">Dibatalkan</span>'
          : `<button class="badge badge-amber" type="button" data-order-payment="${esc(o.id)}">Menunggu · Detail</button>`
      }</td>
      <td class="px-4 py-3">${fmtDate(o.created_at)}</td>
    </tr>`;
    })
    .join(""));
}

/* ==================== SECTION 7: AKUN & PROFIL ==================== */
function loadAccountSection() {
  const u = state.user;
  if (!u) return;
  const sess = getActiveSessionObj();
  const initials = (u.name || "A")
    .split(/\s+/)
    .map((w) => w[0])
    .join("")
    .slice(0, 2)
    .toUpperCase();
  if ($("#acc-avatar-initials")) $("#acc-avatar-initials").textContent = initials;
  if ($("#acc-header-name")) $("#acc-header-name").textContent = u.name || "-";
  if ($("#acc-header-meta")) {
    $("#acc-header-meta").textContent = `${u.email} · Pemilik Workspace · Paket ${(sess?.planCode || "free").toUpperCase()} (${sess?.maxGroups || 2} grup)`;
  }
  setInputIfNotFocused($("#acc-name"), u.name || "");
  setInputIfNotFocused($("#acc-email"), u.email || "");
}

let quoteRevision = 0;
async function updateOrderSummary({ showMissingToast = false } = {}) {
  const revision = ++quoteRevision;
  const planCode = String($("#order-plan-select")?.value || "").toLowerCase();
  const plan = state.plans.find((p) => String(p.code || "").toLowerCase() === planCode) || null;
  const sess = getActiveSessionObj();
  const botPhone = sess ? getSessionPhone(sess) : "";
  const botText = sess
    ? `${sess.label || "Bot WhatsApp"}${botPhone ? ` · ${botPhone}` : ""}`
    : "Belum ada bot dipilih";

  if ($("#order-summary-bot")) $("#order-summary-bot").textContent = botText;

  const tierLabel = planCode.toUpperCase();
  const planTitle = plan?.name || planCode;
  const durDays = Number(plan?.duration_days ?? 30);
  let price = Number(plan?.price || 0);

  if ($("#order-summary-tier-pill")) $("#order-summary-tier-pill").textContent = tierLabel;
  if ($("#order-summary-plan-label")) {
    $("#order-summary-plan-label").textContent = plan ? `${planTitle} · ${durDays} hari` : "-";
  }
  if ($("#order-summary-plan-price")) $("#order-summary-plan-price").textContent = fmtRupiah(price);
  if ($("#order-summary-subtotal")) $("#order-summary-subtotal").textContent = fmtRupiah(price);

  const voucherInput = $("#order-voucher-input");
  const voucherMsg = $("#order-voucher-msg");
  const discountRow = $("#order-summary-discount-row");
  const discountEl = $("#order-summary-discount");
  const totalEl = $("#order-summary-total");

  const rawCode = String(voucherInput?.value || "").trim().toUpperCase();
  const paymentMethod = $("#order-payment-method")?.value || "manual";
  let discount = 0;
  let appliedVoucher = "";

  let error = "";
  let valid = false;
  if (voucherMsg) voucherMsg.hidden = true;
  if (!rawCode && showMissingToast) showToast("Masukkan kode voucher terlebih dahulu.", true);
  if (sess && plan) {
    const { data } = await apiFetch("/api/orders/quote", {
      method: "POST",
      body: JSON.stringify({ planCode, sessionId: sess.sessionId, voucher: rawCode, paymentMethod }),
    });
    if (revision !== quoteRevision) return { valid: false };
    if (data.ok && data.quote) {
      price = data.quote.price;
      discount = data.quote.discount;
      appliedVoucher = data.quote.voucher || "";
      valid = paymentMethod !== "wallet" || data.quote.walletBalance >= data.quote.total;
      if (!valid) error = "Saldo akun tidak mencukupi.";
      if ($("#order-wallet-balance")) $("#order-wallet-balance").textContent = `Saldo tersedia ${fmtRupiah(data.quote.walletBalance)}`;
      if (rawCode && voucherMsg) {
        voucherMsg.hidden = false;
        voucherMsg.className = "font-body text-[12.5px] leading-snug text-light-primary";
        voucherMsg.textContent = `Voucher ${appliedVoucher} diterapkan${data.quote.bonusDays ? " · bonus " + data.quote.bonusDays + " hari" : ""}.`;
      }
    } else {
      error = data.message || (typeof data.error === "string" ? data.error : data.error?.message) || "Gagal memeriksa harga paket.";
      if (voucherMsg) {
        voucherMsg.hidden = false;
        voucherMsg.className = "font-body text-[12.5px] leading-snug text-light-error";
        voucherMsg.textContent = error;
      }
    }
  } else {
    error = "Pilih bot dan paket terlebih dahulu.";
  }
  if ($("#order-summary-plan-price")) $("#order-summary-plan-price").textContent = fmtRupiah(price);
  if ($("#order-summary-subtotal")) $("#order-summary-subtotal").textContent = fmtRupiah(price);

  if (discountRow && discountEl) {
    discountRow.hidden = discount <= 0;
    discountEl.textContent = `-${fmtRupiah(discount)}`;
  }
  if (totalEl) {
    totalEl.textContent = fmtRupiah(Math.max(0, price - discount));
  }
  return { valid, error, planCode, botID: sess?.sessionId, appliedVoucher, paymentMethod, discount, total: Math.max(0, price - discount) };
}

function bindAccount() {
  $("#orders-tbody")?.addEventListener("click", async (event) => {
    const button = event.target.closest("[data-order-payment]");
    if (!button) return;
    const { data } = await apiFetch(`/api/orders/${encodeURIComponent(button.dataset.orderPayment)}/payment`);
    if (!data.ok) { showToast(data.message || data.error || "Gagal memuat pembayaran.", true); return; }
    await confirmAction({
      title: `Invoice ${data.order.id}`,
      message: `${fmtRupiah(data.payment.amount)} · ${data.payment.instructions}`,
      confirmText: "Tutup",
    });
  });
  // Modul 11: Telegram & Subscription
  on("#btn-tg-generate", "click", async (_e, _el) => {
    const { data } = await apiFetch("/api/telegram/link-token", { method: "POST" });
    if (!data.ok) { showToast(data.error || "Gagal membuat link Telegram.", true); return; }
    if ($("#tg-deep-link")) {
      $("#tg-deep-link").textContent = data.deepLink;
      $("#tg-deep-link").href = data.deepLink;
    }
    if ($("#tg-open-btn")) $("#tg-open-btn").href = data.deepLink;
    if ($("#tg-link-box")) $("#tg-link-box").hidden = false;

    let secs = Number(data.expiresInSeconds || 600);
    if ($("#tg-countdown")) $("#tg-countdown").textContent = String(secs);
    clearInterval(state.tgTimer);
    state.tgTimer = setInterval(() => {
      secs -= 1;
      if ($("#tg-countdown")) $("#tg-countdown").textContent = String(Math.max(0, secs));
      if (secs <= 0) clearInterval(state.tgTimer);
    }, 1000);
    showToast("Deep Link Telegram siap digunakan (berlaku 10 menit).");
  });

  on("#btn-tg-copy", "click", async (_e, _el) => {
    await navigator.clipboard?.writeText($("#tg-deep-link")?.href || "").catch(() => {});
    showToast("Deep Link Telegram disalin!");
  });

  on("#btn-tg-unlink", "click", async (_e, _el) => {
    if (!(await confirmAction({ title: "Putuskan Tautan Telegram?", message: "Putuskan tautan akun Telegram Anda?", confirmText: "Putuskan", danger: true }))) return;
    const { data } = await apiFetch("/api/telegram/link", { method: "DELETE" });
    if (data.ok) {
      state.user.telegramId = null;
      state.user.telegramUsername = null;
      showToast("Tautan Telegram diputuskan.");
      loadTelegramAndPlans();
    }
  });

  on("#order-plan-select", "change", () => updateOrderSummary());
  on("#order-payment-method", "change", () => updateOrderSummary());
  on("#btn-apply-voucher", "click", () => updateOrderSummary({ showMissingToast: true }));
  on("#order-voucher-input", "keydown", (e, _el) => {
    if (e.key === "Enter") {
      e.preventDefault();
      updateOrderSummary({ showMissingToast: true });
    }
  });

  on("#btn-confirm-order", "click", (_e, _el) => {
    $("#form-create-order")?.requestSubmit();
  });

  on("#form-create-order", "submit", async (e, _el) => {
    e.preventDefault();
    const summary = await updateOrderSummary();
    if (!summary.valid) { showToast(summary.error || "Gagal memeriksa pesanan.", true); return; }
    const planLabel = $("#order-summary-plan-label")?.textContent || $("#order-plan-select")?.value || "Paket";
    const botLabel = $("#order-summary-bot")?.textContent || "Bot WhatsApp";
    const ok = await confirmAction({
      title: "Konfirmasi Pesanan",
      message: `Buat order ${planLabel} untuk "${botLabel}" dengan total ${fmtRupiah(summary.total)}?`,
      confirmText: "Konfirmasi & Buat Order",
    });
    if (!ok) return;

    const note = $("#order-note")?.value.trim() || "";
    const { data } = await apiFetch("/api/orders", {
      method: "POST",
      body: JSON.stringify({
        planCode: summary.planCode,
        sessionId: summary.botID,
        voucher: summary.appliedVoucher,
        paymentMethod: summary.paymentMethod,
        idempotencyKey: crypto.randomUUID(),
        note,
      }),
    });
    if (!data.ok) { showToast(data.error || "Gagal membuat order.", true); return; }
    showToast(data.message || "Order berhasil dibuat.");
    if ($("#order-note")) $("#order-note").value = "";
    if ($("#order-voucher-input")) $("#order-voucher-input").value = "";
    updateOrderSummary();
    loadTelegramAndPlans();
  });
}

export { bindAccount, loadAccountSection, loadTelegramAndPlans, updateOrderSummary };
