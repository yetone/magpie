// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Privacy & Security has one Advanced (rigentei on X: the local model's
// Models folder had an Advanced at How it's found's foot, and PP-OCRv6
// with "Hold back requests with unread images" had another right under
// it; devjia on Discord: How it's found's Advanced and the page's own were
// two on one page). The one fold is the page's last line and holds, in the
// page's order, the local model's Models folder, PP-OCRv6, Hold back, New routing
// groups and how long recorded gateway conversations are kept. Where nothing reads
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
  en: { adv: "Advanced", folder: "Models folder", hold: "Hold back requests the local model hasn't read in full", ocr: "Read images with a local model", strict: "Hold back requests with unread images" },
  zh: { adv: "高级", folder: "模型文件夹", hold: "本地模型没读完时拦截请求", ocr: "用本地模型识别图片", strict: "图片无法识别时拦截请求" },
  "zh-TW": { adv: "進階", folder: "模型資料夾", hold: "本機模型沒讀完時攔截請求", ocr: "用本機模型辨識圖片", strict: "圖片無法辨識時攔截請求" },
  ja: { adv: "詳細設定", folder: "モデルのフォルダー", hold: "ローカルモデルが読み終えていないリクエストを止める", ocr: "ローカルモデルで画像を読み取る", strict: "読み取れない画像を含むリクエストを止める" },
  de: { adv: "Erweitert", folder: "Modellordner", hold: "Anfragen zurückhalten, die das lokale Modell nicht ganz gelesen hat", ocr: "Bilder mit lokalem Modell lesen", strict: "Anfragen mit ungelesenen Bildern zurückhalten" },
  ko: { adv: "고급", folder: "모델 폴더", hold: "로컬 모델이 다 읽지 못한 Request 차단", ocr: "로컬 모델로 이미지 읽기", strict: "읽지 못한 이미지가 있는 Request 차단" },
};
const model = { model: "astrlink-guard", name: "AstrLink Guard", supported: true, installed: true, on: true, running: true, size: 39e6, defaultScore: 0.8, minScore: 0.8, managedWeights: true, folder: "/root/.cache/magpie/pii" };

function serve(lang, system) {
  const settings = { lang, theme: "light", redact: true, redactPersonal: true, imageReader: system };
  const ocr = { model: "pp-ocr", name: "PP-OCRv6", managedWeights: true, supported: true, installed: true, on: true, size: 31190469, reader: "PP-OCRv6", system };
  ocr.models = [{ ...ocr }];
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

// every Advanced on the Privacy page that shows, with the names of the
// rows each holds, and whether it is the page's last line
const folds = (page) => page.evaluate(() => {
  const pg = document.querySelector("#setPage-privacy");
  const shown = [...pg.children].filter((n) => n.getClientRects().length);
  const out = [...pg.querySelectorAll("details.adv-fold")].filter((d) => d.getClientRects().length).map((d) => ({
    label: d.querySelector(":scope > summary").textContent.trim(),
    open: d.open,
    rows: [...d.querySelectorAll(".row .name")].map((x) => x.textContent.trim()),
    last: shown.at(-1) === d,
  }));
  return { folds: out, wide: document.documentElement.scrollWidth > document.documentElement.clientWidth };
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words))) {
    const w = words[lang];
    for (const width of [1100, 420]) {
      for (const system of ["", "Vision"]) {
        test(`${engine} ${lang} ${width}px ${system || "no reader"}: Privacy has one Advanced`, async (t) => {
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
          await page.locator("#redactNewGroupsRow").waitFor({ state: "attached" });
          await page.locator("#gatewayKeepMBRow").waitFor({ state: "attached" });
          await page.locator("#skillCheckRow").waitFor({ state: "attached" });
          const keep = await page.evaluate(() => [t("New routing groups"), t("Keep recorded gateway conversations"), t("Disk space for recorded gateway conversations"), t("Check plugins and skills before use")]);
          let m = await folds(page);
          assert.equal(m.folds.length, 1, `one Advanced, not ${JSON.stringify(m.folds)}`);
          const [f] = m.folds;
          assert.equal(f.label, w.adv);
          assert(f.last, "Advanced is the page's last line");
          assert.deepEqual(f.rows, [w.folder, w.hold, w.ocr, w.strict, ...keep], "the local model's two, the local image reader's, the images' own, the new groups', the gateway's, then the skill check's");
          assert.equal(f.open, !system, system ? "folded where the system reads images" : "open where nothing reads images");
          if (system) {
            const sum = page.locator("#privacyMore > summary");
            await reach(page, sum);
            await sum.click();
            await page.waitForFunction(() => document.querySelector("#privacyMore")?.open);
          }
          await reach(page, page.locator("#redactImagesStrictRow"));
          m = await folds(page);
          assert(!m.wide, "nothing wider than the window");
          // a draw replaced before its model was read (settings read again)
          // answers late, with its rows gone: the fold keeps its rows
          const kept = await page.evaluate(() => {
            window.pmFolder(document.createElement("div"), document.createElement("div"), { supported: true, folder: "/x" }, () => {});
            return document.querySelectorAll("#privacyMoreList > .pm-folder").length;
          });
          assert.equal(kept, 1, "a late answer for rows gone changed the fold");
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.locator("#setPage-privacy").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `one-advanced-${engine}-${lang}-${width}-${system || "none"}.png`) });
          }
          assert.deepEqual(errors, []);
        });
      }
    }
  }
}
