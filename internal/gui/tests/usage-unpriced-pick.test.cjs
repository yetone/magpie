// Run with Node's test runner and Playwright on the module path; see README.md.
// oTcqqywFcEVlCqT on X: the Sessions tab's cost said "31 models unpriced",
// and the only way to price one was a right-click on a Models bar, for the
// six bars shown. The note under the cost, and the one beside the page's
// sum, are now a way to price them: a click lists the models it couldn't
// price, most tokens first, each id once (the same model from two
// providers is priced from any provider, by its bare id), a search box
// when there are many, and a pick opens that model's Set price… sheet.
// With one model the click opens its sheet at once; on the Overview the
// sum's note lists the models whose calls weren't priced, each by its own
// id, a namespace in it kept (#9116). Narrow window,
// both engines, every language; no backend, the API is faked, and
// MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));

const G = (id, name, tokens, extra) => ({ id, name, icon: "generic", calls: 10, input: tokens - 100, output: 100, cache_read: 0, cache_write: 0, cost: 0, ...extra });
const usage = {
  calls: 30, errors: 0, input: 1499700, output: 300, reasoning: 0, cache_read: 0, cache_write: 0, unpriced: 10, cost: 1.5, bucket: "day",
  series: [], path: "~/.config/magpie/usage.jsonl", agents: [G("pi", "Pi", 1500000)],
  models: [
    G("relay/sol-7", "sol-7", 900000, { provider: "relay", model: "sol-7", cost: 1.5 }),
    G("relay/agent-only-9", "agent-only-9", 300000, { provider: "relay", model: "agent-only-9", unpriced: 10 }),
    G("relay/auto", "auto → sol-7", 300000, { provider: "relay", model: "sol-7", asked: "auto", cost: 0.5 }),
  ],
};
const today = new Date();
const iso = (d) => [d.getFullYear(), d.getMonth() + 1, d.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
const U = (model, input, priced) => ({ agent: "claude", cwd: "/work/a", model, input, output: 1000, cache_read: 0, cache_write: 0, cost: priced ? 1 : 0, priced });
// eleven unpriced: ten ids, agent-only-9 from two providers the most
const unpricedIds = ["m-01", "m-02", "m-03", "m-04", "m-05", "m-06", "m-07", "m-08", "m-09"];
const days = [{
  date: iso(today), active: [],
  usage: [U("sol-7", 900000, true), U("relay/agent-only-9", 300000, false), U("other/agent-only-9", 200000, false), ...unpricedIds.map((id, i) => U(id, 1000 * (i + 1), false))],
}];

function serve(lang, asks) {
  return async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    const settings = () => ({ lang, theme: "light" });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], clients: [{ id: "pi", name: "Pi", icon: "pi" }], profiles: [], settings: settings() });
    if (url.pathname === "/api/model-price") {
      const model = url.searchParams.get("model");
      asks.gets.push(model);
      return json({ model, price: null });
    }
    if (url.pathname === "/api/usage") return json(asks.usage || usage);
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], models: [], gateway: { running: false } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/sessions/progress") return json({ indexing: false });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: ["/test/sessions"] });
    if (url.pathname === "/api/sessions/stats") return json({ from: days[0].date, to: days[0].date, days, agents: { claude: "Claude Code" } });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const L = {
  en: { models: "11 models unpriced", calls: "10 calls unpriced", head: "Set a price", search: "Search models", title: "Price of agent-only-9", tokens: "502K tokens" },
  zh: { models: "11 个模型未计价", calls: "10 次调用未计价", head: "设置价格", search: "搜索模型", title: "agent-only-9 的价格" },
  "zh-TW": { models: "11 個模型未計價", calls: "10 次呼叫未計價", head: "設定價格", search: "搜尋模型" },
  ja: { models: "11 個のモデルは価格不明", calls: "10 件の呼び出しは価格不明", head: "価格を設定", search: "モデルを検索" },
  de: { models: "11 Modelle ohne Preis", calls: "10 Aufrufe ohne Preis", head: "Preis festlegen", search: "Modelle suchen" },
};

const inside = (p, sel) => p.evaluate((sel) => {
  const r = document.querySelector(sel).getBoundingClientRect();
  return r.left >= 0 && r.right <= innerWidth + 0.5 && document.documentElement.scrollWidth <= innerWidth + 1;
}, sel);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the models a cost couldn't price are priced from its note", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(L)) {
      const w = L[lang];
      await t.test(lang, async () => {
        const errors = [];
        const asks = { gets: [] };
        const ctx = await browser.newContext({ viewport: { width: 420, height: 760 }, reducedMotion: "reduce" });
        const p = await ctx.newPage();
        p.setDefaultTimeout(5000);
        p.setDefaultNavigationTimeout(60000);
        recordNavigationErrors(p, engine, errors);
        await p.route("**/*", serve(lang, asks));
        await p.addInitScript(() => { localStorage.setItem("magpie.usageTab", "sessions"); localStorage.setItem("magpie.sessRange", "all"); });
        await p.goto("http://magpie.test/?view=usage");

        // the cost tile's note is a button, in the page's words
        const pick = p.locator("#sessStats .kpi small .kpi-unpriced");
        await pick.waitFor();
        assert.equal((await pick.textContent()).trim(), w.models);
        assert.ok(await inside(p, "#sessStats .kpi-unpriced"), "the note stays inside the window");
        await pick.scrollIntoViewIfNeeded();
        await pick.click();
        const menu = p.locator(".proto-menu.sess-menu");
        await menu.waitFor();
        assert.equal((await menu.locator(".pm-head").textContent()).trim(), w.head);
        // each bare id once, most tokens first; the priced one not in it
        const names = (await menu.locator(".pm-item:not([hidden]) .pm-name").allTextContents()).map((s) => s.trim());
        assert.deepEqual(names, ["agent-only-9", ...[...unpricedIds].reverse()]);
        if (w.tokens) assert.equal((await menu.locator(".pm-item .pm-note").first().textContent()).trim(), w.tokens);
        assert.ok(await inside(p, ".proto-menu.sess-menu"), "the list stays inside the window");
        // more than eight: a search box narrows them
        const q = menu.locator(".sc-q");
        assert.equal(await q.getAttribute("placeholder"), w.search);
        await q.fill("m-0");
        assert.equal(await menu.locator(".pm-item:not([hidden])").count(), unpricedIds.length);
        await q.fill("agent");
        await menu.locator(".pm-item:not([hidden])").first().click();
        const sheet = p.locator("#modal .price-ask");
        await sheet.waitFor();
        assert.equal(asks.gets.at(-1), "agent-only-9");
        if (w.title) assert.equal((await sheet.locator(".ehead b").textContent()).trim(), w.title);
        await sheet.locator("input").first().press("Escape");
        await sheet.waitFor({ state: "detached" });

        // the same list from the note beside the page's sum, by keyboard too
        const head = p.locator("#usageCost .unpriced.pick");
        assert.equal((await head.textContent()).trim(), w.models);
        await head.focus();
        await head.press("Enter");
        await menu.waitFor();
        assert.equal(await menu.locator(".pm-item").count(), 10);
        await menu.locator(".pm-item", { hasText: "m-09" }).click();
        await sheet.waitFor();
        assert.equal(asks.gets.at(-1), "m-09");
        await sheet.locator("input").first().press("Escape");
        await sheet.waitFor({ state: "detached" });

        // the Overview: one model's calls unpriced, so its sheet at once
        await p.evaluate(() => localStorage.setItem("magpie.usageTab", "usage"));
        await p.addInitScript(() => localStorage.setItem("magpie.usageTab", "usage"));
        await p.goto("http://magpie.test/?view=usage");
        const over = p.locator("#usageCost .unpriced.pick");
        await over.waitFor();
        assert.equal((await over.textContent()).trim(), w.calls);
        const gets = asks.gets.length;
        await over.click();
        await sheet.waitFor();
        assert.deepEqual(asks.gets.slice(gets), ["agent-only-9"]);
        assert.equal(await menu.count(), 0);
        await sheet.locator("input").first().press("Escape");
        await sheet.waitFor({ state: "detached" });

        // a model's own id keeps its namespace there (#9116, ManTouMT):
        // qa-a/paperclip-qa and qa-b/paperclip-qa are two models, each
        // priced at the id its calls are looked up by, not one bare
        // paperclip-qa no call matches
        asks.usage = {
          ...usage, unpriced: 20,
          models: [
            G("relay/qa-a/paperclip-qa", "qa-a/paperclip-qa", 300000, { provider: "relay", model: "qa-a/paperclip-qa", unpriced: 10 }),
            G("relay/qa-b/paperclip-qa", "qa-b/paperclip-qa", 200000, { provider: "relay", model: "qa-b/paperclip-qa", unpriced: 10 }),
          ],
        };
        await p.goto("http://magpie.test/?view=usage");
        await over.waitFor();
        await over.click();
        await menu.waitFor();
        assert.deepEqual((await menu.locator(".pm-item .pm-name").allTextContents()).map((s) => s.trim()), ["qa-a/paperclip-qa", "qa-b/paperclip-qa"]);
        await menu.locator(".pm-item", { hasText: "qa-b/paperclip-qa" }).click();
        await sheet.waitFor();
        assert.equal(asks.gets.at(-1), "qa-b/paperclip-qa");

        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
