// Run with Node's test runner and Playwright on the module path; see README.md.
// The provider editor's Fetch models again and Forget, run from
// newmodels.js: Fetch asks provider/models with the key typed, says how
// many it listed and lets go of the picks the vendor dropped; Forget posts
// provider/unfetch. In every language, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const fetched = new Date(Date.now() - 3600e3).toISOString();
const relay = {
  id: "router", name: "Router", icon: "generic", host: "router.example.com", chat: "https://router.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "glm-5", name: "glm-5", on: true }, { id: "kimi-k3", name: "kimi-k3", on: true }], chosen: ["glm-5", "kimi-k3"], fetched,
  agents: [], fallback: [], headers: {}, key: { set: true, masked: "sk-…one" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "",
};

function serve(lang, posts) {
  const providers = { providers: [relay], presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/provider/models") { posts.push(["models", req.postDataJSON()]); return json({ count: 7, dropped: ["kimi-k3"] }); }
    if (url.pathname === "/api/provider/unfetch") { posts.push(["unfetch", req.postDataJSON()]); return json({}); }
    if (url.pathname === "/api/provider/save") { posts.push(["save", req.postDataJSON()]); return json(providers); }
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: the editor's Fetch models again and Forget`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 1100, height: 760 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const posts = [];
      await page.route("**/*", serve(lang, posts));
      await page.goto("http://magpie.test/?view=providers");
      const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
      await page.locator(".row.provider", { hasText: "Router" }).click();
      const editor = page.locator("#modal:not([hidden]) .editor");
      await editor.locator(".mchips .mchip", { hasText: "kimi-k3" }).waitFor();

      await editor.getByRole("button", { name: await tr("Fetch models again"), exact: true }).click();
      await page.locator("#status", { hasText: await tr("{p}: {n} models", { p: "Router", n: 7 }) }).waitFor();
      assert.equal(posts[0][0], "models");
      assert.equal(posts[0][1].id, "router");
      // the pick the vendor dropped left the draft: a Save doesn't put it back
      await editor.locator(".bar").getByRole("button", { name: await tr("Save"), exact: true }).click();
      for (let i = 0; i < 60 && !posts.some((p) => p[0] === "save"); i++) await page.waitForTimeout(50);
      assert.deepEqual(posts.find((p) => p[0] === "save")[1].models, ["glm-5"]);

      await page.locator(".row.provider", { hasText: "Router" }).click();
      await editor.getByRole("button", { name: await tr("Forget"), exact: true }).click();
      for (let i = 0; i < 60 && !posts.some((p) => p[0] === "unfetch"); i++) await page.waitForTimeout(50);
      assert.deepEqual(posts.find((p) => p[0] === "unfetch")[1], { id: "router" });
      assert.deepEqual(errors, []);
    });
  }
}
