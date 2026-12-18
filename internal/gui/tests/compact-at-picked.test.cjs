// Run with Node's test runner and Playwright on the module path; see README.md.
// A 272K picked in every agent's Long conversations is kept as picked, not
// as magpie's default (Brian and cxzlw on Discord: Compact at 272K picked,
// stored as the default's 0, and a Remote magpie's GPT-6.1 Sol still
// compacted at the remote's 500K). Compact at 272K clicked from Full window
// sends the 272K it says; 272k typed shows as typed; the box emptied sends
// 0, magpie's default again, and shows the 272k placeholder. Every
// language, wide and narrow, Chromium and WebKit; no backend, the API is
// faked here and keeps compactAt as the gateway does (provider.SetCompactAt).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

function server(lang, posts) {
  let settings = {
    theme: "light", lang, tray: "panel", currency: "usd", version: "0.1.900", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", visionModels: [], imageGenModels: [], titleModels: [], workbuddyCheckins: [], lanURLs: [], redactWords: [], trayUsageEvery: 3,
    fullContext: true, web: true, gatewayMode: "", gatewayOn: true,
  };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true,gateway:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/settings/full-context") {
      const body = req.postDataJSON();
      posts.push(body);
      settings = { ...settings, fullContext: body.on, defaultWindow: !!(body.on && body.default), ...(body.at !== undefined ? { compactAt: body.at } : {}) };
      return json(settings);
    }
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    try {
      await route.fulfill({ body: await fs.readFile(file), contentType: { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)] });
    } catch {
      await route.fulfill({ status: 404, body: "" });
    }
  };
}

const words = {
  en: { at: "Compact at 272K", full: "Full window" },
  zh: { at: "272K 时压缩", full: "完整窗口" },
  "zh-TW": { at: "272K 時壓縮", full: "完整視窗" },
  ja: { at: "272K で圧縮", full: "ウィンドウ全体" },
  de: { at: "Bei 272K komprimieren", full: "Volles Fenster" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) {
    for (const width of [1100, 360]) {
      test(`${engine} ${lang} ${width}: Compact at 272K picked is sent as 272K, emptied as magpie's default`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, posts));
        await watchSettingsReads(page);
        await page.goto("http://magpie.test/?view=settings&tab=general");
        const row = page.locator("#setPage-general #fullContextRow");
        await row.waitFor();
        const num = row.locator("input.compact-num");
        // the row drawn again with what the fake keeps, not the box as typed
        const drawnAgain = async (act) => {
          await num.evaluate((n) => { n.dataset.before = "1"; });
          await act();
          await page.waitForFunction(() => { const n = document.querySelector("#fullContextRow input.compact-num"); return n && !n.dataset.before; });
        };
        assert(await row.getByText(w.full, { exact: true }).evaluate((b) => b.classList.contains("on")), "Full window to start");
        await drawnAgain(() => row.getByText(w.at, { exact: true }).click());
        assert.deepEqual(posts, [{ on: false, at: 272000 }]);
        assert.equal(await num.isHidden(), false);
        assert.equal(await num.inputValue(), "272k", "the 272K picked shows as picked");
        await drawnAgain(async () => { await num.fill(""); await num.press("Enter"); });
        assert.deepEqual(posts.at(-1), { on: false, at: 0 });
        assert.equal(await num.inputValue(), "");
        assert.equal(await num.getAttribute("placeholder"), "272k");
        await drawnAgain(async () => { await num.fill("272k"); await num.press("Enter"); });
        assert.deepEqual(posts.at(-1), { on: false, at: 272000 });
        assert.equal(await num.inputValue(), "272k");
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "no sideways scroll");
        assert.deepEqual(errors, []);
      });
    }
  }
}
