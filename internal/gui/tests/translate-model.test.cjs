// Run with Node's test runner and Playwright on the module path; see README.md.
// Timzevk on X: the Plugins page's and the Library's listings are
// translated into the app's language with a model the user couldn't pick
// (memory's reading model, else Image recognition's, else magpie's). Settings
// › Models › Advanced now has a Translation row: Automatic names its pick,
// the picker offers Automatic, Off and every model a side job can go to,
// a pick saves translate, Off shows the listings as written, and a pick magpie
// can't find any more says so in sight. The fold is closed at rest (rarely
// changed). Until the user answers (freefcw on X: "不要擅自发起请求"), the
// row reads Ask first and nothing is marked in its picker; Automatic
// picked is the user's yes (translateOK), and once given the row names
// Automatic's pick. Every language; wide and at a phone's width; Chromium and
// WebKit; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, pickItem } = require("./reader.cjs");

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
      { id: "idx/Index-Translate-35B-A3B", name: "Index-Translate-35B-A3B", provider: "idx", providerName: "Index", icon: "" },
    ],
    translate: "",
    translateAuto: "openai/gpt-5-mini",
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
        cur.translateMissing = "";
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
  en: { ask: "Ask first", adv: "Advanced", name: "Translation", auto: "Automatic", off: "Off", asWritten: "shown as written", missing: "missing", gone: /^gone\/translator, picked here, isn't set up any more: .+ GPT-5 mini · OpenAI, the automatic choice, translates in its place/, goneNone: /Listings are shown as written\./ },
  zh: { ask: "先询问", adv: "高级", name: "翻译", auto: "自动", off: "关闭", asWritten: "按原文显示", missing: "已失效", gone: /gone\/translator[^]*GPT-5 mini · OpenAI[^]*代替它翻译/, goneNone: /条目按原文显示/ },
  "zh-TW": { ask: "先詢問", adv: "進階", name: "翻譯", auto: "自動", off: "關閉", asWritten: "以原文顯示", missing: "已失效", gone: /gone\/translator[^]*GPT-5 mini · OpenAI[^]*代替它翻譯/, goneNone: /項目以原文顯示/ },
  ja: { ask: "先に確認", adv: "詳細設定", name: "翻訳", auto: "自動", off: "オフ", asWritten: "原文のまま表示", missing: "見つかりません", gone: /gone\/translator[^]*GPT-5 mini · OpenAI[^]*代わりに翻訳/, goneNone: /原文のまま表示されます/ },
  de: { ask: "Erst fragen", adv: "Erweitert", name: "Übersetzung", auto: "Automatisch", off: "Aus", asWritten: "im Original gezeigt", missing: "fehlt", gone: /gone\/translator[^]*GPT-5 mini · OpenAI[^]*übersetzt an seiner Stelle/, goneNone: /im Original gezeigt/ },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Settings picks the model the listings are translated with", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const shots = [];
    t.after(async () => {
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        for (const [name, buf] of shots) await fs.writeFile(path.join(process.env.ARTIFACT_DIR, `${engine}-translate-model-${name}.png`), buf);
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
      await page.goto("http://magpie.test/?view=settings&tab=models");
      await page.locator("#modelsMoreList #translateRow").waitFor({ state: "attached" });
      return page;
    };
    // reached as a reader scrolls (the row opens under the fold's end, and
    // scrollIntoViewIfNeeded doesn't move the view in WebKit), then pressed
    const click = async (page, loc) => {
      await reach(page, loc);
      const b = await loc.boundingBox();
      await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
    };
    const unfold = async (page) => {
      const more = page.locator("#modelsMore");
      assert.equal(await more.evaluate((d) => d.open), false, "Advanced is folded at rest");
      assert.equal((await more.locator("summary").textContent()).trim(), want[page.lang].adv);
      await reach(page, more.locator("summary"));
      await more.locator("summary").click();
      await page.waitForFunction(() => document.querySelector("#modelsMore").open);
    };
    const fits = (page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    for (const lang of Object.keys(want)) {
      const w = want[lang];
      for (const width of [1100, 400]) {
        await t.test(`${lang} at ${width}px: Automatic once answered names its pick`, async () => {
          const posted = [];
          const page = await open(lang, settingsPayload(lang, { translateOK: true }), width, posted);
          page.lang = lang;
          await unfold(page);
          const row = page.locator("#modelsMoreList #translateRow");
          assert.equal((await row.locator("button.rt-cond").textContent()).trim(), `${w.auto} · GPT-5 mini · OpenAI`);
          assert.deepEqual(posted, []);
          assert.deepEqual(page.errors, []);
          await page.context().close();
        });
        await t.test(`${lang} at ${width}px: not answered it asks first; a model, Off and Automatic are picked`, async () => {
          const posted = [];
          const page = await open(lang, settingsPayload(lang, {}), width, posted);
          page.lang = lang;
          await unfold(page);
          const row = page.locator("#modelsMoreList #translateRow");
          assert.equal((await row.locator(".name").textContent()).trim(), w.name);
          const button = () => row.locator("button.rt-cond");
          assert.equal((await button().textContent()).trim(), w.ask);
          assert.equal(await row.locator(".translate-missing").count(), 0);
          assert.equal(await fits(page), 0, "no sideways scroll");
          shots.push([`${lang}-${width}`, await page.screenshot({ fullPage: true })]);

          await click(page, button());
          await page.locator("#pop").waitFor({ state: "visible" });
          const items = await page.locator("#list li:not(.group)").allInnerTexts();
          assert.equal(items.length, 4, items.join(" | "));
          assert.equal(await page.locator("#list li.cur").count(), 0, "not answered: nothing is marked as picked");
          assert(items[0].startsWith(w.auto) && items[0].includes("GPT-5 mini"), items[0]);
          assert(items[1].startsWith(w.off) && items[1].includes(w.asWritten), items[1]);
          assert(items.some((x) => x.includes("Index-Translate-35B-A3B") && x.includes("Index")), items.join(" | "));
          await pickItem(page, page.locator("#list li:not(.group)", { hasText: "Index-Translate-35B-A3B" }));
          await page.waitForFunction(() => document.querySelector("#translateRow button.rt-cond")?.textContent.includes("Index-Translate"));
          assert.equal(posted.length, 1, JSON.stringify(posted));
          assert.equal(posted[0].translate, "idx/Index-Translate-35B-A3B");
          assert.equal((await button().textContent()).trim(), "Index-Translate-35B-A3B · Index");
          assert.equal(await page.locator("#modelsMore").evaluate((d) => d.open), true, "the fold stays open after a save");

          await click(page, button());
          await page.locator("#pop").waitFor({ state: "visible" });
          await pickItem(page, page.locator("#list li:not(.group):not(.cur)", { hasText: w.asWritten }));
          await page.waitForFunction((off) => document.querySelector("#translateRow button.rt-cond")?.textContent.trim() === off, w.off);
          assert.equal(posted.at(-1).translate, "off");

          await click(page, button());
          await page.locator("#pop").waitFor({ state: "visible" });
          await pickItem(page, page.locator("#list li:not(.group):not(.cur)", { hasText: w.auto }).first());
          await page.waitForFunction((auto) => document.querySelector("#translateRow button.rt-cond")?.textContent.trim().startsWith(auto + " · "), w.auto);
          assert.equal(posted.at(-1).translate, "");
          assert.equal(posted.at(-1).translateOK, true, "Automatic picked is the user's yes");
          assert.equal(posted.length, 3);
          assert.equal("translateOK" in posted[0] || "translateOK" in posted[1], false, "a model or Off is an answer of its own");
          assert.deepEqual(page.errors, []);
          await page.context().close();
        });
        await t.test(`${lang} at ${width}px: a pick magpie can't find any more says so`, async () => {
          const posted = [];
          for (const [auto, re] of [["openai/gpt-5-mini", w.gone], ["", w.goneNone]]) {
            const page = await open(lang, settingsPayload(lang, { translate: "gone/translator", translateMissing: "gone/translator", translateAuto: auto }), width, posted);
            page.lang = lang;
            await unfold(page);
            const row = page.locator("#translateRow");
            assert.equal((await row.locator("button.rt-cond").textContent()).trim(), `gone/translator · ${w.missing}`);
            const gone = row.locator(".translate-missing");
            assert.match((await gone.textContent()).trim(), re);
            await gone.scrollIntoViewIfNeeded();
            assert.equal(await gone.isVisible(), true, "the error is in sight");
            assert.equal(await gone.evaluate((e) => getComputedStyle(e).getPropertyValue("--hint").trim()), "", "the error shows at rest");
            assert.equal(await fits(page), 0);
            if (auto) shots.push([`${lang}-${width}-gone`, await page.screenshot({ fullPage: true })]);
            assert.deepEqual(page.errors, []);
            await page.context().close();
          }
          assert.deepEqual(posted, [], "reading the row changes nothing");
        });
      }
    }
  });
}
