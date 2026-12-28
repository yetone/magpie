// Run with Node's test runner and Playwright on the module path; see README.md.
// Freedom on Discord (#11126): the Plugins › Installed banner for a plugin
// unused for 30+ days offered only Disable and Remove, so a plugin kept on
// purpose was brought up on every visit. Keep sends it to batch-keep, the
// banner goes and the plugin stays installed and on; with several, Keep
// asks which first and says nothing about what is lost, since nothing is.
// Keep sits apart from Remove, so a slip doesn't land on it. Every
// language, Chromium and WebKit, narrow and wide; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const { I18N } = require("./strings.cjs").strings();
const tr = (lang, s) => (lang === "en" ? s : I18N[lang][s]) || s;

const MSMOLI = "magpie-plugin-msmoli@latest";
const STALE = "@magpie-community/opencode-stale-auth@latest";
const plugins = (many) => [
  { spec: MSMOLI, ownName: "ModelScope", version: "0.2.0", providers: ["msmoli"], moved: [], named: true, idle: { reason: "unused", days: 32 } },
  ...(many ? [{ spec: STALE, ownName: "Stale Auth", version: "0.2.0", providers: ["Stale"], moved: ["cursor"], named: true, idle: { reason: "unused", days: 34 } }] : []),
  { spec: "@magpie-community/opencode-active-auth@latest", ownName: "Active Auth", version: "0.3.0", providers: ["Active"], moved: [], named: true },
];

function serve(lang, state, calls) {
  const list = () => ({ plugins: state.plugins, bun: true, bunVersion: "1.4.2", movable: [], leftovers: [], jsRoutings: [] });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"dark",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "dark" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true }, plugins: [] });
    if (url.pathname === "/api/plugins") return json(list());
    if (url.pathname === "/api/plugins/listings" || url.pathname === "/api/plugins/market") return json({ listings: [], state: list() });
    if (url.pathname.startsWith("/api/plugins/batch-")) {
      const { specs } = req.postDataJSON();
      calls.push([url.pathname.slice("/api/plugins/".length), specs]);
      // as pluginIdleOf: a kept plugin is no longer idle
      for (const p of state.plugins) if (specs.includes(p.spec)) delete p.idle;
      return json(list());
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

async function open(engine, lang, width, many, t) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(12000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], calls = [];
  const state = { plugins: plugins(many) };
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, state, calls));
  await page.addInitScript(() => { localStorage.setItem("magpie.pluginTab", "installed"); });
  await page.goto("http://magpie.test/?view=plugins");
  const view = page.locator("#view-plugins");
  await view.locator(".pm-idle").waitFor();
  return { page, view, bar: view.locator(".pm-idle"), errors, calls };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [1000, 420]) {
      test(`${engine} ${lang} ${width}px: Keep takes the one unused plugin out of the banner, installed and on`, async (t) => {
        const w = (s) => tr(lang, s);
        const { page, view, bar, errors, calls } = await open(engine, lang, width, false, t);
        const keep = bar.locator(".pm-idle-keep");
        assert.equal((await keep.textContent()).trim(), w("Keep"));
        // set apart from Disable and Remove: a wider gap before them than between them
        // read in one go: the banner is drawn anew as the page's other answers arrive
        const [k, off, rm] = await view.evaluate((v) => [".pm-idle-keep", ".pm-idle-off", ".pm-idle-rm"].map((s) => v.querySelector(`.pm-idle ${s}`).getBoundingClientRect().toJSON()));
        if (Math.abs(k.y - off.y) < 4) assert(off.x - (k.x + k.width) > rm.x - (off.x + off.width) + 6, `Keep isn't set apart: ${JSON.stringify({ k, off, rm })}`);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false, "banner overflows");
        await keep.click();
        await bar.waitFor({ state: "detached" });
        assert.deepEqual(calls, [["batch-keep", [MSMOLI]]]);
        const row = view.locator(".pm-row", { hasText: "ModelScope" });
        assert.equal(await row.count(), 1, "the kept plugin is gone from the list");
        assert.equal(await row.locator(".pm-idlechip").count(), 0);
        await page.waitForFunction((m) => document.getElementById("status").textContent.includes(m), w("1 plugin kept"));
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: with several unused, Keep asks which and loses nothing`, async (t) => {
        const w = (s) => tr(lang, s);
        const { bar, errors, calls } = await open(engine, lang, width, true, t);
        await bar.locator(".pm-idle-keep").click();
        const ask = bar.locator(".pm-idle-ask");
        await ask.waitFor();
        assert.equal(await ask.locator(".pm-idle-item").count(), 2);
        assert.equal(await ask.locator(".pm-idle-loses").count(), 0, "keeping said something is lost");
        const go = ask.locator(".pm-idle-foot .pm-act");
        assert.equal((await go.textContent()).trim(), w("Keep {n} plugins").replace("{n}", "2"));
        assert.equal(await go.evaluate((b) => b.classList.contains("danger")), false);
        await ask.locator(".pm-idle-item", { hasText: "Stale Auth" }).locator("input").uncheck();
        assert.equal((await go.textContent()).trim(), w("Keep 1 plugin"));
        await go.click();
        assert.deepEqual(calls.at(-1), ["batch-keep", [MSMOLI]]);
        // the other is still brought up, alone now
        await bar.locator(".grow", { hasText: "Stale Auth" }).waitFor();
        assert.equal(calls.length, 1);
        assert.deepEqual(errors, []);
      });
    }
  }
}
