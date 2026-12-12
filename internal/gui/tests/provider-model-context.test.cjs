// #6635: the Providers model tooltip gives the window even below 1M.
// plugins#2380: a model whose whole window is larger than the prompt's
// (GPT-5.4 on: 1,050,000, a prompt up to 922,000) is marked by the whole,
// and its tooltips say both
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const contexts = [128000, 200000, 256000, 300000, 960000, 1048576, 0];
const relay = {
  id: "context-relay", name: "Context Relay", icon: "generic",
  chat: "https://relay.example/v1", responses: "", anthropic: "", catalog: "",
  models: [
    ...contexts.map((context) => ({ id: "model-" + context, name: "Window " + context, context, on: true })),
    { id: "gpt-whole", name: "GPT Whole", context: 922000, whole: 1050000, on: true },
  ],
  agents: [], fallback: [], headers: {}, key: { set: true, masked: "sk-…saved" }, keyList: [],
  balanceToken: { takes: false, set: false }, proxy: "",
};
const translations = {
  en: "holds {n} tokens", zh: "上下文 {n} tokens", "zh-TW": "上下文 {n} tokens",
  ja: "{n} トークンまで", de: "fasst {n} Token",
};
const wholeWords = {
  en: "holds {n} tokens, a prompt up to {m}", zh: "上下文 {n} tokens，输入最多 {m}", "zh-TW": "上下文 {n} tokens，輸入最多 {m}",
  ja: "{n} トークンまで（入力は {m} まで）", de: "fasst {n} Token, davon bis {m} Eingabe",
};

function serve(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [relay], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"]) {
  for (const lang of Object.keys(translations)) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: provider model tooltips include small context windows`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await browser.newPage({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Context Relay" }).click();
        for (const context of contexts) {
          const chip = page.locator(".editor .mchip.pick", { has: page.locator("span", { hasText: new RegExp(`^Window ${context}$`) }) });
          await chip.waitFor();
          const title = await chip.getAttribute("title") || "";
          assert.ok(title.includes("model-" + context), "the model id remains in its tooltip");
          if (context) assert.ok(title.includes(translations[lang].replace("{n}", context.toLocaleString(lang))));
          else assert.ok(!title.includes(translations[lang].replace("{n}", "0")), "an unknown window is not shown as zero");
          assert.equal(await chip.locator(".badge.ctx").count(), context >= 1000000 ? 1 : 0);
        }
        const whole = page.locator(".editor .mchip.pick", { has: page.locator("span", { hasText: /^GPT Whole$/ }) });
        const said = wholeWords[lang].replace("{n}", (1050000).toLocaleString(lang)).replace("{m}", (922000).toLocaleString(lang));
        assert.ok((await whole.getAttribute("title") || "").includes(said), "the chip's tooltip says the whole window and the prompt's");
        const badge = whole.locator(".badge.ctx");
        assert.equal(await badge.count(), 1, "marked by its whole window");
        assert.equal(await badge.textContent(), "1.1M");
        assert.equal(await badge.getAttribute("title"), said);
        assert.deepEqual(errors, []);
      });
    }
  }
}
