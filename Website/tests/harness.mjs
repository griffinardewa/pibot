import { execFileSync, spawn } from "node:child_process";
import { existsSync } from "node:fs";
import { cp, mkdir, mkdtemp, readFile, readdir, rm, writeFile } from "node:fs/promises";
import { once } from "node:events";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { gzipSync } from "node:zlib";
import puppeteer from "puppeteer-core";
import { createServer } from "../server.mjs";

const chrome = process.env.CHROME_PATH || [
  "C:/Program Files/Google/Chrome/Application/chrome.exe",
  "C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe",
  "/usr/bin/chromium", "/usr/bin/google-chrome",
  "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
].find(existsSync);

// Use identical local font files (including the small icon subset) and gzip on
// the reference build. Avoid external availability, DNS and CDN timing in the comparison.
async function createReference(root) {
  await cp("../Website/web/site", root, { recursive: true });
  await cp("src/fonts", join(root, "fonts"), { recursive: true });
  for (const file of await readdir(root, { recursive: true })) {
    if (!/\.(html|css|js|svg)$/.test(file)) continue;
    const path = join(root, file);
    let source = await readFile(path, "utf8");
    if (file.endsWith(".html")) {
      source = source.replace(/<link rel="preconnect"[^>]+>/g, "")
        .replace(/https:\/\/fonts.googleapis.com\/css2[^"]+/g, url =>
          "/fonts/" + (url.includes("Material") ? "symbols" : url.includes("Bricolage") ? "workspace" : "public") + ".css");
      await writeFile(path, source);
    }
    await writeFile(path + ".gz", gzipSync(source, { level: 9 }));
  }
}

export async function withBrowser(callback, compare = false) {
  if (!chrome) throw Error("Set CHROME_PATH to Chrome or Edge.");
  const dir = await mkdtemp(join(tmpdir(), "pibot-browser-"));
  let api, browser;
  const servers = [];
  try {
    const bin = join(dir, process.platform === "win32" ? "fixture.exe" : "fixture");
    execFileSync("go", ["test", "-c", "-o", bin, "./Website/api/internal/http"], { cwd: "..", windowsHide: true });
    api = spawn(bin, ["-test.run=^TestDashboardBrowserFixture$"], {
      env: { ...process.env, PIBOT_BROWSER_FIXTURE: "1" }, windowsHide: true, stdio: ["pipe", "pipe", "inherit"],
    });
    const address = (await once(api.stdout, "data", { signal: AbortSignal.timeout(15000) }))[0].toString().trim();
    if (!/^http:\/\/127\.0\.0\.1:\d+$/.test(address)) throw Error(address);
    async function serve(root) {
      const app = createServer({ api: address, root });
      servers.push(app);
      return app.listen({ host: "127.0.0.1", port: 0 });
    }
    const current = await serve();
    let original;
    if (compare) {
      const root = join(dir, "reference");
      await createReference(root);
      if (compare === "vite") {
        const { createServer: vite } = await import("../../Website/web/node_modules/vite/dist/node/index.js");
        const dev = await vite({
          configFile: false, root, cacheDir: join(dir, "vite-cache"), logLevel: "error",
          server: { host: "127.0.0.1", port: 0, proxy: {
            "/api/events/stream": { target: address, changeOrigin: true, timeout: 0, proxyTimeout: 0 },
            "/api": { target: address, changeOrigin: true },
          } },
        });
        servers.push(dev);
        await dev.listen();
        original = "http://127.0.0.1:" + dev.httpServer.address().port;
      } else {
        original = await serve(root);
      }
    }
    await mkdir("reports", { recursive: true });
    browser = await puppeteer.launch({ executablePath: chrome, headless: true, args: ["--disable-backgrounding-occluded-windows", "--force-color-profile=srgb"] });
    await callback({ browser, current, original });
  } finally {
    await browser?.close();
    await Promise.all(servers.map(server => server.close()));
    if (api && api.exitCode === null) {
      api.stdin.end();
      await once(api, "close");
    }
    await rm(dir, { recursive: true, force: true, maxRetries: 3 });
  }
}

export async function openPage(browser, { guest = false, width = 1440, height = 900 } = {}) {
  const context = await browser.createBrowserContext();
  if (!guest) await context.setCookie({ name: "pibot_session", value: "browser-test", domain: "127.0.0.1", path: "/" });
  const page = await context.newPage();
  page.setDefaultTimeout(7500);
  await page.setViewport({ width, height });
  page.errors = [];
  page.on("pageerror", error => page.errors.push(error.message));
  return page;
}

export async function navigate(page, url, state = "ready") {
  await page.goto(url, { waitUntil: "domcontentloaded" });
  if (url.includes("/dashboard.html")) {
    await page.waitForFunction(expected => document.documentElement.dataset.dashboardEntry === expected, {}, state);
  }
}

export async function selectPanel(page, route) {
  const [section, sub] = route.split(":");
  const link = sub ? '[data-goto="' + route + '"].nav-item' : '[data-section-link="' + section + '"]';
  await page.click(link);
  await page.waitForSelector('.workspace-section[data-section="' + section + '"]:not([hidden])');
  if (sub) await page.waitForSelector('[data-pane="' + route + '"]:not([hidden])');
}
