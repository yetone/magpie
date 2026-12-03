// weir2009 (X): with OpenRouter as the provider, some models should go to
// one provider of OpenRouter's. An OpenRouter provider's Model settings
// give each model an Upstream button: the app's own menu (never a
// <select>) with OpenRouter's choice first and the providers OpenRouter's
// public list gives for that model (asked once, when the menu first
// opens). A pick is staged and saved as modelPrefs' upstream; OpenRouter's
// choice gives it back. Another vendor's models have no such button. Every
// language, Chromium and WebKit, at a phone's width and wide; the API is
// faked, nothing reaches the network.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { sheetIn, sheetDone } = require("./model-sheet.cjs");

const assets = path.resolve(__dirname, "../assets");
// what /api/openrouter/endpoints makes of OpenRouter's real reply for
// deepseek/deepseek-chat-v3.1 (internal/provider/testdata)
const endpoints = [
  { slug: "deepinfra/fp4", name: "DeepInfra", quant: "fp4", context: 163840, input: 0.25, output: 1 },
  { slug: "siliconflow/fp8", name: "SiliconFlow", quant: "fp8", context: 163840, input: 0.27, output: 1.1 },
  { slug: "coreweave/fp8", name: "CoreWeave", quant: "fp8", context: 163840, input: 0.5, output: 1.5 },
];

function serve(lang, posts, calls, fail) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  const or = {
    id: "openrouter", name: "OpenRouter", icon: "openrouter", preset: "openrouter", chat: "https://openrouter.ai/api/v1", responses: "", anthropic: "https://openrouter.ai/api",
    models: [
      { id: "deepseek/deepseek-chat-v3.1", name: "DeepSeek V3.1", on: true, efforts: [], images: false, merge: "deepseek/deepseek-chat-v3.1" },
      { id: "openai/gpt-5", name: "GPT-5", on: true, efforts: [], images: false, merge: "openai/gpt-5", upstream: "siliconflow/fp8" },
    ],
    agents: [], key: { set: true, masked: "sk-…1234" }, ready: true, picksUpstream: true,
  };
  const relay = { id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example/v1", responses: "", anthropic: "", models: [{ id: "ep-2026-sol", name: "ep-2026-sol", on: true, efforts: [], images: false, merge: "ep-2026-sol" }], agents: [], key: { set: true, masked: "sk-…5678" }, ready: true };
  const providers = { providers: [or, relay], presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/openrouter/endpoints") {
      calls.push(url.searchParams.get("provider") + " " + url.searchParams.get("model"));
      return fail ? route.fulfill({ status: 400, json: { error: "OpenRouter answered 502" } }) : json(url.searchParams.get("model") === "deepseek/deepseek-chat-v3.1" ? endpoints : endpoints.slice(1));
    }
    if (url.pathname.startsWith("/api/provider/")) {
      posts.push({ path: url.pathname, body: route.request().postDataJSON() });
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    await route.fulfill({ body: await fs.readFile(file), contentType: { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)] });
  };
}

const launch = (engine) => engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [400, 900]) {
      test(`${engine} ${lang} ${width}px: an OpenRouter model's upstream is picked from its providers, staged and saved`, async (t) => {
        const browser = await launch(engine);
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 720 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [], calls = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts, calls));
        await page.goto("http://magpie.test/?view=providers");
        const tr = (k) => page.evaluate(([l, k]) => (l === "en" ? null : I18N[l][k]) || k, [lang, k]);
        const [names, upstream, choice, save, unsaved] = await Promise.all([tr("Model settings"), tr("Upstream"), tr("OpenRouter's choice"), tr("Save"), tr("unsaved")]);
        await page.locator('.row.provider[data-id="openrouter"]').click();
        await page.getByRole("button", { name: names, exact: true }).click();
        await sheetIn(page);
        const rowOf = (id) => page.locator(".mname", { has: page.locator("code", { hasText: id }) });
        const ds = rowOf("deepseek/deepseek-chat-v3.1"), gpt = rowOf("openai/gpt-5");
        const pick = ds.getByRole("button", { name: upstream, exact: true });
        const gptPick = gpt.getByRole("button", { name: upstream, exact: true });
        assert.equal(await page.locator("select").count(), 0, "never a native select");
        assert.equal(await pick.innerText(), choice, "no pick is OpenRouter's choice");
        assert.equal(await gptPick.innerText(), "siliconflow/fp8", "a saved pick is shown before the list is read");
        assert.deepEqual(calls, [], "nothing is asked before the menu opens");
        const bb = await ds.boundingBox(), pb = await pick.boundingBox();
        assert(pb.x >= bb.x - 0.5 && pb.x + pb.width <= bb.x + bb.width + 0.5, "the button stays inside its row");
        const y = await page.evaluate(() => scrollY);
        await pick.click();
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        assert.equal(await page.evaluate(() => scrollY), y, "a click never scrolls the page");
        assert.deepEqual(await menu.locator(".pm-name").allTextContents(), [choice, "DeepInfra", "SiliconFlow", "CoreWeave"]);
        assert.equal(await menu.locator(".pm-item.on .pm-name").innerText(), choice);
        assert(/deepinfra\/fp4/.test(await menu.locator(".pm-item").nth(1).locator(".pm-note").innerText()), "its slug is told");
        assert(/164K/.test(await menu.locator(".pm-item").nth(1).locator(".pm-note").innerText()), "its window is told");
        await menu.locator(".pm-item").nth(1).click();
        await menu.waitFor({ state: "hidden" });
        assert.equal(await pick.innerText(), "DeepInfra");
        assert.deepEqual(posts, [], "nothing is sent before the Save");
        assert(await ds.getByText(unsaved, { exact: true }).isVisible(), "it says it is unsaved");
        // opened again it ticks the one picked, and the list is asked for once
        await pick.click();
        await menu.waitFor();
        assert.equal(await menu.locator(".pm-item.on .pm-name").innerText(), "DeepInfra");
        await page.keyboard.press("Escape");
        await menu.waitFor({ state: "hidden" });
        // the other model's saved pick given back to OpenRouter
        await gptPick.click();
        await menu.waitFor();
        assert.equal(await menu.locator(".pm-item.on .pm-name").innerText(), "SiliconFlow");
        await menu.locator(".pm-item").first().click();
        await menu.waitFor({ state: "hidden" });
        assert.equal(await gptPick.innerText(), choice);
        assert.deepEqual(calls, ["openrouter deepseek/deepseek-chat-v3.1", "openrouter openai/gpt-5"]);
        await sheetDone(page);
        await page.getByRole("button", { name: save, exact: true }).click();
        await page.waitForFunction(() => !document.querySelector(".mnames"));
        assert.deepEqual(posts[0].body.modelPrefs, { "deepseek/deepseek-chat-v3.1": { upstream: "deepinfra/fp4" }, "openai/gpt-5": { upstream: "" } });
        const missing = await page.evaluate(() => ["Upstream", "OpenRouter's choice", "The provider at OpenRouter every request for {id} goes to, and no other; the default lets OpenRouter pick", "OpenRouter's providers for {id} could not be read"].flatMap((k) => ["zh", "zh-TW", "ja", "de"].filter((l) => !I18N[l][k]).map((l) => `${l}: ${k}`)));
        assert.deepEqual(missing, []);
        assert.deepEqual(errors, []);
      });
    }
  }
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: another vendor's model has no Upstream, and a list that can't be read says so`, async (t) => {
    const browser = await launch(engine);
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 900, height: 720 }, reducedMotion: "reduce" })).newPage();
    page.setDefaultTimeout(5000);
    const errors = [], calls = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", serve("en", [], calls, true));
    await page.goto("http://magpie.test/?view=providers");
    await page.locator('.row.provider[data-id="relay"]').click();
    await page.getByRole("button", { name: "Model settings", exact: true }).click();
    await sheetIn(page);
    await page.locator(".mname", { has: page.locator("code", { hasText: "ep-2026-sol" }) }).waitFor();
    assert.equal(await page.locator(".mupstream").count(), 0, "a relay's model has no Upstream");
    await page.goto("http://magpie.test/?view=providers");
    await page.locator('.row.provider[data-id="openrouter"]').click();
    await page.getByRole("button", { name: "Model settings", exact: true }).click();
    await sheetIn(page);
    const gpt = page.locator(".mname", { has: page.locator("code", { hasText: "openai/gpt-5" }) });
    await gpt.getByRole("button", { name: "Upstream", exact: true }).click();
    await page.getByText("OpenRouter's providers for openai/gpt-5 could not be read").waitFor();
    // OpenRouter's choice and the saved pick are still there to choose
    const menu = page.locator(".proto-menu");
    await menu.waitFor();
    assert.deepEqual(await menu.locator(".pm-name").allTextContents(), ["OpenRouter's choice", "siliconflow/fp8"]);
    assert.equal(await menu.locator(".pm-item.on .pm-name").innerText(), "siliconflow/fp8");
    assert.deepEqual(errors, []);
  });
}
