// Run with Node's test runner and Playwright on the module path; see README.md.
// An AiHubMix key with no limit (#7434, GoodbyeAntwerpBlue): readAiHubMix
// answers it with an error, not an amount, and the Usage card says to add
// the account's management key, where AiHubMix keeps it now (Developer →
// Management Key), in every language. No backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
// readAiHubMix's words, as balance.go has them
const REASON = "this key has no limit: add the account's management key (AiHubMix → Developer → Management Key) in this provider's settings to see the account's balance, or give the API key a limit in AiHubMix's console";

const quotas = [{ provider: "aihubmix", name: "AiHubMix", icon: "aihubmix", error: REASON, windows: [] }];

function serve(lang) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd" };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (body) => route.fulfill({ json: body });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// the words of each language name the management key, not an access token
const words = {
  en: /management key/,
  zh: /管理密钥/,
  "zh-TW": /管理金鑰/,
  ja: /管理キー/,
  de: /Verwaltungsschlüssel/,
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, said] of Object.entries(words)) {
    for (const width of [900, 420]) {
      test(`${engine} ${lang} ${width}px: an AiHubMix key with no limit asks for the management key`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const errors = [];
        const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=usage");

        const card = page.locator(".subscription-card", { hasText: "AiHubMix" });
        const err = card.locator(".subscription-error");
        await err.waitFor();
        assert.match((await err.textContent()).trim(), said);
        assert.equal(await card.locator(".quota-balance").count(), 0, "no amount for a key with no limit");
        const box = await err.boundingBox();
        assert.ok(box.x + box.width <= width, "the words fit the page");
        assert.deepEqual(errors, []);
      });
    }
  }
}
