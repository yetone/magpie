// Run with Node's test runner and Playwright on the module path; see README.md.
// An opencode.json, as a relay's setup page hands it over (sub2api's
// OpenCode tab, #8207), pasted into the Add sheet's search box or a custom
// provider's key, fills the whole provider: the base URL, the API its npm
// package names, the name, the key, every model, and the windows and
// outputs their limits give, under Advanced. Until #8207 only the key was
// taken from it. English and Chinese, Chromium and WebKit, narrow too.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const own = "sk-3f9a1c7e5b2d8a4c6e0f1b3d5a7c9e2f";

// generateOpenCodeConfig in sub2api's frontend/src/components/keys/
// UseKeyModal.vue, cut to a few models of each: the same keys, nesting and
// JSON.stringify(…, null, 2) it shows for copying
const variants = { low: {}, medium: {}, high: {}, xhigh: {}, max: {} };
const sol = { limit: { context: 1050000, output: 128000 }, options: { store: false }, variants };
const opencode = (platform, baseURL, extra, models, agent) => JSON.stringify({
  provider: { [platform]: { options: { baseURL, apiKey: own }, ...extra, models } },
  ...(agent ? { agent } : {}),
  $schema: "https://opencode.ai/config.json",
}, null, 2);
const openaiModels = {
  "gpt-6": { name: "GPT-6 (Astra)", ...sol },
  "gpt-6.2-sol": { name: "GPT-6.2 Sol", ...sol },
  "gpt-5.2": { name: "GPT-5.2", limit: { context: 400000, output: 128000 }, options: { store: false }, variants },
  "gpt-5.3-codex-spark": { name: "GPT-5.3 Codex Spark", limit: { context: 128000, output: 32000 }, options: { store: false }, variants },
  "codex-mini-latest": { name: "Codex Mini", limit: { context: 200000, output: 100000 }, options: { store: false }, variants },
};
const claude = (name, effort) => ({ name, limit: { context: 1000000, output: 128000 }, modalities: { input: ["text", "image", "pdf"], output: ["text"] }, options: { thinking: { type: "adaptive" }, effort }, variants: { low: { effort: "low" }, medium: { effort: "medium" }, high: { effort: "high" }, xhigh: { effort: "xhigh" }, max: { effort: "max" } } });
const gemini = (name, context) => ({ name, limit: { context, output: 65536 }, modalities: { input: ["text", "image", "pdf"], output: ["text"] } });
const store = { options: { store: false } };
const files = {
  openai: opencode("openai", "https://ai.example.com/v1", {}, openaiModels, { build: store, plan: store }),
  anthropic: opencode("anthropic", "https://ai.example.com/v1", { npm: "@ai-sdk/anthropic" }, { "claude-opus-5-5": claude("Claude Opus 5.5", "medium"), "claude-sonnet-5-5": claude("Claude Sonnet 5.5", "high") }),
  gemini: opencode("gemini", "https://ai.example.com/v1beta", { npm: "@ai-sdk/google" }, { "gemini-2.5-flash": gemini("Gemini 2.5 Flash", 1048576), "gemini-2.5-pro": gemini("Gemini 2.5 Pro", 2097152) }),
  grok: opencode("grok", "https://ai.example.com/v1", { npm: "@ai-sdk/openai-compatible", name: "Grok via Sub2API" }, { "grok-composer-2.5-fast": { name: "Grok Composer 2.5 Fast", limit: { context: 500000, output: 64000 } } }),
};
const openaiContexts = "codex-mini-latest=200k, gpt-5.2=400k, gpt-5.3-codex-spark=128k, gpt-6=1050k, gpt-6.2-sol=1050k";
const openaiOutputs = "codex-mini-latest=100k, gpt-5.2=128k, gpt-5.3-codex-spark=32k, gpt-6=128k, gpt-6.2-sol=128k";

function serve(lang, posts) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  const plain = { id: "plain", name: "Plain", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", models: [{ id: "m", name: "m", on: true }], agents: [], fallback: [], headers: {}, key: { set: true, masked: "sk-…1234" }, keyList: [], ready: true };
  const providers = { providers: [plain], presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/icons/favicon")) { posts.push({ path: url.pathname, body: route.request().postDataJSON() }); return json({ icon: "generic" }); }
    if (url.pathname.startsWith("/api/provider/")) { posts.push({ path: url.pathname, body: route.request().postDataJSON() }); return json(providers); }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    await route.fulfill({ body: await fs.readFile(file), contentType: { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)] });
  };
}

const words = {
  en: { add: "Add", note: "Filled in from the pasted text: Base URL (OpenAI compatible) · API key · 5 models · Context window · Max output." },
  zh: { add: "添加", note: "已从粘贴的文本填入：API 地址 (OpenAI 兼容) · API 密钥 · 5 个模型 · 上下文窗口 · 最大输出。" },
};
const launch = (engine) => engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" });
const paste = (loc, text) => loc.evaluate((i, s) => {
  i.focus();
  const dt = new DataTransfer();
  dt.setData("text/plain", s);
  const e = new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true });
  i.dispatchEvent(e);
  return e.defaultPrevented;
}, text);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: envOf reads an opencode.json's provider`, async (t) => {
    const browser = await launch(engine);
    t.after(() => browser.close());
    const page = await (await browser.newContext()).newPage();
    await page.route("**/*", serve("en", []));
    await page.goto("http://magpie.test/?view=providers");
    await page.waitForFunction(() => typeof envOf === "function");
    const read = (s) => page.evaluate((x) => { const c = envOf(x); return c && { api: c.api, base: c.base, bases: c.bases, key: c.key, placeholder: c.placeholder, name: c.name, models: c.models, model: c.model, contexts: c.contexts, outputs: c.outputs }; }, s);
    assert.deepEqual(await read(files.openai), {
      api: "openai", base: "https://ai.example.com/v1", bases: [["openai", "https://ai.example.com/v1"]], key: own, placeholder: "", name: "Example",
      models: Object.keys(openaiModels), model: "gpt-6", contexts: openaiContexts, outputs: openaiOutputs,
    });
    // Anthropic's base is the root, as ANTHROPIC_BASE_URL takes it
    const a = await read(files.anthropic);
    assert.deepEqual([a.api, a.base, a.key, a.models, a.contexts, a.outputs], ["anthropic", "https://ai.example.com", own, ["claude-opus-5-5", "claude-sonnet-5-5"], "1m", "128k"]);
    const g = await read(files.gemini);
    assert.deepEqual([g.api, g.base, g.models, g.contexts, g.outputs], ["gemini", "https://ai.example.com/v1beta", ["gemini-2.5-flash", "gemini-2.5-pro"], "gemini-2.5-flash=1048576, gemini-2.5-pro=2097152", "65536"]);
    const x = await read(files.grok);
    assert.deepEqual([x.api, x.base, x.name, x.models, x.contexts, x.outputs], ["openai", "https://ai.example.com/v1", "Grok via Sub2API", ["grok-composer-2.5-fast"], "500k", "64k"]);
    // its "provider" piece, or one provider's entry, read the same
    const piece = files.anthropic.slice(files.anthropic.indexOf('"provider"'), files.anthropic.lastIndexOf('"$schema"'));
    assert.deepEqual((await read(piece))?.models, ["claude-opus-5-5", "claude-sonnet-5-5"], "the provider piece");
    const entry = JSON.stringify({ npm: "@ai-sdk/anthropic", options: { baseURL: "https://ai.example.com/v1/", apiKey: own }, models: { "claude-opus-5-5": {} } });
    assert.deepEqual(await read(entry).then((c) => [c?.api, c?.base, c?.models, c?.contexts]), ["anthropic", "https://ai.example.com", ["claude-opus-5-5"], ""], "one entry");
    // OpenCode's own stand-ins for a key are no key
    const env = JSON.stringify({ provider: { r: { options: { baseURL: "https://ai.example.com/v1", apiKey: "{env:RELAY_API_KEY}" } } } });
    assert.deepEqual(await read(env).then((c) => [c?.key, c?.placeholder, c?.models]), ["", "{env:RELAY_API_KEY}", []]);
    // an id that would split the model=size list is left out
    const odd = JSON.stringify({ provider: { r: { options: { baseURL: "https://ai.example.com/v1", apiKey: own }, models: { "a,b": { limit: { context: 8000 } }, "c=d": {}, ok: { limit: { context: 8000 } } } } } });
    assert.deepEqual(await read(odd).then((c) => [c?.models, c?.contexts]), [["ok"], "8k"]);
    // JSON with no such provider reads as before
    const before = await read(JSON.stringify({ env: { ANTHROPIC_BASE_URL: "https://api.moonshot.cn/anthropic", ANTHROPIC_AUTH_TOKEN: own } }));
    assert.deepEqual([before.api, before.base, before.key, before.models], ["anthropic", "https://api.moonshot.cn/anthropic", own, undefined]);
  });

  for (const [lang, width] of [["en", 900], ["zh", 900], ["en", 440], ["zh", 440]]) {
    test(`${engine} ${lang} ${width}px: an opencode.json pasted into the Add sheet opens the whole provider`, async (t) => {
      const browser = await launch(engine);
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], posts = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, posts));
      const w = words[lang];
      const ed = page.locator(".editor");
      await page.goto("http://magpie.test/?view=providers");
      await page.locator("#addProvider").click();
      await page.waitForFunction(() => typeof pastedProvider === "function");
      assert.equal(await paste(page.locator("#addSheet .find"), files.openai), true);
      await ed.waitFor();
      assert.equal(await ed.locator(".base-url").inputValue(), "https://ai.example.com/v1");
      assert.equal(await ed.locator(".base-apis .opt.on").getAttribute("data-api"), "openai");
      assert.equal(await ed.locator(".pair input[type=password]").first().inputValue(), own);
      assert.equal(await ed.locator("input[placeholder]").first().inputValue(), "Example");
      assert.equal((await ed.locator(".editor-error.note").textContent()).trim(), w.note);
      // the limits sit under Advanced, opened to show them
      assert.equal(await ed.locator("details.advanced").evaluate((d) => d.open), true);
      assert.equal(await ed.locator("input.contexts").inputValue(), openaiContexts);
      assert.equal(await ed.locator("input.outputs").inputValue(), openaiOutputs);
      assert.deepEqual(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
      await ed.locator(":scope > .bar").getByRole("button", { name: w.add, exact: true }).click();
      for (let i = 0; i < 60 && !posts.some((p) => p.path === "/api/provider/save"); i++) await page.waitForTimeout(50);
      const body = posts.find((p) => p.path === "/api/provider/save")?.body;
      assert.ok(body, "saved");
      assert.equal(body.chat, "https://ai.example.com/v1");
      assert.equal(body.key, own);
      assert.equal(body.name, "Example");
      assert.deepEqual(body.models, Object.keys(openaiModels));
      assert.deepEqual(body.contexts, { "gpt-6": 1050000, "gpt-6.2-sol": 1050000, "gpt-5.2": 400000, "gpt-5.3-codex-spark": 128000, "codex-mini-latest": 200000 });
      assert.deepEqual(body.outputs, { "gpt-6": 128000, "gpt-6.2-sol": 128000, "gpt-5.2": 128000, "gpt-5.3-codex-spark": 32000, "codex-mini-latest": 100000 });
      assert.ok(!JSON.stringify(posts.filter((p) => p.path !== "/api/provider/save")).includes(own), "the key is sent only when saved");
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang} ${width}px: an opencode.json pasted into a custom provider's key fills it`, async (t) => {
      const browser = await launch(engine);
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], posts = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, posts));
      const w = words[lang];
      const ed = page.locator(".editor");
      const key = ed.locator(".pair input[type=password]").first();
      await page.goto("http://magpie.test/?view=providers");
      await page.locator("#addProvider").click();
      await page.locator("#addSheet .row-head .custom").click();
      await ed.locator(".base-url").waitFor();
      // a window the user typed stays theirs
      await ed.locator("details.advanced > summary").click();
      await ed.locator("input.contexts").fill("256k");
      assert.equal(await paste(key, files.openai), true);
      assert.equal(await ed.locator(".base-url").inputValue(), "https://ai.example.com/v1");
      assert.equal(await key.inputValue(), own);
      assert.equal(await ed.locator("input.contexts").inputValue(), "256k");
      assert.equal(await ed.locator("input.outputs").inputValue(), openaiOutputs);
      assert.equal((await ed.locator(".editor-error.note").textContent()).trim(), w.note.replace(lang === "zh" ? " · 上下文窗口" : " · Context window", ""));
      await ed.locator("input[placeholder]").first().fill("Example");
      await ed.locator(":scope > .bar").getByRole("button", { name: w.add, exact: true }).click();
      for (let i = 0; i < 60 && !posts.some((p) => p.path === "/api/provider/save"); i++) await page.waitForTimeout(50);
      const body = posts.find((p) => p.path === "/api/provider/save")?.body;
      assert.ok(body, "saved");
      assert.deepEqual(body.models, Object.keys(openaiModels));
      assert.deepEqual(body.contexts, { "*": 256000 });
      assert.equal(body.outputs["gpt-5.3-codex-spark"], 32000);
      assert.deepEqual(errors, []);
    });
  }
}
