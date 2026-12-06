// Run with Node's test runner and Playwright on the module path; see README.md.
// Update all on Plugins › Installed goes through the plugins one after
// another, and the banner's bottom edge fills by the plugins done while it
// runs (chen on Discord: nine plugins updating and only "Updating…" to go
// on). A thin bar in the accent, no gradient, along the banner's flat
// bottom edge, moved linearly and briefly, with no movement for a reader
// who asked for less; gone once the update is done. Every language, both
// engines, wide and narrow (narrow with reduced motion); the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

function server(lang, run) {
  const installed = [
    { spec: "opencode-a-auth", providers: ["A"], version: "1.0.0", latest: "1.1.0" },
    { spec: "opencode-b-auth", providers: ["B"], version: "2.0.0", latest: "2.1.0" },
    { spec: "opencode-c-auth", providers: ["C"], version: "0.3.0", latest: "0.4.0" },
  ];
  const state = () => ({ bun: true, bunVersion: "1.3.0", plugins: installed, movable: [] });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/plugins/updates") return json({ checked: "2026-12-06T00:00:00Z", waiting: [], updated: [] });
    if (url.pathname === "/api/plugins") return json(state());
    if (url.pathname === "/api/plugins/listings") return json({ listings: [] });
    if (url.pathname === "/api/plugins/market") return json({ listings: [], state: state() });
    if (url.pathname === "/api/plugins/progress") { run.asked++; return json(run.progress); }
    if (url.pathname === "/api/plugins/update") {
      // held till the test lets it end, as a real one is while bun works
      await run.held;
      for (const e of installed) e.version = e.latest;
      run.progress = { done: 0, total: 0 };
      return json(state());
    }
    if (url.pathname.startsWith("/api/")) return json({});
    if (!/^\/[\w./-]*$/.test(url.pathname) || url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const L = {
  en: { installed: "Installed", all: "Update all (3)", updating: "Updating…" },
  zh: { installed: "已安装", updating: "更新中…" },
  "zh-TW": { installed: "已安裝", updating: "更新中…" },
  ja: { installed: "インストール済み", updating: "アップデート中…" },
  de: { installed: "Installiert", updating: "Wird aktualisiert…" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Update all's progress along the banner", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(L)) for (const width of [1024, 420]) {
      await t.test(lang + " " + width, async (st) => {
        const w = L[lang];
        const reduce = width < 600;
        let release;
        const run = { progress: { done: 0, total: 0 }, asked: 0, held: new Promise((r) => { release = r; }) };
        const ctx = await browser.newContext({ viewport: { width, height: 820 }, reducedMotion: reduce ? "reduce" : "no-preference" });
        const page = await ctx.newPage();
        st.after(() => ctx.close());
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, run));
        await page.goto("http://magpie.test/?view=plugins");
        const view = page.locator("#view-plugins");
        await page.locator(":is(.lib-tabs .opt, .nav-s):visible", { hasText: w.installed }).first().click();
        const bar = view.locator(".pm-updates");
        await bar.waitFor();
        const up = bar.locator(".pm-up");
        if (w.all) assert.equal(await up.textContent(), w.all);
        // nothing running: no bar to read
        assert.equal(await bar.locator(".pm-prog").count(), 0, "no progress before Update all");

        await up.click();
        const prog = bar.locator(".pm-prog");
        await prog.waitFor();
        assert.equal(await up.textContent(), w.updating);
        // a thin line on the banner's flat bottom edge, inside its corners
        const box = await bar.evaluate((b) => {
          const r = b.getBoundingClientRect(), p = b.querySelector(".pm-prog").getBoundingClientRect();
          const radius = parseFloat(getComputedStyle(b).borderBottomLeftRadius);
          return { bottom: r.bottom - p.bottom, h: p.height, left: p.left - r.left, right: r.right - p.right, radius };
        });
        assert.ok(Math.abs(box.bottom) < 0.5, "on the bottom edge: " + JSON.stringify(box));
        assert.ok(box.h > 0 && box.h <= 3, "thin: " + JSON.stringify(box));
        assert.ok(box.left >= box.radius - 0.5 && box.right >= box.radius - 0.5, "clear of the rounded corners: " + JSON.stringify(box));
        // quiet: the accent, flat, moved linearly within 300ms (none when
        // the reader asked for less motion)
        const look = await prog.evaluate((p) => {
          const f = p.querySelector("i"), s = getComputedStyle(f), probe = document.createElement("i");
          probe.style.color = "var(--accent)";
          document.body.append(probe);
          const accent = getComputedStyle(probe).color;
          probe.remove();
          return { fill: s.backgroundColor, accent, image: s.backgroundImage + getComputedStyle(p).backgroundImage, ease: s.transitionTimingFunction, dur: parseFloat(s.transitionDuration) };
        });
        assert.equal(look.fill, look.accent, "filled in the accent");
        assert.equal(look.image, "nonenone", "no gradient");
        // (app.css's reduced-motion rule makes every transition .01ms)
        if (reduce) assert.ok(look.dur < 0.001, "no movement with reduced motion: " + look.dur);
        else {
          assert.equal(look.ease, "linear");
          assert.ok(look.dur > 0 && look.dur <= 0.3, "a step under 300ms: " + look.dur);
        }

        // filled by the plugins done, as the page is told
        const share = () => prog.evaluate((p) => p.querySelector("i").getBoundingClientRect().width / p.getBoundingClientRect().width);
        const reaches = async (want) => {
          await page.waitForFunction((want) => {
            const p = document.querySelector("#view-plugins .pm-prog");
            return p && Math.abs(p.querySelector("i").getBoundingClientRect().width / p.getBoundingClientRect().width - want) < 0.02;
          }, want, { timeout: 5000 }).catch(() => {});
          const got = await share();
          assert.ok(Math.abs(got - want) < 0.02, `filled ${got.toFixed(3)}, want ${want.toFixed(3)}`);
        };
        await reaches(0);
        run.progress = { done: 1, total: 3 };
        await reaches(1 / 3);
        run.progress = { done: 2, total: 3 };
        await reaches(2 / 3);
        // an answer with no run in it (the update just returned) keeps
        // what was drawn, not an empty bar
        run.progress = { done: 0, total: 0 };
        const asked = run.asked;
        for (let i = 0; i < 100 && run.asked < asked + 2; i++) await page.waitForTimeout(100);
        assert.ok(run.asked >= asked + 2, "asked again");
        assert.ok(Math.abs(await share() - 2 / 3) < 0.02, "kept at 2 of 3");

        // done: every plugin current, the banner and its bar gone, and the
        // page stops asking
        release();
        await bar.waitFor({ state: "detached" });
        const after = run.asked;
        await page.waitForTimeout(1200);
        assert.equal(run.asked, after, "no asking once done");
        assert.deepEqual(errors, []);
      });
    }
  });
}
