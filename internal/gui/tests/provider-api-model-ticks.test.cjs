// Run with Node's test runner and Playwright on the module path; see README.md.
// 南京最清纯 on Discord (zh): in Qwen (China)'s editor the embedding models
// under 嵌入模型 couldn't be ticked. They were pale outlined pills, the look
// of an unticked image model just above them, and a click did nothing.
// Now an editor's embedding, rerank, speech-to-text and text-to-speech
// models are ticked as its image and video models are: every one ticked
// to start with, as each is served, a click unticking it and ticking it
// back, Select all / Select none over a list of two or more, and Save
// writing the unticked ones as hiddenApiModels. Reopened, the editor shows
// them as saved. Every language, wide and at a phone's width, both
// engines; the API is faked here, with the reporter's model ids.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const fetched = new Date(Date.now() - 3600e3).toISOString();
const embedIds = ["qwen3.7-text-embedding-flash", "qwen3.7-text-embedding"];
const rerankIds = ["qwen3.7-text-rerank"];
const speechIds = ["qwen3-tts-flash", "qwen3-tts-flash-realtime"];
const drawIds = ["qwen-image-2.0-pro", "qwen-image-2.0", "wan2.7-image-pro", "wan2.7-image"];

function qwen(hidden) {
  return {
    id: "qwen-cn", name: "Qwen (China)", icon: "qwen-color", preset: "qwen-cn", host: "", chat: "https://dashscope.aliyuncs.com/compatible-mode/v1", responses: "", anthropic: "", catalog: "alibaba",
    models: [{ id: "qwen3.7-max", name: "Qwen3.7 Max", on: true }, { id: "qwen3.7-plus", name: "Qwen3.7 Plus", on: true }],
    chosen: [], fetched, agents: [], fallback: [], headers: {}, takesListOff: true,
    key: { set: true, masked: "sk-…a1b2", optional: false }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", ready: true,
    draws: drawIds.length, drawIds, hiddenDrawers: [],
    embedIds, rerankIds, speechIds, apiModels: true, hiddenApiModels: hidden.api,
  };
}

function serve(lang, saves) {
  // gone-embedding: unticked once, no longer listed
  const hidden = { api: ["gone-embedding"] };
  const providers = () => ({ providers: [qwen(hidden)], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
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
      saves.push(body.hiddenApiModels);
      if (body.hiddenApiModels) hidden.api = body.hiddenApiModels;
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
  en: { save: "Save", all: "Select all", none: "Select none", embed: "Embedding models", rerank: "Rerank models", tts: "Text to speech" },
  zh: { save: "保存", all: "全选", none: "全不选", embed: "嵌入模型", rerank: "重排序模型", tts: "文字转语音" },
  "zh-TW": { save: "儲存", all: "全選", none: "全不選", embed: "嵌入模型", rerank: "重排序模型", tts: "文字轉語音" },
  ja: { save: "保存", all: "すべて選択", none: "選択をすべて解除", embed: "埋め込みモデル", rerank: "リランクモデル", tts: "テキストから音声" },
  de: { save: "Speichern", all: "Alle auswählen", none: "Keine auswählen", embed: "Embedding-Modelle", rerank: "Rerank-Modelle", tts: "Text zu Sprache" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": embedding, rerank and speech models are ticked as image models are", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(words)) {
      const w = words[lang];
      for (const width of [1000, 360]) {
        await t.test(`${lang} at ${width}px`, async () => {
          const saves = [];
          const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, saves));
          await page.goto("http://magpie.test/?view=providers");
          const editor = page.locator("#modal:not([hidden]) .editor");
          // the field labelled label (field(): the label, then its box), its chips by name
          const field = (label) => editor.locator("label", { hasText: new RegExp("^" + label + "$") }).locator("xpath=following-sibling::div[1]");
          const chip = (label, id) => field(label).locator(".mchip", { hasText: new RegExp("^" + id.replace(/\./g, "\\.") + "$") });
          const pressed = (label) => field(label).locator(".mchip").evaluateAll((cs) => cs.map((c) => [c.textContent, c.getAttribute("aria-pressed")]));
          const open = async () => {
            await page.locator(".row.provider", { hasText: "Qwen (China)" }).first().click();
            await chip(w.embed, embedIds[0]).waitFor();
          };
          await open();

          // every one ticked to start with, as each is served
          assert.deepEqual(await pressed(w.embed), embedIds.map((id) => [id, "true"]), "the embedding models start ticked");
          assert.deepEqual(await pressed(w.rerank), rerankIds.map((id) => [id, "true"]));
          assert.deepEqual(await pressed(w.tts), speechIds.map((id) => [id, "true"]));
          // the reporter's click: it unticks, and a second ticks it back
          await chip(w.embed, embedIds[0]).click();
          assert.equal(await chip(w.embed, embedIds[0]).getAttribute("aria-pressed"), "false", "a click unticks it");
          assert.equal(await chip(w.embed, embedIds[0]).evaluate((c) => c.classList.contains("on")), false);
          await chip(w.embed, embedIds[0]).click();
          assert.equal(await chip(w.embed, embedIds[0]).getAttribute("aria-pressed"), "true", "a second click ticks it back");
          assert.equal(await chip(w.embed, embedIds[0]).evaluate((c) => c.classList.contains("on")), true);
          // the rerank and speech rows the same way
          await chip(w.rerank, rerankIds[0]).click();
          assert.deepEqual(await pressed(w.rerank), [[rerankIds[0], "false"]]);
          await chip(w.tts, speechIds[1]).click();
          assert.deepEqual(await pressed(w.tts), [[speechIds[0], "true"], [speechIds[1], "false"]]);
          // Select none and Select all over the embedding models alone
          await field(w.embed).getByRole("button", { name: w.none, exact: true }).click();
          assert.deepEqual(await pressed(w.embed), embedIds.map((id) => [id, "false"]));
          await field(w.embed).getByRole("button", { name: w.all, exact: true }).click();
          assert.deepEqual(await pressed(w.embed), embedIds.map((id) => [id, "true"]));
          await chip(w.embed, embedIds[1]).click();
          // a phone's width: the chips stay inside the editor
          const fit = await editor.evaluate((ed) => {
            const e = ed.getBoundingClientRect();
            return [...ed.querySelectorAll(".mchip")].every((c) => { const r = c.getBoundingClientRect(); return r.width === 0 || (r.left >= e.left - 1 && r.right <= e.right + 1); });
          });
          assert.equal(fit, true, "a chip runs out of the editor");
          assert.equal(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), 0);

          await editor.getByRole("button", { name: w.save, exact: true }).click();
          await editor.waitFor({ state: "detached" });
          assert.deepEqual(saves.at(-1)?.slice().sort(), ["gone-embedding", embedIds[1], rerankIds[0], speechIds[1]].sort(), "Save sends the unticked ones, the gone one kept");
          await open();
          assert.deepEqual(await pressed(w.embed), [[embedIds[0], "true"], [embedIds[1], "false"]], "reopened as saved");
          assert.deepEqual(await pressed(w.rerank), [[rerankIds[0], "false"]]);
          assert.deepEqual(await pressed(w.tts), [[speechIds[0], "true"], [speechIds[1], "false"]]);
          assert.equal(await page.locator("select").count(), 0);
          assert.deepEqual(errors, []);
          await page.context().close();
        });
      }
    }
  });
}
