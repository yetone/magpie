// Run with Node's test runner and Playwright on the module path; see README.md.
// A window that counts some models only is, over the accounts together,
// the figure of the accounts that report it, and the hover says how many
// have no data for it (ywxzm03 on X, #10123): WorkBuddy AI's eight
// accounts, two refused deepseek-v4.1-flash (the plugin's card, 100% used
// and no count), one with the ledger's estimate under its own name, five
// with no card. 88c5c9f317 made the "All 8 accounts" strip say Unknown
// there, as it had read "0% left" while one account had 99,952,114 of
// 100,000,000 left; the reporter asked for the figure, as each account has
// one. The two cards are one day of the same models: the strip on Usage →
// Overview and in the tray panel says one row, the mean of the three
// (66.7% used), with a bar, the five left out and said on hover; the
// provider's row in the Overview's table says the column's mean, and its
// hover the five. Every language, both engines; the API is faked.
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
const NO_DATA = { en: "5 more have no data for it", zh: "另有 5 个账号没有这项数据", "zh-TW": "另有 5 個帳號沒有這項資料", ja: "ほかに 5 アカウントはこの項目のデータがなく", de: "5 weitere haben dazu keine Daten" };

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
function dayRow(rows, lang) {
  const flash = rows.filter((r) => r.name.startsWith("deepseek-v4.1-flash"));
  assert.equal(flash.length, 1, JSON.stringify(rows));
  // the mean of 100, 100 and 0.05: 66.7% used, 33.3% left
  assert.match(flash[0].n, /66[.,]7|33[.,]3/, "the figure of the three that report it, not 0% left nor Unknown");
  assert.equal(flash[0].bar, true);
  assert.ok(flash[0].title.includes(NO_DATA[lang]), `the tooltip counts the five with no data for it: ${flash[0].title}`);
  assert.ok(rows.every((r) => r.bar), "every row has its bar");
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a window some accounts have no data for is the figure of the others, and says how many", async (t) => {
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
        dayRow(await strip(p, "#subscriptionUsage .quota-all"), lang);
        // the table's row of the provider's accounts
        await p.evaluate(() => localStorage.setItem("magpie.quotaView", '"table"'));
        await p.reload();
        await p.waitForSelector("#subscriptionUsage .qt tr.qt-group", { timeout: 20000 });
        const cells = await p.locator('#subscriptionUsage .qt tr.qt-group[data-provider="workbuddy-ai"] td.qt-w').evaluateAll((cs) => cs.map((c) => [c.textContent, c.querySelector(".qt-win")?.title || "", !!c.querySelector(".quota-track")]));
        // the day's column: the estimate is in it too, so the mean is of
        // the three and five have nothing there
        const day = cells.find(([, title]) => title);
        assert.ok(day, JSON.stringify(cells));
        assert.match(day[0], /^(67|33)%$/, JSON.stringify(cells));
        assert.equal(day[2], true, "a bar");
        assert.ok(day[1].includes(NO_DATA[lang]), day[1]);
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
        dayRow(await strip(p, "#panelQuota .pq-all"), lang);
        assert.deepEqual(errors, []);
      });
    }
  });
}
