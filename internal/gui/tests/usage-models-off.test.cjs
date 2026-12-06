// Run with Node's test runner and Playwright on the module path; see README.md.
// A quota window that counts only models its account was set not to serve
// (modelsOff, provider.WithModelsOff; Axel Burks on Discord) is left out
// of Usage → Overview, its cards and its table, and of the tray panel's
// Allowances tab; a card left with no row and no balance goes with it.
// The rest of the card stays. Every language, both engines; the API is
// faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const win = (name, used, more = {}) => ({ name, used, resetSecs: 3 * 3600, ...more });
const QUOTAS = [
  { provider: "claude", name: "Claude Code", icon: "claude-color", user: "a@b.c", plan: "max", windows: [win("5 hours", 20), win("7 days", 30), win("7 days Opus", 90, { modelsOff: true })] },
  { provider: "antigravity", name: "Antigravity", icon: "antigravity-color", plan: "Pro", windows: [win("5 hours", 10, { pool: "Gemini" }), win("5 hours", 60, { pool: "Claude & GPT", modelsOff: true }), win("7 days", 70, { pool: "Claude & GPT", modelsOff: true })] },
  // every window off, no balance: the card goes
  { provider: "kimi", name: "Kimi Code", icon: "kimi-color", windows: [win("Weekly", 40, { modelsOff: true })] },
  { provider: "codex", name: "Codex", icon: "codex-color", user: "x@y.z", windows: [win("5 hours", 8)] },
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

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": windows of models an account doesn't serve are left out of the Overview and the panel", async (t) => {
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
        await p.locator("#subscriptionUsage .subscription-card").first().waitFor({ timeout: 20000 });
        const card = (id) => p.locator(`#subscriptionUsage > [data-provider="${id}"]`);
        const rows = (id) => card(id).locator(".quota-name").allTextContents();
        await p.waitForFunction(() => document.querySelectorAll('#subscriptionUsage > [data-provider="codex"] .quota').length === 1);
        const claude = await rows("claude");
        assert.equal(claude.length, 2, "Claude keeps 5 hours and 7 days: " + claude);
        assert(!claude.some((n) => n.includes("Opus")), "the Opus window is left out: " + claude);
        const agy = await rows("antigravity");
        assert.equal(agy.length, 1, "Antigravity keeps its Gemini pool alone: " + agy);
        assert(agy[0].startsWith("Gemini"), agy[0]);
        assert.equal(await card("kimi").count(), 0, "a card with every window off goes");
        assert.equal(await card("codex").locator(".quota").count(), 1);
        // nothing calls them hidden: the user hid nothing
        assert.equal(await p.locator("#quotaHid").isHidden(), true);
        // the table, too
        await p.evaluate(() => localStorage.setItem("magpie.quotaView", '"table"'));
        await p.reload();
        await p.waitForSelector("#subscriptionUsage .qt tbody tr", { timeout: 20000 });
        const table = (await p.locator("#subscriptionUsage .qt").innerText()).replace(/\s+/g, " ");
        assert(table.includes("Claude Code") && table.includes("Codex"), table);
        assert(!table.includes("Kimi"), "the card with every window off is left out of the table: " + table);
        assert(!table.includes("Opus") && !table.includes("Claude & GPT"), "the windows off are left out of the table: " + table);
        assert.deepEqual(errors, []);
      });
      await t.test(lang + " tray panel", async () => {
        const errors = [];
        const ctx = await browser.newContext({ viewport: { width: 440, height: 600 }, reducedMotion: "reduce" });
        t.after(() => ctx.close());
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.panelTab", "usage"); } catch {} });
        const p = await ctx.newPage();
        p.setDefaultTimeout(5000);
        p.setDefaultNavigationTimeout(60000);
        p.on("pageerror", (e) => errors.push(e.message));
        await p.route("**/*", server(lang, "cards"));
        await p.goto("http://magpie.test/?mode=panel");
        await p.waitForFunction(() => document.querySelectorAll("#panelQuota .pq-card").length >= 2);
        const cards = await p.evaluate(() => [...document.querySelectorAll("#panelQuota .pq-card")].map((c) => c.dataset.card));
        assert(!cards.some((c) => c.startsWith("kimi")), "the card with every window off is left out: " + cards);
        assert(cards.includes("claude|a@b.c") && cards.includes("codex|x@y.z"), String(cards));
        assert.equal(await p.locator('#panelQuota .pq-card[data-card="claude|a@b.c"] .pq-ring').count(), 2, "Claude's Opus window is left out");
        assert.deepEqual(errors, []);
      });
    }
  });
}
