// Run with Node's test runner and Playwright on the module path; see README.md.
// A window that counts some models only and that the other accounts don't
// report is unknown over the accounts together, never the figure of the
// ones that report it (ywxzm03 on X, #10123): WorkBuddy AI's eight
// accounts, two refused deepseek-v4.1-flash (the plugin's card, 100% used
// and no count), one with the ledger's estimate under its own name, five
// with no card. The "All 8 accounts" strip read "deepseek-v4.1-flash tokens
// 0% left" while one account had 99,952,114 of 100,000,000 left. The strip
// on Usage → Overview and in the tray panel says Unknown with no bar, and
// so does the provider's row in the Overview's table. Every language, both
// engines; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const FLASH = ["deepseek-v4.1-flash", "deepseek-v4.1-flash-sg"];
const later = new Date(Date.now() + 5 * 3600e3).toISOString();
const credits = { name: "Credits", used: 10 };
const refused = { name: "deepseek-v4.1-flash tokens", used: 100, display: "", resetsAt: later, period: 86400, forModels: FLASH };
const est = { name: "deepseek-v4.1-flash tokens (est.)", used: 0.05, amount: 47886, limit: 1e8, display: "47.9K / ~100M", resetsAt: later, period: 86400, aside: true, forModels: FLASH };
const wb = (user, windows) => ({ provider: "workbuddy-ai", name: "WorkBuddy AI", icon: "workbuddy-color", user, plan: "Free", windows, models: [...FLASH, "glm-5.1"] });
const QUOTAS = [
  wb("a@x.y", [credits, refused]), wb("b@x.y", [credits, refused]), wb("c@x.y", [credits, est]),
  ...["d", "e", "f", "g", "h"].map((u) => wb(u + "@x.y", [credits])),
];
const UNKNOWN = { en: "Unknown", zh: "未知", "zh-TW": "未知", ja: "不明", de: "Unbekannt" };

function server(lang) {
  const settings = { lang, theme: "light", tray: "panel", currency: "usd", usageOrder: [], panelUsageHidden: [], usageCardsHidden: [], usageWindowsHidden: [] };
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

// the strip's rows: name, figure, whether it has a bar, and its tooltip
const strip = (p, scope) => p.locator(scope + " .quota-all-w").evaluateAll((ws) => ws.map((w) => ({
  name: w.querySelector(".quota-all-name").textContent,
  n: w.querySelector(".quota-all-n").textContent,
  bar: !!w.querySelector(".quota-all-bar"),
  title: w.title,
})));
function unknownRow(rows, lang) {
  const flash = rows.filter((r) => r.name.startsWith("deepseek-v4.1-flash"));
  assert.equal(flash.length, 1, JSON.stringify(rows));
  assert.equal(flash[0].n, UNKNOWN[lang], "not 0% left, not 100% used");
  assert.equal(flash[0].bar, false);
  assert.match(flash[0].title, /6/, "the tooltip counts the six that don't report it");
  assert.ok(rows.some((r) => r.bar), "the windows every account reports still have their bar");
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a window the other accounts don't report is unknown together", async (t) => {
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
        await p.route("**/*", server(lang));
        await p.goto("http://magpie.test/?view=usage");
        await p.waitForSelector("#subscriptionUsage .quota-all .quota-all-w", { timeout: 20000 });
        unknownRow(await strip(p, "#subscriptionUsage .quota-all"), lang);
        // the table's row of the provider's accounts
        await p.evaluate(() => localStorage.setItem("magpie.quotaView", '"table"'));
        await p.reload();
        await p.waitForSelector("#subscriptionUsage .qt tr.qt-group", { timeout: 20000 });
        const cells = await p.locator('#subscriptionUsage .qt tr.qt-group[data-provider="workbuddy-ai"] td.qt-w').evaluateAll((cs) => cs.map((c) => [c.textContent, c.querySelector(".qt-win")?.title || "", !!c.querySelector(".quota-track")]));
        const day = cells.find(([text]) => text === UNKNOWN[lang]);
        assert.ok(day, JSON.stringify(cells));
        assert.equal(day[2], false, "no bar");
        // the estimate is in the column too: five have nothing there
        assert.match(day[1], /5/);
        assert.ok(cells.some(([text]) => text === "10%"), "Credits' mean still says it");
        assert.deepEqual(errors, []);
      });
      await t.test(lang + " tray panel", async () => {
        const errors = [];
        const ctx = await browser.newContext({ viewport: { width: 360, height: 800 }, reducedMotion: "reduce" });
        t.after(() => ctx.close());
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.panelTab", "usage"); } catch {} });
        const p = await ctx.newPage();
        p.setDefaultTimeout(5000);
        p.setDefaultNavigationTimeout(60000);
        p.on("pageerror", (e) => errors.push(e.message));
        await p.route("**/*", server(lang));
        await p.goto("http://magpie.test/?mode=panel");
        await p.waitForSelector("#panelQuota .pq-all .quota-all-w", { timeout: 20000 });
        unknownRow(await strip(p, "#panelQuota .pq-all"), lang);
        assert.deepEqual(errors, []);
      });
    }
  });
}
