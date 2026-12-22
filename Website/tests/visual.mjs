import { PNG } from "pngjs";
import { writeFile } from "node:fs/promises";
import { withBrowser, navigate, openPage } from "./harness.mjs";

const routes = [
  "/", "/login.html?paket=pro30", "/daftar.html", "/kebijakan-privasi.html", "/syarat-ketentuan.html",
  "/dashboard.html#home", "/dashboard.html#bots", "/dashboard.html#channels:wa",
  "/dashboard.html#channels:telegram", "/dashboard.html#community:groups",
  "/dashboard.html#messaging:direct", "/dashboard.html#settings:features",
  "/dashboard.html#billing:stats", "/dashboard.html#workspace", "/dashboard.html#logs:console",
  "/dashboard.html#account", "/dashboard.html#api",
];
const cases = routes.map(route => ({ route }));
cases.push({ route: "/dashboard.html", guest: true }, { route: "/dashboard.html#home", dark: true });
const results = [];

async function capture(browser, base, size, { route, guest, dark }) {
  const page = await openPage(browser, { ...size, guest });
  try {
    await page.emulateMediaFeatures([{ name: "prefers-reduced-motion", value: "reduce" }]);
    if (dark) await page.evaluateOnNewDocument(() => localStorage.setItem("pibot_theme", "dark"));
    await navigate(page, base + route, guest ? "guest" : "ready");
    await page.addStyleTag({ content: "*, *::before, *::after { animation: none !important; transition: none !important; caret-color: transparent !important }" });
    await page.evaluate(async () => {
      if (document.readyState !== "complete") await new Promise(resolve => addEventListener("load", resolve, { once: true }));
      await document.fonts.ready;
      await new Promise(resolve => setTimeout(resolve, 350));
    });
    if (page.errors.length) throw Error(route + " " + page.errors.join(", "));
    return Buffer.from(await page.screenshot());
  } finally {
    await page.browserContext().close();
  }
}

for (const size of [{ width: 1440, height: 900 }, { width: 390, height: 844 }]) {
  await withBrowser(async ({ browser, original, current }) => {
    for (const item of cases) {
      const key = [size.width, item.route, item.dark ? "dark" : item.guest ? "guest" : ""].join("-").replace(/[^\w-]/g, "_");
      const before = await capture(browser, original, size, item);
      const after = await capture(browser, current, size, item);
      const a = PNG.sync.read(before), b = PNG.sync.read(after);
      let pixels = 0;
      const diff = new PNG({ width: a.width, height: a.height });
      for (let i = 0; i < a.data.length; i += 4) {
        if (a.data.readUInt32LE(i) !== b.data.readUInt32LE(i)) {
          pixels++;
          diff.data.writeUInt32BE(0xff215aff, i);
        }
      }
      results.push({ ...size, ...item, pixels });
      console.log(key, pixels);
      if (pixels) {
        await Promise.all([["original", before], ["new", after], ["diff", PNG.sync.write(diff)]].map(
          ([label, data]) => writeFile("reports/" + key + label + ".png", data)
        ));
      }
    }
  }, true);
}
await writeFile("reports/visual.json", JSON.stringify(results, null, 2));
if (results.some(r => r.pixels)) process.exitCode = 1;
