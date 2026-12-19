// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Privacy & Security's Read images with a local model (rigentei on X: it
// was a row named PP-OCRv6 with Download and Delete model; asked to look
// like Find with a local model): PP-OCR, a reader for the text in images
// that runs on this computer, picked in the app's menu (PP-OCRv6 alone so
// far) beside Off and On. On downloads it once, its progress read each
// second, and has images read by it; off has them read by the system's
// own reader (Vision here), or by nothing where it has none (Docker),
// which the row says and Text in images' Unavailable shows; off with it on
// disk offers Delete model, which asks first. A PP-OCR downloaded before
// there was a switch is on. The row is under Advanced on every system:
// open where nothing reads images yet, folded where the system does.
// Nothing it does moves the page. Its model's menu sits as far from Off
// and On as Find with a local model's (rigentei on X: it sat against
// them). In every language, Chromium and WebKit, in a wide window and a
// narrow one; `MAGPIE_ASSETS` selects older
// assets to see it fail, `BROWSER` narrows a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const words = {
  en: { name: "Read images with a local model", none: "Unavailable", del: "Delete model", ok: "Delete", cancel: "Cancel", off: "Off", on: "On",
    offNone: "Off: nothing on this computer reads images. Turning it on downloads", offNoneGot: "Off: nothing on this computer reads images. The model is downloaded", offVision: "Off: images are read by Vision. Turning it on downloads", reading: "Reads text in images (", downloading: "Downloading the model:" },
  zh: { name: "用本地模型识别图片", none: "不可用", del: "删除模型", ok: "删除", cancel: "取消", off: "关闭", on: "开启",
    offNone: "已关闭，这台电脑无法识别图片。开启后会下载一次", offNoneGot: "已关闭，这台电脑无法识别图片。模型已下载", offVision: "已关闭，图片由 Vision 识别。开启后会下载一次", reading: "正在识别图片中的文字（", downloading: "正在下载模型：" },
  "zh-TW": { name: "用本機模型辨識圖片", none: "無法使用", del: "刪除模型", ok: "刪除", cancel: "取消", off: "關閉", on: "開啟",
    offNone: "已關閉，這台電腦無法辨識圖片。開啟後會下載一次", offNoneGot: "已關閉，這台電腦無法辨識圖片。模型已下載", offVision: "已關閉，圖片由 Vision 辨識。開啟後會下載一次", reading: "正在辨識圖片中的文字（", downloading: "正在下載模型：" },
  ja: { name: "ローカルモデルで画像を読み取る", none: "利用不可", del: "モデルを削除", ok: "削除", cancel: "キャンセル", off: "オフ", on: "オン",
    offNone: "オフ。このコンピュータでは画像を読み取れません。オンにすると", offNoneGot: "オフ。このコンピュータでは画像を読み取れません。モデルはダウンロード済み", offVision: "オフ。画像は Vision で読み取ります。オンにすると", reading: "画像内の文字を読み取っています（", downloading: "モデルをダウンロード中：" },
  de: { name: "Bilder mit lokalem Modell lesen", none: "Nicht verfügbar", del: "Modell löschen", ok: "Löschen", cancel: "Abbrechen", off: "Aus", on: "An",
    offNone: "Aus. Dieser Computer kann keine Bilder lesen. Einschalten lädt einmalig", offNoneGot: "Aus. Dieser Computer kann keine Bilder lesen. Das Modell ist geladen", offVision: "Aus. Bilder liest Vision. Einschalten lädt einmalig", reading: "Liest Text in Bildern (", downloading: "Modell wird geladen:" },
  ko: { name: "로컬 모델로 이미지 읽기", none: "사용할 수 없음", del: "모델 삭제", ok: "삭제", cancel: "취소", off: "끔", on: "켬",
    offNone: "끔. 이 컴퓨터에서는 이미지를 읽을 수 없어요. 켜면", offNoneGot: "끔. 이 컴퓨터에서는 이미지를 읽을 수 없어요. 모델은 다운로드되어 있어요", offVision: "끔. 이미지는 Vision에서 읽어요. 켜면", reading: "이미지 속 텍스트를 읽어요(", downloading: "모델 다운로드 중:" },
};
const SIZE = 31190469;

// serve answers as magpie does: on is PP-OCR on disk (or downloading)
// and not turned off; the reader images are read by is PP-OCR while it is
// on and on disk, else the system's; a download is done after two reads
// of its state. installed starts it on disk with nothing saved, as for a
// user who downloaded it before there was a switch.
function serve(lang, system, did, installed = false, find = [findModel]) {
  const ocr = { model: "pp-ocr", name: "PP-OCRv6", managedWeights: true, supported: true, installed, size: SIZE, system };
  let turnedOff = false;
  const now = () => {
    ocr.on = !turnedOff && (ocr.installed || !!ocr.downloading);
    ocr.reader = ocr.on && ocr.installed ? "PP-OCRv6" : system;
    const { models, ...one } = ocr;
    ocr.models = [one];
    return ocr;
  };
  let settings = { lang, theme: "light", redact: true, redactPersonal: true, imageReader: now().reader };
  const state = { agents: [], profiles: [], settings };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") {
      if (r.request().method() === "POST") settings = JSON.parse(r.request().postData());
      return json({ ...settings, imageReader: now().reader });
    }
    if (url.pathname === "/api/image-reader") {
      if (r.request().method() === "POST") {
        const { do: doing, model } = JSON.parse(r.request().postData());
        did.push(model ? `${doing} ${model}` : doing);
        if (doing === "on") {
          turnedOff = false;
          if (!ocr.installed) Object.assign(ocr, { downloading: true, done: 0, total: SIZE });
        }
        if (doing === "off") turnedOff = true;
        if (doing === "off" || doing === "cancel") Object.assign(ocr, { downloading: false, done: 0, total: 0 });
        if (doing === "remove") ocr.installed = false;
      } else if (ocr.downloading) {
        ocr.done += SIZE / 2;
        if (ocr.done >= SIZE) Object.assign(ocr, { downloading: false, done: 0, total: 0, installed: true });
      }
      return json(now());
    }
    // Find with a local model, on as by default, whose controls the row's
    // are compared with
    if (url.pathname === "/api/privacy-model") return json({ ...findModel, models: find });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(engine, lang, width, system, did, installed, find) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 1400 } })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, system, did, installed, find));
  await watchSettingsReads(page);
  await page.goto("http://magpie.test/?view=settings&tab=privacy");
  await page.locator("#redactList .row").first().waitFor();
  await settingsDrawn(page);
  return { browser, page, errors };
}

const look = (page) => page.evaluate(() => {
  const r = document.querySelector("#imageReaderRow");
  if (!r) return null;
  const list = r.parentElement.getBoundingClientRect(), b = r.getBoundingClientRect();
  const val = r.querySelector(".val"), find = document.querySelector("#privacyModelRow .val");
  return {
    name: r.querySelector(".name")?.textContent,
    sub: r.querySelector(".sub")?.textContent,
    pick: r.querySelector(".val > button.sess-pick.pm-model")?.textContent || "",
    seg: r.querySelector(".val .segs .opt.on")?.textContent || "",
    buttons: [...r.querySelectorAll(".val > button.text")].map((x) => x.textContent),
    // its controls, by kind, in order: Find with a local model's are a
    // picker in the app's menu, then Off and On
    like: find && val ? [...val.children].map((x) => x.className.replace(/\s*\bopen\b/, "")).join("|") : "",
    afterImages: r.previousElementSibling?.id === "redactImagesRow",
    inAdvanced: r.parentElement.id === "privacyMoreList",
    inside: !!val && b.left >= list.left - 1 && b.right <= list.right + 1 && [...val.children].every((x) => x.getBoundingClientRect().right <= b.right + 1),
    wide: document.documentElement.scrollWidth > document.documentElement.clientWidth,
    pill: document.querySelector("#redactImagesRow .static-pill")?.textContent || "",
    rows: document.querySelectorAll("#imageReaderRow").length,
  };
});
const findModel = { model: "astrlink-guard", name: "AstrLink Guard", supported: true, installed: true, on: true, running: true, size: 39e6, defaultScore: 0.8, minScore: 0.8, managedWeights: true, folder: "/root/.cache/magpie/pii" };
// Find with a local model with a second model to pick, so its row shows
// the model's menu beside Off and On as the images row does
const twoFind = [findModel, { model: "privacy-filter", name: "Privacy Filter", supported: true, installed: false, size: 1.3e9 }];
// how each row's controls sit (rigentei on X: the images row's model menu
// sat against Off and On, Find with a local model's a gap apart): the
// space between the menu and Off and On, and how the row's line wraps
const spacing = (page) => page.evaluate(() => Object.fromEntries(["#privacyModelRow", "#imageReaderRow"].map((id) => {
  const r = document.querySelector(id), p = r.querySelector(".val > .pm-model").getBoundingClientRect(), s = r.querySelector(".val > .segs").getBoundingClientRect();
  const sub = getComputedStyle(r.querySelector(".who .sub")), b = r.getBoundingClientRect();
  return [id, { gap: Math.round((s.left - p.right) * 10) / 10, wrap: `${sub.whiteSpace} ${sub.overflowWrap}`, inside: s.right <= b.right + 1 && p.left >= b.left - 1, level: Math.abs((p.top + p.bottom) / 2 - (s.top + s.bottom) / 2) <= 1 }];
})));
// where the page is scrolled, and how far the view can scroll
const where = (page) => page.evaluate(() => {
  const v = document.querySelector("#view-settings");
  return { x: scrollX, y: scrollY, top: v.scrollTop, end: v.scrollHeight - v.clientHeight };
});
// nothing moved the page: where the view was, unless the row's shorter
// line took that place away at the page's foot, then the foot
const unmoved = (now, before, why) => assert.deepEqual([now.x, now.y, now.top], [before.x, before.y, Math.min(before.top, now.end)], why);
const sub = (page, s, timeout) => page.waitForFunction((s) => document.querySelector("#imageReaderRow .sub")?.textContent.startsWith(s), s, timeout ? { timeout } : undefined);
const seg = (page, v) => page.locator("#imageReaderRow .segs .opt", { hasText: new RegExp(`^${v}$`) });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) {
    for (const width of [1100, 640]) {
      test(`${engine} ${lang} ${width}px: turned on where the system has no reader, off, and deleted`, async (t) => {
        const did = [];
        const { browser, page, errors } = await open(engine, lang, width, "", did);
        t.after(() => browser.close());
        await page.locator("#imageReaderRow").waitFor();
        await reach(page, page.locator("#imageReaderRow"));
        let m = await look(page);
        assert.equal(m.name, w.name);
        assert(m.inAdvanced && !m.afterImages, "under Advanced");
        assert.equal(await page.locator("#privacyMore").evaluate((d) => d.open), true, "open, with nothing to read images yet");
        assert.equal(m.pick, "PP-OCRv6", "the model, picked in the app's menu");
        assert.equal(m.seg, w.off);
        assert.deepEqual(m.buttons, []);
        assert(m.sub.startsWith(w.offNone), m.sub);
        assert.equal(m.pill, w.none);
        assert(m.inside && !m.wide, "inside the page");

        // the row is near the page's foot: On is wheeled clear of the
        // view's floating ends too, as a reader would
        await reach(page, seg(page, w.on));
        const before = await where(page);
        await seg(page, w.on).click();
        await sub(page, w.downloading);
        m = await look(page);
        assert.equal(m.seg, w.on);
        assert.deepEqual(m.buttons, [w.cancel], "Cancel while it downloads");
        // read again each second until it is on disk
        await sub(page, w.reading, 6000);
        m = await look(page);
        assert.equal(m.seg, w.on);
        assert.deepEqual(m.buttons, [], "no Delete model while it is on");
        assert.equal(m.pill, "", "read on this computer now");
        assert.equal(m.rows, 1);
        unmoved(await where(page), before, "the download moved nothing");

        await seg(page, w.off).click();
        await sub(page, w.offNoneGot);
        m = await look(page);
        assert.equal(m.seg, w.off);
        assert.equal(m.pill, w.none, "unread again, turned off");
        assert.deepEqual(m.buttons, [w.del]);
        assert(m.inside && !m.wide, "inside the page with Delete model too");

        await reach(page, page.locator("#imageReaderRow .val > button.text"));
        await page.locator("#imageReaderRow .val > button.text").click();
        await page.locator("dialog.action-confirm button", { hasText: new RegExp(`^${w.ok}$`) }).click();
        await sub(page, w.offNone);
        m = await look(page);
        assert.deepEqual(m.buttons, []);
        assert.equal(m.pill, w.none);
        assert.equal(await page.locator("#privacyMore").evaluate((d) => d.open), true, "still open");
        assert.deepEqual(did, ["on", "off", "remove"]);
        assert.deepEqual(errors, []);
      });
    }

    test(`${engine} ${lang}: under Advanced where the system reads images, off till turned on`, async (t) => {
      const did = [];
      const { browser, page, errors } = await open(engine, lang, 640, "Vision", did);
      t.after(() => browser.close());
      await page.locator("#imageReaderRow").waitFor({ state: "attached" });
      let m = await look(page);
      assert(m.inAdvanced && !m.afterImages, "under Advanced");
      assert.equal(await page.locator("#privacyMore").evaluate((d) => d.open), false, "folded");
      await reach(page, page.locator("#privacyMore > summary"));
      await page.locator("#privacyMore > summary").click();
      await reach(page, page.locator("#imageReaderRow"));
      m = await look(page);
      assert.equal(m.name, w.name);
      assert(m.sub.startsWith(w.offVision), m.sub);
      assert.equal(m.seg, w.off);
      assert.equal(m.pill, "");
      assert(m.inside && !m.wide, "inside the page");
      assert.deepEqual(did, []);
      assert.deepEqual(errors, []);
    });
  }

  for (const lang of Object.keys(words)) {
    test(`${engine} ${lang}: the model's menu sits as far from Off and On as Find with a local model's, wide and narrow`, async (t) => {
      const { browser, page, errors } = await open(engine, lang, 1100, "", [], false, twoFind);
      t.after(() => browser.close());
      await page.locator("#imageReaderRow .val > .pm-model").waitFor();
      await page.locator("#privacyModelRow .val > .pm-model").waitFor();
      for (const width of [1100, 640]) {
        await page.setViewportSize({ width, height: 1400 });
        await reach(page, page.locator("#imageReaderRow"));
        const m = await spacing(page), find = m["#privacyModelRow"], img = m["#imageReaderRow"];
        assert.equal(img.gap, find.gap, `${width}px: the images row's menu and Off/On as far apart as Find with a local model's`);
        assert(find.gap >= 6, `${width}px: a gap, not touching (${find.gap})`);
        assert.equal(img.wrap, find.wrap, `${width}px: the row's line wraps as Find with a local model's`);
        assert.equal(img.wrap, "normal anywhere", `${width}px: a download or an error read in full`);
        for (const [id, x] of Object.entries(m)) assert(x.inside && x.level, `${width}px: ${id}'s controls inside the row, on one line: ${JSON.stringify(m)}`);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth), false, `${width}px: no sideways scroll`);
      }
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: a PP-OCR downloaded before there was a switch is on, its model in the app's menu`, async (t) => {
    const did = [];
    const { browser, page, errors } = await open(engine, "en", 1100, "Vision", did, true);
    t.after(() => browser.close());
    await page.locator("#imageReaderRow").waitFor({ state: "attached" });
    await reach(page, page.locator("#privacyMore > summary"));
    await page.locator("#privacyMore > summary").click();
    await reach(page, page.locator("#imageReaderRow"));
    await sub(page, words.en.reading);
    const m = await look(page);
    assert.equal(m.seg, "On");
    assert.deepEqual(m.buttons, []);
    await page.locator("#privacyModelRow .val .segs").waitFor();
    assert.equal(m.like, "sess-pick pm-model|segs", "the same controls as Find with a local model's");
    await reach(page, page.locator("#imageReaderRow .pm-model"));
    await page.locator("#imageReaderRow .pm-model").click();
    const item = page.locator(".sess-menu .pm-item", { hasText: "PP-OCRv6" });
    await item.waitFor();
    assert.equal(await page.locator(".sess-menu .pm-item").count(), 1, "PP-OCRv6 alone so far");
    assert.match(await item.textContent(), /downloaded/);
    await page.keyboard.press("Escape");
    assert.deepEqual(did, [], "nothing turned off or downloaded by drawing it");
    assert.deepEqual(errors, []);
  });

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

  test(`${engine}: images turned off take the row away`, async (t) => {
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
