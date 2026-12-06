// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin's new npm version and a plugin added to the community list reach
// the market without anything done for them (NG_shiyu on X: an update
// published that morning still not on the page). The server answers with
// what it read some time ago, at once, marked stale while it reads again;
// the page draws that, asks again with wait, and draws the newer answer:
// the plugin added, with npm asked of it, and the version published since.
// Every language, both engines, a wide and a narrow window; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const A = "@magpie-community/opencode-alpha-auth", B = "@magpie-community/opencode-beta-auth", C = "opencode-gamma-auth";
const listing = (pkg, name) => ({ package: pkg, name, providers: [name.toLowerCase()], community: true, summary: { en: name + "." } });
const state = { bun: true, bunVersion: "1.3.0", plugins: [] };

function server(lang, h) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    const wait = !!url.searchParams.get("wait");
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json(state);
    if (url.pathname === "/api/plugins/listings") {
      if (wait) { h.listWaited = true; return json({ listings: h.listAfter }); }
      return json({ listings: h.listBefore, ...(h.listStale && { stale: true }) });
    }
    if (url.pathname === "/api/plugins/counts") return json({ plugins: {}, liked: [] });
    if (url.pathname === "/api/plugins/npm") {
      const names = (url.searchParams.get("names") || "").split(",");
      h.npmAsked.push({ names, wait });
      const v = wait ? h.versionAfter : h.versionBefore;
      const out = {};
      for (const n of names) out[n] = { version: v, weekly: 10 };
      return json({ npm: out, ...(!wait && h.npmStale && { stale: true }) });
    }
    if (url.pathname === "/api/plugins/github") return json({ repos: [], topic: "magpie-plugin" });
    if (url.pathname === "/api/plugins/search") return json({ hits: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.hostname !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function open(browser, lang, h, width) {
  const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
  const page = await ctx.newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", server(lang, h));
  await page.goto("http://magpie.test/?view=plugins");
  return { ctx, page, errors };
}

const card = (pkg) => `#view-plugins .pm-card[data-pkg="${pkg}"]`;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const launch = () => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));

  test(engine + ": a plugin added to the list since it was read shows on the look itself", async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1180, 420]) {
      await t.test(`${lang} ${width}`, async () => {
        const h = {
          listBefore: [listing(A, "Alpha"), listing(B, "Beta")], listAfter: [listing(A, "Alpha"), listing(B, "Beta"), listing(C, "Gamma")],
          listStale: true, npmAsked: [], versionBefore: "0.1.0", versionAfter: "0.1.0",
        };
        const { ctx, page, errors } = await open(browser, lang, h, width);
        await page.locator(card(C)).first().waitFor({ state: "attached" });
        assert.equal(h.listWaited, true);
        assert.ok(await page.locator(card(A)).count(), "the list held is drawn too");
        // npm asked of the plugin added, its version drawn
        await page.waitForFunction((pkg) => document.querySelector(`#view-plugins .pm-card[data-pkg="${pkg}"] .pm-ver`)?.textContent === "v0.1.0", C);
        assert.ok(h.npmAsked.some((a) => a.names.includes(C)), "npm not asked of the plugin added");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });

  test(engine + ": a version published since npm was asked is drawn on the look itself", async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1180, 420]) {
      await t.test(`${lang} ${width}`, async () => {
        const h = {
          listBefore: [listing(A, "Alpha"), listing(B, "Beta")], listStale: false, npmAsked: [],
          npmStale: true, versionBefore: "0.1.0", versionAfter: "0.1.1",
        };
        const { ctx, page, errors } = await open(browser, lang, h, width);
        await page.waitForFunction((pkg) => document.querySelector(`#view-plugins .pm-card[data-pkg="${pkg}"] .pm-ver`)?.textContent === "v0.1.1", A);
        assert.ok(h.npmAsked.some((a) => a.wait && a.names.includes(A)), "npm not asked again with wait");
        assert.equal(h.listWaited, undefined, "a fresh list is not asked again");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
