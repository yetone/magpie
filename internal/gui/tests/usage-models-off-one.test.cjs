// Run with Node's test runner and Playwright on the module path; see README.md.
// What a provider's accounts have left together keeps a window that one
// account alone still serves when the others have it too and serve none of
// its models (modelsOff; Axel Burks on Discord: five accounts, four set
// off a week's two models, and the week left the "All 5 accounts" strip).
// A window that one account has and the others don't have at all stays
// out: a Plus and a Pro account have no 5 hours in common. Every language,
// both engines; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const win = (name, used, more = {}) => ({ name, used, resetSecs: 3 * 3600, ...more });
const relay = (user, week, off) => ({ provider: "relay", name: "Relay", icon: "claude-color", user, plan: "Pro", windows: [win("5 hours", 10), win("Opus week", week, { modelsOff: off })] });
const QUOTAS = [
  relay("r1@x.y", 70, false), relay("r2@x.y", 20, true), relay("r3@x.y", 30, true), relay("r4@x.y", 40, true), relay("r5@x.y", 50, true),
  // only k1 has a 5 hours; k2 doesn't have one at all
  { provider: "kimi", name: "Kimi Code", icon: "kimi-color", user: "k1@x.y", plan: "Moderato", windows: [win("5 hours", 60), win("Weekly", 20)] },
  { provider: "kimi", name: "Kimi Code", icon: "kimi-color", user: "k2@x.y", plan: "Moderato", windows: [win("Weekly", 40)] },
];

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

const names = (p, scope) => p.locator(scope + " .quota-all-name").allTextContents();
const tips = (p, scope) => p.locator(scope + " .quota-all-w").evaluateAll((ws) => ws.map((w) => w.title));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a window one account still serves stays in its accounts' strip", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      const check = async (p, scope) => {
        const relayNames = await names(p, scope("relay"));
        assert.equal(relayNames.length, 2, "5 hours and the week r1 serves: " + relayNames);
        assert(relayNames.some((n) => n.includes("Opus week")), "the week r1 serves stays in: " + relayNames);
        const tip = (await tips(p, scope("relay"))).find((s) => s.includes("Opus week"));
        assert(tip.includes("70%"), "the week's figure is r1's alone: " + tip);
        if (lang === "en") {
          assert(tip.includes("One account's alone"), tip);
          assert(tip.includes("4 more serve none of its models: left out"), tip);
        }
        const kimiNames = await names(p, scope("kimi"));
        assert.equal(kimiNames.length, 1, "Kimi's strip has its Weekly alone: " + kimiNames);
        assert(!kimiNames.some((n) => n.includes("5")), "one account's own 5 hours stays out: " + kimiNames);
      };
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
        await check(p, (id) => `#subscriptionUsage > [data-provider="${id}"]`);
        // each account's card keeps only what it serves
        assert.equal(await p.locator('#subscriptionUsage > [data-provider="relay"] .quota-name', { hasText: "Opus week" }).count(), 1);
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
        await check(p, (id) => `#panelQuota .pq-group[data-provider="${id}"]`);
        assert.deepEqual(errors, []);
      });
    }
  });
}
