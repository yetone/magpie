// GoldenLoaf12h (X): a decision model should pick one model's reasoning
// each turn, as a routing group's whose effort is picked per turn does,
// without a group of that one model. A model that reasons gets an Effort
// button in Model settings, where a decision model is set up: the app's
// own menu (never a <select>) with the agent's level first and each
// decision model. A pick is staged and saved as modelPrefs' effortBy, the
// agent's level gives it back. A model that doesn't reason has no button,
// nor has any model with no decision model set up. Every language,
// Chromium and WebKit, at a phone's width and wide; the API is faked,
// nothing reaches the network.
//
// The decision models offered are the server's list, the one a routing
// group's pickers take (providers.deciders): GoldenLoaf12h came back with
// a Jev the groups offered and Effort didn't, as the page made its own
// list from each provider's models. Here Vercel's Jev is on that list
// while Vercel's own models are its chat models alone.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { sheetIn, sheetDone } = require("./model-sheet.cjs");

const assets = path.resolve(__dirname, "../assets");

function serve(lang, posts, jev = true) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  const levels = ["low", "medium", "high", "xhigh"];
  const relay = {
    id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example/v1", responses: "https://relay.example/v1", anthropic: "",
    models: [
      { id: "gpt-6-luna", name: "gpt-6-luna", on: true, efforts: levels, images: false, merge: "gpt-6-luna" },
      { id: "gpt-6-sol", name: "gpt-6-sol", on: true, efforts: levels, images: false, merge: "gpt-6-sol", effortBy: "ts/jev-latest" },
      { id: "flash-lite", name: "flash-lite", on: true, efforts: [], images: false, merge: "flash-lite" },
    ],
    agents: [], key: { set: true, masked: "sk-…5678" }, ready: true,
  };
  const ts = { id: "ts", name: "TypeSafe", icon: "generic", decide: "https://api.typesafe.example/v1", chat: "", responses: "", anthropic: "", models: [{ id: "jev-latest", name: "jev-latest", on: true, efforts: [] }], agents: [], key: { set: true, masked: "ts-…9" }, ready: true };
  // a gateway that serves chat and System One, its models list its chat
  // models alone: its Jev is on the server's list all the same
  const vercel = { id: "vercel", name: "Vercel AI Gateway", icon: "vercel", chat: "https://ai-gateway.example/v1", responses: "", anthropic: "", decide: "https://ai-gateway.example/v1/decisions", models: [{ id: "openai/gpt-6", name: "openai/gpt-6", on: true, efforts: [] }], agents: [], key: { set: true, masked: "vk-…1" }, ready: true };
  const deciders = jev ? [{ id: "ts/jev-latest", name: "Jev", provider: "ts", providerName: "TypeSafe" }, { id: "vercel/jev-latest", name: "Jev", provider: "vercel", providerName: "Vercel AI Gateway" }] : [];
  const providers = { providers: jev ? [relay, ts, vercel] : [relay, vercel], deciders, presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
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
      test(`${engine} ${lang} ${width}px: a model's reasoning is left to a decision model, staged and saved`, async (t) => {
        const browser = await launch(engine);
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 720 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=providers");
        const tr = (k) => page.evaluate(([l, k]) => (l === "en" ? null : I18N[l][k]) || k, [lang, k]);
        const [names, effort, agents, save, unsaved, head] = await Promise.all([tr("Model settings"), tr("Effort"), tr("Agent's"), tr("Save"), tr("unsaved"), tr("Decided by")]);
        await page.locator('.row.provider[data-id="relay"]').click();
        await page.getByRole("button", { name: names, exact: true }).click();
        await sheetIn(page);
        const rowOf = (id) => page.locator(".mname", { has: page.locator("code", { hasText: new RegExp("^" + id + "$") }) });
        const luna = rowOf("gpt-6-luna"), sol = rowOf("gpt-6-sol"), lite = rowOf("flash-lite");
        const pick = luna.getByRole("button", { name: effort, exact: true });
        const solPick = sol.getByRole("button", { name: effort, exact: true });
        await pick.waitFor();
        assert.equal(await page.locator("select").count(), 0, "never a native select");
        assert.equal(await pick.innerText(), agents, "no pick is the agent's level");
        assert.equal(await solPick.innerText(), "jev-latest", "a saved pick is shown");
        assert.equal(await lite.locator(".meffortby").count(), 0, "a model that doesn't reason has none");
        const bb = await luna.boundingBox(), pb = await pick.boundingBox();
        assert(pb.x >= bb.x - 0.5 && pb.x + pb.width <= bb.x + bb.width + 0.5, "the button stays inside its row");
        const y = await page.evaluate(() => scrollY);
        await pick.click();
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        assert.equal(await page.evaluate(() => scrollY), y, "a click never scrolls the page");
        assert.equal(await menu.locator(".pm-head").innerText(), head);
        assert.deepEqual(await menu.locator(".pm-name").allTextContents(), [agents, "jev-latest", "jev-latest"], "every decision model the routing groups offer");
        assert.equal(await menu.locator(".pm-item.on .pm-name").innerText(), agents);
        assert.equal(await menu.locator(".pm-item").nth(1).locator(".pm-note").innerText(), "TypeSafe", "its provider is told");
        assert.equal(await menu.locator(".pm-item").nth(2).locator(".pm-note").innerText(), "Vercel AI Gateway", "a gateway's Jev its own models leave out");
        await menu.locator(".pm-item").nth(1).click();
        await menu.waitFor({ state: "hidden" });
        assert.equal(await pick.innerText(), "jev-latest");
        assert.deepEqual(posts, [], "nothing is sent before the Save");
        assert(await luna.getByText(unsaved, { exact: true }).isVisible(), "it says it is unsaved");
        // the other model's saved pick given back to the agent
        await solPick.click();
        await menu.waitFor();
        assert.equal(await menu.locator(".pm-item.on .pm-name").innerText(), "jev-latest");
        await menu.locator(".pm-item").first().click();
        await menu.waitFor({ state: "hidden" });
        assert.equal(await solPick.innerText(), agents);
        await sheetDone(page);
        await page.getByRole("button", { name: save, exact: true }).click();
        await page.waitForFunction(() => !document.querySelector(".mnames"));
        assert.deepEqual(posts[0].body.modelPrefs, { "gpt-6-luna": { effortBy: "ts/jev-latest" }, "gpt-6-sol": { effortBy: "" } });
        const missing = await page.evaluate(() => ["Effort", "Agent's", "Decided by", "How hard {id} reasons: the level the agent asks for, or one a decision model picks as each turn begins, where the agent asks for reasoning"].flatMap((k) => ["zh", "zh-TW", "ja", "de"].filter((l) => !I18N[l][k]).map((l) => `${l}: ${k}`)));
        assert.deepEqual(missing, []);
        assert.deepEqual(errors, []);
      });
    }
  }
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: with no decision model set up, only a model already left to one has the button, and Restore default gives it back`, async (t) => {
    const browser = await launch(engine);
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 900, height: 720 }, reducedMotion: "reduce" })).newPage();
    page.setDefaultTimeout(5000);
    const errors = [], posts = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", serve("en", posts, false));
    await page.goto("http://magpie.test/?view=providers");
    await page.locator('.row.provider[data-id="relay"]').click();
    await page.getByRole("button", { name: "Model settings", exact: true }).click();
    await sheetIn(page);
    const sol = page.locator(".mname", { has: page.locator("code", { hasText: /^gpt-6-sol$/ }) });
    const solPick = sol.getByRole("button", { name: "Effort", exact: true });
    await solPick.waitFor();
    assert.equal(await solPick.innerText(), "ts/jev-latest", "a decision model that is gone is said by its name");
    assert.equal(await page.locator(".meffortby").count(), 1, "no other model has the button");
    await sol.getByRole("button", { name: "Restore default", exact: true }).click();
    assert.equal(await solPick.innerText(), "Agent's");
    await sheetDone(page);
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await page.waitForFunction(() => !document.querySelector(".mnames"));
    assert.equal(posts[0].body.modelPrefs["gpt-6-sol"].effortBy, "");
    assert.deepEqual(errors, []);
  });
}
