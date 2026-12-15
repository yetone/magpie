// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Privacy's PP-OCR (rigentei on X): a reader for the text in
// images that runs on this computer, downloaded once. Its row is under
// Advanced on every system (it was beside "Text in images" in Docker and
// under Advanced on Windows): where the system has no reader of its own
// Advanced is open, and Text in images' Unavailable goes once PP-OCR is
// downloaded and comes back once it is deleted; where the system has
// one, Advanced is folded.
// Download shows its progress, read each second, then Delete model,
// which asks first. Nothing it does moves the page. In every language,
// Chromium and WebKit, in a wide window and a narrow one.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const words = {
  en: { none: "Unavailable", download: "Download", del: "Delete model", ok: "Delete", offer: "Reads text in images on this computer:", instead: "Reads text in images in place of Vision:", on: "Reads text in images (", downloading: "Downloading the model:" },
  zh: { none: "不可用", download: "下载", del: "删除模型", ok: "删除", offer: "在这台电脑上识别图片中的文字：", instead: "代替 Vision 识别图片中的文字：", on: "正在识别图片中的文字（", downloading: "正在下载模型：" },
  "zh-TW": { none: "無法使用", download: "下載", del: "刪除模型", ok: "刪除", offer: "在這台電腦上辨識圖片中的文字：", instead: "代替 Vision 辨識圖片中的文字：", on: "正在辨識圖片中的文字（", downloading: "正在下載模型：" },
  ja: { none: "利用不可", download: "ダウンロード", del: "モデルを削除", ok: "削除", offer: "このコンピュータで画像内の文字を読み取ります：", instead: "Vision の代わりに画像内の文字を読み取ります：", on: "画像内の文字を読み取っています（", downloading: "モデルをダウンロード中：" },
  de: { none: "Nicht verfügbar", download: "Herunterladen", del: "Modell löschen", ok: "Löschen", offer: "Liest Text in Bildern auf diesem Computer:", instead: "Liest Text in Bildern anstelle von Vision:", on: "Liest Text in Bildern (", downloading: "Modell wird geladen:" },
};
const SIZE = 31190469;

// serve answers as magpie does: the reader images are read by is PP-OCR
// once it is downloaded, else the system's; a download is done after two
// reads of its state.
function serve(lang, system, did) {
  const ocr = { model: "pp-ocr", name: "PP-OCRv6", managedWeights: true, supported: true, installed: false, size: SIZE, reader: system, system };
  let settings = { lang, theme: "light", redact: true, redactPersonal: true, imageReader: system };
  const state = { agents: [], profiles: [], settings };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") {
      if (r.request().method() === "POST") settings = JSON.parse(r.request().postData());
      return json({ ...settings, imageReader: ocr.reader });
    }
    if (url.pathname === "/api/image-reader") {
      if (r.request().method() === "POST") {
        const { do: doing } = JSON.parse(r.request().postData());
        did.push(doing);
        if (doing === "download") Object.assign(ocr, { downloading: true, done: 0, total: SIZE });
        if (doing === "remove") Object.assign(ocr, { installed: false, reader: system });
      } else if (ocr.downloading) {
        ocr.done += SIZE / 2;
        if (ocr.done >= SIZE) Object.assign(ocr, { downloading: false, done: 0, total: 0, installed: true, reader: "PP-OCRv6" });
      }
      return json(ocr);
    }
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(engine, lang, width, system, did) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 1400 } })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, system, did));
  await watchSettingsReads(page);
  await page.goto("http://magpie.test/?view=settings&tab=privacy");
  await page.locator("#redactList .row").first().waitFor();
  await settingsDrawn(page);
  return { browser, page, errors };
}

const look = (page) => page.evaluate(() => {
  const r = document.querySelector("#imageReaderRow");
  if (!r) return null;
  const list = r.parentElement.getBoundingClientRect(), b = r.getBoundingClientRect(), btn = r.querySelector("button.text").getBoundingClientRect();
  return {
    name: r.querySelector(".name").textContent,
    sub: r.querySelector(".sub").textContent,
    button: r.querySelector("button.text").textContent,
    afterImages: r.previousElementSibling?.id === "redactImagesRow",
    inAdvanced: r.parentElement.id === "privacyMoreList",
    inside: b.left >= list.left - 1 && b.right <= list.right + 1 && btn.right <= b.right + 1,
    wide: document.documentElement.scrollWidth > document.documentElement.clientWidth,
    pill: document.querySelector("#redactImagesRow .static-pill")?.textContent || "",
    rows: document.querySelectorAll("#imageReaderRow").length,
  };
});
const where = (page) => page.evaluate(() => [scrollX, scrollY, document.querySelector("#view-settings").scrollTop]);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) {
    for (const width of [1100, 640]) {
      test(`${engine} ${lang} ${width}px: PP-OCR downloaded where the system has no reader, and deleted`, async (t) => {
        const did = [];
        const { browser, page, errors } = await open(engine, lang, width, "", did);
        t.after(() => browser.close());
        await page.locator("#imageReaderRow").waitFor();
        await reach(page, page.locator("#imageReaderRow"));
        let m = await look(page);
        assert.equal(m.name, "PP-OCRv6");
        assert(m.inAdvanced && !m.afterImages, "under Advanced");
        assert.equal(await page.locator("#privacyMore").evaluate((d) => d.open), true, "open, with nothing to read images yet");
        assert(m.sub.startsWith(w.offer), m.sub);
        assert.equal(m.button, w.download);
        assert.equal(m.pill, w.none);
        assert(m.inside && !m.wide, "inside the page");

        // the row ends the page: the button is wheeled clear of the view's
        // floating ends too, as a reader would
        await reach(page, page.locator("#imageReaderRow button.text"));
        const before = await where(page);
        await page.locator("#imageReaderRow button.text").click();
        await page.waitForFunction((s) => document.querySelector("#imageReaderRow .sub")?.textContent.startsWith(s), w.downloading);
        // read again each second until it is on disk
        await page.waitForFunction((s) => document.querySelector("#imageReaderRow .sub")?.textContent.startsWith(s), w.on, { timeout: 6000 });
        m = await look(page);
        assert.equal(m.button, w.del);
        assert.equal(m.pill, "", "read on this computer now");
        assert.equal(m.rows, 1);
        assert.deepEqual(await where(page), before, "the download moved nothing");

        await page.locator("#imageReaderRow button.text").click();
        await page.locator("dialog.action-confirm button", { hasText: new RegExp(`^${w.ok}$`) }).click();
        await page.waitForFunction((s) => document.querySelector("#imageReaderRow button.text")?.textContent === s, w.download);
        m = await look(page);
        assert.equal(m.pill, w.none, "unread again once it is deleted");
        assert.equal(await page.locator("#privacyMore").evaluate((d) => d.open), true, "still open");
        assert.deepEqual(did, ["download", "remove"]);
        assert.deepEqual(errors, []);
      });
    }

    test(`${engine} ${lang}: PP-OCR under Advanced where the system reads images`, async (t) => {
      const did = [];
      const { browser, page, errors } = await open(engine, lang, 640, "Vision", did);
      t.after(() => browser.close());
      await page.locator("#imageReaderRow").waitFor({ state: "attached" });
      let m = await look(page);
      assert(m.inAdvanced && !m.afterImages, "under Advanced");
      assert.equal(await page.locator("#privacyMore").evaluate((d) => d.open), false, "folded");
      await page.locator("#privacyMore > summary").click();
      await reach(page, page.locator("#imageReaderRow"));
      m = await look(page);
      assert(m.sub.startsWith(w.instead), m.sub);
      assert.equal(m.pill, "");
      assert(m.inside && !m.wide, "inside the page");
      assert.deepEqual(did, []);
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: Advanced closed by hand stays closed`, async (t) => {
    const { browser, page, errors } = await open(engine, "en", 1100, "", []);
    t.after(() => browser.close());
    await page.locator("#imageReaderRow").waitFor();
    await reach(page, page.locator("#privacyMore > summary"));
    await page.locator("#privacyMore > summary").click();
    await page.waitForFunction(() => document.querySelector("#privacyMore")?.open === false);
    for (const v of ["Off", "On"]) {
      const opt = page.locator("#redactImagesRow .segs .opt", { hasText: v });
      await reach(page, opt);
      await opt.click();
      await page.waitForFunction((v) => document.querySelector("#redactImagesRow .segs .opt.on")?.textContent === v, v);
    }
    await page.locator("#imageReaderRow").waitFor({ state: "attached" });
    assert.equal(await page.locator("#privacyMore").evaluate((d) => d.open), false);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: images turned off take PP-OCR's row away`, async (t) => {
    const { browser, page, errors } = await open(engine, "en", 1100, "", []);
    t.after(() => browser.close());
    await page.locator("#imageReaderRow").waitFor();
    const off = page.locator("#redactImagesRow .segs .opt", { hasText: "Off" });
    await reach(page, off);
    await off.click();
    await page.waitForFunction(() => document.querySelector("#redactImagesRow .segs .opt.on")?.textContent === "Off");
    await new Promise((r) => setTimeout(r, 300));
    assert.equal(await page.locator("#imageReaderRow").count(), 0);
    assert.deepEqual(errors, []);
  });
}
