// Run with Node's test runner and Playwright on the module path; see README.md.
// A provider's models of the kinds agents don't chat with each have a
// right-click, as its chat models do (JonahFu on X: embedding, rerank,
// speech and image models in their own rows had lost the menu that tests
// a model and copies its id). Every such chip's menu has Copy model ID,
// which puts the bare id on the clipboard (/api/copy), says so and ticks
// nothing. Test this model is there for the kinds the provider's test
// asks as the gateway does: an image, embedding or rerank model, sent
// alone to /api/provider/test; a video, speech-to-text or text-to-speech
// model has no such test, so none is offered. A provider whose models
// can't be tested shows it off. Every language, both engines, wide and
// narrow; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { expectStatus } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const { I18N } = require("./strings.cjs").strings();
const say = (lang, k) => lang === "en" ? k : I18N[lang][k];
const base = { icon: "generic", catalog: "", agents: [], fallback: [], headers: {}, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", responses: "", anthropic: "" };
const relay = {
  ...base, id: "relay", name: "Relay", chat: "https://relay.example.com/v1",
  models: [{ id: "chat-1", name: "chat-1", on: true }],
  drawIds: ["gpt-image-1"], filmIds: ["veo-3"],
  embedIds: ["BAAI/bge-m3"], rerankIds: ["BAAI/bge-reranker-v2-m3"], transcribeIds: ["whisper-1"], speechIds: ["tts-1"], apiModels: true,
  key: { set: true, masked: "sk-…one" },
};
// one reached through its own API: nothing of it is sent a test
const own = { ...relay, id: "own", name: "Own API", modelTest: "own-api", drawIds: [], filmIds: [], rerankIds: [], transcribeIds: [], speechIds: [] };

function serve(lang, copies, tests) {
  const providers = { providers: [relay, own], presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/copy") { copies.push(route.request().postDataJSON().text); return json({}); }
    if (url.pathname === "/api/provider/test") {
      const b = route.request().postDataJSON();
      tests.push(b);
      return json({ results: b.test.map((model) => ({ model, ok: true, protocol: "chat", ms: 120 })) });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    try { await route.fulfill({ body: await fs.readFile(file), contentType: { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)] }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// scroll the chip in and let the frame pass before the right-click, or
// Chromium's late scroll event closes the menu it opened
async function rclick(loc) {
  await loc.scrollIntoViewIfNeeded();
  await loc.page().evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
  await loc.click({ button: "right" });
}

// each chip, and whether its kind has a test
const CHIPS = [["gpt-image-1", true], ["veo-3", false], ["BAAI/bge-m3", true], ["BAAI/bge-reranker-v2-m3", true], ["whisper-1", false], ["tts-1", false]];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a media model's right-click tests it where a test exists, and copies its id", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [900, 420]) {
      await t.test(`${lang}, ${width}px`, async () => {
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const copies = [], tests = [];
        await page.route("**/*", serve(lang, copies, tests));
        const TEST = say(lang, "Test this model"), COPY = say(lang, "Copy model ID"), GROUP = say(lang, "Add to routing group…");
        const menu = page.locator(".pop.row-menu");
        const chip = (id) => page.locator(".editor .mchip", { hasText: id }).first();
        const until = async (f) => { for (let i = 0; i < 60 && !f(); i++) await page.waitForTimeout(50); };

        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Relay" }).first().click();
        await page.locator(".editor .mchips.apimodels .mchip").first().waitFor();
        const ticked = () => page.locator(".editor .mchip[aria-pressed=true]").count();
        const on = await ticked();
        for (const [id, tests_] of CHIPS) {
          await rclick(chip(id));
          await menu.waitFor();
          const names = await menu.getByRole("menuitem").allTextContents();
          // an image model joins a routing group as a chat model does
          assert.deepEqual(names, [...(tests_ ? [TEST] : []), COPY, ...(id === "gpt-image-1" ? [GROUP] : [])], `${id}: ${names}`);
          const n = copies.length;
          await menu.getByRole("menuitem", { name: COPY, exact: true }).click();
          await until(() => copies.length > n);
          await menu.waitFor({ state: "detached" });
          assert.equal(copies.at(-1), id, "the bare id");
          await expectStatus(page, say(lang, "Model ID {model} copied").replace("{model}", id));
        }
        assert.equal(await ticked(), on, "copying ticks nothing");
        assert.equal(tests.length, 0, "copying tests nothing");

        // the embedding model tested alone, on its provider
        await rclick(chip("BAAI/bge-m3"));
        await menu.getByRole("menuitem", { name: TEST, exact: true }).click();
        await until(() => tests.length > 0);
        assert.equal(tests.length, 1);
        assert.equal(tests[0].id, "relay");
        assert.deepEqual(tests[0].test, ["BAAI/bge-m3"]);
        assert.equal(await ticked(), on, "testing ticks nothing");

        // the menu fits the window
        await rclick(chip("BAAI/bge-reranker-v2-m3"));
        await menu.waitFor();
        const box = await menu.boundingBox();
        assert(box.x >= 0 && box.x + box.width <= width + 0.5, `the menu fits: ${JSON.stringify(box)}`);
        await page.keyboard.press("Escape");
        await menu.waitFor({ state: "detached" });

        // a provider none of whose models can be tested: the test is off
        await page.locator(".editor .bar .ed-cancel").click();
        await page.locator(".editor").waitFor({ state: "hidden" });
        await page.locator(".row.provider", { hasText: "Own API" }).first().click();
        await page.locator(".editor .mchips.apimodels .mchip").first().waitFor();
        await rclick(chip("BAAI/bge-m3"));
        await menu.waitFor();
        assert(!(await menu.getByRole("menuitem", { name: TEST }).isEnabled()), "can't be tested here");
        assert(await menu.getByRole("menuitem", { name: COPY }).isEnabled());
        assert.equal(tests.length, 1);
        assert.deepEqual(errors, []);
        await page.context().close();
      });
    }
  });
}
