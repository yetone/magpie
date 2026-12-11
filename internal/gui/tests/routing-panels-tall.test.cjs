// Run with Node's test runner and Playwright on the module path; see README.md.
// KaCli on Discord: the Routing page's two lists under the stage were low,
// and an account to try again was hard to find. Side by side, the requests
// and the accounts beside them go on down to the window's foot, the stage
// in sight above once the page's title is scrolled away, so a taller
// window shows more of each; the two
// still end on one line. Under each other (a narrower page) the requests
// keep to 420px, so the accounts still come into sight below them. Every
// language, Chromium and WebKit; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const now = new Date();
const at = (i) => new Date(now.getTime() - (i + 1) * 60e3).toISOString();
const renew = new Date(now.getTime() + 3 * 864e5).toISOString();
const ds = { id: "deepseek", provider: "deepseek", name: "DeepSeek", kind: "provider", model: "deepseek-flash", icon: "deepseek-color", routing: "smart" };
const accts = [..."abcdefghijkl"].map((c) => ({ id: "codex:" + c, provider: "codex", name: "Codex", who: c + "@example.com", plan: "plus", kind: "account", model: "gpt-5.6-terra", known: true, used: 9, renews: [renew], icon: "codex-color", routing: "smart" }));
const routes = Array.from({ length: 60 }, (_, i) => {
  const w = i % 3 ? accts[i % accts.length] : ds, model = w === ds ? "deepseek/deepseek-flash" : "codex/gpt-5.6-terra";
  return {
    id: 200 - i, seq: 200 - i, time: at(i), agent: i % 2 ? "codex" : "curl", model, provider: w.provider,
    order: w === ds ? [ds] : accts, done: true, status: 200, ms: 5000 + i * 90, tokens: 90000 + i * 70,
    tries: [{ id: w.id, model: w.model, start: at(i), done: true, status: 200, ms: 5000 }],
  };
});
function serve(lang) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/t", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  const assets = path.resolve(__dirname, "../assets");
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: now.toISOString(), seq: 200, totals: { requests: routes.length, rerouted: 0, errors: 0 }, routes });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the lists under the stage go on down to the window's foot", { timeout: 300000 }, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(lang, async () => {
        const page = await browser.newPage({ viewport: { width: 1440, height: 1400 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=routing");
        await page.locator(".rt-act").first().waitFor();
        const box = (s) => page.locator(s).first().evaluate((e) => { const b = e.getBoundingClientRect(); return { top: b.top, bottom: b.bottom, height: b.height, scroll: e.scrollHeight > e.clientHeight + 1 }; });
        const settled = (want) => page.waitForFunction((want) => {
          const r = document.querySelector(".rt-reqs"), v = document.querySelector("#view-routing");
          return document.querySelector("#rtMore").classList.contains("min1150") === want && r.getBoundingClientRect().height > 0 && v.scrollTop === 0;
        }, want);

        for (const height of [1400, 1100]) {
          await page.setViewportSize({ width: 1440, height });
          await settled(true);
          // the list sized in the frame after a resize
          // with the page's title scrolled away, the stage at the view's
          // top, the list ends 28px over the window's foot
          const ends = () => page.evaluate(() => {
            const r = document.querySelector(".rt-reqs").getBoundingClientRect(), v = document.querySelector("#view-routing").getBoundingClientRect();
            return v.bottom - (r.bottom - (document.querySelector("#rt").getBoundingClientRect().top - v.top));
          });
          await page.waitForFunction(() => {
            const r = document.querySelector(".rt-reqs").getBoundingClientRect(), v = document.querySelector("#view-routing").getBoundingClientRect();
            const gap = v.bottom - (r.bottom - (document.querySelector("#rt").getBoundingClientRect().top - v.top));
            return gap >= 27 && gap <= 29;
          }).catch(async () => assert.fail(`${height}px: the list ends ${await ends()}px over the foot, not 28`));
          const reqs = await box(".rt-reqs"), foot = await box(".rt-acts-foot"), acts = await box(".rt-acts");
          assert(reqs.height > 440, `${height}px: the requests are taller than 420px (${reqs.height})`);
          assert(reqs.scroll, `${height}px: the rest of the requests scroll`);
          assert(acts.height > 440, `${height}px: the accounts are as tall (${acts.height})`);
          assert(Math.abs(foot.bottom - reqs.bottom) <= 1, `${height}px: the two lists end on one line (${reqs.bottom} / ${foot.bottom})`);
        }
        const tall = (await box(".rt-reqs")).height;
        await page.setViewportSize({ width: 1440, height: 1400 });
        await page.waitForFunction((h) => document.querySelector(".rt-reqs").getBoundingClientRect().height > h + 200, tall);
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-routing-panels-tall-${lang}.png`) });
        }

        // under each other: the requests keep to 420px and the accounts
        // come after them
        await page.setViewportSize({ width: 1000, height: 1400 });
        await settled(false);
        await page.waitForFunction(() => document.querySelector(".rt-reqs").getBoundingClientRect().height <= 420.5);
        const reqs = await box(".rt-reqs"), acts = await box(".rt-acts"), v = await box("#view-routing");
        assert(acts.top > reqs.bottom && acts.top < v.bottom, "one column: the accounts start in sight under the requests");
        assert.deepEqual(errors, []);
        await page.close();
      });
    }
  });
}
