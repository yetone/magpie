// Run with Node's test runner and Playwright on the module path; see README.md.
// What a provider's accounts have left together leaves out each window an
// account was set not to serve (modelsOff; Axel Burks on Discord: don't
// count an unchecked model in the sum over several accounts): the "All N
// accounts" strip on Usage → Overview and in the tray panel (mergeQuotas),
// and a provider's row in the Overview's table (the accounts' mean). One
// Antigravity account has its Claude & GPT pool off, one Kimi account its
// weekly window; every figure is the mean of the accounts that count it.
// Every language, both engines; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const win = (name, used, more = {}) => ({ name, used, resetSecs: 3 * 3600, ...more });
const agy = (user, gemini, cg5, cg7, off) => ({ provider: "antigravity", name: "Antigravity", icon: "antigravity-color", user, plan: "Pro", windows: [win("5 hours", gemini, { pool: "Gemini" }), win("5 hours", cg5, { pool: "Claude & GPT", modelsOff: off }), win("7 days", cg7, { pool: "Claude & GPT", modelsOff: off })] });
const kimi = (user, week, off) => ({ provider: "kimi", name: "Kimi Code", icon: "kimi-color", user, plan: "Moderato", windows: [win("5 hours", 10), win("Weekly", week, { modelsOff: off })] });
const QUOTAS = [
  // counted, Claude & GPT's 5 hours would be 46.7% used and its 7 days 36.7%
  agy("a1@x.y", 10, 80, 70, true), agy("a2@x.y", 30, 20, 10), agy("a3@x.y", 50, 40, 30),
  // counted, the week would be 56.7% used
  kimi("k1@x.y", 90, true), kimi("k2@x.y", 30), kimi("k3@x.y", 50),
];
// each strip's bars, used (the settings don't ask for left), lowest first
const AGY = ["20%", "30%", "30%"], KIMI = ["10%", "40%"];

function server(lang, view) {
  const settings = { lang, theme: "light", tray: "panel", currency: "usd", usageOrder: [], panelUsageHidden: [], usageCardsHidden: [], usageWindowsHidden: [], usageQuotaView: view };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], clients: [], profiles: [], settings, fx: { rate: 7.2, at: new Date().toISOString() } });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/usage/quotas") return json(QUOTAS);
    if (url.pathname === "/api/usage") return json({ calls: 0, errors: 0, input: 0, output: 0, reasoning: 0, cache_read: 0, cache_write: 0, unpriced: 0, cost: 0, bucket: "day", series: [], agents: [], models: [], days: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], models: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const bars = (p, scope) => p.locator(scope + " .quota-all-bar i").evaluateAll((is) => is.map((i) => i.style.width).sort((a, b) => parseFloat(a) - parseFloat(b)));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": accounts' windows together leave out the ones an account doesn't serve", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(lang + " Overview", async () => {
        const errors = [];
        const ctx = await browser.newContext({ viewport: { width: 1200, height: 800 }, reducedMotion: "reduce" });
        t.after(() => ctx.close());
        const p = await ctx.newPage();
        p.setDefaultTimeout(5000);
        p.setDefaultNavigationTimeout(60000);
        p.on("pageerror", (e) => errors.push(e.message));
        await p.route("**/*", server(lang, "cards"));
        await p.goto("http://magpie.test/?view=usage");
        await p.waitForFunction(() => document.querySelectorAll("#subscriptionUsage .quota-all").length === 2, null, { timeout: 20000 });
        assert.deepEqual(await bars(p, '#subscriptionUsage > [data-provider="antigravity"]'), AGY);
        assert.deepEqual(await bars(p, '#subscriptionUsage > [data-provider="kimi"]'), KIMI);
        // the table's row of a provider's accounts: each column their mean
        await p.evaluate(() => localStorage.setItem("magpie.quotaView", '"table"'));
        await p.reload();
        await p.waitForSelector("#subscriptionUsage .qt tr.qt-group", { timeout: 20000 });
        const mean = (id) => p.locator(`#subscriptionUsage .qt tr.qt-group[data-provider="${id}"] td.qt-w`).allTextContents();
        assert.deepEqual(await mean("antigravity"), ["30%", "20%"], "5 hours, 7 days");
        assert.deepEqual(await mean("kimi"), ["10%", "40%"], "5 hours, Weekly");
        assert.deepEqual(errors, []);
      });
      await t.test(lang + " tray panel", async () => {
        const errors = [];
        const ctx = await browser.newContext({ viewport: { width: 440, height: 800 }, reducedMotion: "reduce" });
        t.after(() => ctx.close());
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.panelTab", "usage"); } catch {} });
        const p = await ctx.newPage();
        p.setDefaultTimeout(5000);
        p.setDefaultNavigationTimeout(60000);
        p.on("pageerror", (e) => errors.push(e.message));
        await p.route("**/*", server(lang, "cards"));
        await p.goto("http://magpie.test/?mode=panel");
        await p.waitForFunction(() => document.querySelectorAll("#panelQuota .pq-all").length === 2, null, { timeout: 20000 });
        assert.deepEqual(await bars(p, '#panelQuota .pq-group[data-provider="antigravity"]'), AGY);
        assert.deepEqual(await bars(p, '#panelQuota .pq-group[data-provider="kimi"]'), KIMI);
        assert.deepEqual(errors, []);
      });
    }
  });
}
