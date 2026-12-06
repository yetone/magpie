// Run with Node's test runner and Playwright on the module path; see README.md.
// jimlee0824v2 on X (zh-TW): an OpenRouter editor's text models had
// 全選 / 全不選, but its ~35 image models under 影像模型 had neither, so
// each had to be unticked by hand. Now Image models and Video models each
// have the chat models' Select all / Select none row, the same buttons in
// the same .mbulk row: Select none unticks every model of that list alone,
// Select all ticks them back, and Save writes them as hiddenDrawers /
// hiddenVideomakers. A hidden id the list no longer has stays hidden, and
// a list of one model has no row. Every language, wide and at a phone's
// width, both engines; the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const fetched = new Date(Date.now() - 3600e3).toISOString();
const drawIds = ["doubao-seedream-5-0-pro-260628", "doubao-seedream-5-0-flash-260915", "doubao-seedream-4-5-251128"];
const filmIds = ["doubao-seedance-2-0-260128", "doubao-seedance-2-0-fast-260128"];

function providerFor(hidden) {
  return {
    id: "volcengine-2", name: "Volcengine Ark", icon: "volcengine", preset: "volcengine", host: "", chat: "https://ark.cn-beijing.volces.com/api/v3", responses: "", anthropic: "", catalog: "",
    models: [{ id: "doubao-seed-2-1-pro-260915", name: "Doubao Seed 2.1 Pro", on: true }, { id: "doubao-seed-2-1-lite-260915", name: "Doubao Seed 2.1 Lite", on: true }],
    chosen: [], fetched, agents: [], fallback: [], headers: {},
    key: { set: true, masked: "ark-…one", optional: false }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", ready: true,
    draws: drawIds.length, drawIds, hiddenDrawers: hidden.images, filmIds: hidden.films || filmIds, hiddenVideomakers: hidden.videos,
  };
}

function serve(lang, saves, films) {
  // gone-image: hidden once, no longer listed
  const hidden = { images: ["doubao-seedream-4-5-251128", "gone-image"], videos: [], films };
  const providers = () => ({ providers: [providerFor(hidden)], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true,textSize:100};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", textSize: 100 } });
    if (url.pathname === "/api/settings") return json({ lang, theme: "light", textSize: 100, fx: { rate: 7.2, at: new Date().toISOString(), stale: false } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname === "/api/provider/save") {
      const body = req.postDataJSON();
      saves.push({ images: body.hiddenDrawers, videos: body.hiddenVideomakers, chosen: body.chosen });
      if (body.hiddenDrawers) hidden.images = body.hiddenDrawers;
      if (body.hiddenVideomakers) hidden.videos = body.hiddenVideomakers;
      return json(providers());
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [], models: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const words = {
  en: { save: "Save", all: "Select all", none: "Select none", images: "Image models" },
  zh: { save: "保存", all: "全选", none: "全不选", images: "图像模型" },
  "zh-TW": { save: "儲存", all: "全選", none: "全不選", images: "影像模型" },
  ja: { save: "保存", all: "すべて選択", none: "選択をすべて解除", images: "画像モデル" },
  de: { save: "Speichern", all: "Alle auswählen", none: "Keine auswählen", images: "Bildmodelle" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": image and video models have the chat models' Select all / Select none", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const open = async (lang, width, saves, films) => {
      const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.errors = [];
      page.on("pageerror", (e) => page.errors.push(e.message));
      await page.route("**/*", serve(lang, saves, films));
      await page.goto("http://magpie.test/?view=providers");
      const editor = page.locator("#modal:not([hidden]) .editor");
      page.openEditor = async () => {
        await page.locator(".row.provider", { hasText: "Volcengine Ark" }).first().click();
        await editor.locator(".mchips.drawers .mchip").first().waitFor();
      };
      await page.openEditor();
      return [page, editor];
    };
    for (const lang of Object.keys(words)) {
      const w = words[lang];
      for (const width of [1000, 360]) {
        await t.test(`${lang} at ${width}px: Select none and Select all over each media list`, async () => {
          const saves = [];
          const [page, editor] = await open(lang, width, saves);
          const ticked = (cls) => editor.locator(`.mchips.${cls} .mchip.on`).evaluateAll((cs) => cs.map((c) => c.textContent));
          const bulkOf = (cls) => editor.locator(`.models:has(> .mchips.${cls}) > .mbulk`);
          const btn = (cls, name) => bulkOf(cls).getByRole("button", { name, exact: true });
          for (const cls of ["drawers", "videomakers"]) {
            assert.equal(await bulkOf(cls).count(), 1, cls + " has its row");
            assert.deepEqual(await bulkOf(cls).locator("button").allTextContents(), [w.all, w.none], cls + ": the chat models' words");
          }
          // the same look as the chat models' row: classes and computed style
          const look = (sel) => editor.locator(sel).first().evaluate((b) => { const s = getComputedStyle(b); return [b.className, s.fontSize, s.fontWeight, s.color, s.height, s.borderRadius, getComputedStyle(b.parentElement).gap]; });
          const chat = await look(`.models:has(> .mchips:not(.drawers):not(.videomakers)) > .mbulk > button.text.action`);
          assert.deepEqual(await look(`.models:has(> .mchips.drawers) > .mbulk > button`), chat, "looks like the chat models' Select all");
          assert.deepEqual(await ticked("drawers"), drawIds.slice(0, 2));
          await btn("drawers", w.none).click();
          assert.deepEqual(await ticked("drawers"), [], "Select none unticks every image model");
          assert.deepEqual(await ticked("videomakers"), filmIds, "and leaves the video models be");
          assert.equal(await editor.locator(`.mchips.drawers .mchip[aria-pressed="true"]`).count(), 0);
          await btn("videomakers", w.none).click();
          assert.deepEqual(await ticked("videomakers"), []);
          await btn("videomakers", w.all).click();
          assert.deepEqual(await ticked("videomakers"), filmIds);
          // a phone's width: the row and the chips stay inside the editor
          const fit = await editor.evaluate((ed) => {
            const e = ed.getBoundingClientRect();
            return [...ed.querySelectorAll(".mbulk button, .mchips.drawers .mchip")].every((c) => { const r = c.getBoundingClientRect(); return r.left >= e.left - 1 && r.right <= e.right + 1; });
          });
          assert.equal(fit, true, "a button or chip runs out of the editor");
          assert.equal(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), 0);
          await editor.getByRole("button", { name: w.save, exact: true }).click();
          await editor.waitFor({ state: "detached" });
          assert.deepEqual(saves.at(-1).images.slice().sort(), ["gone-image", ...drawIds].sort(), "every listed image model hidden, the gone one kept");
          assert.deepEqual(saves.at(-1).videos, []);
          await page.openEditor();
          assert.deepEqual(await ticked("drawers"), [], "reopened as saved");
          await btn("drawers", w.all).click();
          assert.deepEqual(await ticked("drawers"), drawIds);
          await editor.getByRole("button", { name: w.save, exact: true }).click();
          await editor.waitFor({ state: "detached" });
          assert.deepEqual(saves.at(-1).images, ["gone-image"], "Select all ticks the listed ones, a gone one stays hidden");
          assert.equal(await page.locator("select").count(), 0);
          assert.deepEqual(page.errors, []);
          await page.context().close();
        });
      }
      await t.test(`${lang}: a list of one model has no row`, async () => {
        const [page, editor] = await open(lang, 1000, [], ["doubao-seedance-2-0-260128"]);
        await editor.locator(".mchips.videomakers .mchip").waitFor();
        assert.equal(await editor.locator(".models:has(> .mchips.videomakers)").count(), 0);
        assert.equal(await editor.locator(".models:has(> .mchips.drawers) > .mbulk").count(), 1);
        assert.deepEqual(page.errors, []);
        await page.context().close();
      });
    }
  });
}
