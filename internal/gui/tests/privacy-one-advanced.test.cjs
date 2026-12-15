// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Privacy › How it's found has one Advanced (rigentei on X: the
// local model's Models folder had an Advanced at the card's foot, and
// PP-OCRv6 with "Hold back requests with unread images" had another right
// under it, two folds of model settings one after the other). The one fold
// is the card's last line and holds, in the card's order, the local
// model's Models folder, PP-OCRv6 and Hold back. Where nothing reads
// images (Docker) it is open of itself; where the system reads them it is
// folded, and opening it shows all three. In every language, in a wide
// window and a narrow one, on Chromium and WebKit; `MAGPIE_ASSETS` selects
// older assets to see it fail, `BROWSER` and `LANGS` narrow a run, and
// `ARTIFACT_DIR` keeps a screenshot of each.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const words = {
  en: { adv: "Advanced", folder: "Models folder", strict: "Hold back requests with unread images" },
  zh: { adv: "高级", folder: "模型文件夹", strict: "图片无法识别时拦截请求" },
  "zh-TW": { adv: "進階", folder: "模型資料夾", strict: "圖片無法辨識時攔截請求" },
  ja: { adv: "詳細設定", folder: "モデルのフォルダー", strict: "読み取れない画像を含むリクエストを止める" },
  de: { adv: "Erweitert", folder: "Modellordner", strict: "Anfragen mit ungelesenen Bildern zurückhalten" },
};
const model = { model: "astrlink-guard", name: "AstrLink Guard", supported: true, installed: true, on: true, running: true, size: 39e6, defaultScore: 0.8, minScore: 0.8, managedWeights: true, folder: "/root/.cache/magpie/pii" };

function serve(lang, system) {
  const settings = { lang, theme: "light", redact: true, redactPersonal: true, imageReader: system };
  const ocr = { model: "pp-ocr", name: "PP-OCRv6", managedWeights: true, supported: true, installed: true, size: 31190469, reader: "PP-OCRv6", system };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/privacy-model") return json({ ...model, models: [model] });
    if (url.pathname === "/api/image-reader") return json(ocr);
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

// every Advanced from How it's found's head to the next section's, with the
// names of the rows each holds, and the open ones' rows in sight
const folds = (page) => page.evaluate(() => {
  const find = document.querySelector("#findList");
  const out = [];
  for (let n = find.previousElementSibling.nextElementSibling; n && !n.matches(".row-head"); n = n.nextElementSibling) {
    for (const d of n.matches("details.adv-fold") ? [n] : n.querySelectorAll("details.adv-fold")) {
      out.push({
        label: d.querySelector(":scope > summary").textContent.trim(),
        open: d.open,
        rows: [...d.querySelectorAll(".row .name")].map((x) => x.textContent.trim()),
        last: find.lastElementChild === d.parentElement,
      });
    }
  }
  return { folds: out, wide: document.documentElement.scrollWidth > document.documentElement.clientWidth };
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words))) {
    const w = words[lang];
    for (const width of [1100, 420]) {
      for (const system of ["", "Vision"]) {
        test(`${engine} ${lang} ${width}px ${system || "no reader"}: How it's found has one Advanced`, async (t) => {
          const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
          t.after(() => browser.close());
          const page = await (await browser.newContext({ viewport: { width, height: 1400 } })).newPage();
          page.setDefaultTimeout(8000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, system));
          await watchSettingsReads(page);
          await page.goto("http://magpie.test/?view=settings&tab=privacy");
          await page.locator("#redactList .row").first().waitFor();
          await settingsDrawn(page);
          // every part drawn: the local model's, PP-OCR's and the images'
          await page.locator("#imageReaderRow").waitFor({ state: "attached" });
          await page.locator(".pm-folder").waitFor({ state: "attached" });
          await page.locator("#redactImagesStrictRow").waitFor({ state: "attached" });
          let m = await folds(page);
          assert.equal(m.folds.length, 1, `one Advanced, not ${JSON.stringify(m.folds)}`);
          const [f] = m.folds;
          assert.equal(f.label, w.adv);
          assert(f.last, "Advanced is the card's last line");
          assert.deepEqual(f.rows, [w.folder, "PP-OCRv6", w.strict], "the local model's, PP-OCR's, then the images' own");
          assert.equal(f.open, !system, system ? "folded where the system reads images" : "open where nothing reads images");
          if (system) {
            const sum = page.locator("#findMore > summary");
            await reach(page, sum);
            await sum.click();
            await page.waitForFunction(() => document.querySelector("#findMore")?.open);
          }
          await reach(page, page.locator("#redactImagesStrictRow"));
          m = await folds(page);
          assert(!m.wide, "nothing wider than the window");
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.locator("#findList").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `one-advanced-${engine}-${lang}-${width}-${system || "none"}.png`) });
          }
          assert.deepEqual(errors, []);
        });
      }
    }
  }
}
