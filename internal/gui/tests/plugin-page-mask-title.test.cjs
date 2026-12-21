// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (v0.1.6988): in phone web's More menu, plugin pages with a
// monochrome SVG icon (Contributors wall, Usage glance) showed doubled names
// ("贡献墙贡献墙", "用量速览用量速览"). toneCheck swaps a one-tone <img> inside
// .nav-pic for <span class="mask">. A second loadPluginPages() then matched
// that .mask span with b.querySelector("span") and wrote the title into it,
// leaving the real label span stale and doubling the button's textContent.
// Sibling nav label readers (renderCrumb, navSubs, navpages.js, usefor.js,
// phonetabs.js) also hit .mask before the direct label span.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const MONO = "a".repeat(32), COLOR = "b".repeat(32);
const icons = {
  [MONO]: () => fs.readFile(path.join(__dirname, "fixtures/day-card-icon.svg")),
  [COLOR]: () => fs.readFile(path.resolve(__dirname, "../testdata/page-plugin/page/icon.svg")),
};
const pages = [
  { spec: "/x/contributors", name: "page-contributors", key: "plugin-page-contributors", title: "Contributors wall", titles: { zh: "贡献墙", "zh-TW": "貢獻牆", ja: "コントリビューター", de: "Mitwirkende" }, reads: [], url: `/_magpie/plugin/${MONO}/index.html`, icon: `/_magpie/plugin/${MONO}/icon.svg` },
  { spec: "/x/glance", name: "page-usage", key: "plugin-page-usage", title: "Usage glance", titles: { zh: "用量速览", "zh-TW": "用量速覽" }, reads: [], url: `/_magpie/plugin/${COLOR}/index.html`, icon: `/_magpie/plugin/${COLOR}/icon.svg` },
];

function serve(lang, web) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"dark",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "dark" } });
    if (url.pathname === "/api/settings") return json({ lang, theme: "dark", web });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugin-pages") return json(pages);
    if (url.pathname.startsWith("/api/")) return json({});
    const m = url.pathname.match(/^\/_magpie\/plugin\/([0-9a-f]{32})\/icon\.svg$/);
    if (m && icons[m[1]]) return route.fulfill({ contentType: "image/svg+xml", body: await icons[m[1]]() });
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: one-tone plugin icon mask never takes or doubles the page title`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());

    await t.test("desktop: breadcrumb, reload, language switch, and Sidebar pages list", async () => {
      const context = await browser.newContext({ viewport: { width: 1100, height: 760 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve("zh", true));
      await page.goto("http://magpie.test/");
      const tab = page.locator('#nav button[data-view="plugin-page-contributors"]');
      await tab.locator(".nav-pic .mask").waitFor();

      // Breadcrumb on first load (before any second loadPluginPages) reads the
      // label span, not the empty .mask span inside .nav-pic.
      await page.evaluate(() => show("plugin-page-contributors"));
      await page.waitForFunction(() => document.querySelector('#nav button[data-view="plugin-page-contributors"]').classList.contains("on"));
      assert.equal((await page.locator("#crumb b").textContent()).trim(), "贡献墙", "breadcrumb shows title on first load");

      // Reloading plugin pages after toneCheck must not write into .mask.
      await page.evaluate(() => window.loadPluginPages());
      await page.waitForTimeout(150);
      assert.equal(await tab.locator(".nav-pic .mask").textContent(), "", "icon mask stays empty after reload");
      assert.equal(await tab.locator(":scope > span").textContent(), "贡献墙", "direct label span keeps title");
      assert.equal((await tab.textContent()).trim(), "贡献墙", "tab textContent is not doubled");

      // Switching language updates the direct label span and keeps .mask empty.
      await page.evaluate(() => { locale = "en"; document.documentElement.lang = "en"; return window.loadPluginPages(); });
      await page.waitForTimeout(150);
      assert.equal(await tab.locator(".nav-pic .mask").textContent(), "", "icon mask stays empty after language switch");
      assert.equal(await tab.locator(":scope > span").textContent(), "Contributors wall", "direct label span updates on language switch");
      assert.equal((await tab.textContent()).trim(), "Contributors wall", "tab textContent matches new language alone");
      assert.equal((await page.locator("#crumb b").textContent()).trim(), "Contributors wall", "breadcrumb updates to new language");

      // Settings > General > Sidebar pages (navpages.js) reads the label span.
      await page.locator("#prefs").click();
      await page.locator("#navPagesRow:not([hidden]) .nav-pages-pick").waitFor({ state: "visible" });
      await page.locator("#navPagesRow .nav-pages-pick").click();
      const item = page.locator('.nav-pages-menu .pm-item[data-v="plugin-page-contributors"]');
      await item.waitFor({ state: "visible" });
      assert.equal((await item.locator(".pm-name").textContent()).trim(), "Contributors wall", "Sidebar pages lists the title once");

      assert.deepEqual(errors, []);
      await context.close();
    });

    await t.test("phone web: More menu shows the title once after reload", async () => {
      const context = await browser.newContext({ viewport: { width: 390, height: 760 }, reducedMotion: "reduce", hasTouch: true, isMobile: engine === "chromium" });
      const page = await context.newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve("zh", true));
      await page.goto("http://magpie.test/");
      await page.locator('#nav button[data-view="plugin-page-contributors"] .nav-pic .mask').waitFor({ state: "attached" });
      // Trigger the second load that occurs when plugins/locale refresh.
      await page.evaluate(() => window.loadPluginPages());
      await page.waitForTimeout(150);
      await page.locator("#nav .nav-more").tap();
      const menu = page.locator(".nav-more-menu");
      await menu.waitFor({ state: "visible" });
      const item = menu.locator('.pm-item[data-v="plugin-page-contributors"]');
      assert.equal((await item.locator(".pm-name").textContent()).trim(), "贡献墙", "phone More shows title once, never 贡献墙贡献墙");
      assert.equal(await item.locator(".nav-pic .mask").textContent(), "", "cloned icon mask carries no text");
      assert.deepEqual(errors, []);
      await context.close();
    });
  });
}
