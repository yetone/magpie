// Run with Node's test runner and Playwright on the module path; see README.md.
// new_niu_ma on X: an OpenAI key's editor listed image, embedding and audio
// models and no Decisions models, and its Endpoints' Test couldn't ask the
// Decisions API. Its Decisions models row lists gpt-6-luna, takes an id
// added by hand, ticked, and a Save sends it; Endpoints has a Decisions
// row whose Test result is its own, asked with the form as it stands.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const fetched = new Date(Date.now() - 3600e3).toISOString();

function providerFor(saved) {
  return {
    id: "openai", name: "OpenAI", preset: "openai", icon: "openai", host: "api.openai.com", chat: "https://api.openai.com/v1", responses: "https://api.openai.com/v1", anthropic: "", catalog: "",
    models: [{ id: "gpt-6-sol", name: "gpt-6-sol", on: true }], chosen: [], fetched, agents: [], fallback: [], headers: {},
    key: { set: true, masked: "sk-…one", optional: false }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", ready: true,
    takesDecisions: true, apiModels: 1, decisionModels: ["gpt-6-luna"], decisionIds: saved.decisionIds, hiddenApiModels: saved.hiddenApiModels,
  };
}

function settingsPayload(lang) {
  return {
    theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", textSize: 100,
    dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
    version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", login: false, visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
  };
}

function serve(lang, seen) {
  const saved = { decisionIds: [], hiddenApiModels: [] };
  const providers = () => ({ providers: [providerFor(saved)], presets: [{ id: "openai", name: "OpenAI", kind: "vendor", icon: "openai", chat: "https://api.openai.com/v1", responses: "https://api.openai.com/v1", added: true }], excluded: [], gateway: { running: true, window: true }, plugins: [] });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true,textSize:100};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", textSize: 100 } });
    if (url.pathname === "/api/settings") return json(settingsPayload(lang));
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname === "/api/provider/test") {
      const b = req.postDataJSON();
      seen.tests.push(b);
      const model = (b.decisionIds || []).find((id) => !(b.hiddenApiModels || []).includes(id)) || "gpt-6-luna";
      return json({ results: [{ protocol: "chat", ok: true, ms: 420, model: "gpt-6-sol" }, { protocol: "decisions", ok: false, ms: 310, model, status: 404, error: "The model `" + model + "` does not exist" }] });
    }
    if (url.pathname === "/api/provider/save") {
      const b = req.postDataJSON();
      seen.saves.push(b);
      if (b.decisionIds) saved.decisionIds = b.decisionIds;
      if (b.hiddenApiModels) saved.hiddenApiModels = b.hiddenApiModels;
      return json(providers());
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [], models: [], deciders: [], decisions: [] });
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
  en: { row: "Decisions models", add: "Add model", save: "Save" },
  zh: { row: "Decisions 模型", add: "添加模型", save: "保存" },
  "zh-TW": { row: "Decisions 模型", add: "新增模型", save: "儲存" },
  ja: { row: "Decisions モデル", add: "モデルを追加", save: "保存" },
  de: { row: "Decisions-Modelle", add: "Modell hinzufügen", save: "Speichern" },
  ko: { row: "Decisions 모델", add: "모델 추가", save: "저장" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": an OpenAI key's Decisions models take an id by hand, and Endpoints tests its Decisions API", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const [lang, w] of Object.entries(words)) {
      for (const width of [1000, 360]) {
        await t.test(`${lang} at ${width}px`, async () => {
          const seen = { tests: [], saves: [] };
          const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.errors = [];
          page.on("pageerror", (e) => page.errors.push(e.message));
          await page.route("**/*", serve(lang, seen));
          await page.goto("http://magpie.test/?view=providers");
          await page.locator(".row.provider", { hasText: "OpenAI" }).first().click();
          const editor = page.locator("#modal:not([hidden]) .editor");
          const row = editor.locator(".decisions-models");
          await row.locator(".mchip").first().waitFor();
          assert.ok((await editor.innerText()).includes(w.row), "the row is named");
          assert.deepEqual(await row.locator(".mchip.on").allInnerTexts(), ["gpt-6-luna"]);

          const add = row.locator(".mfoot input");
          const go = row.getByRole("button", { name: w.add, exact: true });
          assert.equal(await go.isDisabled(), true, "nothing typed, nothing to add");
          await add.fill("gpt-6-luna-pro");
          await add.press("Enter");
          await row.locator(".mchip", { hasText: "gpt-6-luna-pro" }).waitFor();
          assert.deepEqual(await row.locator(".mchip.on").allInnerTexts(), ["gpt-6-luna", "gpt-6-luna-pro"], "added ticked");
          assert.equal(await row.locator(".mfoot input").evaluate((e) => e === document.activeElement), true, "the box stays for another");
          // gpt-6-luna unticked: the one added is the one asked
          await row.locator(".mchip", { hasText: /^gpt-6-luna$/ }).click();

          // Endpoints: a Decisions row with its own result, its Test the form unsaved
          const ep = editor.locator(".eps .ep", { hasText: "Decisions" });
          assert.equal(await ep.locator("code").innerText(), "https://api.openai.com/v1", "its address as OpenAI's row shows its own");
          assert.equal(await editor.locator(".eps .ep", { hasText: "OpenAI" }).first().locator("code").innerText(), "https://api.openai.com/v1");
          await editor.locator('.eps button[data-tests="openai"]').click();
          await ep.locator(".res.bad").waitFor();
          assert.equal(seen.tests.length, 1);
          assert.deepEqual(seen.tests[0].decisionIds, ["gpt-6-luna-pro"]);
          assert.deepEqual(seen.tests[0].hiddenApiModels, ["gpt-6-luna"]);
          assert.match(await ep.locator(".res").innerText(), /404/);
          assert.equal(await editor.locator(".eps .ep", { hasText: "OpenAI" }).first().locator(".res.ok").count() > 0, true, "chat's result in its own slot");

          // its address is changed on the row, the result there gone with it
          await ep.locator(".key-edit").click();
          await ep.locator("input.decisions-url").fill("https://dec.example.com/v1");
          await ep.locator("input.decisions-url").press("Enter");
          assert.equal(await ep.locator("code").innerText(), "https://dec.example.com/v1");
          assert.equal(await ep.locator(".res").innerText(), "", "the 404 was the other address's");
          await ep.locator("code").click();
          await ep.locator("input.decisions-url").fill("");
          await ep.locator("input.decisions-url").press("Enter");
          assert.equal(await ep.locator("code").innerText(), "https://api.openai.com/v1");

          await editor.getByRole("button", { name: w.save, exact: true }).click();
          for (const end = Date.now() + 5000; !seen.saves.length && Date.now() < end;) await new Promise((r) => setTimeout(r, 25));
          assert.equal(seen.saves.length, 1, "saved");
          assert.deepEqual(seen.saves[0].decisionIds, ["gpt-6-luna-pro"]);
          assert.deepEqual(seen.saves[0].hiddenApiModels, ["gpt-6-luna"]);
          const box = await row.boundingBox().catch(() => null);
          if (box) assert.ok(box.x + box.width <= width + 1, "the row fits the window");
          assert.deepEqual(page.errors, []);
          await page.context().close();
        });
      }
    }
  });
}
