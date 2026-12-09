// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings' search offers only the Library tabs the Library shows
// (ManTouMT, #9384). A tab for agents none here takes (Hooks, Environment
// variables and Subagents with only Goose, remembered in
// magpie.libUntaken while the library loads) and one the reader hid in
// Library's Sections are not offered: their Open went to the Library and
// found no tab to open, leaving the reader where they were. A tab it
// shows is still found, and Open opens it. Every language, Chromium and
// WebKit, in the smallest window; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

function server(lang, hide) {
  const state = { agents: [{ id: "goose", name: "Goose", path: "/test/goose", fields: [] }], profiles: [], settings: { lang, theme: "light", textSize: 100 } };
  const boot = { lang, theme: "light", web: false, textSize: 100, pluginConfig: hide ? { library: { hide } } : {} };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify(boot)};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") return json({ theme: "light", lang, textSize: 100, version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425", proxyNow: "none", proxySource: "none", lanURLs: [], redactWords: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    // the library is still on its way: the tabs are the ones left out last time
    if (url.pathname === "/api/library") return new Promise(() => {});
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the Library's rows found
const libRows = (page) => page.evaluate(() => [...document.querySelectorAll('#setElse .find-page[data-page="library"] .find-row')].filter((r) => r.getClientRects().length)
  .map((r) => r.querySelector(".name").textContent));
const viewIs = (page, v) => page.waitForFunction((v) => !document.querySelector("#view-" + v).hidden, v);

const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Settings' search offers only the Library tabs the Library shows (#9384)", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const open = async (lang, { untaken = "", hide = "" } = {}) => {
      const context = await browser.newContext({ viewport: { width: 560, height: 420 }, reducedMotion: "reduce" });
      if (untaken) await context.addInitScript((u) => localStorage.setItem("magpie.libUntaken", u), untaken);
      const page = await context.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.errors = [];
      recordNavigationErrors(page, engine, page.errors, (e) => {
        if (/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) return;
        page.errors.push(e.message);
      });
      await page.route("**/*", server(lang, hide));
      await page.goto("http://magpie.test/?view=settings");
      await viewIs(page, "settings");
      return page;
    };
    const type = async (page, s) => {
      await page.locator("#setQ").fill(s);
      await page.waitForFunction(() => window.setFind && document.querySelector("#setElse"));
      await page.waitForTimeout(60);
    };

    // with nothing left out, Hooks is found (what the rest is measured against)
    await t.test("every tab shown", async () => {
      const page = await open("en");
      await type(page, "hooks");
      assert.deepEqual(await libRows(page), ["Hooks"]);
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    for (const lang of LANGS) {
      await t.test(lang, async () => {
        const page = await open(lang, { untaken: "hooks,env,subagents", hide: "memory" });
        const tr = (s) => page.evaluate((s) => t(s), s);
        // no agent here takes them
        for (const q of ["hooks", "environment variables", "subagents", await tr("Hooks")]) {
          await type(page, q);
          assert.deepEqual(await libRows(page), [], q);
        }
        // hidden in Library's Sections
        await type(page, "memory");
        assert(!(await libRows(page)).includes(await tr("Memory")), "Memory is hidden");
        // a tab it shows is found, and Open opens it
        await type(page, "skills");
        assert.deepEqual(await libRows(page), [await tr("Skills")]);
        await page.locator('#setElse .find-page[data-page="library"] .find-row button').click();
        await viewIs(page, "library");
        await page.waitForFunction(() => document.querySelector('#view-library .lib-tabs .opt[data-seg="skills"]')?.classList.contains("on"));
        assert.deepEqual(page.errors, []);
        await page.context().close();
      });
    }
  });
}
