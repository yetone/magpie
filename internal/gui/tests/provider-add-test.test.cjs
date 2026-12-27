// Run with Node's test runner and Playwright on the module path; see README.md.
// A provider being added is tested before its Save (star_flow_ai on X:
// 添加供应商的时候，不能测试模型，每次添加完保存完之后，再重新打开弹窗才可以
// 测试模型了). The custom provider's add form has Test models beside Fetch
// models: it asks nothing without a URL or a model, then posts provider/test
// with new, the URL, key and models typed and no id, and says how they
// answered; a fetched chip carries its model's dot, and its right-click
// tests it alone. A preset's add form has Test under Endpoints, posting the
// same with its preset. Nothing is saved by any of it. No click moves the
// page. English and Chinese, Chromium and WebKit; the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const URL_ = "https://relay.example.com/v1";
const presets = [{ id: "openai", name: "OpenAI", kind: "vendor", icon: "openai", chat: "https://api.openai.example/v1", added: false }];
const listed = [{ id: "gpt-5.5" }, { id: "claude-sonnet-5", name: "Claude Sonnet 5" }, { id: "deepseek-v4" }];

function serve(lang, posts) {
  const providers = { providers: [{ id: "anthropic", name: "Anthropic", icon: "anthropic", preset: "anthropic", models: [], agents: [], key: { set: true, masked: "sk-…ab12" } }], presets, excluded: [], gateway: { running: true, window: true } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data, status = 200) => route.fulfill({ json: data, status });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname.startsWith("/api/provider/")) {
      const body = route.request().postDataJSON();
      posts.push({ path: url.pathname, body });
      if (url.pathname === "/api/provider/list") return json({ models: listed });
      if (url.pathname === "/api/provider/test") {
        // a model test: own-model isn't served; an endpoint test: chat answers
        if (body.test) return json({ results: body.test.map((m) => m === "own-model" ? { model: m, ok: false, status: 404, error: "model not found" } : { model: m, ok: true, ms: 120, protocol: "chat" }) });
        return json({ results: [{ protocol: "chat", model: "gpt-5.5", ok: true, ms: 80 }] });
      }
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    try { await route.fulfill({ body: await fs.readFile(file), contentType: { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)] }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const until = async (ok, what) => {
  for (let i = 0; i < 100; i++) { if (await ok()) return; await new Promise((r) => setTimeout(r, 50)); }
  assert.fail(what);
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh"])) {
    test(`${engine} ${lang}: a provider being added is tested before its Save`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 900, height: 760 }, reducedMotion: "reduce" })).newPage();
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-provider-add-test.png`) }).catch(() => {});
        }
        await browser.close();
      });
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], posts = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, posts));
      await page.goto("http://magpie.test/?view=providers");
      const zh = lang === "zh";
      const L = { custom: zh ? "自定义供应商" : "Custom provider", fetch: zh ? "获取模型" : "Fetch models", testAll: zh ? "测试模型" : "Test models", test: zh ? "测试" : "Test", one: zh ? "测试此模型" : "Test this model" };
      // the status line as the window's words say it
      const said = (key, vars) => page.evaluate(([k, v]) => t(k, { ...v, took: v.took && ledTook(v.took), api: v.api && apiLabel(v.api) }), [key, vars]);
      const status = () => page.locator("#status").textContent();
      const tests = () => posts.filter((p) => p.path === "/api/provider/test");

      // a click that leaves the page, and the button, where they were
      const still = async (loc, what, opts) => {
        await loc.scrollIntoViewIfNeeded();
        await page.waitForTimeout(120);
        const before = await loc.evaluate((e) => e.getBoundingClientRect().top);
        const y = await page.evaluate(() => [scrollY, ...[...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => e.scrollTop)].join());
        await loc.click(opts);
        await page.waitForTimeout(200);
        if (await loc.count()) assert.equal(await loc.evaluate((e) => e.getBoundingClientRect().top), before, what + " moved");
        assert.equal(await page.evaluate(() => [scrollY, ...[...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => e.scrollTop)].join()), y, what + " scrolled the page");
      };

      // the custom provider's add form
      await openAdd(page);
      await page.locator("#addSheet .row-head .custom").click();
      const ed = page.locator(".editor.new");
      await ed.locator(".add-models").waitFor();
      const testAll = ed.locator(".add-models .detect-row").getByRole("button", { name: L.testAll, exact: true });

      // narrow, the field keeps room and nothing leaves the form: the
      // buttons go under it, together
      await page.setViewportSize({ width: 420, height: 760 });
      await page.waitForTimeout(300);
      const fit = await ed.locator(".add-models .detect-row").evaluate((r) => {
        const right = r.getBoundingClientRect().right, [f, b] = [...r.children].map((c) => c.getBoundingClientRect());
        return { field: f.width, out: [...r.querySelectorAll("*")].some((c) => c.getBoundingClientRect().right > right + 0.5), together: [...r.querySelectorAll("button")].every((x) => x.getBoundingClientRect().top === b.top) };
      });
      assert(fit.field >= 150, "the field is " + fit.field + "px");
      assert(!fit.out && fit.together, JSON.stringify(fit));
      await page.setViewportSize({ width: 900, height: 760 });

      // no URL, then no model: said, nothing asked
      await testAll.click();
      await until(async () => await status() === await said("Type the base URL first", {}), "no URL said");
      await ed.locator('input[type="url"][placeholder="https://…/v1"]').first().fill(URL_);
      await ed.locator('input[type="password"]').first().fill("sk-typed");
      await testAll.click();
      await until(async () => await status() === await said("Pick a model first.", {}), "no model said");
      assert.equal(tests().length, 0, "nothing asked without a URL and a model");

      // the models typed, asked as the form stands, the one not served named
      await ed.locator(".add-models .detect-row input").fill("gpt-5.5, own-model");
      await still(testAll, "Test models");
      await until(async () => tests().length === 1, "Test models asked nothing");
      const sent = tests()[0].body;
      assert.equal(sent.new, true);
      assert.equal(sent.typed, true);
      assert(!sent.id, "no id: nothing saved is asked");
      assert.equal(sent.chat, URL_, "the URL typed");
      assert.equal(sent.key, "sk-typed", "the key typed");
      assert.deepEqual(sent.test, ["gpt-5.5", "own-model"]);
      const bad = await said("{n} of {all} models didn't answer; {model}: {error}", { n: 1, all: 2, model: "own-model", error: "404 · model not found" });
      await until(async () => await status() === bad, "Test models' result said: " + bad);

      // fetched, a chip carries its model's dot; its right-click tests it alone
      await ed.getByRole("button", { name: L.fetch, exact: true }).click();
      const chip = (id) => ed.locator(`.add-models-list .mchip[data-model="${id}"]`);
      await chip("gpt-5.5").waitFor();
      assert.equal(await chip("gpt-5.5").locator(".tdot.ok").count(), 1, "gpt-5.5's dot");
      assert.equal(await chip("deepseek-v4").locator(".tdot").count(), 0, "a model not asked has no dot");
      await chip("claude-sonnet-5").click({ button: "right" });
      await page.locator(".row-menu").getByRole("menuitem", { name: L.one }).click();
      await until(async () => tests().length === 2, "the chip's test asked nothing");
      assert.deepEqual(tests()[1].body.test, ["claude-sonnet-5"]);
      assert.equal(tests()[1].body.new, true);
      const one = await said("{model} answered via {api} in {took}", { model: "claude-sonnet-5", api: "chat", took: 120 });
      await until(async () => await status() === one, "the chip's result said: " + one);
      assert.equal(await chip("claude-sonnet-5").locator(".tdot.ok").count(), 1, "the chip's own dot");
      assert.equal(await chip("gpt-5.5").locator(".tdot.ok").count(), 1, "the others' kept");
      assert.equal(await chip("claude-sonnet-5").getAttribute("class"), "mchip pick", "a right-click picks nothing");

      // a preset's add form: Test under Endpoints, with its preset
      await page.goto("http://magpie.test/?view=providers");
      await openAdd(page);
      await page.locator("#addSheet .tile .n", { hasText: /^OpenAI$/ }).click();
      const pe = page.locator(".editor.new");
      await pe.locator(".ehead b", { hasText: "OpenAI" }).waitFor();
      await pe.locator('input[type="password"]').first().fill("sk-openai");
      const ep = pe.locator(".eps").getByRole("button", { name: L.test, exact: true });
      // its Decisions row's script (decisionsurl.js) comes after the form is
      // drawn, and the row puts Test 27px lower: on a busy machine, mid-click
      await pe.locator(".eps .ep-at").waitFor();
      await still(ep, "Test under Endpoints");
      await until(async () => tests().length === 3, "the endpoints' Test asked nothing");
      const es = tests()[2].body;
      assert.equal(es.new, true);
      assert.equal(es.preset, "openai");
      assert.equal(es.key, "sk-openai");
      assert(!es.id && !es.test, "no id, no model list: the endpoints' test");
      await pe.locator(".eps .res.ok").waitFor();

      assert.equal(posts.filter((p) => p.path === "/api/provider/save").length, 0, "nothing saved");
      assert.deepEqual(errors, []);
    });
  }
}
