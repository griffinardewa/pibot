// Begin the authenticated read while the browser parses the HTML and downloads scripts.
let preferred = new URLSearchParams(location.search).get("inspect");
let route = location.hash.slice(1);
try {
  preferred ||= sessionStorage.getItem("pibot_active_session");
  route ||= sessionStorage.getItem("pibot_route");
} catch {}
const params = new URLSearchParams();
if (preferred) params.set("sessionId", preferred);
if (!route || route.split(":")[0] === "home") params.set("home", "1");

async function fetchWithTimeout(url, timeoutMs = 20000) {
  return fetch(url, {
    credentials: "same-origin",
    cache: "no-store",
    signal: AbortSignal.timeout(timeoutMs),
  });
}

const RETRYABLE_STATUSES = new Set([429, 502, 503, 504]);

function entryError(title, detail, status = 0) {
  const err = new Error(title);
  err.title = title;
  err.detail = detail;
  err.status = status;
  return err;
}

function getRetryDelayMs(response, attempt) {
  const retryAfter = Number(response?.headers?.get("Retry-After"));
  if (Number.isFinite(retryAfter) && retryAfter > 0) {
    return Math.min(3000, Math.round(retryAfter * 1000));
  }
  return attempt === 0 ? 700 : 1600;
}

async function readEntry() {
  let response;
  let url = "/api/dashboard/bootstrap?" + params;
  for (let attempt = 0; attempt < 3; attempt++) {
    try {
      response = await fetchWithTimeout(url, 20000);
    } catch {
      if (attempt < 2) {
        await new Promise(resolve => setTimeout(resolve, getRetryDelayMs(null, attempt)));
        continue;
      }
      throw entryError(
        "Dashboard belum dapat dimuat",
        "Periksa koneksi Anda, lalu coba lagi."
      );
    }
    // Allow rolling out the frontend before the new API binary.
    if (url.startsWith("/api/dashboard/bootstrap") && (response.status === 404 || response.status === 405)) {
      url = "/api/auth/me";
      response = await fetchWithTimeout(url, 20000);
    }
    if (response.status === 401) return null;
    if (RETRYABLE_STATUSES.has(response.status) && attempt < 2) {
      await new Promise(resolve => setTimeout(resolve, getRetryDelayMs(response, attempt)));
      continue;
    }
    break;
  }
  if (!response.ok) {
    const payload = await response.json().catch(() => ({}));
    if (response.status === 429) {
      throw entryError(
        "Terlalu banyak permintaan",
        "Server sedang membatasi permintaan sementara. Tunggu beberapa detik, lalu coba lagi.",
        429
      );
    }
    if (response.status === 503 && payload?.maintenance) {
      throw entryError(
        "Layanan sedang pemeliharaan",
        payload.message || "Sistem sedang dalam pemeliharaan. Silakan coba beberapa saat lagi.",
        503
      );
    }
    if (response.status >= 500) {
      throw entryError(
        "Server sedang bermasalah",
        `Gagal memuat dashboard (kode ${response.status}). Silakan coba lagi sebentar.`,
        response.status
      );
    }
    throw entryError(
      "Dashboard belum dapat dimuat",
      payload?.message || payload?.error || `Permintaan gagal (kode ${response.status}).`,
      response.status
    );
  }
  const data = await response.json();
  if (!data.ok || !data.user) {
    throw entryError(
      "Data akun belum tersedia",
      "Sesi belum siap dimuat. Silakan coba lagi sebentar."
    );
  }
  return data;
}

window.pibotEntry = readEntry().catch(error => ({ error }));
