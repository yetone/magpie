// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Privacy & Security › Advanced: "Hold back requests the local
// model hasn't read in full" (#12019). Its row is there while a local
// model is on, a plugin's with no folder of its own too, and while the
// choice is set, so it can always be taken back; never with the model off.
// A click saves it, and nothing else it was sent changes; set, the fold
// opens by itself. In every language, in a wide window and a narrow one, on
// Chromium and WebKit; a click moves nothing.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, reach } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const words = {
  en: { name: "Hold back requests the local model hasn't read in full", on: "On" },
  zh: { name: "本地模型没读完时拦截请求", on: "开启" },
  "zh-TW": { name: "本機模型沒讀完時攔截請求", on: "開啟" },
  ja: { name: "ローカルモデルが読み終えていないリクエストを止める", on: "オン" },
  de: { name: "Anfragen zurückhalten, die das lokale Modell nicht ganz gelesen hat", on: "An" },
  ko: { name: "로컬 모델이 다 읽지 못한 Request 차단", on: "켬" },
};

// saved holds each POST of /api/settings, and the page reads back the last
function serve(lang, model, kept, saved) {
  // a system that reads images, so Advanced starts folded
  let settings = { lang, theme: "light", redact: true, redactPersonal: true, redactImagesStrict: false, imageReader: "Vision", ...kept };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") {
      if (r.request().method() === "POST") {
        const body = JSON.parse(r.request().postData());
        saved.push(body);
        settings = { ...settings, ...body };
      }
      return json(settings);
    }
    if (url.pathname === "/api/privacy-model") return json({ ...model, models: [model] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(engine, lang, width, model, kept, saved) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 1400 } })).newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, model, kept, saved));
  await watchSettingsReads(page);
  await page.goto("http://magpie.test/?view=settings&tab=privacy");
  await page.locator("#redactList .row").first().waitFor();
  await settingsDrawn(page);
  // the image rows are Advanced's own part, there whatever the model is
  await page.locator("#redactImagesStrictRow").waitFor({ state: "attached" });
  return { browser, page, errors };
}

const guard = (more) => ({ model: "astrlink-guard", name: "AstrLink Guard", supported: true, installed: true, on: true, running: true, size: 1, managedWeights: true, folder: "/Users/me/.cache/magpie/pii", ...more });
const view = () => [scrollX, scrollY, document.querySelector("#view-settings").scrollTop];
const row = "#privacyMoreList > #redactModelStrictRow";

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words))) {
    const w = words[lang];
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: a click under Advanced saves it`, async (t) => {
        const saved = [];
        const { browser, page, errors } = await open(engine, lang, width, guard(), {}, saved);
        t.after(() => browser.close());
        await page.locator(row).waitFor({ state: "attached" });
        const box = page.locator("#privacyMore");
        assert.equal(await box.evaluate((d) => d.open), false, "folded with the choice not made");
        await reach(page, box.locator("summary"));
        await box.locator("summary").click();
        assert.equal(await page.locator(`${row} .name`).textContent(), w.name);
        const on = page.locator(`${row} .segs .opt`).nth(1);
        assert.equal(await on.textContent(), w.on);
        await reach(page, on);
        const fits = await page.locator(row).evaluate((r) => [...r.querySelectorAll(".name, .segs")].every((e) => {
          const b = e.getBoundingClientRect();
          return b.left >= 0 && b.right <= innerWidth && e.scrollWidth <= e.clientWidth + 1;
        }));
        assert(fits, "the row is whole inside the window");
        const before = await page.evaluate(view);
        await on.click();
        await page.waitForFunction((r) => document.querySelector(`${r} .segs .opt.on`) === document.querySelectorAll(`${r} .segs .opt`)[1], row);
        assert.equal(saved.length, 1);
        assert.equal(saved[0].redactModelStrict, true);
        assert.equal(saved[0].redactImagesStrict, false, "the images' own choice is as it was");
        assert.deepEqual(await page.evaluate(view), before, "the click moved nothing");
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.locator("#setPage-privacy").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `model-strict-${engine}-${lang}-${width}.png`) });
        }
        assert.deepEqual(errors, []);
      });
    }
  }

  test(`${engine}: there while a model is on or the choice is set, and another save keeps it`, async () => {
    for (const [name, model, kept, there] of [
      ["a plugin's model, with no folder", guard({ model: "acme", name: "Acme", folder: "", managedWeights: false }), {}, true],
      ["the model off", guard({ on: false, running: false }), {}, false],
      ["the model off, the choice set", guard({ on: false, running: false }), { redactModelStrict: true }, true],
      ["a plugin's model off, the choice set", guard({ folder: "", on: false, running: false }), { redactModelStrict: true }, true],
      ["the choice set", guard(), { redactModelStrict: true }, true],
    ]) {
      const saved = [];
      const { browser, page, errors } = await open(engine, "en", 1100, model, kept, saved);
      try {
        if (model.folder) await page.locator("#privacyMoreList > .pm-folder").waitFor({ state: "attached" });
        else if (there) await page.locator(row).waitFor({ state: "attached" });
        assert.equal(await page.locator(row).count(), there ? 1 : 0, name);
        if (kept.redactModelStrict) {
          assert.equal(await page.locator("#privacyMore").evaluate((d) => d.open), true, `${name}: open with the choice made`);
          assert.equal(await page.locator(`${row} .segs .opt.on`).textContent(), "On", name);
          // another setting saved leaves this one as it is
          const images = page.locator("#redactImagesStrictRow .segs .opt", { hasText: "On" });
          await reach(page, images);
          await images.click();
          await page.waitForFunction(() => document.querySelector("#redactImagesStrictRow .segs .opt.on")?.textContent === "On");
          assert.equal(saved[0].redactModelStrict, true, `${name}: another save dropped it`);
          // and it can be taken back
          const off = page.locator(`${row} .segs .opt`, { hasText: "Off" });
          await reach(page, off);
          await off.click();
          await page.waitForFunction(() => document.querySelector("#redactModelStrictRow .segs .opt.on")?.textContent !== "On");
          assert.equal(saved[1].redactModelStrict, false, name);
        }
        assert.deepEqual(errors, [], name);
      } finally {
        await browser.close();
      }
    }
  });
}
