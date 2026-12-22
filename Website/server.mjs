import Fastify from "fastify";
import proxy from "@fastify/http-proxy";
import serveStatic from "@fastify/static";
import { fileURLToPath, pathToFileURL } from "node:url";

export function createServer({
  api = process.env.PIBOT_API_URL || "http://127.0.0.1:3000",
  root = fileURLToPath(new URL("./dist/", import.meta.url)),
  preCompressed = true,
} = {}) {
  const app = Fastify({ bodyLimit: 32 * 1024 * 1024 });
  // Keep the host reachable for monitoring even during planned maintenance.
  app.get("/healthz", async () => {
    try {
      const response = await fetch(new URL("/api/system/public", api), { signal: AbortSignal.timeout(1200) });
      if (response.ok) {
        const state = await response.json();
        return { ok: true, service: "website", settings_loaded_at: state.loaded_at };
      }
    } catch {}
    return { ok: true, service: "website" };
  });
  const MAINTENANCE_CACHE_MS = 4000;
  let maintenanceCache = { expiresAt: 0, state: null };
  let maintenanceInflight = null;
  async function fetchMaintenanceState() {
    const now = Date.now();
    if (maintenanceCache.state !== null && now < maintenanceCache.expiresAt) {
      return maintenanceCache.state;
    }
    if (maintenanceInflight) return maintenanceInflight;
    maintenanceInflight = (async () => {
      try {
        const response = await fetch(new URL("/api/system/public", api), { signal: AbortSignal.timeout(1500) });
        if (!response.ok) return maintenanceCache.state;
        const state = await response.json();
        maintenanceCache = { expiresAt: Date.now() + MAINTENANCE_CACHE_MS, state };
        return state;
      } catch {
        return maintenanceCache.state;
      } finally {
        maintenanceInflight = null;
      }
    })();
    return maintenanceInflight;
  }

  app.addHook("onRequest", async (request, reply) => {
    const path = request.url.split("?")[0];
    if (request.method !== "GET" && request.method !== "HEAD") return;
    if (path !== "/" && !path.endsWith(".html")) return;
    const state = await fetchMaintenanceState();
    if (!state?.maintenance) return;
    const message = String(state.message || "Website sedang dalam pemeliharaan.")
      .replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;");
    return reply.code(503).header("Cache-Control", "no-store").header("Retry-After", "30")
      .type("text/html; charset=utf-8").send(`<!doctype html><html lang="id"><meta name="viewport" content="width=device-width, initial-scale=1"><meta charset="utf-8"><title>Pibot.id - Maintenance</title><style>body{margin:0;background:#eef6f0;color:#133c2b;font:16px system-ui;display:grid;min-height:100vh;place-items:center}main{background:white;border:1px solid #cee2d2;padding:clamp(24px,6vw,64px);border-radius:18px;max-width:480px;margin:20px}p{line-height:1.6}a{color:#087a40}</style><main><strong>Pibot.id</strong><h1>Sedang dalam pemeliharaan</h1><p>${message}</p><a href="">Coba lagi</a></main></html>`);
  });
  app.register(proxy, {
    upstream: api,
    prefix: "/api",
    rewritePrefix: "/api",
    http2: false,
    undici: {
      headersTimeout: 15000,
      bodyTimeout: 0,
      keepAliveTimeout: 30000,
      keepAliveMaxTimeout: 60000,
    },
    replyOptions: {
      onError(reply, error) {
        if (!reply.raw.headersSent) {
          reply.code(502).send({ ok: false, error: "upstream_unavailable" });
        } else {
          reply.raw.destroy(error.error);
        }
      },
    },
  });
  app.register(serveStatic, {
    root, preCompressed, cacheControl: false,
    setHeaders(reply, path) {
      const versioned = /[\\/]assets[\\/]/.test(path);
      reply.header("Cache-Control", versioned ? "public, max-age=31536000, immutable" : "no-cache");
      reply.header("Vary", "Accept-Encoding");
    },
  });
  return app;
}

if (process.argv[1] && pathToFileURL(process.argv[1]).href === import.meta.url) {
  const app = createServer();
  const url = await app.listen({ host: "127.0.0.1", port: Number(process.env.PORT || 5175) });
  console.log("Pibot.id", url);
}
