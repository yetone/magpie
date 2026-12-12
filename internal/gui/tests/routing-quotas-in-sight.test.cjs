// Run with Node's test runner and Playwright on the module path; see README.md.
// Routing's allowances stay current while it is in sight (JNDliuliuM on X:
// 路由界面的额度显示都不是实时的，还得手动去供应商里点击让它刷新). The page
// read them on the way in and never again, so an account's windows stood
// as first read until a card was refreshed by hand on Providers. Now,
// while Routing (or Providers, whose balances are the same readings) is in
// sight, the allowances are read again a minute after the last read went
// out, and at once when the window comes back after that; out of sight, or
// on a page that shows none, nothing is read. Every read is unasked, so
// the backend's caches and #1518's "only when I ask" decide whether a
// vendor is asked. A clock stands in for time, so nothing waits on a
// duration; the API is faked. Chromium and WebKit, every language, at a
// window's width and at 420px. MAGPIE_ASSETS selects older assets to see
// it fail; BROWSER, LANGS and WIDTHS narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const acct = { id: "claude", provider: "claude", name: "Claude", who: "work@example.com", kind: "account", agent: "claude", model: "claude-opus-5", known: true, used: 40, plan: "Max" };
const route = {
  id: 7, seq: 7, time: iso(now - 2000), agent: "claude", model: acct.model, provider: acct.provider, done: true, status: 200, ms: 900, tokens: 1500,
  order: [acct], tries: [{ id: acct.id, model: acct.model, start: iso(now - 2000), done: true, ms: 800, status: 200 }],
};

function serve(lang, vendor) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft: false } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 7, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route] });
    }
    if (url.pathname === "/api/usage/quotas") {
      vendor.reads.push(url.search ? "asked" : "unasked");
      return json([{ provider: "claude", name: "Claude", kind: "subscription", user: "work@example.com", plan: "Max",
        windows: [{ name: "5 hours", used: vendor.used, resetsAt: "2030-01-01T00:00:00Z" }] }]);
    }
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

// what an account's windows say in its tooltip on Routing (winsOf)
const words = {
  en: (n) => `5 hours ${n}% used`,
  zh: (n) => `5 小时 已用 ${n}%`,
  "zh-TW": (n) => `5 小時 已用 ${n}%`,
  ja: (n) => `5 時間 使用済み ${n}%`,
  de: (n) => `5 Stunden ${n}% verbraucht`,
};
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words);
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Routing's allowances are read again while it is in sight, and only then`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) {
      for (const width of widths) {
        await t.test(`${lang} at ${width}px`, async () => {
          const ctx = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
          try {
            const page = await ctx.newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [], vendor = { reads: [], used: 40 };
            page.on("pageerror", (e) => errors.push(e.message));
            await page.clock.install();
            await page.route("**/*", serve(lang, vendor));
            await page.goto("http://magpie.test/?view=routing");
            const shows = (n) => page.waitForFunction((want) => !quotasLoading && [...document.querySelectorAll(".rt-act")].some((e) => e.textContent.includes("work@example.com") && (e.querySelector(".wq")?.title || "").includes(want)), words[lang](n));
            const settle = () => page.waitForFunction(() => !quotasLoading);
            const pass = async (ms) => { await page.clock.fastForward(ms); await settle(); };
            await shows(40);
            const first = vendor.reads.length;
            assert.ok(first >= 1, "opening Routing reads the allowances");

            // within a minute of the last read nothing is read again
            vendor.used = 70;
            await pass(30e3);
            assert.equal(vendor.reads.length, first, `read again within the minute: ${vendor.reads}`);
            // past it, the page left alone shows the new reading
            await pass(31e3);
            await shows(70);
            assert.equal(vendor.reads.length, first + 1, `one read past the minute: ${vendor.reads}`);
            // and again a minute after that
            vendor.used = 75;
            await pass(61e3);
            await shows(75);

            // out of sight: nothing for minutes
            vendor.used = 55;
            await page.evaluate(() => window.magpieWindowVisibility(false));
            let n = vendor.reads.length;
            for (let i = 0; i < 4; i++) await pass(61e3);
            assert.equal(vendor.reads.length, n, `read while out of sight: ${vendor.reads}`);
            // back in sight past the minute: read at once
            await page.evaluate(() => window.magpieWindowVisibility(true));
            await shows(55);
            assert.equal(vendor.reads.length, n + 1, `one read as the window came back: ${vendor.reads}`);
            // back again within the minute: nothing more
            await page.evaluate(() => { window.magpieWindowVisibility(false); window.magpieWindowVisibility(true); });
            await settle();
            assert.equal(vendor.reads.length, n + 1, `read again within the minute of coming back: ${vendor.reads}`);

            // another page that shows no allowances reads none
            await page.evaluate(() => show("agents"));
            n = vendor.reads.length;
            for (let i = 0; i < 3; i++) await pass(61e3);
            assert.equal(vendor.reads.length, n, `Agents read the allowances: ${vendor.reads}`);
            // Providers, whose balances are these readings, reads as Routing does
            await page.evaluate(() => show("providers"));
            await settle();
            assert.equal(vendor.reads.length, n + 1, `Providers opened past the minute reads: ${vendor.reads}`);
            await pass(61e3);
            assert.equal(vendor.reads.length, n + 2, `Providers in sight reads again: ${vendor.reads}`);

            // never an asked read: the vendors are asked only as the backend's
            // caches and the user's Allowance reads let them
            assert.deepEqual(vendor.reads.filter((r) => r !== "unasked"), [], `asked by itself: ${vendor.reads}`);
            assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), "the page fits");
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }
  });
}
