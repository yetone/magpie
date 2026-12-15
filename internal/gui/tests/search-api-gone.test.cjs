// Run with Node's test runner and Playwright on the module path; see README.md.
// A search API whose plugin isn't on now (switched off, removed, or
// withdrawn as the Antigravity plugin was) came in Settings › Models › Web
// search as "1. antigravity:antigravity", its id said twice, with a Test that
// nothing could answer and a keys row of its own with no key in it
// (Guanran928 on X). It is named for its plugin's provider ("1. Antigravity"),
// says as an error that its plugin is off or not installed, has no Test, and
// has no keys row unless it kept keys; an API whose plugin is on is drawn as
// before, and its keys sit with it as one item, no line between them as
// between two APIs. In all five languages, Chromium and WebKit, 980px and
// 420px wide, with the API faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const vendors = [{ id: "tavily", name: "Tavily", key: "https://tavily.com" }];
const words = {
  en: "Not available: its plugin is off or not installed",
  zh: "暂不可用：它的插件已关闭或未安装",
  "zh-TW": "暫不可用：它的外掛已關閉或未安裝",
  ja: "利用できません：プラグインがオフか、インストールされていません",
  de: "Nicht verfügbar: Sein Plugin ist aus oder nicht installiert",
};

function serve(lang) {
  // the gateway names an unknown vendor's API by its plugin, "antigravity"
  // (provider.SearchAPI.Name); one still holds a key it was given
  const apis = [
    { vendor: "antigravity:antigravity", name: "antigravity", ready: true, gone: true, keyList: [] },
    { vendor: "tavily", name: "Tavily", ready: true, keyList: [{ key: "tvly-…abcd", on: true }] },
    { vendor: "kept:web", name: "kept", ready: true, gone: true, keyList: [{ key: "kp-…wxyz", on: true }] },
  ];
  const settings = () => ({ lang, theme: "light", searchVendors: vendors, searchAPIs: apis });
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, status = 200) => r.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: settings() });
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words);
  for (const lang of langs) for (const width of [980, 420]) {
    test(`${engine} ${lang} ${width}px: a search API whose plugin is gone is named, says so, and has no Test`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width, height: 1400 } })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang));
      await watchSettingsReads(page);
      await page.goto("http://magpie.test/?view=settings&tab=models");
      await settingsDrawn(page);
      const list = page.locator("#searchList");
      const rows = list.locator(".row.search-api");
      await rows.first().waitFor();
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await list.scrollIntoViewIfNeeded();
        await list.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${lang}-search-api-gone.png`) });
      }

      const units = list.locator(".search-unit");
      assert.equal(await units.count(), 3);
      // the gone one: its provider's name, an error that says why, no Test,
      // and no empty keys row
      const gone = units.nth(0);
      assert.equal(await gone.locator(".row.search-api .name").innerText(), "1. Antigravity");
      const sub = gone.locator(".row.search-api .sub");
      assert.equal(await sub.innerText(), words[lang]);
      assert.equal(await sub.evaluate((e) => e.classList.contains("err")), true, "the reason is an error");
      assert.equal(await gone.locator(".search-test").count(), 0, "no Test");
      assert.equal(await gone.locator(".row.search-keys").count(), 0, "no keys row with no key");

      // one whose plugin is on is drawn as before: its Test and its keys
      const on = units.nth(1);
      assert.equal(await on.locator(".row.search-api .name").innerText(), "2. Tavily");
      assert.equal(await on.locator(".search-test").count(), 1);
      assert.equal(await on.locator(".row.search-keys").count(), 1);

      // an API and its keys read as one item: no line between them, while
      // a line parts one API from the next
      const lines = await on.evaluate((u) => [getComputedStyle(u.querySelector(".row.search-keys")).borderTopWidth, getComputedStyle(u).borderTopWidth]);
      assert.deepEqual(lines, ["0px", "1px"], "no line inside an API's item, one between items");

      // a gone one that kept a key lists it, under its plugin's name, with
      // nothing in the page reading an id
      const kept = units.nth(2);
      assert.equal(await kept.locator(".row.search-api .name").innerText(), "3. kept");
      assert.equal(await kept.locator(".row.search-keys").count(), 1);
      const text = await list.innerText();
      assert.ok(!/antigravity:antigravity|kept:web/.test(text), "no id shown: " + text);
      assert.deepEqual(errors, []);
    });
  }
}
