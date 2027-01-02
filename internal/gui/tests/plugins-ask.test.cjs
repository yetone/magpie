// Run with Node's test runner and Playwright on the module path; see README.md.
// A search of the Providers page ends in a row to Plugins, on the same words,
// whatever it found: what the reader wants may be a plugin's (yetone:
// 这里缺少了一个明显的提示和入口，如果没有找到满意的，那么让大家去插件里去搜索供应商).
// Under the page's own list and its catalog, there still when neither has a
// match, and last in the add sheet; not there with nothing searched for, nor
// while selecting. Every language, at 1280px, 900px and 420px; no backend,
// the API is faked here. SHOTS keeps screenshots.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

const presets = [
  { id: "minimax", name: "MiniMax", icon: "minimax-color", kind: "vendor", chat: "https://api.minimax.example.com/v1" },
  { id: "deepseek", name: "DeepSeek", icon: "deepseek", kind: "vendor", chat: "https://api.deepseek.example.com/v1" },
];
const list = [["relay-one", "Relay One", "minimax-m4"], ["relay-two", "Relay Two", "glm-5"]].map(([id, name, model]) => ({
  id, name, icon: "generic", kind: "custom", chat: `https://${id}.example.com/v1`, models: [{ id: model, name: model, on: true }], agents: [], key: { set: true, masked: "sk-…ab12" },
}));

const server = (lang) => async (route) => {
  const url = new URL(route.request().url());
  const json = (data) => route.fulfill({ json: data });
  if (url.hostname !== "magpie.test") return route.abort();
  if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
  if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
  if (url.pathname === "/api/providers") return json({ providers: list, presets, excluded: [], gateway: { running: true, window: true } });
  if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
  if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
  if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.3.0", plugins: [] });
  if (url.pathname === "/api/plugins/listings") return json({ listings: [] });
  if (url.pathname === "/api/plugins/market") return json({ listings: [], state: { bun: true, plugins: [] } });
  if (url.pathname === "/api/plugins/search") return json({ hits: [] });
  if (url.pathname === "/api/plugins/builtin") return json([]);
  if (url.pathname.startsWith("/api/")) return json({});
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
};

const L = {
  en: ["Not what you're looking for?", "Search Plugins for “MiniMax”"],
  zh: ["没找到满意的？", "在插件里搜索「MiniMax」"],
  "zh-TW": ["沒找到滿意的？", "在外掛裡搜尋「MiniMax」"],
  ja: ["お探しのものが見つかりませんか？", "プラグインで「MiniMax」を検索"],
  de: ["Nicht das Richtige dabei?", "In Erweiterungen nach „MiniMax“ suchen"],
  ko: ["원하는 게 없나요?", "플러그인에서 “MiniMax” 검색"],
};

// where a row is, and what of it doesn't fit
const look = (row) => row.evaluate((b) => {
  const r = (e) => e.getBoundingClientRect(), view = document.querySelector("#view-providers"), me = r(b);
  const before = [...view.querySelectorAll("#pvNone, #providers, #offProviders, #pvBelow, #addSheet .tile, #addSheet .none")].filter((x) => x.getClientRects().length && !x.contains(b));
  return {
    words: [...b.querySelectorAll(".say > span")].map((x) => x.textContent), height: me.height,
    // the icon's middle from the first line's, which it stands by
    icon: (() => { const i = r(b.querySelector("svg")), l = r(b.querySelector(".say > span")); return Math.abs(i.top + i.height / 2 - l.top - l.height / 2); })(),
    lines: new Set([...b.querySelectorAll(".say > span")].map((x) => Math.round(r(x).top))).size,
    gap: me.top - Math.max(...before.map((x) => r(x).bottom)),
    over: view.scrollWidth - view.clientWidth, in: me.left >= r(view).left && me.right <= r(view).right,
    cut: [...b.querySelectorAll(".say > span")].some((x) => x.scrollWidth > x.clientWidth + 1),
  };
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a search of Providers ends in a row to Plugins", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(L)) for (const width of [1280, 900, 420]) await t.test(lang + " " + width, async () => {
      const page = await (await browser.newContext({ viewport: { width, height: 760 } })).newPage();
      page.setDefaultTimeout(10000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang));
      const shot = (name) => process.env.SHOTS && page.screenshot({ path: path.join(process.env.SHOTS, `plugins-ask-${name}-${engine}-${lang}-${width}.png`) });
      await page.goto("http://magpie.test/?view=providers");
      await page.locator("#providers .row.provider[data-id]").first().waitFor();
      const ask = page.locator("#pvAsk .plugins-ask"), q = page.locator("#pvQ");
      const fits = async (row, why) => {
        const got = await look(row);
        assert.deepEqual(got.words, L[lang], why);
        assert(got.gap >= 12, `${why}: ${got.gap}px under what is before it`);
        assert(got.icon <= 1, `${why}: the icon is ${got.icon}px off the first line`);
        assert(got.height >= 44, `${why}: ${got.height}px high`);
        assert(got.over <= 0 && got.in && !got.cut, `${why}: doesn't fit ${JSON.stringify(got)}`);
      };
      assert.equal(await ask.count(), 0, "there with nothing searched for");

      // a provider and a preset match, and the row comes after both
      await q.fill("MiniMax");
      await ask.waitFor();
      assert.equal(await page.locator("#pvBelow .tile").count(), 1);
      assert.equal(await page.locator(".plugins-ask, .more-plugins").count(), 1, "one way to Plugins");
      await fits(ask, "with matches");
      await shot("found");

      // the page drawn again under it keeps the focus on it
      await ask.focus();
      await page.evaluate(() => renderProviders());
      assert.equal(await page.evaluate(() => !!document.activeElement.closest("#pvAsk")), true, "the focus is lost");

      // selecting has the page to itself
      await page.locator("#view-providers").evaluate((v) => v.classList.add("pv-picking"));
      assert.equal(await ask.isVisible(), false, "there while selecting");
      await page.locator("#view-providers").evaluate((v) => v.classList.remove("pv-picking"));

      // neither the list nor the catalog has it: the row stays, a long name
      // ends in an ellipsis and not past the page
      const long = "no such provider " + "anywhere ".repeat(20).trim();
      await q.fill(long);
      await page.locator("#pvNone").waitFor();
      assert.equal(await page.locator("#pvBelow").isVisible(), false);
      assert.equal(await ask.isVisible(), true, "gone with nothing found");
      const wide = await look(ask);
      assert(wide.over <= 0 && wide.in && wide.cut, "a long name: " + JSON.stringify(wide));
      assert(wide.lines === 2 && wide.icon <= 1, "the icon isn't by the first of the two lines: " + JSON.stringify(wide));
      await shot("none");
      await q.fill("");
      await ask.waitFor({ state: "detached" });

      // the add sheet's search: the last row of what it found, and of nothing
      await openAdd(page);
      const sheet = page.locator("#addSheet"), its = sheet.locator(".plugins-ask");
      await sheet.locator(".tile").first().waitFor();
      assert.equal(await its.count(), 0, "in the sheet with nothing searched for");
      await sheet.locator("input.find").fill("MiniMax");
      await its.waitFor();
      assert.equal(await sheet.locator(".tile").count(), 1);
      assert.equal(await page.locator(".plugins-ask, .more-plugins").count(), 1, "one way to Plugins in the sheet");
      await fits(its, "in the sheet");
      await shot("sheet");
      await sheet.locator("input.find").fill("Fake Co");
      await sheet.locator(".none").waitFor();
      assert.equal(await sheet.locator(".none button").count(), 1);
      await its.click();
      await page.locator("#view-plugins").waitFor({ state: "visible" });
      assert.equal(await page.locator(".pm-find input").inputValue(), "Fake Co");

      // the page's own, as typed
      await page.goto("http://magpie.test/?view=providers");
      await page.locator("#providers .row.provider[data-id]").first().waitFor();
      await q.fill("MiniMax");
      await ask.click();
      await page.locator("#view-plugins").waitFor({ state: "visible" });
      assert.equal(await page.locator(".pm-find input").inputValue(), "MiniMax");
      assert.deepEqual(errors, []);
      await page.context().close();
    });
  });
}
