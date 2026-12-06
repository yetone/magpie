// Run with Node's test runner and Playwright on the module path; see README.md.
// A custom provider's editor draws its top-up rate field once keyrates.js
// has loaded (keyRateField). Closed with Escape before that, the field
// is drawn into nothing: the editor's draft is gone while the dialog
// folds away, and the late field read it ("Cannot read properties of null
// (reading 'topUpRate')", seen by provider-name-mask.test.cjs under load).
// keyrates.js is held here until Escape. Every language, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const NAME = "Relay";
const providers = () => ({ providers: [
  { id: "relay", name: NAME, icon: "generic", host: "relay.example.com", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "", agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
    models: [{ id: "gpt-5", name: "GPT-5", on: true }], key: { set: true, masked: "sk-T…7a2f" } },
], presets: [], excluded: [], gateway: { running: true, window: true } });

function serve(lang, held) {
  const settings = { theme: "light", lang, quotaLeft: false, currency: "usd" };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.pathname === "/keyrates.js") { held.asked(); await held.until; }
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"])) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}: a rate field loaded after its editor closed draws nothing`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        let release, asked;
        const held = { until: new Promise((r) => (release = r)), asked: null };
        const wasAsked = new Promise((r) => (held.asked = r));
        await page.route("**/*", serve(lang, held));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator("#providers .row .who", { hasText: NAME }).first().click();
        await page.waitForFunction(() => [...document.querySelectorAll("input")].some((i) => i.value === "https://relay.example.com/v1"));
        await wasAsked;
        // closed, and the module in while the editor folds away
        await page.keyboard.press("Escape");
        release();
        await page.waitForFunction(() => typeof window.topUpRateField === "function");
        await page.waitForFunction(() => ![...document.querySelectorAll("input")].some((i) => i.value === "https://relay.example.com/v1"));
        assert.deepEqual(errors, []);
        assert.equal(await page.locator(".rate-every, input[placeholder='0.07']").count(), 0);
      });
    }
  }
}
