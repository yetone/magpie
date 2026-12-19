// Run with Node's test runner and Playwright on the module path; see README.md.
// gandli on X: on Plugins › Installed, provider plugins with no sign-in or
// gateway calls for 30+ days get a banner above the list to batch disable or
// batch remove them with a per-plugin checklist confirmation. Every language,
// Chromium and WebKit, narrow and wide windows. While a batch removal runs,
// only its own button says so: the updates bar's button is held, not
// "Updating…" (cxzlw on Discord).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const { I18N } = require("./strings.cjs").strings();
const tr = (lang, s) => (lang === "en" ? s : I18N[lang][s]) || s;

function makePlugins() {
  return [
    { spec: "@magpie-community/opencode-old-auth@latest", ownName: "Old Auth", version: "0.1.2", providers: ["Old"], moved: [], named: true, idle: { reason: "unsigned", days: 45 } },
    { spec: "@magpie-community/opencode-stale-auth@latest", ownName: "Stale Auth", version: "0.2.0", providers: ["Stale"], moved: ["cursor"], named: true, idle: { reason: "unused", days: 34 } },
    { spec: "@magpie-community/opencode-off-auth@latest", ownName: "Already Off", version: "0.1.0", off: true, providers: [], moved: [], named: true, idle: { reason: "unsigned", days: 60 } },
    { spec: "@magpie-community/opencode-active-auth@latest", ownName: "Active Auth", version: "0.3.0", latest: "0.4.0", providers: ["Active"], moved: [], named: true },
  ];
}

function serve(lang, state, calls) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"dark",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "dark" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true }, plugins: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: state.plugins, bun: true, bunVersion: "1.4.2", movable: [], leftovers: [], jsRoutings: [] });
    if (url.pathname === "/api/plugins/listings" || url.pathname === "/api/plugins/market") return json({ listings: [], state: { plugins: state.plugins, bun: true, bunVersion: "1.4.2", movable: [], leftovers: [], jsRoutings: [] } });
    if (url.pathname === "/api/plugins/batch-off") {
      const { specs } = req.postDataJSON();
      calls.push(["batch-off", specs]);
      for (const p of state.plugins) if (specs.includes(p.spec)) p.off = true;
      return json({ plugins: state.plugins, bun: true, bunVersion: "1.4.2", movable: [], leftovers: [], jsRoutings: [] });
    }
    if (url.pathname === "/api/plugins/batch-remove") {
      const { specs } = req.postDataJSON();
      await state.held;
      calls.push(["batch-remove", specs]);
      state.plugins = state.plugins.filter((p) => !specs.includes(p.spec));
      return json({ plugins: state.plugins, bun: true, bunVersion: "1.4.2", movable: [], leftovers: [], jsRoutings: [] });
    }
    if (url.pathname === "/api/plugins/npm") return json({ npm: {} });
    if (url.pathname === "/api/plugins/updates") return json({ waiting: [], looked: {} });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: 30-day idle plugins batch disable and remove`, async (t) => {
      const w = (s) => tr(lang, s);
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const context = await browser.newContext({ viewport: { width: 480, height: 760 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(12000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], calls = [];
      const state = { plugins: makePlugins() };
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, state, calls));
      await page.addInitScript(() => { localStorage.setItem("magpie.pluginTab", "installed"); });
      t.after(() => browser.close());
      await page.goto("http://magpie.test/?view=plugins");

      const view = page.locator("#view-plugins");
      const bar = view.locator(".pm-idle");
      await bar.waitFor();
      // 3 idle plugins total, 2 currently enabled
      assert.equal(await view.locator(".pm-idlechip").count(), 3);
      assert.equal((await bar.locator(".pm-idle-off").textContent()).trim(), w("Disable unused ({n})").replace("{n}", "2"));
      assert.equal((await bar.locator(".pm-idle-rm").textContent()).trim(), w("Remove unused ({n})").replace("{n}", "3"));
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false, "banner overflows narrow viewport");

      // Open batch disable checklist, uncheck one, confirm disabling the other
      await bar.locator(".pm-idle-off").click();
      const ask = bar.locator(".pm-idle-ask");
      await ask.waitFor();
      assert.equal(await ask.locator(".pm-idle-item").count(), 2);
      // a built-in moved onto one: what switching it off does is said, as
      // the row's own ask says it, and only on that one
      const cursor = (await page.evaluate(() => SUBS.find((s) => s.agent === "cursor")?.name)) || "cursor";
      assert.equal(await ask.locator(".pm-idle-loses").count(), 1);
      assert.equal((await ask.locator(".pm-idle-item", { hasText: "Stale Auth" }).locator(".pm-idle-loses").textContent()).trim(),
        w("{names} stops working while the plugin is off. Its accounts are kept.").replace("{names}", cursor));
      await ask.locator(".pm-idle-item", { hasText: "Stale Auth" }).locator("input").uncheck();
      const goOff = ask.locator(".pm-idle-foot .pm-act");
      assert.equal((await goOff.textContent()).trim(), w("Disable 1 plugin"));
      await goOff.click();
      await page.waitForFunction(() => document.querySelectorAll("#view-plugins .pm-idle-off").length === 1 && document.querySelector("#view-plugins .pm-idle-off").textContent.includes("1"));
      assert.deepEqual(calls, [["batch-off", ["@magpie-community/opencode-old-auth@latest"]]]);

      // Open batch remove checklist (all 3 idle plugins, including disabled ones) and remove all 3
      await bar.locator(".pm-idle-rm").click();
      await ask.waitFor();
      assert.equal(await ask.locator(".pm-idle-item").count(), 3);
      assert.equal((await ask.locator(".pm-idle-item", { hasText: "Stale Auth" }).locator(".pm-idle-loses").textContent()).trim(),
        w("{names} stops working until the plugin is installed again. Its accounts are kept.").replace("{names}", cursor));
      const goRm = ask.locator(".pm-idle-foot .pm-act");
      assert.equal((await goRm.textContent()).trim(), w("Remove {n} plugins").replace("{n}", "3"));
      let let_go;
      state.held = new Promise((r) => { let_go = r; });
      await goRm.click();
      // while it runs: Removing on its own button, the update button held
      // and still saying what it does
      await page.waitForFunction(() => document.querySelector("#view-plugins .pm-idle-rm")?.disabled);
      assert.equal((await bar.locator(".pm-idle-rm").textContent()).trim(), w("Removing…"));
      const up = view.locator(".pm-updates .pm-up");
      assert.equal((await up.textContent()).trim(), w("Update all ({n})").replace("{n}", "1"));
      assert.equal(await up.isDisabled(), true);
      let_go();
      await bar.waitFor({ state: "detached" });
      assert.equal(await view.locator(".pm-row").count(), 1);
      assert.deepEqual(calls[1], ["batch-remove", [
        "@magpie-community/opencode-old-auth@latest",
        "@magpie-community/opencode-stale-auth@latest",
        "@magpie-community/opencode-off-auth@latest",
      ]]);
      assert.deepEqual(errors, []);
    });
  }
}
