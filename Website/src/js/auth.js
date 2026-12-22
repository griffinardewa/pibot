function getCsrfToken() {
  const match = document.cookie.match(/(?:^|;\s*)pibot_csrf=([^;]+)/);
  return match ? decodeURIComponent(match[1]) : "";
}

async function ensureCsrfToken() {
  let token = getCsrfToken();
  if (!token) {
    try {
      const r = await fetch("/api/auth/csrf", { credentials: "same-origin" });
      const d = await r.json().catch(() => ({}));
      token = d.csrfToken || getCsrfToken();
    } catch {}
  }
  return token;
}

const planNames = {
  free: "Paket Free · Gratis (2 grup)",
  pro7: "Trial Pro · 7 hari (20 grup)",
  pro30: "Paket Pro · 30 hari (20 grup)",
  max30: "Paket Max · 30 hari (100 grup)",
};

const selectedPlan = new URLSearchParams(window.location.search).get("paket");
const selectedPlanMessage = document.querySelector("#selected-plan");
if (selectedPlanMessage && planNames[selectedPlan]) {
  selectedPlanMessage.textContent = `Paket yang dipilih: ${planNames[selectedPlan]}.`;
  selectedPlanMessage.hidden = false;
  document.querySelectorAll("[data-preserve-plan]").forEach((link) => {
    link.href = `${link.dataset.preservePlan}.html?paket=${encodeURIComponent(selectedPlan)}`;
  });
}

function setFeedback(el, message, isError = false) {
  if (!el) return;
  el.textContent = message;
  el.classList.remove("is-error");
  if (isError) {
    void el.offsetWidth;
    el.classList.add("is-error");
  }
}

document.querySelectorAll("[data-auth-provider]").forEach((button) => {
  button.addEventListener("click", () => {
    const feedback = button.closest(".auth-card")?.querySelector(".auth-feedback");
    const isRegistration = Boolean(button.closest(".auth-card")?.querySelector('[data-form-kind="register"]'));
    const action = isRegistration ? "Daftar" : "Masuk";
    setFeedback(feedback, `${action} dengan ${button.dataset.authProvider} belum diaktifkan. Gunakan form email & kata sandi.`, true);
  });
});

document.querySelectorAll('[data-auth-action="reset"]').forEach((button) => {
  button.addEventListener("click", () => {
    const feedback = button.closest(".auth-card")?.querySelector(".auth-feedback");
    setFeedback(feedback, "Hubungi admin untuk reset kata sandi akun Anda.", true);
  });
});

document.querySelectorAll(".auth-password-toggle").forEach((button) => {
  button.addEventListener("click", () => {
    const input = document.getElementById(button.getAttribute("aria-controls"));
    if (!input) return;

    const isVisible = input.type === "text";
    input.type = isVisible ? "password" : "text";
    button.textContent = isVisible ? "Tampilkan" : "Sembunyikan";
    button.setAttribute("aria-pressed", String(!isVisible));
    button.setAttribute("aria-label", isVisible ? "Tampilkan kata sandi" : "Sembunyikan kata sandi");
  });
});

const registerPassword = document.querySelector("#register-password");
const registerConfirmField = document.querySelector("#register-confirm-field");
const registerPasswordConfirmation = document.querySelector("#register-password-confirm");
if (registerPassword && registerConfirmField && registerPasswordConfirmation) {
  const syncPasswordConfirmation = () => {
    const showConfirmation = registerPassword.value.length > 0;
    registerConfirmField.hidden = !showConfirmation;
    registerPasswordConfirmation.required = showConfirmation;
    if (!showConfirmation) registerPasswordConfirmation.value = "";
  };

  registerPassword.addEventListener("input", syncPasswordConfirmation);
  syncPasswordConfirmation();
}

document.querySelectorAll("[data-auth-form]").forEach((form) => {
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    if (!form.reportValidity()) return;

    const feedback = document.getElementById(form.dataset.feedback);
    const submitBtn = form.querySelector(".auth-submit");
    const originalLabel = submitBtn?.textContent || "";

    if (form.dataset.formKind === "register") {
      const name = form.querySelector('[name="name"]')?.value.trim();
      const email = form.querySelector('[name="email"]')?.value.trim();
      const password = form.querySelector('[name="password"]')?.value;
      const confirmation = form.querySelector('[name="password-confirm"]')?.value;

      if (password !== confirmation) {
        setFeedback(feedback, "Kata sandi yang kamu masukkan belum sama.", true);
        form.querySelector('[name="password-confirm"]')?.focus();
        return;
      }

      try {
        if (submitBtn) {
          submitBtn.disabled = true;
          submitBtn.textContent = "Memproses...";
        }
        setFeedback(feedback, "Membuat akun...", false);

        const csrfToken = await ensureCsrfToken();
        const resp = await fetch("/api/auth/register", {
          method: "POST",
          credentials: "same-origin",
          headers: {
            "Content-Type": "application/json",
            ...(csrfToken ? { "X-CSRF-Token": csrfToken } : {}),
          },
          body: JSON.stringify({
            name,
            email,
            password,
            planCode: selectedPlan || "free",
          }),
        });
        const data = await resp.json().catch(() => ({ ok: false, error: "Gagal memproses respons server." }));
        if (!resp.ok || !data.ok) {
          setFeedback(feedback, data.error || "Pendaftaran gagal.", true);
          return;
        }

        const nextUrl = selectedPlan
          ? `dashboard.html?paket=${encodeURIComponent(selectedPlan)}`
          : "dashboard.html";
        window.location.assign(nextUrl);
      } catch {
        setFeedback(feedback, "Tidak dapat terhubung ke server backend.", true);
      } finally {
        if (submitBtn) {
          submitBtn.disabled = false;
          submitBtn.textContent = originalLabel;
        }
      }
      return;
    }

    // Login
    const identifier = form.querySelector('[name="username"]')?.value.trim();
    const password = form.querySelector('[name="password"]')?.value;

    try {
      if (submitBtn) {
        submitBtn.disabled = true;
        submitBtn.textContent = "Masuk...";
      }
      setFeedback(feedback, "Memverifikasi akun...", false);

      const csrfToken = await ensureCsrfToken();
      const resp = await fetch("/api/auth/login", {
        method: "POST",
        credentials: "same-origin",
        headers: {
          "Content-Type": "application/json",
          ...(csrfToken ? { "X-CSRF-Token": csrfToken } : {}),
        },
        body: JSON.stringify({ identifier, password }),
      });
      const data = await resp.json().catch(() => ({ ok: false, error: "Gagal memproses respons server." }));
      if (!resp.ok || !data.ok) {
        setFeedback(feedback, data.error || "Nama pengguna/email atau kata sandi tidak sesuai.", true);
        return;
      }

      const nextUrl = selectedPlan
        ? `dashboard.html?paket=${encodeURIComponent(selectedPlan)}`
        : "dashboard.html";
      window.location.assign(nextUrl);
    } catch {
      setFeedback(feedback, "Tidak dapat terhubung ke server backend.", true);
    } finally {
      if (submitBtn) {
        submitBtn.disabled = false;
        submitBtn.textContent = originalLabel;
      }
    }
  });
});

import "./shared/no-zoom.js";
