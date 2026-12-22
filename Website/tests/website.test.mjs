import test from "node:test";
import assert from "node:assert/strict";
import { checkHealth } from "../scripts/health.mjs";
import { navigate, openPage, selectPanel, withBrowser } from "./harness.mjs";

test("Pibot browser + Go API", { timeout: 90000 }, async t => {
  await withBrowser(async ({ browser, current }) => {
    await t.test("Go API, WhatsApp, Telegram and event bus health through the proxy", async () => {
      assert.equal(await checkHealth(current), true);
    });
    await t.test("compressed HTML and immutable assets", async () => {
      const html = await fetch(current + "/dashboard.html", { headers: { "Accept-Encoding": "br" } });
      assert.equal(html.headers.get("content-encoding"), "br");
      const asset = (await html.text()).match(/"(\/assets\/panel-bots-[^"]+)"/)[1];
      const js = await fetch(current + asset, { headers: { "Accept-Encoding": "gzip" } });
      assert.match(js.headers.get("cache-control"), /immutable/);
      assert.equal(js.headers.get("content-encoding"), "gzip");
    });
    await t.test("guest cannot load private data", async () => {
      const page = await openPage(browser, { guest: true });
      const requests = [];
      page.on("request", req => { if (req.url().includes("/api/")) requests.push(new URL(req.url()).pathname); });
      await navigate(page, current + "/dashboard.html", "guest");
      assert.deepEqual(requests, ["/api/dashboard/bootstrap"]);
      assert.deepEqual(page.errors, []);
      await page.browserContext().close();
    });
    await t.test("plan selection, registration, logout and login through Go cookies", async () => {
      const page = await openPage(browser, { guest: true });
      await navigate(page, current + "/");
      await page.click('[data-order="pro30"]');
      await page.waitForSelector("#plan-modal.is-open");
      const link = await page.$eval("#plan-modal-primary", el => el.href);
      assert.equal(link, current + "/daftar.html?paket=pro30");
      await navigate(page, link);
      await page.type("#register-name", "Browser Test");
      await page.type("#register-email", "browser@example.test");
      await page.type("#register-password", "local-demo");
      await page.type("#register-password-confirm", "local-demo");
      await page.click("#register-consent");
      const follow = selector => Promise.all([
        page.waitForNavigation({ waitUntil: "domcontentloaded" }), page.click(selector),
      ]);
      await follow("#register-form .auth-submit");
      await page.waitForSelector('html[data-dashboard-entry="ready"] [data-section="bots"]:not([hidden])');
      assert.match(page.url(), /dashboard.html\?paket=pro30/);
      await follow("[data-logout]");
      await page.type("#login-email", "browser@example.test");
      await page.type("#login-password", "local-demo");
      await follow("#login-form .auth-submit");
      await page.waitForSelector('html[data-dashboard-entry="ready"]');
      assert.equal(await page.$eval("#user-display-name", el => el.textContent), "Browser Test");
      assert.deepEqual(page.errors, []);
      await page.browserContext().close();
    });
    await t.test("works with the preceding API and handles an unavailable API", async () => {
      const page = await openPage(browser);
      let status = 404;
      await page.setRequestInterception(true);
      page.on("request", request => request.url().includes("/api/dashboard/bootstrap")
        ? request.respond({ status }) : request.continue());
      await navigate(page, current + "/dashboard.html");
      assert.match(await page.$eval("#kpi-msg-total-pill", el => el.innerText), /14 pesan/);
      status = 503;
      await navigate(page, current + "/dashboard.html", "error");
      assert.deepEqual(page.errors, []);
      await page.browserContext().close();
    });
    const page = await openPage(browser);
    const requests = [];
    page.on("request", req => requests.push(new URL(req.url()).pathname));
    page.on("pageerror", console.error);
    await t.test("home overview and live updates via SSE", async () => {
      const stream = page.waitForResponse(response => response.url().endsWith("/events/stream"));
      await navigate(page, current + "/dashboard.html");
      assert.match(await page.$eval("#kpi-msg-total-pill", el => el.innerText), /14 pesan/);
      assert.equal(requests.includes("/api/bot/action"), false);
      assert.equal(requests.some(path => path.includes("panel-settings")), false);
      assert.equal((await stream).status(), 200);
      await fetch(current + "/api/test/group-event");
      await page.waitForFunction(() => Boolean(document.querySelector('#home-live-feed [data-event-type="groups_update"]')));
    });
    await t.test("dashboard advertises only implemented bot actions", async () => {
      const capabilities = await page.evaluate(async () => {
        const response = await fetch("/api/dashboard/bootstrap");
        return (await response.json()).capabilities;
      });
      assert.equal(capabilities.version, 1);
      assert.ok(capabilities.actions.includes("groupguard"));
      assert.ok(capabilities.actions.includes("feat_global"));
      assert.ok(!capabilities.actions.includes("list_backups"));
      assert.ok(capabilities.features.some(feature => feature.key === "sticker"));
    });
    if (process.env.PIBOT_BROWSER_QUEUE_FIXTURE === "1") {
      await t.test("message from dashboard reaches durable queue and receipt updates history", async () => {
        await selectPanel(page, "messaging:direct");
        await page.type("#send-target", "628123456789");
        await page.type("#send-text", "Browser queue test");
        await page.click('#form-send-text button[type="submit"]');
        await page.waitForFunction(() => document.querySelector("#messages-tbody")?.innerText.includes("Browser queue test"));
        assert.match(await page.$eval("#messages-tbody", el => el.innerText), /Menunggu/);
        assert.equal((await fetch(current + "/api/test/deliver-message", { method: "POST" })).status, 204);
        await page.waitForFunction(() => document.querySelector("#messages-tbody")?.innerText.includes("Diterima"));
      });
      await t.test("dashboard can create and cancel a persistent reminder", async () => {
        await page.click('[data-msg-dir-tab="schedule"]');
        await page.type("#sch-time", "10m");
        await page.type("#sch-target", "628123456789");
        await page.type("#sch-text", "Browser reminder");
        await page.click("#btn-schedule-submit");
        await page.waitForFunction(() => document.querySelector("#schedules-tbody")?.innerText.includes("Browser reminder"));
        await page.click("#schedules-tbody [data-del-sch]");
        await page.waitForFunction(() => !document.querySelector("#schedules-tbody")?.innerText.includes("Browser reminder"));
      });
      await t.test("dashboard previews, creates and cancels a broadcast campaign", async () => {
        await page.click('[data-subtabs="messaging"] [data-subtab="broadcast"]');
        await page.waitForSelector('[data-pane="messaging:broadcast"]:not([hidden])');
        await page.select("#bc-target-type", "groups");
        await page.type("#bc-text", "Browser broadcast");
        await page.click('#form-broadcast button[type="submit"]');
        await page.waitForSelector('#action-dialog-modal:not([hidden])');
        await page.click("#action-dialog-confirm");
        await page.waitForFunction(() => document.querySelector("#bc-report")?.innerText.includes("1 penerima"));
        await page.waitForFunction(() => document.querySelector("#bh-tbody")?.innerText.includes("Browser broadcast"));
        await page.click('#bh-tbody [data-broadcast-action="cancel"]');
        await page.waitForFunction(() => document.querySelector("#bh-tbody")?.innerText.includes("Dibatalkan"));
      });
      await t.test("dashboard checkout persists the selected bot and server quote", async () => {
        await selectPanel(page, "billing:paket");
        await page.waitForSelector('#order-plan-select option[value="pro30"]');
        await page.select("#order-plan-select", "pro30");
        await page.waitForFunction(() => document.querySelector("#order-summary-total")?.innerText.includes("25.000"));
        await page.click("#btn-confirm-order");
        await page.waitForSelector('#action-dialog-modal:not([hidden])');
        await page.click("#action-dialog-confirm");
        await page.waitForFunction(() => document.querySelector("#orders-tbody")?.innerText.includes("Menunggu"));
        assert.match(await page.$eval("#orders-tbody", el => el.innerText), /25.000/);
        const orders = await page.evaluate(async () => (await fetch("/api/orders").then(r => r.json())).orders);
        assert.equal(orders[0].session_id, "alpha");
        assert.equal(orders[0].amount, 25000);
      });
      await t.test("group operation shows confirmed WhatsApp fixture result", async () => {
        await selectPanel(page,"community:groups");
        await page.waitForSelector('[data-g-inspect="120363123@g.us"]');
        await page.click('[data-g-inspect="120363123@g.us"]');
        await page.waitForSelector("#group-detail-card:not([hidden])");
        await page.click('[data-gd-tab="operations"]');
        await page.click('[data-native-group-action="invite"]');
        await page.waitForFunction(() => document.querySelector("#gd-action-status")?.innerText.includes("antrean"));
        assert.equal((await fetch(current+"/api/test/complete-group-action",{method:"POST"})).status,204);
        await page.waitForFunction(() => document.querySelector("#gd-action-result input")?.value.includes("chat.whatsapp.com/fixture"));
        assert.match(await page.$eval("#gd-operations-list",el=>el.innerText),/Berhasil/);
      });
    }
    await t.test("profile switching, statistics and panel navigation", async () => {
      await selectPanel(page, "billing:stats");
      const summary = value => page.waitForFunction(n => document.querySelector("#statistics-period-summary")?.textContent.includes(n), {}, value);
      await summary("12");
      await page.select("#active-session-select", "beta");
      await summary("34");
      for (const panel of ["community", "bots", "messaging:direct", "settings:features", "billing:paket", "account", "channels:personal"]) {
        await selectPanel(page, panel);
      }
      assert.deepEqual(page.errors, []);
    });
    for (const {legacy, features} of [{}, {legacy: true}, {features: true}]) {
      await t.test((features ? "rapid feature switches" : "rapid group switches") + " keep the last click through reload " + (legacy ? "(legacy)" : "(batch)"), async () => {
        const tab = await openPage(browser);
        const route = features ? "#settings:features" : "#community:groups";
        const url = current + "/dashboard.html?inspect=alpha" + route;
        const selector = features ? "[data-feat-global]" : "#gd-guards [data-guard-key]";
        const states = () => tab.$$eval(selector, buttons => buttons.map(b => b.getAttribute("aria-checked") === "true"));
        let writes = 0;
        await tab.setRequestInterception(true);
        tab.on("request", async req => {
          if (req.postData()?.includes(features ? '"feat_global"' : '"groupguard"')) {
            writes++;
            await new Promise(resolve => setTimeout(resolve, 250));
            if (legacy) {
              const body = JSON.parse(req.postData());
              delete body.params.additional;
              const headers = { ...req.headers() };
              delete headers["content-length"];
              const response = await fetch(req.url(), { method: "POST", headers, body: JSON.stringify(body) });
              const data = await response.json();
              delete data.batch;
              return req.respond({ status: response.status, contentType: "application/json", body: JSON.stringify(data) });
            }
          }
          await req.continue();
        });
        await navigate(tab, url);
        await tab.waitForSelector(selector, { visible: true });
        const before = await states();
        assert.ok(features ? before.length > 8 : before.length === 8);
        await tab.$$eval(selector, buttons => {
          for (const button of buttons) button.click();
          buttons[0].click();
          buttons[2].click();
          buttons[2].click();
        });
        const expected = before.map((on, i) => i === 0 ? on : !on);
        assert.deepEqual(await states(), expected);
        await tab.waitForFunction(() => /Pengaturan (otomatis|fitur) tersimpan/.test(document.body.innerText));
        assert.equal(writes, legacy ? 9 : 2);
        await navigate(tab, url.split("#")[0] + "&reload=1" + route);
        await tab.waitForSelector(selector, { visible: true });
        assert.deepEqual(await states(), expected);
        assert.deepEqual(tab.errors, []);
        await tab.browserContext().close();
      });
    }
    await t.test("Telegram link from Go and local WhatsApp pairing", async () => {
      await navigate(page, current + "/dashboard.html?inspect=offline#channels:telegram");
      await page.click("#btn-tg-generate");
      await page.waitForSelector("#tg-link-box:not([hidden])");
      assert.match(await page.$eval("#tg-deep-link", link => link.href), /^https:\/\/t.me\/fixture_bot\?start=\w{32}$/);
      await selectPanel(page, "channels:wa");
      await page.click("#btn-add-number-submit");
      await page.waitForFunction(() => document.querySelector("#qr-image")?.naturalWidth > 0);
      assert.deepEqual(page.errors, []);
    });
    await page.browserContext().close();
  });
});
