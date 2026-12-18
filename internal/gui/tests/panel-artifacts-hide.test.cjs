// Run with Node's test runner and Playwright on the module path; see README.md.
// The tray panel's Artifacts tab, turned off by a user who would rather not
// have it (Phoen1xCode on Discord; plugins/library/panelart.js): shown by
// default, a right-click on the tab (or on its list's head) opens the
// app's own menu with Hide in panel, which saves panelArtHidden, takes the
// tab away, puts the panel on Agents and reads nothing more. A panel
// opened with it hidden never reads them, and shows the tab again once
// the settings say so. Settings › General has a row to bring it back only
// while it is hidden. APIs are mocked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { holdWrite } = require("./held-write.cjs");

const assets = path.resolve(__dirname, "../assets");
const arts = Array.from({ length: 3 }, (_, i) => ({
  id: "art" + i,
  title: "Page " + i,
  url: "http://127.0.0.1:3425/a/art" + i + "/",
  updated: new Date(Date.now() - (i + 1) * 3600e3).toISOString(),
  versions: [{ n: 1, url: "http://127.0.0.1:3425/a/art" + i + "@1/" }],
}));
const agents = [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }];

function serve(lang, w, seen) {
  const settings = () => ({ theme: "light", lang, tray: "panel", panelArtHidden: w.hidden || undefined });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents, profiles: [], settings: settings() });
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/settings/panel-art") {
      const body = req.postDataJSON();
      seen.posts.push(body);
      w.hidden = !!body.hidden;
      return json(settings());
    }
    if (url.pathname === "/api/artifacts") { seen.reads.push(url.search); return json({ artifacts: arts }); }
    if (url.pathname === "/api/window/fit") { seen.fits.push(Number(url.searchParams.get("h")) || 0); return route.fulfill({ status: 204 }); }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ days: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function open(browser, lang, w, query) {
  const seen = { reads: [], posts: [], fits: [] }, errors = [];
  const context = await browser.newContext({ viewport: { width: 340, height: 640 }, reducedMotion: "reduce" });
  await context.addInitScript(() => { try { localStorage.setItem("magpie.panelTab", "agents"); } catch {} });
  const page = await context.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, w, seen));
  await page.goto("http://magpie.test/" + query);
  const tr = (s) => page.evaluate((s) => t(s), s);
  return { page, seen, errors, tr };
}

const panel = async (browser, lang, w) => {
  const p = await open(browser, lang, w, "?mode=panel");
  await p.page.waitForFunction(() => typeof fit === "function" && document.querySelector("#agents .row.agent"));
  return p;
};
const tick = (page, ms = 50) => page.evaluate((ms) => new Promise((r) => setTimeout(r, ms)), ms);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: the tab's menu hides the panel's Artifacts tab`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(async () => { await browser.close(); });
      const w = {};
      const { page, seen, errors, tr } = await panel(browser, lang, w);
      await page.waitForFunction(() => document.querySelectorAll("#panelArt .pa-row").length === 3);
      const tab = page.locator('#ptabs [data-ptab="art"]');
      await tab.click();
      assert.equal(await page.locator("#panelArt").isVisible(), true);

      // a right-click on the tab: the app's menu, in the panel's language
      await tab.click({ button: "right" });
      const menu = page.locator(".pop.row-menu");
      await menu.waitFor();
      const name = await tr("Hide in panel");
      if (lang !== "en") assert.notEqual(name, "Hide in panel", "Hide in panel is said in " + lang);
      assert.deepEqual(await menu.locator(".rm-item .rm-name").allTextContents(), [name]);
      await menu.locator(".rm-item").click();

      // saved, the tab gone, the panel on Agents, and where it comes back
      // said
      for (let i = 0; i < 100 && !seen.posts.length; i++) await tick(page, 20);
      assert.deepEqual(seen.posts, [{ hidden: true }]);
      await page.waitForFunction(() => document.querySelector("#panelArt").hidden);
      assert.equal(await menu.count(), 0, "the menu closed");
      assert.equal(await page.locator("#panelArt").isVisible(), false);
      assert.equal(await tab.isVisible(), false, "the tab is gone");
      assert.equal(await page.locator("#panelArt .pa-row").count(), 0);
      assert.equal(await page.evaluate(() => [panelTab, document.body.dataset.ptab].join()), "agents,agents");
      assert.equal(await page.locator("#agents .row.agent").isVisible(), true);
      const said = await tr("Artifacts hidden; Settings › General brings them back");
      if (lang !== "en") assert.notEqual(said, "Artifacts hidden; Settings › General brings them back");
      assert.equal(await page.locator("#status").textContent(), said);

      // shown again, and the state read again: still hidden, nothing read
      await tick(page, 2100);
      await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
      await page.evaluate(() => load(true));
      await tick(page);
      assert.equal(await page.locator("#panelArt").isVisible(), false);
      assert.equal(await tab.isVisible(), false);
      assert.deepEqual(seen.reads, ["?recent=5"], "nothing read once hidden");
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: Settings › General brings the panel's artifacts back`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(async () => { await browser.close(); });
      // shown: no row
      const shown = await open(browser, lang, {}, "?view=settings&tab=general");
      await shown.page.locator("#guideBackRow").waitFor({ state: "attached" });
      await shown.page.waitForFunction(() => typeof window.panelArtBack === "function" && prefs);
      await tick(shown.page, 100);
      assert.equal(await shown.page.locator("#panelArtRow").isVisible(), false, "no row while they are shown");

      const w = { hidden: true };
      const { page, seen, errors, tr } = await open(browser, lang, w, "?view=settings&tab=general");
      const row = page.locator("#panelArtRow");
      await row.locator("button").waitFor();
      const label = await tr("Artifacts in the panel");
      if (lang !== "en") assert.notEqual(label, "Artifacts in the panel", "the row is named in " + lang);
      assert.equal(await row.locator(".name").textContent(), label);
      assert.equal(await row.locator("button").textContent(), await tr("Show"));
      // beside the tray's own options
      assert.equal(await page.evaluate(() => document.querySelector("#panelArtRow").previousElementSibling.id), "panelKeyRow");
      await row.locator("button").click();
      await row.waitFor({ state: "hidden" });
      assert.deepEqual(seen.posts, [{ hidden: false }]);
      assert.equal(w.hidden, false);
      const said = await tr("Artifacts are back in the panel");
      if (lang !== "en") assert.notEqual(said, "Artifacts are back in the panel");
      assert.equal(await page.locator("#status").textContent(), said);
      assert.deepEqual(shown.errors, []);
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: a panel opened with them hidden reads none until shown again`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(async () => { await browser.close(); });
    const w = { hidden: true };
    const { page, seen, errors } = await panel(browser, "en", w);
    await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
    await tick(page, 300);
    const tab = page.locator('#ptabs [data-ptab="art"]');
    assert.equal(await page.locator("#panelArt").isVisible(), false);
    assert.equal(await tab.isVisible(), false);
    assert.deepEqual(seen.reads, [], "nothing read while hidden");
    // brought back in the window: the panel's next state read shows the tab
    w.hidden = false;
    await page.evaluate(() => load(true));
    await page.waitForFunction(() => document.querySelectorAll("#panelArt .pa-row").length === 3);
    await tab.waitFor();
    await tab.click();
    assert.equal(await page.locator("#panelArt").isVisible(), true);
    assert.deepEqual(seen.reads, ["?recent=5"]);
    // the list's head has the same menu
    await page.locator("#panelArt .row-head").click({ button: "right", position: { x: 4, y: 4 } });
    const menu = page.locator(".pop.row-menu");
    await menu.waitFor();
    assert.deepEqual(await menu.locator(".rm-item .rm-name").allTextContents(), ["Hide in panel"]);
    await page.keyboard.press("Escape");
    assert.deepEqual(errors, []);
  });
}

// Hide in panel takes the tab away and says so at the click, the write
// still held (as the Routing panel's Hide, chen on Discord, 12-18); a
// write that fails brings the tab back and says why instead.
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const fails of [false, true]) {
    test(`${engine}: Hide in panel says so before its write answers${fails ? ", and a failed write brings the tab back" : ""}`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(async () => { await browser.close(); });
      const w = {};
      const { page, seen, errors, tr } = await panel(browser, "en", w);
      await page.waitForFunction(() => document.querySelectorAll("#panelArt .pa-row").length === 3);
      const tab = page.locator('#ptabs [data-ptab="art"]');
      const write = await holdWrite(page, "/api/settings/panel-art");
      await tab.click({ button: "right" });
      await page.locator(".pop.row-menu .rm-item").click();
      await write.asked();
      const said = await tr("Artifacts hidden; Settings › General brings them back");
      await page.waitForFunction((s) => document.querySelector("#status")?.textContent === s, said);
      assert.equal(await tab.isVisible(), false, "the tab gone at the click");
      assert.deepEqual(seen.posts, [], "the write still held");
      if (fails) {
        write.fail("disk full");
        await page.waitForFunction(() => document.querySelector("#status")?.textContent === "disk full");
        await tab.waitFor();
        assert.equal(w.hidden, undefined, "nothing saved");
      } else {
        write.go();
        for (let i = 0; i < 100 && !seen.posts.length; i++) await tick(page, 20);
        assert.deepEqual(seen.posts, [{ hidden: true }]);
        await tick(page, 100);
        assert.equal(await tab.isVisible(), false);
        assert.equal(await page.locator("#status").textContent(), said, "still said once written");
      }
      assert.deepEqual(errors, []);
    });
  }
}
