// Run with Node's test runner and Playwright on the module path; see README.md.
// A switch in Settings turned on and off again before the first save had
// answered stayed on: the second choice was what the page was drawn with, so
// it wasn't sent. With many providers a save takes seconds. In both engines,
// API faked, each save held:
// - a switch set and set back is saved and shown as set back;
// - of two set, the one set back goes back, the other stays;
// - a font chosen meanwhile takes neither back;
// - one whose save fails is shown as it was, and can be set again.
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
        const sent = JSON.parse(r.request().postData());
        // held until the test answers it: true fails it
        if (await new Promise((answer) => saves.push({ sent, answer }))) return json({ error: "settings.json could not be written" }, 500);
        Object.assign(st, sent);
      }
      return json(settings());
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas" || url.pathname === "/api/fonts") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a switch set back while its save is out goes back`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 1000, height: 760 } })).newPage();
    page.setDefaultTimeout(10000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const st = { theme: "light", keepAwake: false, quitNoAsk: false }, saves = [];
    await page.route("**/*", serve(st, saves));
    await watchSettingsReads(page);
    await page.goto("http://magpie.test/?view=settings&tab=general");
    await settingsDrawn(page);
    const awake = "#keepAwakeSegs", asks = "#quitAskSegs";
    const pick = (id, of) => page.locator(`${of} .opt[data-seg="${id}"]`).click();
    const shows = async (want, why) => assert.deepEqual(await page.evaluate((ids) => ids.map((id) => document.querySelector(id + " .opt.on").dataset.seg), [awake, asks]), want, why);
    // the next n saves answered, one after another, and what each sent
    let done = 0;
    const answer = async (n, fail) => {
      const sent = [];
      for (; n; n--) {
        for (const end = Date.now() + 10000; saves.length <= done; ) {
          assert.ok(Date.now() < end, "a save that never came");
          await new Promise((ok) => setTimeout(ok, 20));
        }
        saves[done].answer(fail);
        sent.push(saves[done++].sent);
      }
      await page.waitForFunction(() => !prefsBusy);
      return sent;
    };
    await shows(["off", "on"]);

    await pick("on", awake);
    await pick("off", awake);
    assert.deepEqual((await answer(2)).map((s) => s.keepAwake), [true, false], "set back, it wasn't sent");
    await shows(["off", "on"]);

    await pick("on", awake);
    await pick("off", asks);
    await pick("off", awake);
    assert.deepEqual((await answer(3)).map((s) => [s.keepAwake, s.quitNoAsk]), [[true, false], [true, true], [false, true]]);
    await shows(["off", "off"]);

    await pick("on", awake);
    await page.evaluate(() => { chooseFont("fallbackFont", "Georgia"); });
    assert.deepEqual((await answer(2)).map((s) => [s.keepAwake, s.fallbackFont || ""]), [[true, ""], [true, "Georgia"]], "a font took the switch back");
    await shows(["on", "off"]);

    await pick("off", awake);
    await answer(1, true);
    await shows(["on", "off"], "a save that failed left its choice");
    await pick("off", awake);
    assert.equal((await answer(1))[0].keepAwake, false);
    await shows(["off", "off"]);
    assert.deepEqual(errors, []);
  });
}
