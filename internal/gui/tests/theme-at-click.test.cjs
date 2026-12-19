// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord: switching between dark and light in Settings held the
// window for 2 to 3 seconds. The page waited for the save's reply, the
// whole settings state, which with many providers took that long to build.
// In both engines, with the API faked and the save held until the test lets
// it answer:
// - the theme picked is on the page before the save answers: in the
//   click's own task where it changes at once, else in the view
//   transition's first frame (theme-fade);
// - a state read while the save is out (from before it) doesn't put the
//   old theme back, nor does the save's answer;
// - a save that fails puts the theme it had back, on the page and in the
//   picker.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

function serve(st, saves) {
  const settings = () => ({ lang: "en", theme: st.theme, searchVendors: [], searchAPIs: [] });
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, status = 200) => r.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"en",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: settings() });
    if (url.pathname === "/api/settings") {
      if (r.request().method() === "POST") {
        const b = JSON.parse(r.request().postData());
        // held until the test answers it
        const fail = await new Promise((answer) => saves.push({ theme: b.theme, answer }));
        if (fail) return json({ error: "settings.json could not be written" }, 500);
        st.theme = b.theme;
      }
      return json(settings());
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a theme picked shows at the click, before its save answers`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 1000, height: 760 } })).newPage();
    page.setDefaultTimeout(10000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const st = { theme: "light" }, saves = [];
    await page.route("**/*", serve(st, saves));
    await watchSettingsReads(page);
    await page.goto("http://magpie.test/?view=settings&tab=general");
    await settingsDrawn(page);
    const themeNow = () => page.evaluate(() => document.documentElement.dataset.theme || "system");
    const picked = () => page.locator("#themeSegs .opt.on").getAttribute("data-seg");
    const saveAsked = async (n) => { while (saves.length < n) await new Promise((ok) => setTimeout(ok, 20)); return saves[n - 1]; };
    assert.equal(await themeNow(), "light");

    // the click's own task paints it, or the fade it starts does in its
    // first frame
    const at = await page.evaluate(() => {
      const vts = [], start = document.startViewTransition?.bind(document);
      if (start) document.startViewTransition = (cb) => { const vt = start(cb); vts.push(vt); return vt; };
      document.querySelector('#themeSegs .opt[data-seg="dark"]').click();
      if (start) document.startViewTransition = start;
      const now = document.documentElement.dataset.theme;
      return vts.length ? vts[0].updateCallbackDone.then(() => document.documentElement.dataset.theme) : now;
    });
    assert.equal(at, "dark", "the theme waited for its save");
    const first = await saveAsked(1);
    assert.equal(first.theme, "dark");
    // a state read from before the save, while it is out
    await page.evaluate(() => load(true));
    assert.equal(await themeNow(), "dark", "a state read while the save was out put the old theme back");
    assert.equal(await picked(), "dark");
    first.answer(false);
    await page.waitForFunction(() => !prefsBusy);
    await settingsDrawn(page);
    assert.equal(await themeNow(), "dark");
    assert.equal(await picked(), "dark");

    // a save that fails puts back what was saved
    await page.locator('#themeSegs .opt[data-seg="light"]').click();
    await page.waitForFunction(() => document.documentElement.dataset.theme === "light");
    const second = await saveAsked(2);
    assert.equal(second.theme, "light");
    second.answer(true);
    await page.waitForFunction(() => !prefsBusy);
    // put back through the same fade, so in its first frame
    await page.waitForFunction(() => document.documentElement.dataset.theme === "dark", null, { timeout: 2000 }).catch(() => {});
    assert.equal(await themeNow(), "dark", "a save that failed left its theme on the page");
    assert.equal(await picked(), "dark", "a save that failed left its theme picked");
    assert.deepEqual(errors, []);
  });
}
