// Run with Node's test runner and Playwright on the module path; see README.md.
// An account turned off or paused in its provider's list (off, set by
// provider.WithAccountsOff) is not one left to spend. 蛋仔 on Discord: a
// ChatGPT Plus account in use and three Free ones turned off, and the tray
// panel's Usage tab listed all four and headed them "All 4 accounts ·
// 30 days · free". The tray panel leaves the off ones out; the Usage page
// still lists them, as the provider's list does, but its strip sums only
// the accounts in use and says so, as does its table's row of the
// provider's accounts. Every language, both engines, narrow
// widths; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const win = (name, used) => ({ name, used, resetSecs: 3 * 3600 });
const gpt = (user, plan, windows, off) => ({ provider: "codex", name: "ChatGPT", icon: "openai", user, plan, windows, ...(off ? { off: true } : {}) });
const plus = (user, w5, w7) => gpt(user, "plus", [win("5 hours", w5), win("7 days", w7)]);
const free = (user) => gpt(user, "free", [win("30 days", 37)], true);
// the reporter's case: one Plus in use, three Free turned off
const REPORTED = [plus("55@x.y", 10, 20), free("f1@x.y"), free("f2@x.y"), free("f3@x.y")];
// two in use: the strip is of those two, 5 hours and 7 days at their mean
const TWO = [plus("p1@x.y", 10, 20), plus("p2@x.y", 30, 40), free("f1@x.y")];
const IN_USE = { en: "2 accounts in use", zh: "使用中的 2 个账号", "zh-TW": "使用中的 2 個帳號", ja: "使用中の 2 アカウント", de: "2 Konten in Gebrauch" };

function server(lang, quotas) {
  const settings = { lang, theme: "light", tray: "panel", currency: "usd", usageOrder: [], panelUsageHidden: [], usageCardsHidden: [], usageWindowsHidden: [], usageQuotaView: "cards" };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], clients: [], profiles: [], settings, fx: { rate: 7.2, at: new Date().toISOString() } });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/usage/quotas") return json(quotas);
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

async function open(browser, t, lang, quotas, width, url, panel) {
  const errors = [];
  const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
  t.after(() => ctx.close());
  if (panel) await ctx.addInitScript(() => { try { localStorage.setItem("magpie.panelTab", "usage"); } catch {} });
  const p = await ctx.newPage();
  p.setDefaultTimeout(5000);
  p.setDefaultNavigationTimeout(60000);
  p.on("pageerror", (e) => errors.push(e.message));
  await p.route("**/*", server(lang, quotas));
  await p.goto("http://magpie.test/" + url);
  return { p, errors };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": accounts turned off are none of what is left", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(lang + " tray panel, the reported case", async () => {
        const { p, errors } = await open(browser, t, lang, REPORTED, 320, "?mode=panel", true);
        await p.waitForSelector('#panelQuota .pq-group[data-provider="codex"] .pq-card', { timeout: 20000 });
        const g = p.locator('#panelQuota .pq-group[data-provider="codex"]');
        assert.equal(await g.locator(".pq-card").count(), 1, "only the Plus account's card");
        assert.equal(await g.locator(".pq-all").count(), 0, "no strip over one account");
        assert.equal(await g.locator(".pq-count").count(), 0, "no count of four");
        assert(!/4/.test(await g.locator(".pq-gh").innerText()), "no count of four");
        assert.equal(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "no sideways scroll");
        assert.deepEqual(errors, []);
      });
      await t.test(lang + " tray panel, two in use", async () => {
        const { p, errors } = await open(browser, t, lang, TWO, 320, "?mode=panel", true);
        await p.waitForSelector('#panelQuota .pq-group[data-provider="codex"] .pq-all', { timeout: 20000 });
        const g = '#panelQuota .pq-group[data-provider="codex"]';
        assert.deepEqual(await bars(p, g), ["20%", "30%"]);
        // the panel doesn't list the one off, so its strip is of all it lists
        const head = (await p.locator(g + " .quota-all-head").innerText()).trim();
        assert(head.includes("2") && head !== IN_USE[lang], head);
        assert(!(await p.locator(g).innerText()).includes("f1@x.y"), "the Free account isn't listed");
        assert.deepEqual(errors, []);
      });
      for (const width of [1200, 560]) {
        await t.test(lang + " Usage page at " + width, async () => {
          const { p, errors } = await open(browser, t, lang, TWO, width, "?view=usage", false);
          const card = '#subscriptionUsage > [data-provider="codex"]';
          await p.waitForSelector(card + " .quota-all", { timeout: 20000 });
          assert.deepEqual(await bars(p, card), ["20%", "30%"], "the strip leaves the Free account's 30 days out");
          assert.equal((await p.locator(card + " .quota-all-head").innerText()).trim(), IN_USE[lang]);
          assert.match(await p.locator(card + " .quota-all-head").getAttribute("title"), /1/);
          // the table's row of the provider's accounts: the mean of those in use
          await p.evaluate(() => localStorage.setItem("magpie.quotaView", '"table"'));
          await p.reload();
          await p.waitForSelector('#subscriptionUsage .qt tr.qt-group[data-provider="codex"]', { timeout: 20000 });
          const mean = (await p.locator('#subscriptionUsage .qt tr.qt-group[data-provider="codex"] td.qt-w').allTextContents()).filter(Boolean).sort();
          assert.deepEqual(mean, ["20%", "30%"], "no Free account's 30 days in the mean");
          assert.deepEqual(errors, []);
        });
      }
      await t.test(lang + " Usage page, the reported case", async () => {
        const { p, errors } = await open(browser, t, lang, REPORTED, 1200, "?view=usage", false);
        const card = '#subscriptionUsage > [data-provider="codex"]';
        await p.waitForSelector(card, { timeout: 20000 });
        await p.waitForFunction(() => document.querySelector("#subscriptionUsage").textContent.length > 0);
        assert.equal(await p.locator(card + " .quota-all").count(), 0, "no strip over one account in use");
        assert.deepEqual(errors, []);
      });
    }
  });
}
