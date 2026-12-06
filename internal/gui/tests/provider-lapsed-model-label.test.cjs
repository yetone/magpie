// Run with Node's test runner and Playwright on the module path; see README.md.
// #8394: when every account in use on a provider is signed out, the model
// change button on that provider's row showed only an agent logo. Its purpose
// lived only in a tooltip. The button now names the agent beside "Change
// model", the row's "Signed out" stays the one visible word for the sign-in
// (the tooltip says it again), and the picker keeps working. Chromium,
// WebKit, every language, window and phone width.
// No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const AGENT = "DeepSeek Harness";
const MODEL = "DeepSeek-V4-Pro-Official-max";
const REF = `trae-cn/${MODEL}`;
const LAPSE = "The vendor revoked this sign-in; sign in again";
const W = {
  en: { label: "{agent} · Change model", warn: "Current provider needs sign-in again" },
  zh: { label: "{agent} · 换模型", warn: "当前供应商需重新登录" },
  "zh-TW": { label: "{agent} · 換模型", warn: "目前供應商需重新登入" },
  ja: { label: "{agent} · モデルを変更", warn: "現在のプロバイダーは再サインインが必要です" },
  de: { label: "{agent} · Modell ändern", warn: "Der aktuelle Anbieter muss erneut angemeldet werden" },
};

function fixture(lang) {
  const agents = [{
    id: "dsh",
    name: AGENT,
    path: "/test/dsh.json",
    icon: "deepseek-color",
    wired: true,
    fields: [{
      key: "model",
      label: "model",
      value: REF,
      options: [{ value: REF, ref: REF, label: MODEL, group: "Trae CN", icon: "trae" }],
    }],
  }];
  const providers = {
    providers: [{
      id: "trae-cn",
      name: "Trae CN",
      icon: "trae",
      host: "trae.cn",
      chat: "https://trae.cn/v1",
      responses: "",
      anthropic: "",
      catalog: "",
      models: [{ id: MODEL, name: MODEL, on: true }],
      fallback: [],
      headers: {},
      keyList: [],
      proxy: "",
      agents: [{ id: "dsh", name: AGENT, current: true, model: MODEL, icon: "deepseek-color" }],
      account: {
        agent: "trae-cn",
        agentName: "Trae CN",
        user: "deepseek-btn@trae.cn",
        plan: "Free",
        logins: [{ user: "deepseek-btn@trae.cn", plan: "Free", active: true, on: true, lapsed: LAPSE }],
      },
    }],
    presets: [],
    excluded: [],
    gateway: { running: true, window: true },
  };
  const state = { agents, profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(W)) {
    test(`${engine} ${lang}: a signed-out provider names the agent and the model change`, async (t) => {
      const words = W[lang], label = words.label.replace("{agent}", AGENT);
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [900, 360]) {
        const context = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", fixture(lang));
        await page.goto("http://magpie.test/?view=providers");
        const row = page.locator('.row.provider[data-id="trae-cn"]');
        await row.waitFor({ timeout: 60000 }); // the first paint loads the page and the lazy picker
        const use = row.locator(".uses .use");
        const text = use.locator(".use-label");

        assert.equal((await row.locator(".key").textContent()).trim(), await page.evaluate(() => t("Signed out")), "the row starts signed out");
        assert.equal(await text.count(), 1, "the model change names its purpose");
        assert.equal((await text.textContent()).trim(), label);
        assert.equal((await row.locator(".uses").textContent()).trim(), label, "the buttons say nothing the row's Signed out already says");
        const title = await use.getAttribute("title");
        assert(title.includes(`${AGENT} · ${MODEL}`), `the tooltip keeps the model: ${title}`);
        assert(title.includes(words.warn), `the tooltip keeps the sign-in problem: ${title}`);
        assert.equal(await use.getAttribute("aria-label"), label);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "the provider row fits the window");

        await use.click();
        const choice = page.locator("#pop:not([hidden]) #list li", { hasText: MODEL });
        await choice.waitFor();
        assert.equal(await choice.count(), 1, "the model picker still opens");
        assert.deepEqual(errors, []);
        await context.close();
      }
    });
  }
}
