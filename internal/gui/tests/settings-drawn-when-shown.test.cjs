// Run with Node's test runner and Playwright on the module path; see README.md.
// Gateway shows a few of its own settings, and read all of them for that: the
// whole Settings page, about 1,600 elements, was drawn out of sight as
// Gateway was opened. A page that needs only what the settings say (loadPrefs)
// leaves the rows for Settings, which shows them at the click, from what was
// read, or for a sheet that borrows them (rowsStale). Chromium and WebKit, in
// English and Chinese; no backend, the API is faked.
// MAGPIE_ASSETS picks another assets folder (the old code, to see it red).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

function serve(lang, back) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data }).catch(() => {});
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") {
        const body = req.postDataJSON();
        back.saved.push(body);
        back.settings = { ...back.settings, ...body };
        return json(back.settings);
      }
      back.reads++;
      if (back.fail) return route.fulfill({ status: 500, body: "no answer" }).catch(() => {});
      const now = back.settings;
      if (back.hold) await back.hold;
      return json(now);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    return body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    const start = async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 1100, height: 800 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(10000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], back = { reads: 0, saved: [], settings: { lang, theme: "light", dir: "/fake/magpie", version: "0.1.0" } };
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, back));
      await page.goto("http://magpie.test/");
      await page.waitForLoadState("networkidle");
      // what a draw of Settings adds: the choices of a theme, the version
      const held = () => page.evaluate(() => ({
        all: document.querySelectorAll("#view-settings *").length,
        themes: document.querySelectorAll("#themeSegs button").length,
      }));
      const theme = () => page.evaluate(() => document.querySelector("#themeSegs button.on, #themeSegs [aria-pressed=true], #themeSegs [aria-checked=true]")?.textContent);
      const go = (view) => page.evaluate((v) => {
        (document.querySelector(`#nav button[data-view="${v}"]`) || document.querySelector("#prefs")).click();
        return document.querySelectorAll("#themeSegs button").length;
      }, view);
      return { page, back, errors, go, held, theme };
    };
    // Gateway opened, and the settings it reads in
    const gateway = async ({ page, back, go }) => {
      await go("gateway");
      await page.waitForFunction(() => prefs);
      await page.waitForLoadState("networkidle");
      assert.ok(back.reads > 0, "Gateway reads the settings");
    };

    test(`${engine} ${lang}: Settings isn't drawn under Gateway, and is there at the click`, async (t) => {
      const at = await start(t), { page, back, errors, go, held } = at;
      const before = await held();
      await gateway(at);
      assert.deepEqual(await held(), before, "Settings was drawn under Gateway");
      // from what was read: its own read isn't answered yet
      let let_go;
      back.hold = new Promise((done) => { let_go = done; });
      assert.ok(await go("settings") > 1, "the rows are there at the click");
      let_go();
      await page.waitForLoadState("networkidle");
      // the tabs out of sight come right after the one opened
      await page.waitForFunction((n) => document.querySelectorAll("#view-settings *").length > n, before.all + 300).catch(() => assert.fail("Settings isn't drawn whole"));
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: opened while Gateway's read is out, Settings is drawn from it though its own fails`, async (t) => {
      const at = await start(t), { page, back, errors, go } = at;
      let let_go;
      back.hold = new Promise((done) => { let_go = done; });
      await go("gateway");
      await page.waitForFunction(() => view === "gateway");
      for (const end = Date.now() + 10000; !back.reads && Date.now() < end;) await page.waitForTimeout(20);
      assert.equal(back.reads, 1);
      back.fail = true;
      await go("settings");
      let_go();
      await page.waitForFunction(() => document.querySelectorAll("#themeSegs button").length > 1);
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: two choices saved from Gateway are both kept`, async (t) => {
      const at = await start(t), { page, back, errors } = at;
      await gateway(at);
      // the second asked for before the first is answered: it sends its own
      // change, not the first's old value
      await page.evaluate(() => Promise.all([
        savePrefs({ ...prefsKeep(prefs), theme: "dark" }),
        savePrefs({ ...prefsKeep(prefs), reduceMotion: true }),
      ]));
      assert.equal(back.saved.length, 2);
      assert.equal(back.saved[1].reduceMotion, true);
      assert.equal(back.saved[1].theme, "dark", "the first choice was undone");
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: rows a sheet borrows are drawn, and once drawn kept up`, async (t) => {
      const at = await start(t), { page, back, errors, go, held, theme } = at;
      await gateway(at);
      assert.equal(await page.evaluate(() => rowsStale()), true, "a sheet that borrows the rows reads them");
      await page.evaluate(() => agentRowsIn(rowsStale()));
      assert.ok((await held()).themes > 1, "drawn for the sheet");
      assert.equal(await page.evaluate(() => rowsStale()), false);

      const was = await theme();
      assert.ok(was, "the theme in use is marked");
      back.settings = { ...back.settings, theme: "dark" };
      await page.evaluate(() => loadPrefs());
      assert.notEqual(await theme(), was, "the rows show the settings before");
      await go("agents");
      assert.deepEqual(errors, []);
    });
  }
}
