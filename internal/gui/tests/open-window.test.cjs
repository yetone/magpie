// Run with Node's test runner and Playwright on the module path; see README.md.
// Alex on Discord: another app's updater opens magpie again after each
// update, and its window came up every time. Settings › General ›
// Advanced › Show window when magpie opens is On by default, with the fold
// closed; Off sends settings/open-window {on:false} and the answer's
// openInTray opens the fold on its own next time. The app's only: a
// browser's page is opened by nothing. In every language, both engines,
// 1100 and 420 wide; segments, never a native <select>, and the click
// moves nothing.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

// MAGPIE_ASSETS runs it on other assets, to see it fail on the old ones
const assets = path.resolve(__dirname, process.env.MAGPIE_ASSETS || "../assets");
const words = {
  en: { name: "Show window when magpie opens", off: "Off", on: "On" },
  zh: { name: "打开 magpie 时显示窗口", off: "关闭", on: "开启" },
  "zh-TW": { name: "開啟 magpie 時顯示視窗", off: "關閉", on: "開啟" },
  ja: { name: "magpie を開いたときにウィンドウを表示", off: "オフ", on: "オン" },
  de: { name: "Fenster beim Öffnen von magpie zeigen", off: "Aus", on: "An" },
};

function serve(lang, sent, own, web) {
  const settings = { lang, theme: "light", redact: true, ...own };
  const state = { agents: [], profiles: [], settings };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings/open-window") {
      const body = JSON.parse(r.request().postData());
      sent.push(body);
      if (body.on) delete settings.openInTray;
      else settings.openInTray = true;
      return json(settings);
    }
    if (url.pathname === "/api/settings") {
      if (r.request().method() === "POST") sent.push({ page: JSON.parse(r.request().postData()) });
      return json(settings);
    }
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) for (const width of [1100, 420]) {
    const w = words[lang];
    const open = async (t, own = {}, web = false) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width, height: 900 } })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      t.after(() => assert.deepEqual(errors, []));
      const sent = [];
      await page.route("**/*", serve(lang, sent, own, web));
      await watchSettingsReads(page);
      await page.goto("http://magpie.test/?view=settings&tab=general");
      await settingsDrawn(page);
      return { page, sent };
    };
    // scrolled to as a reader does, with the wheel
    const reach = async (page, row) => {
      await page.mouse.move(width / 2, 450);
      for (let i = 0; i < 40; i++) {
        const box = await row.boundingBox();
        if (box && box.y >= 0 && box.y + box.height <= 900) break;
        await page.mouse.wheel(0, 120);
        await page.waitForTimeout(50);
      }
    };
    const press = async (page, button) => {
      const b = await button.boundingBox();
      await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
    };
    const until = async (f) => { for (let i = 0; i < 100 && !f(); i++) await new Promise((r) => setTimeout(r, 50)); };
    const pressed = (row, word) => row.locator(".segs button", { hasText: word }).getAttribute("aria-pressed");

    test(`${engine} ${lang} ${width}: Show window is On under a closed Advanced, and Off sends on:false`, async (t) => {
      const { page, sent } = await open(t);
      const fold = page.locator("#setPage-general #generalMore");
      const row = fold.locator("#openWindowRow");
      await row.waitFor({ state: "attached" });
      assert.equal(await fold.evaluate((d) => d.open), false, "Advanced stays closed");
      const summary = fold.locator("summary");
      await reach(page, summary);
      await press(page, summary);
      await row.waitFor();
      await reach(page, row);
      assert.equal(await row.locator(".name").textContent(), w.name);
      for (const part of [".name", ".segs"]) {
        const fit = await row.locator(part).first().evaluate((e) => {
          const r = e.getBoundingClientRect();
          return e.scrollWidth <= e.clientWidth + 1 && r.width > 0 && r.left >= 0 && r.right <= innerWidth + 1;
        });
        assert.ok(fit, `${part} fits at ${width}`);
      }
      assert.equal(await row.locator("select").count(), 0, "no native <select>");
      assert.equal(await pressed(row, w.on), "true", "On by default");
      const before = await page.evaluate(() => [scrollX, scrollY, document.querySelector("#view-settings")?.scrollTop]);
      await press(page, row.locator(".segs button", { hasText: w.off }));
      await until(() => sent.length);
      assert.deepEqual(sent, [{ on: false }], "its own route alone, once");
      await row.locator(".segs button[aria-pressed=true]", { hasText: w.off }).waitFor();
      assert.deepEqual(await page.evaluate(() => [scrollX, scrollY, document.querySelector("#view-settings")?.scrollTop]), before, "the click moved nothing");
    });

    test(`${engine} ${lang} ${width}: Off saved opens Advanced, and On sends on:true`, async (t) => {
      const { page, sent } = await open(t, { openInTray: true });
      const fold = page.locator("#setPage-general #generalMore");
      const row = fold.locator("#openWindowRow");
      await row.waitFor();
      assert.equal(await fold.evaluate((d) => d.open), true, "Advanced opened by itself");
      await reach(page, row);
      assert.equal(await pressed(row, w.off), "true");
      await press(page, row.locator(".segs button", { hasText: w.on }));
      await until(() => sent.length);
      assert.deepEqual(sent, [{ on: true }]);
    });

    if (width === 420) test(`${engine} ${lang}: a browser's page has no Show window`, async (t) => {
      const { page } = await open(t, { openInTray: true }, true);
      await page.locator("#setPage-general #langPick").waitFor({ state: "attached" });
      assert.equal(await page.locator("#openWindowRow").isVisible(), false);
    });
  }
}
