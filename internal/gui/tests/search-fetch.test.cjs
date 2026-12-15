// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Models › Advanced (#9030): "Fetch pages in search turns" sits
// in Models' one Advanced with Web search's other rows, first (shown even
// with one search API and no page reader, folded while off, open when on),
// is off by default,
// saves on its own (POST /api/settings/search-fetch), is kept when the rest of
// the page saves, states the shortened offer and risk note without naming Read
// pages with or Claude, and fits wide and narrow windows in every language.
// MAGPIE_ASSETS selects older assets to verify it fails without the row.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, reach } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS ? path.resolve(process.env.MAGPIE_ASSETS) : path.resolve(__dirname, "../assets");
const words = {
  en: { adv: "Advanced", name: "Fetch pages in search turns", off: "Off", on: "On", offer: "magpie's web_fetch", risk: "steer the model", apis: "Search APIs" },
  zh: { adv: "高级", name: "搜索时允许抓取网页", off: "关闭", on: "开启", offer: "magpie 的 web_fetch", risk: "诱导模型", apis: "搜索 API" },
  "zh-TW": { adv: "進階", name: "搜尋時允許抓取網頁", off: "關閉", on: "開啟", offer: "magpie 的 web_fetch", risk: "誘導模型", apis: "搜尋 API" },
  ja: { adv: "詳細設定", name: "検索ターンでページを取得", off: "オフ", on: "オン", offer: "magpie の web_fetch", risk: "別 URL を取得", apis: "検索 API" },
  de: { adv: "Erweitert", name: "Seiten in Suchrunden abrufen", off: "Aus", on: "An", offer: "magpies web_fetch", risk: "weiterer URLs verleiten", apis: "Such-APIs" },
};

function serve(lang, saved, fetches, { searchFetch = false } = {}) {
  const settings = {
    lang, theme: "light", redact: true, searcher: "ds", searchFetch,
    searchProvider: "DeepSeek · deepseek-flash",
    searchVendors: [{ id: "tavily", name: "Tavily", keysURL: "https://app.tavily.com/home" }],
    searchAPIs: [{ vendor: "tavily", name: "Tavily", key: "tvly…abcd", ready: true }],
    searchChoices: [{ id: "ds", name: "DeepSeek", icon: "deepseek", small: "deepseek-flash", models: [] }],
  };
  const state = { agents: [], profiles: [], settings };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings/search-fetch") {
      fetches.push(JSON.parse(r.request().postData()));
      settings.searchFetch = fetches.at(-1).on;
      return json(settings);
    }
    if (url.pathname === "/api/settings") {
      if (r.request().method() === "POST") {
        saved.push(JSON.parse(r.request().postData()));
        Object.assign(settings, saved.at(-1));
      }
      return json(settings);
    }
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404 }); }
  };
}

async function open(engine, t, lang, saved, opts, width = 1100, fetches = []) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width, height: 900 } })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, saved, fetches, opts));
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

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) {
    for (const width of [1100, 560]) {
      test(`${engine} ${lang} ${width}px: searchFetch sits under Models › Advanced and toggles on its own`, async (t) => {
        const saved = [], fetches = [];
        const { page, errors } = await open(engine, t, lang, saved, {}, width, fetches);
        assert.equal(await page.locator("#searchList #searchFetchRow").count(), 0, "not in the main list");
        const more = page.locator("#modelsMore");
        await reach(page, more.locator("summary"));
        assert.equal(await more.evaluate((d) => d.open), false, "folded while off");
        assert.equal((await more.locator("summary").textContent()).trim(), w.adv);
        await press(page, more.locator("summary"));

        const row = page.locator("#modelsMoreList #searchFetchRow");
        await reach(page, row);
        assert.equal(await row.locator(".name").textContent(), w.name);
        const sub = await row.locator(".sub").innerText();
        assert(sub.includes(w.offer), `missing offer note in ${lang}: ${sub}`);
        assert(sub.includes(w.risk), `missing risk note in ${lang}: ${sub}`);
        assert(!sub.includes("Claude"), `dropped Claude scope note in ${lang}: ${sub}`);

        const offBtn = row.locator(".segs button", { hasText: w.off });
        const onBtn = row.locator(".segs button", { hasText: w.on });
        assert(await offBtn.evaluate((b) => b.classList.contains("on")), "off by default");
        assert(!await onBtn.evaluate((b) => b.classList.contains("on")));
        assert(await page.evaluate(() => document.scrollingElement.scrollWidth <= innerWidth), "the page scrolls sideways");
        const rb = await row.boundingBox();
        for (const b of [offBtn, onBtn]) {
          const bb = await b.boundingBox();
          assert(bb.x >= rb.x - 1 && bb.x + bb.width <= rb.x + rb.width + 1, `${await b.textContent()} sticks out of its row`);
        }

        await reach(page, onBtn);
        const before = await page.evaluate(() => [scrollX, scrollY, document.scrollingElement.scrollTop]);
        await press(page, onBtn);
        for (let i = 0; i < 50 && !fetches.length; i++) await page.waitForTimeout(50);
        assert.deepEqual(fetches, [{ on: true }], "set once, on its own");
        assert.equal(saved.length, 0, "the rest of the settings not written");
        await page.waitForFunction(() => prefsBusy === 0);
        await page.locator("#modelsMoreList #searchFetchRow .segs button.on", { hasText: w.on }).waitFor();
        assert.deepEqual(await page.evaluate(() => [scrollX, scrollY, document.scrollingElement.scrollTop]), before, "the click moved nothing");

        // Saving another setting on the page does not send searchFetch and keeps it on.
        await press(page, page.locator("#searchFirstRow .segs button", { hasText: w.apis }));
        for (let i = 0; i < 50 && saved.length < 1; i++) await page.waitForTimeout(50);
        assert.equal(saved.at(-1).searchFirst, "api");
        assert.equal("searchFetch" in saved.at(-1), false, "save settings must not overwrite searchFetch");
        await page.waitForFunction(() => prefsBusy === 0);
        await page.locator("#modelsMoreList #searchFetchRow .segs button.on", { hasText: w.on }).waitFor();

        // Turn back off.
        await press(page, page.locator("#modelsMoreList #searchFetchRow .segs button", { hasText: w.off }));
        for (let i = 0; i < 50 && fetches.length < 2; i++) await page.waitForTimeout(50);
        assert.deepEqual(fetches.at(-1), { on: false });
        assert.deepEqual(errors, []);
      });
    }

    test(`${engine} ${lang}: searchFetch on opens Advanced at load`, async (t) => {
      const { page, errors } = await open(engine, t, lang, [], { searchFetch: true }, 560);
      assert.equal(await page.locator("#modelsMore").evaluate((d) => d.open), true, "Advanced opens when searchFetch is on");
      await page.locator("#modelsMoreList #searchFetchRow .segs button.on", { hasText: w.on }).waitFor();
      assert.deepEqual(errors, []);
    });
  }
}
