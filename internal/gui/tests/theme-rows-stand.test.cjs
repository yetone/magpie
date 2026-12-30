// Run with Node's test runner and Playwright on the module path; see README.md.
// A theme picked in Settings showed late: the save's answer drew every page
// of Settings again, some 1,600 elements, between the click and the frame its
// fade starts from. The picker and the page show the theme already, and no
// other row goes by it, so they stand as drawn. In both engines, API faked:
// - a theme saved leaves the rows the elements they were, and the picker on
//   it; picked back while the first save is out, the last pick is what is
//   saved and shown (the page was drawn with it, so it was not sent);
// - another row changed after it doesn't take the theme back;
// - an answer that says something else has changed too draws the rows again,
//   as does a save that fails.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

function serve(st, saves) {
  const settings = () => ({ lang: "en", searchVendors: [], searchAPIs: [], ...st });
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, status = 200) => r.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"en",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: settings() });
    if (url.pathname === "/api/settings") {
      if (r.request().method() === "POST") {
        const { theme, keepAwake } = JSON.parse(r.request().postData());
        // held until the test answers it: true fails it, an object is what
        // has changed besides
        const with_ = await new Promise((answer) => saves.push({ theme, answer }));
        if (with_ === true) return json({ error: "settings.json could not be written" }, 500);
        Object.assign(st, { theme, keepAwake }, with_);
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
  test(`${engine}: a theme picked leaves Settings' rows as drawn`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 1000, height: 760 } })).newPage();
    page.setDefaultTimeout(10000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const st = { theme: "light", keepAwake: false }, saves = [];
    await page.route("**/*", serve(st, saves));
    // Each Settings draw asks again for Browser access. Its reply
    // replaces that switch independently of the theme save below.
    await watchSettingsReads(page, ["/api/web-page"]);
    await page.goto("http://magpie.test/?view=settings&tab=general");
    await settingsDrawn(page);
    const pick = (id, of = "#themeSegs") => page.locator(`${of} .opt[data-seg="${id}"]`).click();
    const shows = async (theme, why) => {
      await page.waitForFunction((t) => document.documentElement.dataset.theme === t, theme, { timeout: 2000 }).catch(() => {});
      assert.deepEqual(await page.evaluate(() => [document.documentElement.dataset.theme, document.querySelector("#themeSegs .opt.on").dataset.seg]), [theme, theme], why);
    };
    const save = async (n) => { while (saves.length < n) await new Promise((ok) => setTimeout(ok, 20)); return saves[n - 1]; };
    const saved = () => page.waitForFunction(() => !prefsBusy);
    // the rows drawn, marked: how many of the marks are still in the page
    const mark = () => page.evaluate(() => { globalThis.marked = [...document.querySelectorAll("#view-settings .segs")]; });
    const stand = () => page.evaluate(() => { const n = marked.filter((x) => x.isConnected).length; return n === marked.length ? "all" : n + " of " + marked.length; });

    await mark();
    await pick("dark");
    (await save(1)).answer();
    await saved();
    await shows("dark");
    assert.equal(await stand(), "all", "the rows were drawn again for a theme");

    // back and forth before the first save has answered
    await pick("light");
    await pick("dark");
    (await save(2)).answer();
    (await save(3)).answer();
    await saved();
    assert.deepEqual(saves.map((s) => s.theme), ["dark", "light", "dark"], "the last pick wasn't sent");
    await shows("dark");
    await pick("light");
    (await save(4)).answer();
    await saved();
    await shows("light", "picked back to what the page was drawn with");
    await pick("dark");
    (await save(5)).answer();
    await saved();
    assert.equal(await stand(), "all");

    // another row keeps the theme, and draws the rows
    await pick("on", "#keepAwakeSegs");
    assert.equal((await save(6)).theme, "dark", "another row took the theme back");
    saves[5].answer();
    await saved();
    await shows("dark");
    assert.notEqual(await stand(), "all");

    // changed elsewhere meanwhile
    await mark();
    await pick("light");
    (await save(7)).answer({ keepAwake: false });
    await saved();
    await shows("light");
    assert.equal(await page.locator("#keepAwakeSegs .opt.on").getAttribute("data-seg"), "off", "what changed besides isn't shown");

    // a save that fails
    await pick("dark");
    (await save(8)).answer(true);
    await saved();
    await shows("light", "a save that failed left its theme");
    assert.deepEqual(errors, []);
  });
}
