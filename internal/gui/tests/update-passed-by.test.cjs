// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings → Version, a version downloaded while a newer one is out (Moer
// on Discord: each update was two). The row names the newer one and its
// Download update asks for a check, which a click lets take the newest.
// English and Chinese; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

const words = {
  en: { version: "Version", downloaded: "0.1.401 is downloaded", out: "0.1.402 is out", get: "Download update", restart: "Restart to update" },
  zh: { version: "版本", downloaded: "0.1.401 已下载", out: "0.1.402 已发布", get: "下载更新", restart: "重启以更新" },
};

function settingsPayload(lang) {
  return {
    theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd",
    dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
    codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "", workbuddyCheckin: false, noStats: false,
    trayUsage: "", trayUsageEvery: 3, vision: "", imageGen: "",
    version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", login: false,
    visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
  };
}

// ctl.update is what a finished check reports. While a check is held, a read
// still says checking, which is what a second click used to draw.
function server(lang, ctl) {
  const postWait = [], getWait = [];
  ctl.releasePosts = () => { for (const go of postWait.splice(0)) go(); };
  ctl.releaseGets = () => { for (const go of getWait.splice(0)) go(); };
  const cur = settingsPayload(lang);
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" }, fx: cur.fx });
    if (url.pathname === "/api/settings") return json(cur);
    if (url.pathname === "/api/update/check") {
      ctl.posts++;
      ctl.inflight++;
      if (ctl.holdPost) await new Promise((go) => postWait.push(go));
      ctl.inflight--;
      return json({ ...ctl.update });
    }
    if (url.pathname === "/api/update") {
      ctl.gets++;
      if (url.searchParams.get("fresh") === "1") ctl.freshGets++;
      const body = ctl.inflight ? { state: "checking", current: ctl.update.current || "0.1.400" } : { ...ctl.update };
      if (ctl.holdGets) await new Promise((go) => getWait.push(go));
      return json(body);
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

function fresh(over) {
  return { update: { state: "latest", current: "0.1.400" }, posts: 0, gets: 0, freshGets: 0, inflight: 0, holdPost: false, holdGets: false, ...over };
}


for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a downloaded version says a newer one is out", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const open = async (lang, ctl) => {
      const errors = [];
      const page = await (await browser.newContext({ viewport: { width: 900, height: 600 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) errors.push(e.message); });
      await page.route("**/*", server(lang, ctl));
      await watchSettingsReads(page);
      await page.goto("http://magpie.test/?view=settings&tab=about");
      await settingsDrawn(page);
      return { page, errors };
    };
    const rowOf = (page, name) => page.locator("#about .row.pref", { has: page.locator(".name", { hasText: name }) }).first();

    for (const lang of ["en", "zh"]) {
      const w = words[lang];
      await t.test(lang + ": passed by, Download update checks for the newest", async () => {
        const ctl = fresh({ update: { state: "ready", current: "0.1.400", latest: "0.1.401", passedBy: "0.1.402" } });
        const { page, errors } = await open(lang, ctl);
        const row = rowOf(page, w.version);
        const get = row.locator("button", { hasText: w.get });
        await get.waitFor();
        assert.equal((await row.locator(".sub").textContent()).trim(), w.downloaded + " · " + w.out);
        assert.equal(await row.locator("button", { hasText: w.restart }).count(), 1, "Restart to update stays");
        ctl.update = { state: "downloading", current: "0.1.400", latest: "0.1.402" };
        await get.click();
        for (let i = 0; i < 50 && ctl.posts === 0; i++) await page.waitForTimeout(20);
        assert.equal(ctl.posts, 1, "the click asks for a check");
        assert.deepEqual(errors, []);
      });
      await t.test(lang + ": the newest downloaded, no Download update", async () => {
        const ctl = fresh({ update: { state: "ready", current: "0.1.400", latest: "0.1.401" } });
        const { page, errors } = await open(lang, ctl);
        const row = rowOf(page, w.version);
        await row.locator("button", { hasText: w.restart }).waitFor();
        assert.equal((await row.locator(".sub").textContent()).trim(), w.downloaded);
        assert.equal(await row.locator("button", { hasText: w.get }).count(), 0);
        assert.deepEqual(errors, []);
      });
    }
  });
}
