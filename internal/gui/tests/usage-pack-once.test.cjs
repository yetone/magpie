// Run with Node's test runner and Playwright on the module path; see README.md.
// The Usage page's cards are packed once for what they hold and the page's
// width. Leaving the page and coming back wrote every card's place again
// twice: cleared out of sight, then measured in each number of columns that
// fits, and the same once more when the read brought the same numbers. Now the
// cards stay packed out of sight, so they are in their places in the first
// frame back and nothing is written; the same answer measures the cards drawn
// anew in the columns they stand in, no others. What did change is packed as
// ever: a taller answer, another width of the window while away.
// And the lines late modules put in the cards (usage-remote-group.test.cjs) are
// packed once when several come together, not once for each.
// Every language, Chromium and WebKit; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_PACK_ASSETS || path.resolve(__dirname, "../assets");
const H = 3600e3;

// tall: Claude's card has two windows more
function quotas(now, tall) {
  const w = (name, used, h) => ({ name, used, resetsAt: new Date(now + h * H).toISOString() });
  const claude = [w("5 hours", 23, 3), w("7 days", 41, 90)];
  if (tall) claude.push(w("Sonnet", 12, 90), w("Opus", 55, 90));
  return [
    ...["a@example.com", "b@example.com"].map((user) => ({ provider: "codex", name: "Codex", icon: "codex-color", user, plan: "Plus", windows: [w("5 hours", 20, 2), w("7 days", 40, 90)] })),
    { provider: "claude", name: "Claude Code", icon: "claude-color", user: "me@example.com", plan: "Max 5x", windows: claude },
    { provider: "opencode-zen-free", name: "OpenCode Zen", icon: "opencode", plan: "OpenCode Zen Free", windows: [] },
    { provider: "deepseek", name: "DeepSeek", icon: "deepseek", windows: [], balance: "¥17.41", readAt: new Date(now).toISOString() },
    { provider: "zai", name: "Z.ai", icon: "zai", windows: [w("5 hours", 5, 2)] },
  ];
}

function serve(lang, data) {
  const settings = { theme: "light", lang, tray: "panel", currency: "usd" };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (body) => route.fulfill({ json: body });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") { await data.held; return json(data.quotas); }
    if (url.pathname.startsWith("/api/usage/quotas/history")) return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 0, input: 0, output: 0, cost: 0, agents: [], accounts: [], models: [], series: [], days: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const frames = (page) => page.evaluate(() => new Promise((r) => {
  const next = (n) => n ? requestAnimationFrame(() => next(n - 1)) : r();
  document.fonts.ready.then(() => next(4));
}));
const show = async (page, view) => {
  await page.locator(`#nav button[data-view="${view}"]`).click();
  await page.locator("#view-" + view).waitFor();
  await frames(page);
};
const usage = async (page) => {
  await page.locator('#nav button[data-view="usage"]').click();
  await page.locator("#subscriptionUsage.packed > .subscription-card").first().waitFor();
  await frames(page);
};

// stands() without the heights: a card's windows are fitted a frame later
const places = (as) => as.map((s, i) => i ? s.replace(/ \d+$/, "") : s);

// In the page: stands() is the columns and each card's box in the list; wrote,
// every style written on the list or a card; tried, the columns a card was
// measured in.
const watch = () => {
  const list = document.querySelector("#subscriptionUsage"), rect = Element.prototype.getBoundingClientRect;
  window.stands = () => {
    const from = rect.call(list);
    return [list.style.gridTemplateColumns, ...[...list.children].map((c) => {
      const r = rect.call(c);
      return [c.dataset.key, ...[r.left - from.left, r.top - from.top, r.width, r.height].map(Math.round)].join(" ");
    })];
  };
  window.wrote = [];
  new MutationObserver((all) => {
    for (const { target: e } of all) if (e === list || e.parentNode === list) window.wrote.push(`${e.dataset.key || "list"}: ${e.getAttribute("style")}`);
  }).observe(list, { subtree: true, attributes: true, attributeFilter: ["style"] });
  window.tried = new Set();
  Element.prototype.getBoundingClientRect = function () {
    if (this.parentNode === list) window.tried.add(list.style.gridTemplateColumns);
    return rect.call(this);
  };
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the Usage cards aren't packed again for the same`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) await t.test(lang, async () => {
      const errors = [], now = Date.now(), data = { quotas: quotas(now), held: null };
      const open = async (width) => {
        const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, data));
        await page.goto("http://magpie.test/");
        await usage(page);
        await page.evaluate(watch);
        return page;
      };
      const stands = (page) => page.evaluate(() => window.stands());
      const page = await open(1100);
      // (lines a late module put in a card while in sight kept the columns:
      // the first way back chooses them anew)
      await show(page, "agents");
      await usage(page);
      const before = await stands(page);
      assert.equal(before.length, 6, before.join(" | "));

      // away and back, the reads that go with it held
      await show(page, "agents");
      await page.evaluate(() => { window.wrote.length = 0; window.tried.clear(); });
      let release;
      data.held = new Promise((r) => { release = r; });
      const first = await page.evaluate(() => new Promise((r) => {
        document.querySelector('#nav button[data-view="usage"]').click();
        requestAnimationFrame(() => r(window.stands()));
      }));
      assert.deepEqual(places(first), places(before), "back on the page the cards are in their places in the first frame");
      await frames(page);
      assert.deepEqual(await page.evaluate(() => window.wrote), [], "nothing is written on cards that stand as they did");
      assert.deepEqual(await page.evaluate((as) => [...window.tried].filter((c) => c !== as), before[0]), [], "and no other number of columns is tried");
      assert.deepEqual(await stands(page), before);

      // the same answer: the cards are drawn anew
      await page.evaluate(() => { window.tried.clear(); for (const c of document.querySelectorAll(".subscription-card")) c.dataset.drawnBefore = "1"; });
      release();
      await page.waitForFunction(() => document.querySelector(".subscription-card") && !document.querySelector('.subscription-card[data-drawn-before="1"]'));
      await frames(page);
      assert.deepEqual(await page.evaluate(() => [...window.tried]), [before[0]], "the same answer tries no other number of columns");
      assert.deepEqual(await stands(page), before, "and leaves the cards where they were");

      // a taller answer, come when the page is in sight already
      data.quotas = quotas(now, true);
      await show(page, "agents");
      data.held = new Promise((r) => { release = r; });
      await usage(page);
      release();
      await page.waitForFunction((was) => window.stands().find((s) => s.startsWith("claude ")) !== was, before.find((s) => s.startsWith("claude ")));
      await frames(page);
      assert.equal((await stands(page))[0], before[0], "a taller answer while in sight keeps the columns");
      // the next way back chooses them anew
      await show(page, "agents");
      await usage(page);
      const fresh = await open(1100);
      assert.deepEqual(await stands(page), await stands(fresh), "a taller answer: as on a page opened new");
      await fresh.context().close();

      // the window made narrower, then wider, while away
      for (const width of [860, 1500]) {
        await show(page, "agents");
        await page.setViewportSize({ width, height: 900 });
        await usage(page);
        const fresh = await open(width);
        assert.deepEqual(await stands(page), await stands(fresh), `${width}px wide: as on a page opened new`);
        await fresh.context().close();
      }
      assert.deepEqual(errors, []);
      await page.context().close();
    });
  });

  test(`${engine}: lines late modules put in the cards are packed once for all of them`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await browser.newPage({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" });
    page.setDefaultTimeout(10000);
    page.setDefaultNavigationTimeout(60000);
    await page.route("**/*", serve("en", { quotas: quotas(Date.now()), held: null }));
    await page.goto("http://magpie.test/");
    await usage(page);
    const saw = await page.evaluate(async () => {
      const list = document.querySelector("#subscriptionUsage"), rect = Element.prototype.getBoundingClientRect;
      const cards = [...list.children], frame = () => new Promise((r) => requestAnimationFrame(r));
      let measured = 0;
      Element.prototype.getBoundingClientRect = function () { if (this === cards[0]) measured++; return rect.call(this); };
      const count = async (f) => { measured = 0; await f(); return measured; };
      const over = () => {
        const at = cards.map((c) => rect.call(c)), out = [];
        for (const [i, a] of at.entries()) for (const b of at.slice(i + 1)) if (a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom) out.push([a.top, b.top].join());
        return out;
      };
      // each card a line taller when its module has come
      const names = ["creditsHeldSay", "keyLimitLine", "ownLine"], come = {};
      const wait = () => {
        for (const name of names) modWait[name] = new Promise((r) => { come[name] = r; }).then(() => {
          for (const c of cards) c.append(Object.assign(document.createElement("div"), { textContent: name, style: "height: 40px" }));
        });
        packUsageNow(list);
      };
      const one = await count(() => packUsage());
      wait();
      await frame(); await frame();
      const together = await count(async () => { for (const name of names) come[name](); await new Promise((r) => setTimeout(r)); });
      await frame();
      const overTogether = over();
      await frame(); await frame();
      // one by one: the last is packed before the next paint too
      wait();
      await frame(); await frame();
      come.creditsHeldSay(); come.ownLine();
      await frame(); await frame();
      const overSome = over();
      come.keyLimitLine();
      await frame();
      return { one, together, overTogether, overSome, overLast: over() };
    });
    assert.ok(saw.one > 0, "a packing measures the cards");
    assert.equal(saw.together, saw.one, "three modules that come together take one packing");
    assert.deepEqual([saw.overTogether, saw.overSome, saw.overLast], [[], [], []], "and no card lies over another");
  });
}
