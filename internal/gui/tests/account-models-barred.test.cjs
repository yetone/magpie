// Run with Node's test runner and Playwright on the module path; see README.md.
// A model every account that's on is set not to serve fails its test
// with where to change that, in the window's language (xybioinfo on X:
// 「5 个模型中有 2 个没有响应；gpt-6.2-sol：every account that's on is set
// not to serve this model」, in English, with nothing on what to do). The
// words name the labels the account's row shows: Providers, its model
// count, Save and All models. Test models' status line, a chip's tooltip
// and a model tested alone say it; a vendor's own error, with its status,
// is left as it came. In every language, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
// provider.AccountsBarred, as test.go words it
const BARRED = "every account that's on is set not to serve this model: in Providers, click the model count on an account's row (such as “2 models”), tick this model and Save, or choose All models";
const IDS = ["gpt-6.1-sol", "gpt-6.2-sol", "gpt-6.2-astra"];
const codex = {
  id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: IDS.map((id) => ({ id, name: "", on: true })), agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
  account: {
    agent: "codex", agentName: "Codex", user: "me@example.com", plan: "PLUS",
    logins: [{ user: "me@example.com", plan: "PLUS", active: true, on: true }, { user: "spare@example.com", plan: "PLUS", on: true }],
  },
  accountModels: { "me@example.com": ["gpt-6.1-sol", "gpt-5.5"], "spare@example.com": ["gpt-6.1-sol", "gpt-5.5"] },
};
const answer = (id) => id === "gpt-6.1-sol" ? { ok: true, ms: 120, model: id }
  : id === "gpt-6.2-astra" ? { ok: false, status: 400, error: "the vendor's own words", model: id }
  : { ok: false, error: BARRED, model: id };

function serve(lang, tests) {
  const providers = { providers: [codex], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/provider/test") {
      const body = route.request().postDataJSON();
      tests.push(body);
      return json({ results: body.test.map(answer) });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the labels the words name, as the window shows them
const labels = {
  en: { providers: "Providers", count: "2 models", save: "Save", all: "All models" },
  zh: { providers: "供应商", count: "2 个模型", save: "保存", all: "全部模型" },
  "zh-TW": { providers: "供應商", count: "2 個模型", save: "儲存", all: "全部模型" },
  ja: { providers: "プロバイダ", count: "2 件のモデル", save: "保存", all: "すべてのモデル" },
  de: { providers: "Anbieter", count: "2 Modelle", save: "Speichern", all: "Alle Modelle" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(labels)) {
    test(`${engine} ${lang}: a model no account may serve says where to let one`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 900, height: 760 }, reducedMotion: "reduce" })).newPage();
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-account-models-barred.png`) });
        }
        await browser.close();
      });
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const tests = [];
      await page.route("**/*", serve(lang, tests));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator(".row.provider", { hasText: "Codex" }).click();
      await page.locator(".editor .mchips .mchip").first().waitFor();
      // the count the words point at is on each account's row
      const pill = page.locator(".editor .accts .acc .amodels.set", { hasText: labels[lang].count });
      await pill.first().waitFor();
      assert.equal(await pill.count(), 2, "each account's row shows its model count");
      const said = await page.evaluate((k) => t(k), BARRED);
      if (lang === "en") assert.equal(said, BARRED);
      else assert.notEqual(said, BARRED, "translated");
      const l = labels[lang];
      for (const k of ["providers", "count", "save", "all"]) assert(said.includes(l[k]), `${lang} names ${l[k]}: ${said}`);
      // and each label is the window's own word for it
      assert.deepEqual(await page.evaluate(() => [t("Providers"), t("{n} models", { n: 2 }), t("Save"), t("All models")]), [l.providers, l.count, l.save, l.all]);

      await page.locator(".editor .mfoot button", { hasText: await page.evaluate(() => t("Test models")) }).first().click();
      for (let i = 0; i < 60 && !tests.length; i++) await page.waitForTimeout(50);
      const status = page.locator("#status");
      await page.waitForFunction((w) => document.querySelector("#status")?.textContent.includes(w), said);
      assert((await status.textContent()).includes("gpt-6.2-sol"));
      const chip = (id) => page.locator(".editor .mchips .mchip", { hasText: id });
      await chip("gpt-6.2-sol").locator(".tdot.bad").waitFor();
      assert((await chip("gpt-6.2-sol").getAttribute("title")).includes(said), "the chip's tooltip");
      // a vendor's own words, with their status, go as they came
      assert((await chip("gpt-6.2-astra").getAttribute("title")).includes("400 · the vendor's own words"));
      assert.deepEqual(errors, []);
    });
  }
}
