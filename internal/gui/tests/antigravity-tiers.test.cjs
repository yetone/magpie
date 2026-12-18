// Run with Node's test runner and Playwright on the module path; see README.md.
// Antigravity's flash and flash-lite models (辰林鸭~ on Discord: its
// computer use and titles ran on the app's own flash pick, which they
// couldn't set): settings of the user's own (agent.Field.Own) that write
// the app's models.tiers, folded under Advanced in its settings, unset by
// default, picked from the app's menu with a search over magpie's models
// named as they are, and posted to /api/set. Off magpie the server sends
// neither (fieldsOf), so the fold has none. Chromium and WebKit, every
// language, wide and narrow; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, agentRow, openAgentSettings, pickItem } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const MODELS = Array.from({ length: 10 }, (_, i) => ({ value: `magpie/fake/m${i}`, label: `Model ${i}`, ref: `fake/m${i}`, group: "Fake" }));

function serve(lang, posts, fixture) {
  const settings = {
    theme: "light", lang, tray: "panel", currency: "usd", version: "0.1.900", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425", proxyNow: "none", proxySource: "none", visionModels: [], imageGenModels: [], titleModels: [], workbuddyCheckins: [], lanURLs: [], redactWords: [], trayUsageEvery: 3, compactAt: 400000,
  };
  const agy = () => {
    const a = agentRow("antigravity", "Antigravity");
    a.own = fixture.wired ? [
      { key: "flash", label: "flash model", value: fixture.flash, options: MODELS },
      { key: "flashlite", label: "flash-lite model", value: fixture.flashlite, options: MODELS },
    ] : [];
    return a;
  };
  const state = () => ({ agents: [agy(), agentRow("codex", "Codex")], profiles: [], settings: { lang, theme: "light" } });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state());
    if (url.pathname === "/api/set") {
      const body = req.postDataJSON();
      posts.push(body);
      fixture[body.field] = body.value;
      return json(state());
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    try {
      await route.fulfill({ body: await fs.readFile(file), contentType: { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)] });
    } catch {
      await route.fulfill({ status: 404, body: "" });
    }
  };
}

const W = {
  en: { advanced: "Advanced", flash: "Flash model", lite: "Flash-lite model", unset: "Not set", search: "Search models" },
  zh: { advanced: "高级", flash: "Flash 模型", lite: "Flash-Lite 模型", unset: "未设置", search: "搜索模型" },
  "zh-TW": { advanced: "進階", flash: "Flash 模型", lite: "Flash-Lite 模型", unset: "未設定", search: "搜尋模型" },
  ja: { advanced: "詳細設定", flash: "Flash モデル", lite: "Flash-Lite モデル", unset: "未設定", search: "モデルを検索" },
  de: { advanced: "Erweitert", flash: "Flash-Modell", lite: "Flash-Lite-Modell", unset: "Nicht festgelegt", search: "Modelle suchen" },
  ko: { advanced: "고급", flash: "Flash 모델", lite: "Flash-Lite 모델", unset: "미설정", search: "모델 검색" },
};

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(W);
const row = '.row.agent[data-id="antigravity"]';

for (const engine of engines) {
  for (const lang of langs) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: Antigravity's flash and flash-lite models are set under Advanced`, async (t) => {
        const w = W[lang];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [], fixture = { wired: true, flash: "", flashlite: "" };
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts, fixture));
        await watchSettingsReads(page);
        await page.goto("http://magpie.test/?view=agents");
        const agent = page.locator(row);
        await agent.waitFor();
        await openAgentSettings(page, "antigravity");
        assert.equal(await agent.locator('.field[data-key="flash"], .field[data-key="flashlite"]').count(), 0, "not pickers on the row");
        const fold = page.locator(`${row} details.own-fields`);
        await fold.waitFor();
        assert.equal(await fold.evaluate((d) => d.open), false, "folded by default");
        assert.equal((await fold.locator("summary").textContent()).trim(), w.advanced);
        await fold.locator("summary").click();
        const flash = fold.locator('.own-field[data-key="flash"]'), lite = fold.locator('.own-field[data-key="flashlite"]');
        await flash.waitFor();
        assert.equal(await flash.locator(".name").textContent(), w.flash);
        assert.equal(await lite.locator(".name").textContent(), w.lite);
        for (const r of [flash, lite]) {
          assert.equal((await r.locator("button.sess-pick").textContent()).trim(), w.unset, "unset: the app's own pick");
          assert.equal(await r.locator(".who").evaluate((e) => e.children.length), 1, "no line under the label");
        }
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "no sideways scroll");
        for (const r of [flash, lite]) {
          const b = await r.locator("button.sess-pick").boundingBox();
          assert(b && b.x >= 0 && b.x + b.width <= width, JSON.stringify(b));
        }

        const btn = flash.locator("button.sess-pick");
        await btn.click();
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".pm-name").allTextContents(), [w.unset, ...MODELS.map((m) => m.label)]);
        assert.equal(await menu.locator("input.sc-q").getAttribute("placeholder"), w.search, "a search over magpie's models");
        const box = await menu.boundingBox();
        assert(box && box.x >= 0 && box.x + box.width <= width, JSON.stringify(box));
        assert.equal(await page.locator("select").count(), 0, "no native select");
        await pickItem(page, menu.locator(".pm-item", { hasText: "Model 3" }).first());
        await page.waitForFunction((s) => document.querySelector(s)?.textContent.trim() === "Model 3", `${row} .own-field[data-key="flash"] button`);
        assert.deepEqual(posts, [{ agent: "antigravity", field: "flash", value: "magpie/fake/m3" }]);
        assert.equal((await lite.locator("button.sess-pick").textContent()).trim(), w.unset, "flash-lite stays unset");

        await btn.click();
        await menu.waitFor();
        await pickItem(page, menu.locator(".pm-item").first());
        await page.waitForFunction((v) => document.querySelector('.own-field[data-key="flash"] button')?.textContent.trim() === v, w.unset);
        assert.deepEqual(posts.at(-1), { agent: "antigravity", field: "flash", value: "" }, "Not set posts an empty value");

        // off magpie the server sends neither: nothing under Advanced for them
        fixture.wired = false;
        await page.goto("http://magpie.test/?view=agents");
        await page.locator(row).waitFor();
        await openAgentSettings(page, "antigravity");
        assert.equal(await page.locator(`${row} .own-field[data-key^="flash"]`).count(), 0);
        assert.deepEqual(errors, []);
      });
    }
  }
}
