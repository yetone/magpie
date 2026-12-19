// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Privacy & Security's "Text in images" (rigentei on X): a row under how
// values are found, On unless the user turned it off, with Unavailable
// beside it where this computer has no reader for an image's text. A click
// on Off saves redactImagesOff with the rest of the settings as they were,
// and moves nothing. Holding back a request with an unread image is rare,
// so it sits under Advanced, folded, and goes while images are off. In
// every language, Chromium and WebKit, in a wide window and a narrow one.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const words = {
  en: { name: "Text in images", none: "Unavailable", strict: "Hold back requests with unread images", on: "On", off: "Off" },
  zh: { name: "图片中的文字", none: "不可用", strict: "图片无法识别时拦截请求", on: "开启", off: "关闭" },
  "zh-TW": { name: "圖片中的文字", none: "無法使用", strict: "圖片無法辨識時攔截請求", on: "開啟", off: "關閉" },
  ja: { name: "画像内の文字", none: "利用不可", strict: "読み取れない画像を含むリクエストを止める", on: "オン", off: "オフ" },
  de: { name: "Text in Bildern", none: "Nicht verfügbar", strict: "Anfragen mit ungelesenen Bildern zurückhalten", on: "An", off: "Aus" },
};

function serve(lang, saved, reader) {
  let settings = { lang, theme: "light", redact: true, redactPersonal: true, redactWords: ["Nightjar"], imageReader: reader };
  const state = { agents: [], profiles: [], settings };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") {
      if (r.request().method() === "POST") {
        // the server answers with what it read, the reader included
        settings = { ...JSON.parse(r.request().postData()), imageReader: reader };
        saved.push(JSON.parse(r.request().postData()));
      }
      return json(settings);
    }
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(engine, lang, width, saved, reader) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 1400 } })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, saved, reader));
  await watchSettingsReads(page);
  await page.goto("http://magpie.test/?view=settings&tab=privacy");
  await page.locator("#redactList .row").first().waitFor();
  await settingsDrawn(page);
  return { browser, page, errors };
}

const look = (page) => page.locator("#redactImagesRow").evaluate((r) => {
  const list = document.querySelector("#findList").getBoundingClientRect(), b = r.getBoundingClientRect();
  const more = document.querySelector("#redactImagesStrictRow")?.closest("details");
  return {
    name: r.querySelector(".name").textContent,
    sub: !!r.querySelector(".sub"),
    on: r.querySelector(".segs .opt.on")?.textContent,
    pill: r.querySelector(".static-pill")?.textContent || "",
    inside: b.left >= list.left - 1 && b.right <= list.right + 1,
    wide: document.documentElement.scrollWidth > document.documentElement.clientWidth,
    more: more ? { hidden: more.hidden, open: more.open, last: more.id === "privacyMore" && document.querySelector("#setPage-privacy").lastElementChild === more } : null,
    strict: document.querySelector("#redactImagesStrictRow .name")?.textContent || "",
  };
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) {
    for (const width of [1100, 640]) {
      test(`${engine} ${lang} ${width}px: text in images is masked unless turned off`, async (t) => {
        const saved = [];
        const { browser, page, errors } = await open(engine, lang, width, saved, "Vision");
        t.after(() => browser.close());
        const row = page.locator("#redactImagesRow");
        await reach(page, row);
        let m = await look(page);
        assert.equal(m.name, w.name);
        assert.equal(m.on, w.on, "on unless the user turned it off");
        assert.equal(m.pill, "", "read on this computer");
        assert(!m.sub, "no secondary words");
        assert(m.inside && !m.wide, "inside the page");
        assert.deepEqual(m.more, { hidden: false, open: false, last: true }, "the strict choice is folded under Privacy's Advanced, the page's last line");
        assert.equal(m.strict, w.strict);

        const before = await page.evaluate(() => [scrollX, scrollY, document.querySelector("#view-settings").scrollTop]);
        const b = await row.locator(".segs .opt", { hasText: w.off }).boundingBox();
        await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
        await page.waitForFunction(() => document.querySelector("#redactImagesRow .segs .opt.on")?.textContent === t("Off"));
        await new Promise((r) => setTimeout(r, 300));
        assert.equal(saved.length, 1, "one save");
        assert.equal(saved[0].redactImagesOff, true);
        assert.equal(saved[0].redactImagesStrict, false);
        assert.equal(saved[0].redactPersonal, true);
        assert.deepEqual(saved[0].redactWords, ["Nightjar"]);
        assert.deepEqual(await page.evaluate(() => [scrollX, scrollY, document.querySelector("#view-settings").scrollTop]), before, "the click moved nothing");
        m = await look(page);
        assert.equal(m.more, null, "nothing to hold back while images are off");
        assert.deepEqual(errors, []);
      });
    }
  }

  test(`${engine}: Unavailable where this computer can't read an image, and the strict choice saves`, async (t) => {
    const saved = [];
    const { browser, page, errors } = await open(engine, "en", 1100, saved, "");
    t.after(() => browser.close());
    await reach(page, page.locator("#redactImagesRow"));
    let m = await look(page);
    assert.equal(m.pill, "Unavailable");
    assert.equal(m.on, "On");
    assert.equal(m.more.open, true, "Advanced, where PP-OCR's download is, opens of itself where nothing reads images");
    const strict = page.locator("#redactImagesStrictRow .segs .opt", { hasText: "On" });
    await reach(page, strict);
    await strict.click();
    await page.waitForFunction(() => document.querySelector("#redactImagesStrictRow .segs .opt.on")?.textContent === "On");
    await new Promise((r) => setTimeout(r, 300));
    assert.equal(saved.length, 1);
    assert.equal(saved[0].redactImagesStrict, true);
    assert.equal(saved[0].redactImagesOff, false);
    m = await look(page);
    assert.equal(m.more.open, true, "the fold stays open after the save");
    assert.equal(await page.locator("#setPage-privacy details.adv-fold").count(), 1, "one fold");
    assert.deepEqual(errors, []);
  });
}
