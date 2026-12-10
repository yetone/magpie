// Run with Node's test runner and Playwright on the module path; see README.md.
// GoldenLoaf12h on X: one fallback for every provider, so a task never stops
// when some provider's model can't be used. Settings › Models › Routing
// starts with Fallback models: numbered chips for settings' fallback, in
// order. Add offers every model and routing group the model picker has and
// none listed, a chip's picker changes or removes it, and each save sends
// the list. One saved that magpie no longer serves shows by its id. Every
// language; wide and at a phone's width; Chromium and WebKit; no backend,
// the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, pickItem, watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

function settingsPayload(lang, over) {
  return {
    theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", textSize: 100,
    dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
    codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "", workbuddyCheckin: false, noStats: false,
    trayUsage: "", trayUsageEvery: 3, vision: "", imageGen: "",
    version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", login: false,
    visionModels: [], workbuddyCheckins: [], lanURLs: [],
    titleModels: [
      { id: "openai/gpt-5-mini", name: "GPT-5 mini", provider: "openai", providerName: "OpenAI", icon: "openai" },
      { id: "deepseek/deepseek-v4", name: "DeepSeek V4", provider: "deepseek", providerName: "DeepSeek", icon: "deepseek" },
      { id: "group/backup", name: "Backup", provider: "", providerName: "Backup", icon: "" },
    ],
    fallback: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
    ...over,
  };
}

function server(lang, cur, posted) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true,textSize:100};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", textSize: 100 }, fx: cur.fx });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") {
        const body = JSON.parse(req.postData() || "{}");
        posted.push(body);
        Object.assign(cur, body);
      }
      return json(cur);
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const want = {
  en: { name: "Fallback models", sub: "For every provider, after its own fallbacks", add: "Add", remove: "Remove" },
  zh: { name: "备用模型", sub: "所有供应商通用，排在各自的备用之后", add: "添加", remove: "移除" },
  "zh-TW": { name: "備用模型", sub: "所有供應商通用，排在各自的備用之後", add: "新增", remove: "移除" },
  ja: { name: "フォールバックモデル", sub: "すべてのプロバイダ共通。各自のフォールバックの後に使われます", add: "追加", remove: "削除" },
  de: { name: "Fallback-Modelle", sub: "Für jeden Anbieter, nach seinen eigenen Fallbacks", add: "Hinzufügen", remove: "Entfernen" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Settings sets the models every provider falls back to", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const shots = [];
    t.after(async () => {
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        for (const [name, buf] of shots) await fs.writeFile(path.join(process.env.ARTIFACT_DIR, `${engine}-fallback-all-${name}.png`), buf);
      }
      await browser.close();
    });
    const open = async (lang, cur, width, posted) => {
      const context = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.errors = [];
      page.on("pageerror", (e) => page.errors.push(e.message));
      await page.route("**/*", server(lang, cur, posted));
      // opening Settings reads them twice and the second draw replaces
      // the row: a press on Add before it lands on a button that is gone
      // by the release, and #pop stays shut (#9283)
      await watchSettingsReads(page);
      await page.goto("http://magpie.test/?view=settings&tab=models");
      await settingsDrawn(page);
      await page.locator("#routeList #fallbackAllRow").waitFor({ state: "attached" });
      return page;
    };
    // reached as a reader scrolls, then pressed
    const click = async (page, loc) => {
      await reach(page, loc);
      const b = await loc.boundingBox();
      await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
    };
    const chips = (page) => page.locator("#fallbackAllRow .searcher-then-pick").allInnerTexts().then((xs) => xs.map((x) => x.replace(/\s+/g, " ").trim()));
    const fits = (page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    for (const lang of Object.keys(want)) {
      const w = want[lang];
      for (const width of [1100, 400]) {
        await t.test(`${lang} at ${width}px: models and groups are added, changed and removed in order`, async () => {
          const posted = [];
          const page = await open(lang, settingsPayload(lang, {}), width, posted);
          const row = page.locator("#fallbackAllRow");
          assert.equal(await page.locator("#routeList > .row").first().getAttribute("id"), "fallbackAllRow", "first in Routing");
          assert.equal((await row.locator(".name").textContent()).trim(), w.name);
          assert.equal((await row.locator(".sub").textContent()).trim(), w.sub);
          assert.deepEqual(await chips(page), []);
          const add = row.locator(".searcher-then-add");
          assert.equal((await add.textContent()).trim(), w.add);
          assert.equal(await fits(page), 0, "no sideways scroll");

          await click(page, add);
          await page.locator("#pop").waitFor({ state: "visible" });
          let items = await page.locator("#list li:not(.group)").allInnerTexts();
          assert.equal(items.length, 3, items.join(" | "));
          assert(items.some((x) => x.includes("Backup")), items.join(" | "));
          await pickItem(page, page.locator("#list li:not(.group)", { hasText: "DeepSeek V4" }));
          await page.waitForFunction(() => document.querySelectorAll("#fallbackAllRow .searcher-then-pick").length === 1);
          assert.deepEqual(posted.at(-1).fallback, ["deepseek/deepseek-v4"]);
          assert.deepEqual(await chips(page), ["1. DeepSeek V4 · DeepSeek"]);

          // Add leaves out the one listed
          await click(page, row.locator(".searcher-then-add"));
          await page.locator("#pop").waitFor({ state: "visible" });
          items = await page.locator("#list li:not(.group)").allInnerTexts();
          assert.equal(items.length, 2, items.join(" | "));
          assert(!items.some((x) => x.includes("DeepSeek V4")), items.join(" | "));
          await pickItem(page, page.locator("#list li:not(.group)", { hasText: "Backup" }));
          await page.waitForFunction(() => document.querySelectorAll("#fallbackAllRow .searcher-then-pick").length === 2);
          assert.deepEqual(posted.at(-1).fallback, ["deepseek/deepseek-v4", "group/backup"]);
          assert.equal(await fits(page), 0);
          shots.push([`${lang}-${width}`, await page.screenshot({ fullPage: true })]);

          // a chip changes in its place
          await click(page, row.locator(".searcher-then-pick").first());
          await page.locator("#pop").waitFor({ state: "visible" });
          await pickItem(page, page.locator("#list li:not(.group)", { hasText: "GPT-5 mini" }));
          await page.waitForFunction(() => document.querySelector("#fallbackAllRow .searcher-then-pick")?.textContent.includes("GPT-5 mini"));
          assert.deepEqual(posted.at(-1).fallback, ["openai/gpt-5-mini", "group/backup"]);

          // and is removed
          await click(page, row.locator(".searcher-then-pick").first());
          await page.locator("#pop").waitFor({ state: "visible" });
          await pickItem(page, page.locator("#list li", { hasText: w.remove }).first());
          await page.waitForFunction(() => document.querySelectorAll("#fallbackAllRow .searcher-then-pick").length === 1);
          assert.deepEqual(posted.at(-1).fallback, ["group/backup"]);
          assert.equal(posted.length, 4, JSON.stringify(posted));
          assert.deepEqual(page.errors, []);
          await page.context().close();
        });
      }
    }
    await t.test("one saved that is no longer served shows by its id, and drawing changes nothing", async () => {
      const posted = [];
      const page = await open("en", settingsPayload("en", { fallback: ["gone/model", "openai/gpt-5-mini"] }), 1100, posted);
      assert.deepEqual(await chips(page), ["1. gone/model", "2. GPT-5 mini · OpenAI"]);
      assert.deepEqual(posted, []);
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });
  });
}
