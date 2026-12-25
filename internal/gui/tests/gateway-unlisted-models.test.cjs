// Run with Node's test runner and Playwright on the module path; see README.md.
// akic404 on Discord: the Gateway page's Models list and count included models
// whose provider is set to "Only through routing groups" (p.unlisted) or whose
// model is kept out of standalone lists by a routing group listing alone
// (Group.Unlists, p.keptBy). Those models are not exposed standalone by
// /v1/models, so the Gateway page omits them while keeping the group and any
// listed models. A provider that hides the ones in a routing group (#2105,
// p.leftTo) keeps the rest.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const providers = {
  providers: [
    {
      id: "relay", name: "Relay", icon: "generic", agents: [], unlisted: false,
      keptBy: { m2: ["Solo"], m3: ["Solo"] },
      models: ["m1", "m2", "m3"].map((id) => ({ id, name: id, on: true, efforts: [], images: false, context: 128000 })),
    },
    {
      id: "hiddenprov", name: "HiddenProv", icon: "generic", agents: [], unlisted: true,
      models: ["u1"].map((id) => ({ id, name: id, on: true, efforts: [], images: false, context: 128000 })),
    },
    {
      id: "half", name: "Half", icon: "generic", agents: [], hideGrouped: true, leftTo: { h1: ["Solo"] },
      models: ["h1", "h2"].map((id) => ({ id, name: id, on: true, efforts: [], images: false, context: 128000 })),
    },
  ],
  gateway: {
    running: true, window: true, mine: true, url: "http://127.0.0.1:3999", models: 3, calls: [],
    groups: [{ id: "group/solo", name: "Solo", icons: ["generic"], providers: ["Relay"], members: ["relay/m2", "relay/m3"] }],
  },
};

function serve(lang) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/agents-off") return json({ off: [], keep: {} });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: Gateway Models omits unlisted providers and Group.Unlists members`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 1100, height: 800 }, reducedMotion: "reduce" })).newPage();
      t.after(() => browser.close());
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang));
      await page.goto("http://magpie.test/?view=gateway");
      await page.locator("#gwModels .row.model").first().waitFor();

      const ids = await page.locator("#gwModels .row.model .name").evaluateAll((els) => els.map((e) => e.textContent.trim()));
      assert.deepEqual(ids, ["group/solo", "relay/m1", "half/h2"]);
      assert.equal((await page.locator("#modelsCount").textContent()).trim(), "3");
      assert.deepEqual(errors, []);
    });
  }
}
