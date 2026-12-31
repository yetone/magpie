// Run with Node's test runner and Playwright on the module path; see README.md.
// Another Settings tab opens at its top. In WebKit, from a tab scrolled to
// its end, a press on Sync and then on About opened About at its very end
// with 311px of nothing under it: the short Sync leaves room under itself
// for where the reader was (.view-room), WebKit's scroll anchoring took that
// room for its anchor, and went down with it when About's rows, more of
// them, came in above. The room is nobody's place to stay at. The top is
// where Sync stands too, 6px down from a tab that was scrolled. In the app's
// WebKit and in Chromium, English and Chinese, a quick press and a slow one;
// the API is faked. MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors, scrollStill } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

function server(lang) {
  const s = {
    theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", textSize: 100,
    dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
    version: "0.1.400", dir: "/config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", login: false,
    gatewayMode: "", gatewayOn: false, gatewayWhy: "",
    visionModels: [], imageGenModels: [], workbuddyCheckins: [], lan: false, lanURLs: [], allowIPs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
  };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light"};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" }, fx: s.fx });
    if (url.pathname === "/api/settings") return json(s);
    if (url.pathname === "/api/settings/https") return json({ on: false });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const engines = { chromium, webkit };
for (const engine of process.env.BROWSER ? [process.env.BROWSER] : ["webkit", "chromium"])
  for (const lang of (process.env.LANGS || "en,zh").split(","))
    test(`a Settings tab opens at its top from one scrolled to its end (${engine}, ${lang})`, { timeout: 60_000 }, async () => {
      const browser = await engines[engine].launch();
      try {
        const page = await browser.newPage({ viewport: { width: 1000, height: 700 } });
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60_000);
        const errors = [];
        recordNavigationErrors(page, engine, errors);
        await page.route("**/*", server(lang));
        await page.goto("http://magpie.test/");
        await page.click("#prefs");
        const view = page.locator("#view-settings");
        // About drawn once before, as it was in the report
        await page.click("#setTab-about");
        for (const pause of [0, 1500]) {
          await page.click("#setTab-general");
          await page.mouse.move(600, 400);
          await page.mouse.wheel(0, 5000);
          await scrollStill(view);
          const down = await view.evaluate((v) => v.scrollTop);
          assert.ok(down > 300, `General is scrolled down: ${down}`);
          await page.waitForTimeout(pause);
          await page.click("#setTab-sync");
          await page.waitForTimeout(pause || 100);
          const sync = await view.evaluate((v) => v.scrollTop);
          assert.ok(sync <= 10, `Sync opens at its top: ${sync}`);
          await page.click("#setTab-about");
          await scrollStill(view);
          await page.waitForTimeout(300);
          const at = await view.evaluate((v) => {
            const room = v.querySelector(":scope > .view-room");
            return { top: v.scrollTop, left: v.scrollHeight - v.clientHeight, room: room ? room.offsetHeight : 0 };
          });
          assert.ok(at.left > 0, "About is longer than the window: " + JSON.stringify(at));
          assert.equal(at.top, sync, `About opens where Sync stood, at its top (pause ${pause}): ${JSON.stringify(at)}`);
        }
        assert.deepEqual(errors, []);
      } finally {
        await browser.close();
      }
    });
