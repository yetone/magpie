// Run with Node's test runner and Playwright on the module path; see README.md.
// L_8ang on X: a plugin's page showed no version anywhere. It showed npm's
// newest, from the market, so a folder plugin of the user's own, which npm
// doesn't have, had none, and an npm one installed behind npm's newest
// showed the newer one. The page now shows the version installed, in the
// Version fact it had, and npm's only for one not installed. Chromium and
// WebKit, en and zh; the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const FOLDER = "/Users/me/plugins/magpie-retry";

function server(lang) {
  const installed = [
    { spec: FOLDER, version: "0.3.1", providers: [], isMiddleware: true, middlewareOnly: true },
    { spec: "opencode-copilot-auth", version: "0.0.7", latest: "0.0.9", providers: [] },
  ];
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins/listings") return json({ listings: [] });
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.3.0", plugins: installed });
    if (url.pathname === "/api/plugins/npm") return json({ npm: { "opencode-copilot-auth": { version: "0.0.9" } } });
    if (url.pathname === "/api/plugins/page") return json({});
    if (url.pathname.startsWith("/api/")) return json({});
    if (!/^\/[\w./-]*$/.test(url.pathname) || url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const L = { en: { installed: "Installed", version: "Version" }, zh: { installed: "已安装", version: "版本" } };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: a plugin's page shows the version installed`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 900, height: 800 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang));
      await page.goto("http://magpie.test/?view=plugins");
      const view = page.locator("#view-plugins");
      await view.locator(".lib-tabs .opt", { hasText: L[lang].installed }).click();
      await view.locator(".pm-row").nth(1).waitFor();
      const version = async (name) => {
        await view.locator(".pm-row .name", { hasText: name }).click();
        const d = page.locator(".pm-detail");
        await d.waitFor();
        const facts = d.locator(".pm-fact").filter({ has: page.locator(".k", { hasText: new RegExp("^" + L[lang].version + "$") }) });
        const got = (await facts.count()) ? await facts.locator(".v").textContent() : "";
        await page.keyboard.press("Escape");
        await d.waitFor({ state: "detached" });
        return got;
      };
      assert.equal(await version("magpie-retry"), "v0.3.1", "a folder plugin's page shows its version");
      assert.equal(await version("opencode-copilot-auth"), "v0.0.7", "the page shows the version installed, not npm's newer one");
      assert.deepEqual(errors, []);
    });
  }
}
