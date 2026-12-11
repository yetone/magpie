// Run with Node's test runner and Playwright on the module path; see README.md.
// Test models with several keys ticked asks each model on every one
// (RainsFlyToDead on X: which keys are dead, and which don't serve which
// models). The request says every; the answer is by key. The status line
// names the dead key with why and the key that left a model unanswered,
// with which; a model's dot is green when a key answered it, and its title
// names each key that didn't. When every key answers every model, the
// line says so. In every language, Chromium and WebKit, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { recordNavigationErrors } = require("./reader.cjs");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = ["gpt-5.1", "model-b"].map((id) => ({ id, name: id, on: true }));
const keyList = [
  { id: "aaaaaaaaa1", name: "Personal", masked: "sk-…a1", on: true, active: true },
  { id: "aaaaaaaaa2", name: "Team", masked: "sk-…a2", on: true },
  { id: "aaaaaaaaa3", name: "Old", masked: "sk-…a3", on: true },
];
const provider = {
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models, agents: [], fallback: [], headers: {}, key: { set: true, masked: "sk-…a1" },
  balanceToken: { takes: false, set: false }, proxy: "", keyList,
};

// how the vendor answers each key: Personal serves both, Team gpt-5.1
// alone, Old is refused; or, with all, every key every model
function answer(model, key, all) {
  if (all || key.name === "Personal" || key.name === "Team" && model === "gpt-5.1") return { ok: true, ms: 120, model, account: key.name };
  if (key.name === "Team") return { ok: false, status: 503, error: "no available channel for model " + model, model, account: key.name };
  return { ok: false, status: 401, error: "Invalid token", model, account: key.name };
}

function serve(lang, asked, mode) {
  const list = { providers: [provider], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(list);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/provider/test") {
      const body = route.request().postDataJSON();
      asked.push(body);
      const ids = body.test || [];
      if (!body.every) return json({ results: ids.map((model) => answer(model, keyList[0], mode.all)) });
      return json({ keys: keyList.map((k) => ({ id: k.id, name: k.name, results: ids.map((m) => answer(m, k, mode.all)) })) });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the button; how the line words a dead key, a key that left model-b
// unanswered, and every key answering; as each language words them
const words = {
  en: ["Test models", "Old: no model answered; 401", "Team didn't answer model-b", "All 2 models answered on each of 3 keys"],
  zh: ["测试模型", "Old：没有模型响应；401", "Team 没有响应 model-b", "3 个密钥上 2 个模型都有响应"],
  "zh-TW": ["測試模型", "Old：沒有模型回應；401", "Team 沒有回應 model-b", "3 個金鑰上 2 個模型都有回應"],
  ja: [null, "Old：応答したモデルはありません。401", "Team は model-b に応答しませんでした", "3 個のキーすべてで 2 個のモデルが応答しました"],
  de: [null, "Old: kein Modell hat geantwortet; 401", "Team hat für model-b nicht geantwortet", "Alle 2 Modelle haben mit jedem der 3 Schlüssel geantwortet"],
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, [label, dead, lacks, all]] of Object.entries(words)) {
    for (const width of [900, 390]) {
      test(`${engine} ${lang} ${width}: Test models asks every ticked key and says which fail`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-test-models-every-key.png`) });
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        recordNavigationErrors(page, engine, errors);
        const asked = [], mode = { all: false };
        await page.route("**/*", serve(lang, asked, mode));
        await page.goto("http://magpie.test/?view=providers");
        const name = label || await page.evaluate(() => t("Test models"));
        await page.locator(".row.provider", { hasText: "Relay" }).first().click();
        await page.locator(".editor .mchips .mchip").first().waitFor();
        const chip = (id) => page.locator(".editor .mchips .mchip", { hasText: id }).first();
        const button = page.locator(".editor .mfoot").getByRole("button", { name, exact: true });
        const said = () => page.locator("#status").textContent();

        await button.click();
        await page.waitForFunction((w) => document.querySelector("#status")?.textContent.includes(w), dead);
        assert.equal(asked.length, 1);
        assert.equal(asked[0].every, true, "the request asks every key");
        assert.deepEqual(asked[0].test, ["gpt-5.1", "model-b"]);
        const line = await said();
        assert(line.includes(dead) && line.includes(lacks), `the line names the dead key and the one missing a model: ${line}`);
        assert(!line.includes("Personal"), `a key that answered everything isn't named: ${line}`);
        assert(await page.locator("#status.err").count(), "the line is an error");

        // a model a key answered is green; its title names each key that didn't
        await chip("model-b").locator(".tdot.ok").waitFor();
        const b = await chip("model-b").getAttribute("title");
        assert(b.includes("Team: 503") && b.includes("Old: 401") && !b.includes("Personal"), `model-b's title: ${b}`);
        const g = await chip("gpt-5.1").getAttribute("title");
        assert(await chip("gpt-5.1").locator(".tdot.ok").count(), "gpt-5.1 answered");
        assert(g.includes("Old: 401") && !g.includes("Team"), `gpt-5.1's title: ${g}`);

        // every key answering every model says so
        mode.all = true;
        await button.click();
        await page.waitForFunction((w) => document.querySelector("#status")?.textContent === w, all);
        assert(await page.locator("#status.ok").count(), "the line is good news");
        assert(!(await chip("model-b").getAttribute("title")).includes("Old"), "a passed test leaves no key named");
        assert.deepEqual(errors, []);
      });
    }
  }
}
