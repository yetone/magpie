// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Models › Web search: each search API's row has a Test, so the
// user can see that one works (the owner, 12-09: "能否在这里加上搜索测试的
// 按钮，让用户测一下这个搜索是否是生效的"). A press asks that API alone for
// one real search (POST /api/pipelines/check with its vendor), one
// switched off too; drawing the page asks nothing, since a search costs
// money. The row then says how long it took, or the API's error in red,
// and what was pressed stays where it was. Every language, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const want = {
  en: { test: "Test", testing: "Testing…", ok: "Answered in 840 ms" },
  zh: { test: "测试", testing: "测试中…", ok: "840 毫秒内响应" },
  "zh-TW": { test: "測試", testing: "測試中…", ok: "840 毫秒內回應" },
  ja: { test: "テスト", testing: "テスト中…", ok: "840 ミリ秒 で応答" },
  de: { test: "Testen", testing: "Wird getestet…", ok: "Antwort in 840 ms" },
};
const answers = {
  tavily: { kind: "search", ok: true, ms: 840, searches: [{ name: "Tavily", ok: true, ms: 840 }] },
  exa: { kind: "search", ok: false, ms: 120, error: "Exa: 401 bad key", searches: [{ name: "Exa", ok: false, ms: 120, error: "401 bad key" }] },
};

// checks are answered only once the test lets them, so the busy state shows
function serve(lang, checks) {
  const settings = { lang, theme: "light", searcher: "off",
    searchVendors: [{ id: "tavily", name: "Tavily", keysURL: "https://app.tavily.com/home" }, { id: "exa", name: "Exa", keysURL: "https://dashboard.exa.ai" }],
    searchAPIs: [
      { vendor: "tavily", name: "Tavily", key: "tvly…abcd", keyList: [{ ref: "a", masked: "tvly…abcd" }], ready: true },
      { vendor: "exa", name: "Exa", key: "exa…wxyz", keyList: [{ ref: "b", masked: "exa…wxyz" }], ready: true, off: true },
    ],
    searchChoices: [] };
  const state = { agents: [], profiles: [], settings };
  return async (r) => {
    const req = r.request(), url = new URL(req.url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/pipelines/check") {
      const body = JSON.parse(req.postData() || "{}");
      let go;
      const held = new Promise((res) => (go = res));
      checks.push({ body, go });
      await held;
      return json(answers[body.vendor]);
    }
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404 }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(want)) {
    for (const width of lang === "en" || lang === "zh" ? [1100, 560] : [1100]) {
      test(`${engine} ${lang} ${width}px: a search API's Test asks it alone and says what it found`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], checks = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, checks));
        await watchSettingsReads(page);
        await page.goto(`http://magpie.test/?view=settings&tab=models&lang=${lang}`);
        await settingsDrawn(page);

        const unit = (v) => page.locator(`#searchList .search-unit[data-vendor="${v}"]`);
        const button = (v) => unit(v).locator(".search-api .search-test");
        const said = (v) => unit(v).locator(".search-api .search-said");
        for (const v of ["tavily", "exa"]) {
          await reach(page, button(v));
          assert.equal((await button(v).textContent()).trim(), w.test);
          assert.equal(await said(v).count(), 0, "nothing found yet");
          const rb = await unit(v).locator(".search-api").boundingBox(), bb = await button(v).boundingBox();
          assert(bb.x >= rb.x - 1 && bb.x + bb.width <= rb.x + rb.width + 1, `${v}'s Test sticks out of its row`);
        }
        await page.waitForTimeout(50);
        assert.deepEqual(checks, [], "a search costs money: none without a press");
        assert(await page.evaluate(() => document.scrollingElement.scrollWidth <= innerWidth), "the page scrolls sideways");

        const press = async (loc) => {
          await reach(page, loc);
          const b = await loc.boundingBox();
          await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
        };
        // the window never scrolls; the view may, to hold the pressed Test
        // still while its row grows a line
        const where = () => page.evaluate(() => [scrollX, scrollY, document.scrollingElement.scrollTop]);

        // Tavily's Test asks Tavily alone, once
        await reach(page, button("tavily"));
        const before = await where(), at = (await button("tavily").boundingBox()).y;
        await press(button("tavily"));
        await page.waitForFunction(() => document.querySelector('.search-unit[data-vendor="tavily"] .search-test').disabled);
        assert.equal((await button("tavily").textContent()).trim(), w.testing);
        await press(button("tavily"));
        assert.deepEqual(checks.map((c) => c.body), [{ kind: "search", vendor: "tavily" }], "one call, for Tavily only");
        checks[0].go();
        await page.waitForFunction(() => !document.querySelector('.search-unit[data-vendor="tavily"] .search-test').disabled);
        assert.equal((await button("tavily").textContent()).trim(), w.test);
        assert.equal((await said("tavily").textContent()).trim(), w.ok);
        assert.equal(await said("tavily").isVisible(), true);
        assert.equal(await said("tavily").evaluate((e) => e.classList.contains("err")), false);
        assert.deepEqual(await where(), before, "the window never scrolls");
        assert(Math.abs((await button("tavily").boundingBox()).y - at) <= 1, "the pressed Test stays put");

        // Exa, switched off, can be tried too; its error reads as one
        await press(button("exa"));
        await page.waitForFunction(() => document.querySelector('.search-unit[data-vendor="exa"] .search-test').disabled);
        assert.deepEqual(checks.map((c) => c.body), [{ kind: "search", vendor: "tavily" }, { kind: "search", vendor: "exa" }]);
        checks[1].go();
        await page.waitForFunction(() => !document.querySelector('.search-unit[data-vendor="exa"] .search-test').disabled);
        assert.equal((await said("exa").textContent()).trim(), "401 bad key");
        assert.equal(await said("exa").isVisible(), true, "the error is in sight");
        assert.equal(await said("exa").evaluate((e) => e.classList.contains("err")), true);
        const [okColor, badColor] = [await said("tavily").evaluate((e) => getComputedStyle(e).color), await said("exa").evaluate((e) => getComputedStyle(e).color)];
        assert.notEqual(okColor, badColor, "the one down reads as down");

        // what was found stays through a redraw of the page
        await page.evaluate(() => renderSettings());
        assert.equal((await said("tavily").textContent()).trim(), w.ok);
        assert.equal((await said("exa").textContent()).trim(), "401 bad key");
        assert.equal(checks.length, 2, "a redraw asks nothing");
        assert(await page.evaluate(() => document.scrollingElement.scrollWidth <= innerWidth), "the page scrolls sideways");
        assert.deepEqual(errors, []);
      });
    }
  }
}
