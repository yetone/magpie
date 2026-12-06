// Run with Node's test runner and Playwright on the module path; see README.md.
// #7727: since 2026-12-01 Mistral counts a Vibe key toward the plan's Vibe
// month only when it is used through Mistral's own Vibe, so magpie's own
// requests with the key count toward the organization's API month. A Vibe
// key's card shows that month beside the Vibe month, and a text row that
// says where magpie's requests go (mistral_plan.go), in the reader's
// language and whole: neither its name nor its words cut off, at 360 and
// 1000px, both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const reset = new Date(Date.now() + 20 * 24 * 3600e3).toISOString();
const row = { name: "Requests from magpie", used: 0, text: true, aside: true, display: "Count toward API · Month from 12-01" };
const quotas = [{
  provider: "mistral", name: "Mistral", icon: "mistral-color", plan: "Pro", user: "vibe-key",
  windows: [
    { name: "Month", used: 42.5, amount: 127.5, limit: 300, unit: "EUR", resetsAt: reset },
    { name: "API · Month", used: 3, amount: 1.5, limit: 50, unit: "EUR", resetsAt: reset, aside: true },
    row,
  ],
}];
function serve(lang) {
  const settings = { lang, theme: "light", currency: "usd", chineseUnits: false };
  const state = { agents: [], profiles: [], settings };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/gateway/trace") return url.searchParams.get("wait") ? new Promise(() => {}) : json({ mine: true, now: new Date().toISOString(), seq: 0, totals: {}, routes: [] });
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

const words = {
  en: { name: "Requests from magpie", says: "Count toward API · Month from 12-01", api: "API · Month" },
  zh: { name: "magpie 发出的请求", says: "12-01 起计入 API · 本月", api: "API · 本月" },
  "zh-TW": { name: "magpie 發出的請求", says: "12-01 起計入 API · 本月", api: "API · 本月" },
  ja: { name: "magpie からのリクエスト", says: "12-01 から API · 今月に計上", api: "API · 今月" },
  de: { name: "Anfragen von magpie", says: "Zählen ab 12-01 zu API · Monat", api: "API · Monat" },
};

for (const [name, engine] of [["webkit", webkit], ["chromium", chromium]]) {
  test(`${name}: a Mistral Vibe key's card shows the API month and says magpie's requests count toward it, in every language, at 360 and 1000px`, async () => {
    const browser = await engine.launch();
    try {
      for (const [lang, w] of Object.entries(words)) {
        for (const width of [360, 1000]) {
          const page = await (await browser.newContext({ viewport: { width, height: 1200 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang));
          await page.goto("http://magpie.test/?view=usage");
          await page.locator(".subscription-card .quota").first().waitFor();
          await page.waitForFunction((n) => document.body.textContent.includes(n), w.name);
          const got = await page.evaluate(() => ({
            rows: [...document.querySelectorAll(".subscription-card .quota")].map((q) => ({
              text: q.textContent.replace(/\s+/g, " ").trim(),
              // a label wider than its row is cut off with nothing saying so
              cut: [...q.querySelectorAll("span")].some((s) => s.scrollWidth > s.clientWidth + 1 || s.getBoundingClientRect().right > q.getBoundingClientRect().right + 1),
            })),
            pageScroll: document.documentElement.scrollWidth > document.documentElement.clientWidth + 1,
          }));
          const at = `${lang} ${width}px`;
          const said = got.rows.filter((r) => r.text.includes(w.name) && r.text.includes(w.says));
          assert.equal(said.length, 1, `${at}: rows ${JSON.stringify(got.rows)}`);
          assert.ok(!/\d%/.test(said[0].text), `${at}: the row read as a share ${said[0].text}`);
          assert.equal(said[0].cut, false, `${at}: the row is cut off ${said[0].text}`);
          assert.ok(got.rows.some((r) => r.text.includes(w.api) && /\b3\s?%|1[.,]5/.test(r.text)), `${at}: the API month ${JSON.stringify(got.rows)}`);
          assert.ok(got.rows.some((r) => /42[.,]5\s?%|127[.,]5/.test(r.text)), `${at}: the Vibe month ${JSON.stringify(got.rows)}`);
          assert.equal(got.pageScroll, false, `${at}: the page scrolls sideways`);
          assert.deepEqual(errors, [], at);
          await page.close();
        }
      }
    } finally { await browser.close(); }
  });
}
