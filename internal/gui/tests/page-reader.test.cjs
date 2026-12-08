// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Models › Web search › Advanced › Read pages with (iwinux on
// Discord): what reads a page for web_fetch, magpie's own fetch or a
// search API on the list that a plugin gives and that reads pages. The
// fold shows when such an API is on even with one API, and the row's menu
// lists magpie's own fetch and those APIs only; a pick is saved (POST
// /api/settings/page-reader {vendor}) and shown. With no API that reads,
// there is no row; a reader that can't read now says so. In every
// language, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const words = {
  en: ["Read pages with", "magpie's own fetch", "Advanced"],
  zh: ["网页读取方式", "magpie 自己读取", "高级"],
  "zh-TW": ["網頁讀取方式", "magpie 自行讀取", "進階"],
  ja: ["ページの読み取りに使う", "magpie 自身で取得", "詳細設定"],
  de: ["Seiten lesen mit", "magpies eigener Abruf", null],
};

const S1 = "search1api:search1api";
const API = {
  s1: { vendor: S1, name: "Search1API", key: "s1…abcd", ready: true },
  tavily: { vendor: "tavily", name: "Tavily", key: "tvly…abcd", ready: true },
  brave: { vendor: "brave", name: "Brave Search", key: "BSA…abcd", ready: true },
  idle: { vendor: "idle:crawl", name: "Idle Crawl", key: "ic…abcd", ready: true, off: true },
};
const VENDORS = [
  { id: S1, name: "Search1API", reads: true },
  { id: "tavily", name: "Tavily" },
  { id: "brave", name: "Brave Search" },
  { id: "idle:crawl", name: "Idle Crawl", reads: true },
];

function serve(lang, apis, reader, posts) {
  const settings = { lang, theme: "light", redact: true, searcher: "off", searchVendors: VENDORS, searchAPIs: apis, pageReader: reader };
  const state = { agents: [], profiles: [], settings };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings/page-reader") {
      const b = JSON.parse(r.request().postData());
      posts.push(b);
      settings.pageReader = b.vendor || undefined;
      return json(settings);
    }
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404 }); }
  };
}

async function open(engine, t, lang, apis, reader, posts, width) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width, height: 900 } })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, apis, reader, posts));
  await watchSettingsReads(page);
  await page.goto(`http://magpie.test/?view=settings&tab=models&lang=${lang}`);
  await settingsDrawn(page);
  return { page, errors };
}

async function press(page, locator) {
  await reach(page, locator);
  const b = await locator.boundingBox();
  await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
}

async function waitPosts(page, posts, n) {
  for (let i = 0; i < 50 && posts.length < n; i++) await page.waitForTimeout(50);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, [name, own, adv]] of Object.entries(words)) {
    for (const width of [1100, 560]) {
      test(`${engine} ${lang} ${width}px: a search API that reads pages is picked to read them, and magpie's own fetch again`, async (t) => {
        const posts = [];
        const { page, errors } = await open(engine, t, lang, [API.s1, API.idle], undefined, posts, width);
        const more = page.locator("#searchMore");
        await reach(page, more.locator("summary"));
        assert.equal(await more.evaluate((d) => d.open), false, "folded: seldom changed");
        if (adv) assert.equal((await more.locator("summary").textContent()).trim(), adv);
        await press(page, more.locator("summary"));
        assert.equal(await page.locator("#searchMixRow").count(), 0, "one API on has nothing to mix");
        const row = page.locator("#searchReaderRow");
        await reach(page, row);
        assert.equal(await row.locator(".name").textContent(), name);
        assert.notEqual(await row.locator(".sub").innerText(), "");
        const pick = row.locator("button.page-reader");
        assert.equal((await pick.innerText()).trim(), own);
        assert(await page.evaluate(() => document.scrollingElement.scrollWidth <= innerWidth), "the page scrolls sideways");
        const rb = await row.boundingBox(), pb = await pick.boundingBox();
        assert(pb.x >= rb.x - 1 && pb.x + pb.width <= rb.x + rb.width + 1, "the menu button sticks out of its row");

        await press(page, pick);
        const items = page.locator(".proto-menu .pm-item .pm-name");
        await items.first().waitFor();
        // an API switched off, or one that doesn't read, isn't offered
        assert.deepEqual(await items.evaluateAll((bs) => bs.map((b) => b.textContent.trim())), [own, "Search1API"]);
        await press(page, page.locator(".proto-menu .pm-item", { hasText: "Search1API" }));
        await waitPosts(page, posts, 1);
        assert.deepEqual(posts, [{ vendor: S1 }]);
        await page.locator("#searchReaderRow button.page-reader", { hasText: "Search1API" }).waitFor();
        assert((await page.locator("#searchReaderRow .sub").innerText()).includes("Search1API"), "the line names who gets the address");

        await press(page, page.locator("#searchReaderRow button.page-reader"));
        await press(page, page.locator(".proto-menu .pm-item", { hasText: own }));
        await waitPosts(page, posts, 2);
        assert.deepEqual(posts[1], { vendor: "" });
        await page.locator("#searchReaderRow button.page-reader", { hasText: own }).waitFor();
        assert.deepEqual(errors, []);
      });
    }

    test(`${engine} ${lang}: no API that reads, no row; a reader that can't read says so`, async (t) => {
      {
        const { page, errors } = await open(engine, t, lang, [API.tavily], undefined, [], 560);
        await press(page, page.locator("#searchMore summary"));
        assert.equal(await page.locator("#searchReaderRow").count(), 0, "nothing to choose");
        assert.deepEqual(errors, []);
      }
      {
        const { page, errors } = await open(engine, t, lang, [API.tavily, API.brave], undefined, [], 560);
        await press(page, page.locator("#searchMore summary"));
        await reach(page, page.locator("#searchMixRow"));
        assert.equal(await page.locator("#searchReaderRow").count(), 0);
        assert.deepEqual(errors, []);
      }
      const { page, errors } = await open(engine, t, lang, [API.tavily, API.idle], "idle:crawl", [], 560);
      await press(page, page.locator("#searchMore summary"));
      const row = page.locator("#searchReaderRow");
      await reach(page, row);
      assert.equal((await row.locator("button.page-reader").innerText()).trim(), own);
      assert.equal(await row.locator(".sub.err").count(), 1);
      assert((await row.locator(".sub").innerText()).includes("Idle Crawl"));
      assert.deepEqual(errors, []);
    });
  }
}
