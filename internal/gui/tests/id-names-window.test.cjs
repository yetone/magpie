// Run with Node's test runner and Playwright on the module path; see README.md.
// #8645 (imty42): with Model IDs as names on, magpie's window names each
// model by the id the agents' lists give it, so the ~500 names of the form
// "openai/gpt-6": "openai/gpt-6" kept for that can go. /api/providers then
// names an unnamed model by its ref (and its image models in drawNames);
// a provider's editor shows each chip by that name once, with no id said
// again after it, and a name the user gave stays with the vendor's name in
// its title. Every language, Chromium and WebKit, wide and at a phone's
// width; the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const fetched = new Date(Date.now() - 3600e3).toISOString();

// what /api/providers sends under Model IDs as names
const provider = {
  id: "openai", name: "OpenAI", icon: "openai", host: "", chat: "https://api.openai.com/v1", responses: "", anthropic: "", catalog: "",
  models: [
    { id: "gpt-6", name: "openai/gpt-6", on: true },
    { id: "gpt-6-mini", name: "Mini", default: "GPT-6 Mini", on: true },
  ],
  chosen: ["gpt-6", "gpt-6-mini"], fetched, agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one", optional: false }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", ready: true,
  draws: 1, drawIds: ["gpt-image-2"], drawNames: { "gpt-image-2": "openai/gpt-image-2" }, hiddenDrawers: [],
};

function serve(lang) {
  const providers = () => ({ providers: [provider], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true,textSize:100};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", textSize: 100, idNames: true } });
    if (url.pathname === "/api/settings") return json({ lang, theme: "light", textSize: 100, idNames: true, plainOwnNames: true, version: "0.1.400", gateway: "http://127.0.0.1:3425" });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [], models: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const langs = ["en", "zh", "zh-TW", "ja", "de"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a provider's editor names its models by their ids under Model IDs as names", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) {
      for (const width of [1000, 360]) {
        await t.test(`${lang} at ${width}px`, async () => {
          const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang));
          await page.goto("http://magpie.test/?view=providers");
          await page.locator(".row.provider", { hasText: "OpenAI" }).first().click();
          const editor = page.locator("#modal:not([hidden]) .editor");
          await editor.locator(".mchips.drawers .mchip").first().waitFor();
          const chip = (name) => editor.locator(".mchip.pick", { has: page.locator(`span:text-is("${name}")`) });
          // the ref alone: no tell repeating the id after it
          const ref = chip("openai/gpt-6");
          assert.equal(await ref.count(), 1);
          assert.equal(await ref.locator(".mtell").count(), 0, "the id said again after the ref");
          assert.match(await ref.getAttribute("title"), /^gpt-6(\n|$)/);
          // a name the user gave: kept, the vendor's in its title
          const own = chip("Mini");
          assert.equal(await own.count(), 1);
          assert.match(await own.getAttribute("title"), /^gpt-6-mini · GPT-6 Mini/);
          // its image model by its ref too
          assert.match(await editor.locator(".mchips.drawers .mchip").first().textContent(), /openai\/gpt-image-2/);
          assert.equal(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), 0);
          assert.equal(await page.locator("select").count(), 0);
          assert.deepEqual(errors, []);
          await page.context().close();
        });
      }
    }
  });
}
