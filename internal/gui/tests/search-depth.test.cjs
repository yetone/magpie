// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings > Models > Web search: Tavily's row has a search depth picker
// (#10799: Basic, Auto for auto_parameters, Advanced, Fast, Ultra-fast),
// sent as POST /api/settings/search-api { vendor: "tavily", depth }. Other
// search APIs (Brave, Exa) have no depth picker. Every language, wide and
// narrow, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const I18N = (() => {
  const src = require("node:fs").readFileSync(path.join(assets, "i18n.js"), "utf8");
  return new Function(src.slice(0, src.indexOf("\n};") + 3) + "; return I18N;")();
})();
const tr = (lang, s, vars = {}) => {
  const got = lang === "en" ? s : I18N[lang][s];
  assert(got, `"${s}" has no ${lang} translation`);
  return got.replace(/\{(\w+)\}/g, (_, k) => String(vars[k]));
};

const vendors = [
  { id: "tavily", name: "Tavily", keysURL: "https://app.tavily.com/home", base: "https://api.tavily.com" },
  { id: "exa", name: "Exa", keysURL: "https://dashboard.exa.ai/api-keys", base: "https://api.exa.ai" },
];

function serve(lang, posted) {
  let depth = "";
  const settings = () => ({
    lang, theme: "light", searchVendors: vendors,
    searchAPIs: [
      { vendor: "tavily", name: "Tavily", key: "tvly-…aaaa", keys: 1, quota: false, depth, ready: true, keyList: [{ ref: "ra", masked: "tvly-…aaaa" }] },
      { vendor: "exa", name: "Exa", key: "exa…wxyz", keys: 1, ready: true, keyList: [{ ref: "rb", masked: "exa…wxyz" }] },
    ],
  });
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, status = 200) => r.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: settings() });
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/settings/search-api") {
      const b = JSON.parse(r.request().postData());
      posted.push(b);
      if (b.depth) depth = b.depth === "basic" ? "" : b.depth;
      return json(settings());
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) for (const width of [1100, 420]) {
    test(`${engine} ${lang} ${width}px: Tavily search depth picker switches modes and stays in bounds`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width, height: 1400 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const posted = [];
      await page.route("**/*", serve(lang, posted));
      await watchSettingsReads(page);
      await page.goto("http://magpie.test/?view=settings&tab=models");
      await settingsDrawn(page);

      const tavily = page.locator('#searchList .search-unit[data-vendor="tavily"] .search-api');
      const exa = page.locator('#searchList .search-unit[data-vendor="exa"] .search-api');
      await tavily.waitFor();
      assert.equal(await exa.locator("button.search-depth").count(), 0, "Exa has no depth picker");

      const btn = tavily.locator("button.search-depth");
      await reach(page, btn);
      assert.equal((await btn.innerText()).trim(), tr(lang, "Depth: {depth}", { depth: tr(lang, "Basic") }));
      assert.equal(await btn.evaluate((e) => e.classList.contains("set")), false);

      const pickMode = async (mode, labelKey) => {
        await reach(page, btn);
        const b = await btn.boundingBox();
        await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
        const menu = page.locator(".proto-menu.search-depth-menu");
        await menu.waitFor();
        assert.equal(await menu.locator(".pm-head").innerText(), tr(lang, "Search depth"));
        const mb = await menu.boundingBox();
        assert(mb.x >= -1 && mb.x + mb.width <= width + 1, `depth menu overflows viewport: ${JSON.stringify(mb)}`);
        const item = menu.locator(".pm-item", { has: page.locator(".pm-name", { hasText: new RegExp(`^${tr(lang, labelKey).replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}$`) }) });
        await item.click();
        const want = tr(lang, "Depth: {depth}", { depth: tr(lang, labelKey) });
        await page.waitForFunction((w) => document.querySelector('#searchList .search-unit[data-vendor="tavily"] button.search-depth')?.textContent?.trim() === w, want);
        assert.equal(await btn.evaluate((e) => e.classList.contains("set")), mode !== "basic");
      };

      await pickMode("auto", "Auto");
      await pickMode("ultra-fast", "Ultra-fast");
      await pickMode("basic", "Basic");
      assert.deepEqual(posted, [
        { vendor: "tavily", depth: "auto" },
        { vendor: "tavily", depth: "ultra-fast" },
        { vendor: "tavily", depth: "basic" },
      ]);
      assert(await page.evaluate(() => document.scrollingElement.scrollWidth <= innerWidth), "nothing wider than the window");
      assert.deepEqual(errors, []);
    });
  }
}
