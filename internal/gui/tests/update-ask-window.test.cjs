// Run with Node's test runner and Playwright on the module path; see README.md.
// Kelen_Yc on X: on Before updating (Settings' When to show what's new)
// the panel's Update restarted without showing what changed: the panel
// skipped the question, having no room for it. Now on Before updating,
// and with nothing chosen, the panel's Update asks the app to bring the
// window up on the question (POST /api/window/askupdate) and restarts
// nothing itself (a found version is downloaded first, as the window's
// pill does); After updating and Off restart (or download, then restart)
// as before, and so does a panel whose app can't open the window. The
// window opened on the question (/?ask=update, or window.askUpdate() in
// one already open, which the tray's Restart to Update uses too) makes
// the pill's click there: what changed, with Later and Restart to update,
// for an update downloaded, and for one only found once it is in. Every
// language, both engines; no backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const { I18N } = strings();
const tr = (lang, key, values = {}) => ((lang === "en" ? key : I18N[lang][key]) || key).replace(/\{(\w+)\}/g, (_, k) => values[k]);
const out = { current: "0.1.600", latest: "0.1.605", notes: "- Five: asked in the window", url: "https://example.invalid/r", size: 52400000 };

// ctl.update: what /api/update says; an install of a found one downloads
// it, and the next read finds it in; one of a ready one restarts.
// ctl.canAsk: the app can bring its window up (the panel's ask answers asked)
function serve(lang, ctl) {
  const settings = () => ({
    theme: "light", lang, tray: "panel", currency: "usd", guideHidden: true, redactWords: [], trayUsageEvery: 3,
    version: out.current, dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
    ...ctl.prefs,
  });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: settings(), fx: settings().fx });
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/update") {
      if (ctl.update.state === "downloading") ctl.update = { ...out, state: "ready" };
      return json({ ...ctl.update });
    }
    if (url.pathname === "/api/update/notes") return json({ latest: out.latest, releases: [{ version: "0.1.605", notes: "- Five: asked in the window" }, { version: "0.1.601", notes: "- One: a fix" }] });
    if (url.pathname === "/api/window/askupdate") {
      ctl.asks++;
      return ctl.canAsk ? json({ asked: true }) : route.fulfill({ status: 204 });
    }
    if (url.pathname === "/api/update/install") {
      ctl.installs.push(ctl.update.state);
      if (ctl.update.state === "ready") return route.fulfill({ status: 204 });
      ctl.update = { ...out, state: "downloading", done: 1000000, total: out.size };
      return json({ ...ctl.update });
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const pillSays = (page, text) => page.waitForFunction((text) => {
  const pill = document.querySelector("#update");
  return pill && !pill.hidden && pill.querySelector("span").textContent.trim() === text;
}, text);
const installed = async (page, ctl, n) => { for (let i = 0; i < 100 && ctl.installs.length < n; i++) await page.waitForTimeout(50); };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: on Before updating the panel's and the tray's Update ask in the window`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const open = async (ctl, url, width) => {
        const errors = [];
        const page = await (await browser.newContext({ viewport: { width, height: 720 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        recordNavigationErrors(page, engine, errors, (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) errors.push(e.message); });
        await page.route("**/*", serve(lang, ctl));
        await page.goto("http://magpie.test/" + url);
        return { page, errors };
      };

      // the panel: Before updating (and nothing chosen) asks the window
      for (const [choice, prefs] of [["before", { whatsNew: "before" }], ["unset", {}], ["after", { whatsNew: "after" }], ["off", { whatsNew: "off" }]]) {
        for (const state of ["ready", "found"]) for (const canAsk of [true, false]) {
          if (!canAsk && choice !== "before") continue;
          await t.test(`panel, ${choice}, ${state}${canAsk ? "" : ", no window to open"}`, async () => {
            const ctl = { prefs, update: { ...out, state }, installs: [], asks: 0, canAsk };
            const { page, errors } = await open(ctl, "?mode=panel", 420);
            await pillSays(page, tr(lang, "Update"));
            await page.locator("#update").click();
            const asks = (choice === "before" || choice === "unset");
            if (asks && canAsk) {
              for (let i = 0; i < 100 && !ctl.asks; i++) await page.waitForTimeout(50);
              await page.waitForTimeout(300);
              assert.equal(ctl.asks, 1, "the window was asked to show what changed");
              assert.deepEqual(ctl.installs, state === "found" ? ["found"] : [], "the panel restarted nothing itself");
              assert.equal(await page.locator("#modal .update-ask").count(), 0, "no question in the panel");
              await pillSays(page, tr(lang, "Update"));
            } else {
              await installed(page, ctl, state === "found" ? 2 : 1);
              assert.deepEqual(ctl.installs, state === "found" ? ["found", "ready"] : ["ready"], "restarted as before");
              assert.equal(ctl.asks, asks ? 1 : 0, "the window asked only on Before updating");
            }
            assert.deepEqual(errors, []);
            await page.context().close();
          });
        }
      }

      // the window, opened on the question or asked while open
      for (const width of [1100, 420]) for (const how of ["opened", "open"]) for (const state of ["ready", "found"]) {
        await t.test(`window ${width}px, ${how}, ${state}`, async () => {
          const ctl = { prefs: { whatsNew: "before" }, update: { ...out, state }, installs: [], asks: 0, canAsk: true };
          const { page, errors } = await open(ctl, how === "opened" ? "?ask=update" : "", width);
          await pillSays(page, tr(lang, "Update"));
          if (how === "open") await page.evaluate(() => window.askUpdate());
          const ask = page.locator("#modal .update-ask");
          await ask.waitFor();
          assert.equal(await ask.locator(".ehead b").textContent(), tr(lang, "Update to {v}", { v: "v0.1.605" }));
          assert.match(await ask.locator(".wn-list").textContent(), /Five: asked in the window/);
          assert.deepEqual(ctl.installs, state === "found" ? ["found"] : [], "no restart before the question is answered");
          if (how === "opened") assert.equal(new URL(page.url()).searchParams.get("ask"), null, "a reload doesn't ask again");
          const box = await ask.boundingBox();
          assert.ok(box.x >= 0 && box.x + box.width <= width + 0.5, `the ask ${box.x}+${box.width} past ${width}`);
          if (process.env.ARTIFACT_DIR && lang === "zh" && how === "opened" && state === "found") {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-window-ask.png`) });
          }
          await ask.locator(".bar button", { hasText: new RegExp("^" + tr(lang, "Later") + "$") }).click();
          await page.locator("#modal").waitFor({ state: "hidden" });
          await page.waitForTimeout(300);
          assert.deepEqual(ctl.installs, state === "found" ? ["found"] : [], "Later sends nothing");

          await page.evaluate(() => window.askUpdate());
          await ask.waitFor();
          await ask.locator("button.primary").click();
          await installed(page, ctl, state === "found" ? 2 : 1);
          assert.deepEqual(ctl.installs, state === "found" ? ["found", "ready"] : ["ready"], "Restart to update restarts");
          await page.locator("#modal").waitFor({ state: "hidden" });
          assert.deepEqual(errors, []);
          await page.context().close();
        });
      }
    });
  }
}
