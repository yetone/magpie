// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Privacy & Security's local model rows (#privacyModelRow and
// #imageReaderRow, ErEbus on Discord): on a phone-wide screen in web UI,
// turning a downloaded local model off adds Delete model beside the model
// picker and Off/On switch. Without max-width: 100% and wrapping on
// .val.pm-val, .prefs .val's 60% cap pushed the Off/On switch past the
// right edge of the viewport so On could not be clicked. Both engines,
// every language, phone width (360px) and narrow desktop width (420px).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { wheelTo, watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const size = 1637572192;
const words = {
  en: { on: "On", off: "Off", del: "Delete model" },
  zh: { on: "开启", off: "关闭", del: "删除模型" },
  "zh-TW": { on: "開啟", off: "關閉", del: "刪除模型" },
  ja: { on: "オン", off: "オフ", del: "モデルを削除" },
  de: { on: "An", off: "Aus", del: "Modell löschen" },
};

function serve(lang, web, pm, ocr, posts) {
  const settings = { lang, theme: "light", redact: true, redactPersonal: false, imageReader: "Apple Vision" };
  const state = { agents: [], profiles: [], settings };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/privacy-model") {
      if (r.request().method() === "POST") {
        const body = JSON.parse(r.request().postData());
        posts.push(["pm", body.do]);
        if (body.do === "on") pm.on = true;
        if (body.do === "off") pm.on = false;
      }
      const models = [
        { model: "astrlink-guard", name: "AstrLink Guard", supported: true, installed: true, on: pm.on, size: 39e6, managedWeights: true },
        { model: "privacy-filter", name: "Privacy Filter", supported: true, installed: false, on: false, size, managedWeights: true },
      ];
      return json({ ...models[0], models });
    }
    if (url.pathname === "/api/image-reader") {
      if (r.request().method() === "POST") {
        const body = JSON.parse(r.request().postData());
        posts.push(["ocr", body.do]);
        if (body.do === "on") ocr.on = true;
        if (body.do === "off") ocr.on = false;
      }
      const item = { model: "pp-ocr-v5", name: "PP-OCR v5", supported: true, installed: true, on: ocr.on, size: 15e6, system: "Apple Vision", reader: ocr.on ? "PP-OCR v5" : "Apple Vision" };
      return json({ ...item, models: [item] });
    }
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const fit = (page, sel) => page.evaluate((sel) => {
  const r = document.querySelector(sel);
  const rb = r.getBoundingClientRect();
  const list = r.closest(".list").getBoundingClientRect();
  const val = r.querySelector(".val.pm-val");
  const vb = val.getBoundingClientRect();
  const kids = [...val.children].map((c) => {
    const b = c.getBoundingClientRect();
    return { cls: c.className, text: c.textContent.trim(), left: Math.round(b.left), right: Math.round(b.right), inRow: b.left >= rb.left - 1 && b.right <= rb.right + 1, inView: b.left >= 0 && b.right <= innerWidth + 1 };
  });
  return {
    wide: document.documentElement.scrollWidth - document.documentElement.clientWidth,
    rowInList: rb.left >= list.left - 1 && rb.right <= list.right + 1,
    valInRow: vb.left >= rb.left - 1 && vb.right <= rb.right + 1,
    kids,
  };
}, sel);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) {
    for (const [width, web] of [[360, true], [420, false]]) {
      test(`${engine} ${lang} ${width}px (${web ? "web" : "window"}): turned-off downloaded local model rows stay inside the screen and On is clickable`, async (t) => {
        const posts = [], pm = { on: false }, ocr = { on: false };
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 900 } })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, web, pm, ocr, posts));
        await watchSettingsReads(page);
        await page.goto("http://magpie.test/?view=settings&tab=privacy");
        await page.locator("#privacyModelRow .val.pm-val button.text").waitFor();
        await settingsDrawn(page);

        // #privacyModelRow (off, installed: picker + Delete model + Off/On)
        await wheelTo(page, page.locator("#privacyModelRow"), 300);
        const pmFit = await fit(page, "#privacyModelRow");
        assert.equal(pmFit.wide, 0, `no horizontal page overflow: ${JSON.stringify(pmFit)}`);
        assert(pmFit.rowInList && pmFit.valInRow, `row/val inside card: ${JSON.stringify(pmFit)}`);
        assert.equal(pmFit.kids.length, 3, `picker + delete + segs: ${JSON.stringify(pmFit.kids)}`);
        for (const k of pmFit.kids) assert(k.inRow && k.inView, `child inside row and viewport: ${JSON.stringify(k)}`);
        assert(pmFit.kids[1].text === w.del, `delete button shown: ${JSON.stringify(pmFit.kids)}`);

        // Clicking On actually reaches the control and turns it back on
        await page.locator("#privacyModelRow .segs .opt", { hasText: new RegExp(`^${w.on}$`) }).click();
        await page.waitForFunction((on) => document.querySelector("#privacyModelRow .segs .opt.on")?.textContent === on, w.on);

        // Open Privacy's Advanced fold and verify sibling #imageReaderRow too
        const more = page.locator("#privacyMore");
        await wheelTo(page, more, 300);
        if (!(await more.evaluate((d) => d.open))) await more.locator("summary").click();
        await page.locator("#imageReaderRow .val.pm-val button.text").waitFor();
        await wheelTo(page, page.locator("#imageReaderRow"), 300);
        const ocrFit = await fit(page, "#imageReaderRow");
        assert.equal(ocrFit.wide, 0, `no horizontal page overflow on ocr: ${JSON.stringify(ocrFit)}`);
        assert(ocrFit.rowInList && ocrFit.valInRow, `ocr row/val inside card: ${JSON.stringify(ocrFit)}`);
        assert.equal(ocrFit.kids.length, 3, `ocr picker + delete + segs: ${JSON.stringify(ocrFit.kids)}`);
        for (const k of ocrFit.kids) assert(k.inRow && k.inView, `ocr child inside row and viewport: ${JSON.stringify(k)}`);
        await page.locator("#imageReaderRow .segs .opt", { hasText: new RegExp(`^${w.on}$`) }).click();
        await page.waitForFunction((on) => document.querySelector("#imageReaderRow .segs .opt.on")?.textContent === on, w.on);

        assert.deepEqual(posts, [["pm", "on"], ["ocr", "on"]]);
        assert.deepEqual(errors, []);
      });
    }
  }
}
