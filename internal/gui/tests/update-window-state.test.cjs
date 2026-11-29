// #7667: an update clicked in one app window is busy in the other window.
// The two pages share only the fixture API, never button state or storage.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const { I18N } = strings();
const tr = (lang, key, values = {}) => ((lang === "en" ? key : I18N[lang][key]) || key).replace(/\{(\w+)\}/g, (_, key) => values[key]);
const base = { state: "ready", current: "0.1.4759", latest: "0.1.4760", url: "https://example.invalid/release" };

function fixture(lang, web = false) {
  let finish, entered;
  const held = new Promise((resolve) => { finish = resolve; });
  const started = new Promise((resolve) => { entered = resolve; });
  const ctl = { update: { ...base }, installs: [], finish, started, pages: 0 };
  const settings = { theme: "light", lang, guideHidden: true, version: base.current };
  ctl.serve = async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/") ctl.pages++;
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/update") return json({ ...ctl.update });
    if (url.pathname === "/api/update/install") {
      ctl.installs.push(req.postDataJSON() || {});
      ctl.update = { ...base, updating: true };
      entered();
      await held;
      if (ctl.noContent) return route.fulfill({ status: 204 });
      return json({ ...ctl.update });
    }
    if (url.pathname === "/api/update/notes") return json({ releases: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
  return ctl;
}

async function labelIs(page, text) {
  await page.waitForFunction((text) => {
    const pill = document.querySelector("#update");
    return pill && !pill.hidden && pill.querySelector("span").textContent.trim() === text;
  }, text);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const source of ["panel", "window"]) {
    test(`${engine} ${lang} ${source}: another window follows the shared update and recovers after failure`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const ctl = fixture(lang), errors = [];
      t.after(async () => { ctl.finish(); await browser.close(); });
      const open = async (mode) => {
        const page = await (await browser.newContext({ viewport: { width: mode === "panel" ? 420 : 1100, height: 720 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message) && !(engine === "webkit" && /due to access control checks/.test(e.message))) errors.push(e.message); });
        await page.route("**/*", ctl.serve);
        await page.goto(`http://magpie.test/?mode=${mode}`);
        return page;
      };
      const initiator = await open(source);
      const screenshot = async (page, step) => {
        if (!process.env.ARTIFACT_DIR || lang !== "zh" || source !== "panel") return;
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${step}.png`) });
      };
      await labelIs(initiator, tr(lang, "Update"));
      await initiator.locator("#update").click();
      if (source === "window") await initiator.locator("#modal .update-ask button.primary").click();
      await ctl.started;
      const observer = await open(source === "panel" ? "window" : "panel");
      await observer.waitForFunction(() => typeof updateLast !== "undefined" && updateLast?.updating === true);
      assert.equal(await observer.locator("#update span").textContent(), tr(lang, "Updating…"), "a newly opened window shows the update already running elsewhere");
      assert.equal(await observer.locator("#update").evaluate((e) => e.classList.contains("busy")), true, "the other window's update control is busy too");
      await screenshot(observer, "busy");
      const bounds = await observer.locator("#update").boundingBox();
      await observer.mouse.click(bounds.x + bounds.width / 2, bounds.y + bounds.height / 2);
      assert.equal(ctl.installs.length, 1, "the observer does not start another update");

      ctl.update = { ...base, error: "fixture install failed" };
      ctl.finish();
      await labelIs(observer, tr(lang, "Update failed"));
      await labelIs(initiator, tr(lang, "Update failed"));
      assert.equal(await observer.locator("#update").evaluate((e) => e.classList.contains("busy")), false, "a failed request does not leave another window stuck");
      await screenshot(observer, "failed");

      // A found version's install handler returns while its clicked download runs
      // There is no restart wait here, unlike a restart's newer-version download
      ctl.update = { ...base, state: "checking", updating: true };
      await observer.reload();
      await labelIs(observer, tr(lang, "Checking for updates…"));
      ctl.update = { ...base, state: "downloading", updating: true, done: 25, total: 100 };
      await labelIs(observer, tr(lang, "Downloading… {p}%", { p: 25 }));
      assert.equal(await observer.locator("#update").evaluate((e) => e.classList.contains("busy")), true);
      await screenshot(observer, "downloading");
      ctl.update = { ...base, state: "error", retry: true, error: "fixture download failed" };
      await labelIs(observer, tr(lang, "Update"));
      assert.equal(await observer.locator("#update").evaluate((e) => e.classList.contains("busy")), false);
      assert.equal(ctl.installs.length, 1, "following a download never starts or restarts it");

      // The request can finish while its global restart still waits on a download
      ctl.update = { ...base, state: "checking", waiting: true };
      await observer.reload();
      await labelIs(observer, tr(lang, "Checking for updates…"));
      ctl.update = { ...base, state: "downloading", waiting: true, done: 25, total: 100 };
      await labelIs(observer, tr(lang, "Downloading… {p}%", { p: 25 }));
      ctl.update = { ...base, waiting: true, busy: { requests: 1 } };
      await labelIs(observer, tr(lang, "Waiting to update"));
      await screenshot(observer, "waiting");
      ctl.update = { ...base }; // a cancellation in Settings must not restart it
      await labelIs(observer, tr(lang, "Update"));
      assert.equal(ctl.installs.length, 1, "following or cancelling a shared restart never sends an install");

      // An ordinary automatic download still has no manual-update pill
      ctl.update = { ...base, state: "downloading", done: 25, total: 100 };
      await observer.reload();
      await observer.waitForFunction(() => typeof updateLast !== "undefined" && updateLast?.state === "downloading");
      assert.equal(await observer.locator("#update").isHidden(), true);
      assert.deepEqual(errors, []);
    });
  }
  test(`${engine}: a browser update reloads into the new version`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const ctl = fixture("en", true), errors = [];
    ctl.noContent = true;
    t.after(async () => { ctl.finish(); await browser.close(); });
    const page = await (await browser.newContext({ viewport: { width: 1100, height: 720 }, reducedMotion: "reduce" })).newPage();
    page.setDefaultTimeout(8000);
    page.setDefaultNavigationTimeout(60000);
    page.on("pageerror", (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message) && !(engine === "webkit" && /due to access control checks/.test(e.message))) errors.push(e.message); });
    await page.route("**/*", ctl.serve);
    await page.goto("http://magpie.test/?mode=panel");
    await labelIs(page, "Update");
    await page.evaluate(() => { window.beforeUpdate = true; });
    await page.locator("#update").click();
    await ctl.started;
    ctl.update = { state: "latest", current: base.latest, latest: base.latest };
    ctl.finish();
    await page.waitForFunction(() => !window.beforeUpdate && document.readyState === "complete");
    assert.equal(ctl.pages, 2, "the page reloads once into the new version");
    assert.deepEqual(errors, []);
  });
}
