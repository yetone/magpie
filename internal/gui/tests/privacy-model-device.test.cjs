// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Privacy & Security › Advanced: where Privacy Filter runs (gunmu0721 on
// X: it ran on the small card his display is on, filled its memory and
// lagged). The fold's "Runs the model on" picks, by the app's menu (no
// native select), Automatic, each GPU pf-serve lists with its memory, or
// the CPU; the pick is posted as privacy-model's device. While the GPUs are
// listed the page asks again. A pick made opens the fold by itself, and a
// GPU picked that isn't there any more says so. AstrLink Guard, and Privacy
// Filter not on disk, have no such row. In every language, in a wide window
// and a narrow one, on Chromium and WebKit; a click moves nothing.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { wheelTo, watchSettingsReads, settingsDrawn, reach } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const size = 1637572192;
const words = {
  en: { name: "Runs the model on", auto: "Automatic", autoNote: "The GPU with the most memory", cpuNote: "Slower, leaves the GPU free", igpu: "Integrated GPU", gone: "Vulkan5 isn't on this computer now" },
  zh: { name: "运行设备", auto: "自动", autoNote: "显存最大的显卡", cpuNote: "较慢，不占显卡", igpu: "集成显卡", gone: "这台电脑上现在没有 Vulkan5" },
  "zh-TW": { name: "執行裝置", auto: "自動", autoNote: "顯示記憶體最大的顯示卡", cpuNote: "較慢，不佔用顯示卡", igpu: "內顯", gone: "這台電腦上現在沒有 Vulkan5" },
  ja: { name: "実行デバイス", auto: "自動", autoNote: "メモリが最も多い GPU", cpuNote: "遅めですが、GPU を使いません", igpu: "内蔵 GPU", gone: "このコンピューターには今 Vulkan5 がありません" },
  de: { name: "Modell läuft auf", auto: "Automatisch", autoNote: "Die GPU mit dem meisten Speicher", cpuNote: "Langsamer, lässt die GPU frei", igpu: "Integrierte GPU", gone: "Vulkan5 ist gerade nicht auf diesem Computer" },
};
const gpus = [
  { id: "Vulkan0", description: "NVIDIA GeForce GT 1030", type: "gpu", memory: 2 * 1024 ** 3 },
  { id: "Vulkan1", description: "NVIDIA GeForce RTX 4090", type: "gpu", memory: 24 * 1024 ** 3 },
  { id: "Vulkan2", description: "Intel(R) UHD Graphics 770", type: "igpu", memory: 32 * 1024 ** 3 },
];

// model is the page's /api/privacy-model: the GPUs are listed by the
// second read, and a device posted is kept as magpie would
function serve(lang, model, posts) {
  // a system that reads images, so How it's found's Advanced starts folded
  const settings = () => ({ lang, theme: "light", redact: true, redactPersonal: false, imageReader: "Vision" });
  const state = { agents: [], profiles: [], settings: settings() };
  let reads = 0;
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/privacy-model") {
      if (r.request().method() === "POST") {
        const body = JSON.parse(r.request().postData());
        posts.push(body);
        if (body.do === "device") model.runOn = body.device || undefined;
      } else if (model.listing && ++reads >= 2) {
        model.listing = false;
        model.devices = gpus;
      }
      const out = { ...model };
      out.models = [{ ...out, models: undefined }];
      return json(out);
    }
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(engine, lang, width, model, posts) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 1400 } })).newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, model, posts));
  await watchSettingsReads(page);
  await page.goto("http://magpie.test/?view=settings&tab=privacy");
  await page.locator("#redactList .row").first().waitFor();
  await settingsDrawn(page);
  return { browser, page, errors };
}

const pf = () => ({ model: "privacy-filter", name: "Privacy Filter", supported: true, installed: true, on: true, running: true, gpu: true, device: "Vulkan0: NVIDIA GeForce GT 1030", deviceId: "Vulkan0", size, managedWeights: true, minScore: 0.5, defaultScore: 0.5, folder: "~/Library/Caches/magpie/pii" });
const view = () => [scrollX, scrollY, document.querySelector("#view-settings").scrollTop];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words))) {
    const w = words[lang];
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: the GPU is picked under Advanced, by the app's menu`, async (t) => {
        const posts = [], model = { ...pf(), listing: true };
        const { browser, page, errors } = await open(engine, lang, width, model, posts);
        t.after(() => browser.close());
        const box = page.locator("#privacyMore");
        await wheelTo(page, box, 300);
        const fold = box;
        await fold.waitFor();
        assert.equal(await fold.evaluate((d) => d.open), false, "closed with nothing picked");
        await box.locator("summary").click();
        const row = box.locator(".pm-device");
        await row.waitFor();
        assert.equal(await row.locator(".name").textContent(), w.name);
        assert.equal(await box.locator("select").count(), 0, "no native select");
        const pick = row.locator("button.pm-device-pick");
        assert.equal((await pick.textContent()).trim(), w.auto);
        const inside = await row.evaluate((r) => { const b = r.getBoundingClientRect(); return b.left >= 0 && b.right <= innerWidth; });
        assert(inside, "the row is inside the window");
        // the fold ends the page: the button wheeled to, as a reader does,
        // before the picks that must move nothing
        await reach(page, pick);
        const before = await page.evaluate(view);
        // the GPUs come with the page's next read, a second on: until
        // then the menu has Automatic and the CPU
        const menu = page.locator(".proto-menu");
        const deadline = Date.now() + 8000;
        for (;;) {
          await pick.click();
          await menu.waitFor();
          if (await menu.locator(".pm-item").count() === 5) break;
          assert.deepEqual(await menu.locator(".pm-item .pm-name").allTextContents(), [w.auto, "CPU"], "while listed");
          assert(Date.now() < deadline, "the GPUs never came");
          await page.keyboard.press("Escape");
          await page.waitForFunction(() => !document.querySelector(".proto-menu"));
          await page.waitForTimeout(100);
        }
        const got = await menu.evaluate((b) => ({
          head: b.querySelector(".pm-head")?.textContent,
          items: [...b.querySelectorAll(".pm-item")].map((i) => [i.querySelector(".pm-name").textContent, i.querySelector(".pm-note")?.textContent || "", i.classList.contains("on")]),
          inside: b.getBoundingClientRect().left >= 0 && b.getBoundingClientRect().right <= innerWidth,
        }));
        assert.equal(got.head, w.name);
        assert.deepEqual(got.items.map((i) => i[0]), [w.auto, ...gpus.map((g) => g.description), "CPU"]);
        assert.deepEqual(got.items.map((i) => i[2]), [true, false, false, false, false], "Automatic is ticked");
        assert.equal(got.items[0][1], w.autoNote);
        assert.match(got.items[1][1], /^2(\.0)? GB$/);
        assert.match(got.items[2][1], /^24(\.0)? GB$/);
        assert.equal(got.items[3][1], w.igpu);
        assert.equal(got.items[4][1], w.cpuNote);
        assert(got.inside, "the menu is inside the window");
        await menu.locator(".pm-item", { hasText: "RTX 4090" }).click();
        await page.waitForFunction(() => document.querySelector(".pm-device-pick")?.textContent.trim() === "NVIDIA GeForce RTX 4090");
        assert.deepEqual(posts.map((p) => [p.do, p.device]), [["device", "Vulkan1"]]);
        await pick.click();
        await menu.waitFor();
        await menu.locator(".pm-item", { hasText: "CPU" }).click();
        await page.waitForFunction(() => document.querySelector(".pm-device-pick")?.textContent.trim() === "CPU");
        await pick.click();
        await menu.waitFor();
        await menu.locator(".pm-item").first().click();
        await page.waitForFunction((auto) => document.querySelector(".pm-device-pick")?.textContent.trim() === auto, w.auto);
        assert.deepEqual(posts.map((p) => [p.do, p.device]), [["device", "Vulkan1"], ["device", "cpu"], ["device", ""]]);
        assert.deepEqual(await page.evaluate(view), before, "the picks moved nothing");
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: a pick opens the fold, and a GPU gone says so`, async (t) => {
        const model = { ...pf(), devices: gpus, runOn: "Vulkan5" };
        const { browser, page, errors } = await open(engine, lang, width, model, []);
        t.after(() => browser.close());
        const row = page.locator("#privacyMoreList .pm-device");
        await row.waitFor();
        assert.equal(await page.locator("#privacyMore").evaluate((d) => d.open), true, "open with a pick made");
        assert.equal((await row.locator("button.pm-device-pick").textContent()).trim(), "Vulkan5");
        assert.equal(await row.locator(".pm-device-gone").textContent(), w.gone);
        const cut = await row.locator(".pm-device-gone").evaluate((e) => e.scrollWidth > e.clientWidth + 1);
        assert(!cut, "the note is shown whole");
        assert.deepEqual(errors, []);
      });
    }

    test(`${engine} ${lang}: no row for AstrLink Guard, or Privacy Filter not downloaded`, async (t) => {
      for (const model of [{ ...pf(), model: "astrlink-guard", name: "AstrLink Guard", devices: undefined, runOn: undefined }, { ...pf(), installed: false, running: false, on: false }]) {
        const { browser, page, errors } = await open(engine, lang, 1100, model, []);
        try {
          await page.locator("#privacyMore").waitFor({ state: "attached" });
          assert.equal(await page.locator("#privacyMoreList .pm-device").count(), 0, `${model.model} installed=${model.installed}`);
          assert.deepEqual(errors, []);
        } finally {
          await browser.close();
        }
      }
    });
  }
}
