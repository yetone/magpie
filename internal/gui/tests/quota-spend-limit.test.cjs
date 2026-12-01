// Run with Node's test runner and Playwright on the module path; see README.md.
// #8431 (0xcb198609 on X): a ChatGPT workspace seat (ent26) with no 5-hour
// or weekly window is held to the spend limit its workspace set it. Its
// Usage card shows that limit as its window, by name in every language,
// with the amount used of the limit in its unit beside the share, and the
// amount left when the share says left. No backend; the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const resets = new Date(Date.now() + 20 * 86400e3).toISOString();
const quotas = [
  { provider: "codex", name: "Codex", icon: "openai", plan: "ent26", user: "seat@example.com", windows: [{ name: "Spending limit", used: 12.34, amount: 12.34, limit: 100, unit: "USD", resetsAt: resets }] },
];

function serve(lang, left) {
  const settings = { lang, theme: "light", quotaLeft: left, currency: "usd" };
  const state = { agents: [], profiles: [], settings };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

const names = { en: "Spending limit", zh: "消费限额", "zh-TW": "消費限額", ja: "利用上限額", de: "Ausgabenlimit" };
const squash = (s) => s.replace(/\s+/g, " ").trim();

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(names)) {
    for (const left of [false, true]) {
      test(`${engine} ${lang}: an ent26 seat's spend limit ${left ? "left" : "used"} on its card`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        let page;
        t.after(async () => {
          if (process.env.ARTIFACT_DIR && page) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${left ? "left" : "used"}-spend-limit.png`) });
          }
          await browser.close();
        });
        page = await (await browser.newContext({ viewport: { width: 1100, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, left));

        await page.goto("http://magpie.test/?view=usage");
        const card = page.locator(".subscription-card", { hasText: "Codex" });
        const quota = card.locator(".quota").first();
        await quota.locator(".quota-n").waitFor();
        assert.equal(squash(await quota.locator(".quota-name").textContent()), names[lang]);
        const n = squash(await quota.locator(".quota-n").textContent());
        const count = left ? "87.66 / 100 USD" : "12.34 / 100 USD";
        assert.ok(n.startsWith(count + " · "), `${n}: want ${count} beside the share`);
        assert.ok(n.includes(left ? "87.7" : "12.3"), `${n}: the share`);
        assert.equal(await quota.locator(".quota-track i").evaluate((i) => i.style.width), left ? "88%" : "12%");
        assert.deepEqual(errors, []);
      });
    }
  }
}
