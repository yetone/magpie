// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin that gives a web search API and signs in to nothing was a
// provider on Plugins › Installed: a Provider chip, and "Signs in to nothing
// magpie can use" under its name, as if something were missing. Its row is
// a tools plugin's, as its card in Discover is: the Tools chip, beside its
// page's when it has one, no word of signing in, and Tools in the strip of
// kinds. One that signs in to a provider too keeps the Provider chip and
// says to what; one that gives nothing says that it signs in to nothing, as
// before. At 1100px and 420px, in every language, on Chromium and WebKit;
// `MAGPIE_ASSETS` points at older assets to see it fail, `BROWSER`, `LANGS`
// and `WIDTHS` narrow a run. The API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];

const W = {
  en: { tl: "Tools", pg: "Page", pv: "Provider", signsIn: "Signs in to Acme", nothing: "Signs in to nothing magpie can use" },
  zh: { tl: "工具", pg: "页面", pv: "供应商", signsIn: "可登录 Acme", nothing: "没有 magpie 能用的登录" },
  "zh-TW": {}, ja: {}, de: {}, ko: {},
};
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(W);

const INSTALLED = [
  { spec: "magpie-mojeek", ownName: "Mojeek", version: "1.0.0", providers: [], searches: ["Mojeek"], named: true },
  { spec: "magpie-mix", ownName: "Mix", version: "1.0.0", providers: [], searches: ["Mix"], named: true, page: { title: "Mix", reads: [] } },
  { spec: "opencode-acme-auth", ownName: "Acme plan", version: "1.0.0", providers: ["Acme"], searches: ["Acme search"], named: true },
  { spec: "opencode-nothing-auth", ownName: "Nothing", version: "1.0.0", providers: [], named: true },
];

function server(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.5.0", plugins: INSTALLED });
    if (url.pathname === "/api/plugin-pages" || url.pathname === "/api/plugin-panels") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a search plugin's row is a tools plugin's`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) for (const width of widths) await t.test(`${lang} ${width}px`, async () => {
      const context = await browser.newContext({ viewport: { width, height: 760 } });
      const page = await context.newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang));
      await page.goto("http://magpie.test/");
      await page.waitForFunction(() => typeof show === "function");
      await page.evaluate(() => { window.pluginTabTo?.("installed", true); return show("plugins"); });
      const row = (spec) => page.locator(`#view-plugins .pm-row[data-spec="${spec}"]`);
      await row("magpie-mix").waitFor();
      // the page's own words for a kind and for signing in, in its language
      const w = await page.evaluate(() => ({ tl: t("Tools"), pg: t("Page"), pv: t("Provider"), signsIn: t("Signs in to {names}", { names: "Acme" }), nothing: t("Signs in to nothing magpie can use"), all: t("All"), pvs: t("Subscriptions") }));
      for (const [k, v] of Object.entries(W[lang])) assert.equal(w[k], v, k);
      const chips = (spec) => row(spec).locator(".name .pm-chip.kind").allInnerTexts();
      const says = async (spec) => (await row(spec).locator(".who > .sub").first().innerText().catch(() => "")).trim();

      assert.deepEqual(await chips("magpie-mojeek"), [w.tl], "a search API alone");
      assert.equal(await row("magpie-mojeek").locator(".who > .sub").count(), 0, "and not a word of signing in");
      assert.deepEqual(await chips("magpie-mix"), [w.tl, w.pg], "with a page beside it");
      assert.doesNotMatch(await row("magpie-mix").innerText(), new RegExp(w.nothing));
      assert.deepEqual(await chips("opencode-acme-auth"), [w.tl, w.pv], "with a provider it signs in to");
      assert.equal(await says("opencode-acme-auth"), w.signsIn);
      assert.deepEqual(await chips("opencode-nothing-auth"), [w.pv], "one that gives nothing is as it was");
      assert.equal(await says("opencode-nothing-auth"), w.nothing);

      // the strip of kinds counts the two that only search as Tools
      const strip = await page.locator("#view-plugins .pm-listhead .pm-kinds .opt").evaluateAll((bs) => bs.map((b) => [b.firstChild.textContent, b.querySelector("em").textContent]));
      assert.deepEqual(strip, [[w.all, "4"], [w.pvs, "2"], [w.tl, "2"]]);
      assert.deepEqual(errors, []);
      await context.close();
    });
  });
}
