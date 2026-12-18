// Run with Node's test runner and Playwright on the module path; see README.md.
// 噜噜噜~ on Discord: with Download updates automatically off, a newer
// version is only found, and the header's Update pill downloads it on a
// click and restarts once it is in. On Before updating (Settings' When to
// show what's new) the notes now come first, before anything is
// downloaded, and name the newest the notes' answer says (they ask the
// feed again): downloaded first and asked after, a Later left that version
// to put in while newer ones came out. Later downloads nothing and leaves
// the pill as Update, whose next click asks again; Restart to update
// downloads it and restarts once it is in, with no second ask. After
// updating and Off download and restart at once, and the tray's panel
// with no window to ask in too. A restart asked already that finds a
// newer version and downloads it first isn't asked twice. Every language,
// Chromium and WebKit, 900 and 420 wide; the API is faked. MAGPIE_ASSETS
// runs it on other assets, BROWSER, LANGS and WIDTHS narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS ? path.resolve(process.env.MAGPIE_ASSETS) : path.resolve(__dirname, "../assets");
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"];
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [900, 420];

// ctl.state: what /api/update says; a click's download (install on found)
// is in on the read after next. ctl.newer: the restart's install finds a
// newer version and downloads it first (what update/install answers then).
// ctl.found: the version /api/update names while found, older than the
// one the notes' answer names (the feed asked again).
function serve(lang, ctl) {
  const out = { current: "0.1.6541", latest: "0.1.6603", notes: "- Six six oh three." };
  const settings = () => ({
    theme: "light", lang, tray: "panel", currency: "usd", redactWords: [], trayUsageEvery: 3,
    version: "0.1.6541", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
    noAutoDownload: true, updateEvery: 30, updateChannel: "beta",
    ...(ctl.whatsNew ? { whatsNew: ctl.whatsNew } : {}),
  });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: settings(), fx: settings().fx });
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/update") {
      if (ctl.state === "downloading" && ++ctl.reads > 1) ctl.state = "ready";
      return json({ ...out, state: ctl.state, ...(ctl.state === "found" ? { size: 52400000, latest: ctl.found || out.latest } : {}), ...(ctl.state === "downloading" ? { done: 1e6, total: 52400000 } : {}) });
    }
    if (url.pathname === "/api/update/notes") ctl.notes = (ctl.notes || 0) + 1;
    if (url.pathname === "/api/update/notes") return json({ latest: "0.1.6603", releases: [{ version: "0.1.6603", notes: "- Six six oh three." }, { version: "0.1.6602", notes: "- Six six oh two." }] });
    if (url.pathname === "/api/update/install") {
      if (ctl.state === "found") {
        ctl.downloads++;
        ctl.state = "downloading", ctl.reads = 0;
        return json({ ...out, state: "downloading", done: 0, total: 52400000 });
      }
      if (ctl.state === "ready" && ctl.newer) {
        ctl.newer = false, ctl.restarts++;
        ctl.state = "downloading", ctl.reads = 0;
        return json({ ...out, state: "downloading", done: 0, total: 52400000 });
      }
      ctl.restarts++;
      return route.fulfill({ status: 204 }); // it restarted
    }
    if (url.pathname === "/api/whatsnew") return json({ show: false, current: "0.1.6541", releases: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const scrolls = (page) => page.evaluate(() => [window.scrollY, document.scrollingElement.scrollTop, ...[...document.querySelectorAll(".view")].map((v) => v.scrollTop)].join(","));
const until = async (page, ok, what) => {
  for (let i = 0; i < 200 && !ok(); i++) await page.waitForTimeout(25);
  assert(ok(), what);
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of langs) for (const width of widths) {
    test(`${engine} ${lang} ${width}px: a found update's click asks before its download on Before updating`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const open = async (ctl, mode = "") => {
        const page = await (await browser.newContext({ viewport: { width, height: 640 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) errors.push(e.message); });
        await page.route("**/*", serve(lang, ctl));
        await page.goto("http://magpie.test/?view=agents" + (mode && "&mode=" + mode));
        const pill = page.locator("#update");
        await pill.waitFor({ state: "visible" });
        const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
        await page.waitForFunction((s) => document.querySelector("#update span").textContent.trim() === s, await tr("Update"));
        return { page, pill, errors, tr };
      };
      const ask = (page) => page.locator("#modal .update-ask");
      // the pill on found: the click downloads, the download comes in
      const download = async (page, pill, ctl) => {
        const before = await scrolls(page);
        await pill.click();
        await until(page, () => ctl.downloads === 1, "the click didn't ask for the download");
        await until(page, () => ctl.state === "ready", "the download never came in");
        assert.equal(await scrolls(page), before, "the click must not scroll the page");
      };

      // Before updating (never chosen, and chosen): the click asks first,
      // about the newest, and downloads nothing until it is answered
      for (const whatsNew of ["", "before"]) {
        const ctl = { state: "found", found: "0.1.6600", reads: 0, downloads: 0, restarts: 0, whatsNew };
        const { page, pill, errors, tr } = await open(ctl);
        const before = await scrolls(page);
        await pill.click();
        await ask(page).waitFor();
        assert.equal(await scrolls(page), before, "the click must not scroll the page");
        assert.equal((await ask(page).locator(".ehead b").textContent()).trim(), await tr("Update to {v}", { v: "v0.1.6603" }));
        await page.waitForFunction(() => document.querySelectorAll("#modal .update-ask .wn-merged li").length === 2);
        assert.equal(ctl.notes, 1, "the ask didn't ask the feed for the newest");
        assert.equal(ctl.downloads, 0, "downloaded before the ask was answered");
        assert.equal(ctl.restarts, 0, "restarted before the ask was answered");
        // Later: nothing downloads or restarts, the pill says Update, its
        // click asks again
        await ask(page).getByRole("button", { name: await tr("Later"), exact: true }).click();
        await page.locator("#modal").waitFor({ state: "hidden" });
        await page.waitForTimeout(300);
        assert.equal(ctl.downloads, 0, "Later downloaded");
        assert.equal(ctl.restarts, 0, "Later restarted");
        assert.equal((await pill.locator("span").textContent()).trim(), await tr("Update"));
        assert.equal(await pill.evaluate((e) => e.classList.contains("busy")), false, "the pill stays busy");
        await pill.click();
        await ask(page).waitFor();
        assert.equal(ctl.notes, 2, "the second ask didn't ask the feed again");
        assert.equal(ctl.downloads + ctl.restarts, 0);
        // Restart to update: the download, then the restart once it is in
        await ask(page).locator(".bar button.primary").click();
        await page.locator("#modal").waitFor({ state: "hidden" });
        await until(page, () => ctl.downloads === 1, "the ask's Restart to update didn't download");
        await until(page, () => ctl.restarts === 1, "the download's end didn't restart");
        await page.waitForTimeout(300);
        assert.equal(await ask(page).count(), 0, "asked again once it was in");
        assert.equal(ctl.restarts, 1, "restarted twice");
        assert.equal(ctl.downloads, 1);
        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert(over <= 0, `the page scrolls sideways by ${over}px`);
        assert.deepEqual(errors, []);
        await page.context().close();
      }

      // After updating and Off: the download's end restarts at once
      for (const whatsNew of ["after", "off"]) {
        const ctl = { state: "found", reads: 0, downloads: 0, restarts: 0, whatsNew };
        const { page, pill, errors } = await open(ctl);
        await download(page, pill, ctl);
        await until(page, () => ctl.restarts === 1, whatsNew + ": didn't restart once it was in");
        assert.equal(await ask(page).count(), 0, whatsNew + ": asked first");
        assert.deepEqual(errors, []);
        await page.context().close();
      }

      // the tray's panel, with no window to ask in, downloads and restarts
      {
        const ctl = { state: "found", reads: 0, downloads: 0, restarts: 0, whatsNew: "before" };
        const { page, pill, errors } = await open(ctl, "panel");
        await download(page, pill, ctl);
        await until(page, () => ctl.restarts === 1, "the panel didn't restart once it was in");
        assert.equal(await ask(page).count(), 0, "the panel asked");
        assert.deepEqual(errors, []);
        await page.context().close();
      }

      // asked once: a restart asked for that finds a newer version, and
      // downloads it first, restarts when it is in without a second ask
      {
        const ctl = { state: "ready", reads: 0, downloads: 0, restarts: 0, whatsNew: "before", newer: true };
        const { page, pill, errors } = await open(ctl);
        await pill.click();
        await ask(page).waitFor();
        await ask(page).locator(".bar button.primary").click();
        await page.locator("#modal").waitFor({ state: "hidden" });
        await until(page, () => ctl.restarts === 2, "the newer version's restart didn't follow");
        assert.equal(await ask(page).count(), 0, "asked twice");
        assert.deepEqual(errors, []);
        await page.context().close();
      }
    });
  }
}
