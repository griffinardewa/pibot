import { writeFile } from "node:fs/promises";
import { withBrowser, navigate, openPage } from "./harness.mjs";

const baseline = process.argv.includes("--vite") ? "vite" : "gzip";
const runs = Number(process.env.RUNS || 5);
const network = { download: 500000, upload: 125000, latency: 100 };
const routes = ["/", "/login.html", "/daftar.html", "/dashboard.html", "/kebijakan-privasi.html", "/syarat-ketentuan.html"];
const median = values => values.toSorted((a,b) => a-b)[Math.floor(values.length / 2)];
const samples = [];
const results = [];

await withBrowser(async ({ browser, current, original }) => {
  for (const route of routes) {
    for (let n = 0; n < runs; n++) {
      for (const variant of n % 2 ? ["current", "original"] : ["original", "current"]) {
        const page = await openPage(browser);
        await page.bringToFront();
        await page.setCacheEnabled(false);
        await page.emulateNetworkConditions(network);
        await page.evaluateOnNewDocument(() => {
          new MutationObserver(() => {
            if (!window.dashboardTime && document.documentElement?.dataset.dashboardEntry === "ready") {
              window.dashboardTime = performance.now();
            }
          }).observe(document, { subtree: true, attributes: true, attributeFilter: ["data-dashboard-entry"] });
        });
        await navigate(page, (variant === "original" ? original : current) + route);
        await page.evaluate(async () => {
          if (document.readyState !== "complete") await new Promise(resolve => addEventListener("load", resolve, { once: true }));
          await document.fonts.ready;
          await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
        });
        const metrics = await page.evaluate(() => {
          const nav = performance.getEntriesByType("navigation")[0];
          const resources = performance.getEntriesByType("resource").filter(r => r.initiatorType !== "link" || !r.name.includes("/pages/"));
          return {
            dom: Math.round(nav.domContentLoadedEventEnd),
            ready: Math.round(window.dashboardTime || nav.loadEventEnd),
            load: Math.round(nav.loadEventEnd),
            transferred: nav.transferSize + resources.reduce((sum, r) => sum + r.transferSize, 0),
          };
        });
        if (page.errors.length || !metrics.ready || !metrics.load) throw Error(JSON.stringify({ route, variant, errors: page.errors, metrics }));
        samples.push({ route, variant, n, ...metrics });
        await page.browserContext().close();
      }
    }
    const row = { route };
    for (const key of ["ready", "load", "dom", "transferred"]) {
      const value = variant => median(samples.filter(s => s.route === route && s.variant === variant && s[key]).map(s => s[key])) || null;
      const before = value("original"), after = value("current");
      row[key] = { before, after, ratio: +(before / after).toFixed(2) };
    }
    console.log(row);
    results.push(row);
    await writeFile("reports/benchmark-" + baseline + ".json", JSON.stringify({ baseline, runs, network, browser: await browser.version(), results, samples }, null, 2));
  }
}, baseline);
