// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin npm's search found, with no listing or tagged repository of its
// own, says what kind it is as its package.json does (/api/plugins/search's
// kind): liuarui's magpie-privacy-cn is a privacy plugin and read Provider
// (plugins#2727). One whose package.json couldn't be read is a kind nobody
// knows, so its card says none, never Provider. The hits are plugin.Hit's
// JSON as TestNPMHitCarriesItsKind's fake npm gives it: magpie-privacy-cn
// 0.2.1 from npm's real bytes, and one package of each other kind. The API
// is faked here and no request leaves the page.
// English, Chinese, Traditional Chinese, Japanese and German, 980px and
// 420px, both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

const HITS = [
  { "package": "magpie-privacy-cn", "kind": "privacy", "version": "0.2.1", "description": "Offline Magpie plugin for Chinese identifiers, verification codes, API keys and access tokens.", "publisher": "GitHub Actions", "license": "MIT", "homepage": "https://github.com/liuarui/magpie-privacy-cn#readme", "repository": "https://github.com/liuarui/magpie-privacy-cn", "weekly": 1511 },
  { "package": "magpie-kind-middleware", "kind": "middleware", "version": "1.0.0", "description": "a magpie plugin", "weekly": 0 },
  { "package": "magpie-kind-hooks", "kind": "hooks", "version": "1.0.0", "description": "a magpie plugin", "weekly": 0 },
  { "package": "magpie-kind-agent", "kind": "agent", "version": "1.0.0", "description": "a magpie plugin", "weekly": 0 },
  { "package": "magpie-kind-provider", "version": "1.0.0", "description": "a magpie plugin", "weekly": 0 },
  { "package": "magpie-kind-down", "kindUnknown": true, "version": "1.0.0", "description": "a magpie plugin", "weekly": 0 },
];
// the chip each card has, as KINDS' words and class say; none for one
// whose kind nobody knows
const CHIP = {
  "magpie-privacy-cn": ["pm", "Privacy"],
  "magpie-kind-middleware": ["mw", "Middleware"],
  "magpie-kind-hooks": ["mw", "Request hook"],
  "magpie-kind-agent": ["ag", "Agent"],
  "magpie-kind-provider": ["pv", "Provider"],
  "magpie-kind-down": null,
};

function server(lang, fetched, searched) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.4.2", plugins: [], picker: false, movable: [] });
    if (url.pathname === "/api/plugins/listings") return json({ listings: [] });
    if (url.pathname === "/api/plugins/npm") return json({ npm: {} });
    if (url.pathname === "/api/plugins/github") return json({ repos: [], topic: "magpie-plugin" });
    if (url.pathname === "/api/plugins/search") { searched.push(url.searchParams.get("q")); return json({ hits: HITS }); }
    if (url.pathname === "/api/plugins/updates") return json({ waiting: [], updated: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test" || !/^\/[\w./-]*$/.test(url.pathname)) { fetched.push(url.href); return route.fulfill({ status: 404, body: "" }); }
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a plugin found on npm alone says its kind", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [980, 420]) {
      await t.test(`${lang} ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 860 } });
        const page = await ctx.newPage();
        page.setDefaultTimeout(6000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], fetched = [], searched = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, fetched, searched));
        await page.addInitScript(() => { try { localStorage.setItem("magpie.pluginTab", "discover"); } catch {} });
        try {
          await page.goto("http://magpie.test/?view=plugins");
          const view = page.locator("#view-plugins");
          await view.locator(".pm-find input").fill("magpie");
          const card = (pkg) => view.locator(`.pm-card[data-pkg="${pkg}"]`);
          for (const h of HITS) await card(h.package).waitFor();
          assert.ok(searched.length > 0, "npm searched");
          const tr = (s) => page.evaluate((s) => t(s), s);
          for (const [pkg, want] of Object.entries(CHIP)) {
            const chip = card(pkg).locator(".pm-chip.kind");
            if (!want) {
              assert.equal(await chip.count(), 0, pkg + ": a kind nobody knows has no chip");
              continue;
            }
            assert.equal(await chip.count(), 1, pkg);
            const [cls, word] = want;
            if (lang !== "en" && word === "Privacy") assert.notEqual(await tr(word), word, word + " in " + lang);
            assert.equal((await chip.innerText()).trim(), await tr(word), pkg);
            assert.equal(await chip.evaluate((e, c) => e.classList.contains(c), cls), true, pkg + "'s chip is " + cls);
          }
          const over = await page.evaluate(() => [document.querySelector("#view-plugins").scrollWidth - document.querySelector("#view-plugins").clientWidth, document.documentElement.scrollWidth - innerWidth]);
          assert.deepEqual(over.map((x) => Math.max(0, x)), [0, 0], "scrolls sideways: " + over);
          if (process.env.ARTIFACT_DIR) await view.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `plugin-npm-kind-${engine}-${lang}-${width}.png`) });
          assert.deepEqual(errors, []);
          assert.deepEqual(fetched, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}
