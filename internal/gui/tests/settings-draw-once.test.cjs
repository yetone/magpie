// Run with Node's test runner and Playwright on the module path; see README.md.
// A Settings tab draws once, its rows with their controls (chen on Discord,
// 12-19): after a refresh on General the labels (Appearance, Increase
// contrast, Language…) showed a few tenths of a second before their
// switches and pickers, which waited for the settings read and then for the
// modules that draw them, asked for one by one after it. Here the settings
// read takes 400ms and each module 120ms, and every frame from the reload
// on is read: no row on the open tab shows its label with nothing beside
// it, no row of it comes in after the tab first shows, and the modules are
// asked for beside the settings read, not after it. Every tab, in the app
// and in a browser, in English and Chinese, Chromium and WebKit; the API is
// faked. MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const wait = (ms) => new Promise((r) => setTimeout(r, ms));

function server(lang, web, seen) {
  const s = {
    theme: "light", lang, web, tray: "panel", quotaLeft: false, currency: "usd", textSize: 100,
    dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
    version: "0.1.400", dir: "/config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", login: false, wsl: true,
    gatewayMode: "", gatewayOn: false, gatewayWhy: "",
    visionModels: [], imageGenModels: [], workbuddyCheckins: [],
    lan: false, lanURLs: [], allowIPs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
    // an allowance in the menu bar: the rows that are there only with one
    trayUsages: ["claude|me"], trayUsage: "claude|me", trayUsageEvery: 3,
  };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" }, fx: s.fx });
    if (url.pathname === "/api/settings") {
      await wait(400);
      seen.settingsAt ??= Date.now();
      return json(s);
    }
    if (url.pathname === "/api/settings/https") return json({ on: false });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([{ provider: "claude", name: "Claude Code", icon: "claude-color", user: "me", plan: "Max", windows: [{ name: "5-hour", used: 42 }] }]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const ext = path.extname(file);
    // a module the page asks for once it runs (index.html's own scripts
    // carry no delay): a round trip each, as magpie web's are
    if (ext === ".js" && !url.pathname.startsWith("/plugins/") && seen.page && !seen.page.includes(`src="${url.pathname.slice(1)}"`)) {
      seen.mods[url.pathname.slice(1)] ??= Date.now();
      await wait(120);
    }
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[ext];
    try {
      const body = await fs.readFile(file);
      if (url.pathname === "/") seen.page = body.toString();
      await route.fulfill({ body, contentType });
    } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// every frame from the start: whether the open tab's rows show, the rows
// showing with a label and nothing beside it, and the rows showing
const probe = () => {
  const frames = window.__frames = [];
  const shown = (n) => n.getClientRects().length > 0 && getComputedStyle(n).visibility !== "hidden";
  const empty = (n) => !n.textContent.trim() && !n.querySelector("img, svg, canvas, input, button, [role]");
  const tick = () => {
    const v = document.getElementById("view-settings");
    const page = v && !v.hidden && v.querySelector(".set-page:not([hidden])");
    if (page && shown(page)) {
      const rows = [...page.querySelectorAll(".row.pref")].filter((r) => shown(r) && r.querySelector(":scope > .who .name"));
      const name = (r) => r.id || r.querySelector(".name").textContent.trim();
      const bare = rows.filter((r) => {
        const rest = [...r.children].filter((c) => !c.classList.contains("who") && getComputedStyle(c).display !== "none");
        return rest.length > 0 && rest.every(empty);
      }).map(name);
      frames.push({ t: Math.round(performance.now()), rows: rows.map(name), bare });
    }
    if (frames.length < 2000) requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
};

const TABS = ["general", "usage", "network", "models", "privacy", "otel", "sync", "about"];
const LANGS = ["en", "zh"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a Settings tab shows its rows with their controls (chen)", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      for (const web of [false, true]) {
        await t.test(`${lang}, ${web ? "browser" : "app"}`, async () => {
          const bad = [];
          for (const tab of TABS) {
            const page = await (await browser.newContext({ viewport: { width: 980, height: 760 }, reducedMotion: "reduce" })).newPage();
            page.setDefaultTimeout(10000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [];
            recordNavigationErrors(page, engine, errors);
            const seen = { mods: {} };
            await page.route("**/*", server(lang, web, seen));
            await page.addInitScript(probe);
            await page.goto(`http://magpie.test/?view=settings&tab=${tab}`);
            // drawn: the settings read in, and every module draw it started
            // (modDraw's, which a draw's own modules add to) settled
            await page.waitForFunction(() => typeof prefs !== "undefined" && prefs);
            await page.evaluate(async () => {
              for (let m; m !== modDrawing; ) { m = modDrawing; await Promise.allSettled([m]); }
            });
            await page.waitForFunction(() => !document.querySelector("#view-settings.set-wait"));
            // and a while after, to see what comes in late: a row whose
            // value stays empty (no fallback models set) is no row waiting
            await wait(800);
            const frames = await page.evaluate(() => window.__frames);
            assert(frames.length, `${tab}: the tab never showed`);
            const last = frames[frames.length - 1];
            assert(last.rows.length >= 2, `${tab}: only ${last.rows.length} rows: ${last.rows.join(", ")}`);
            const bare = [...new Set(frames.flatMap((f) => f.bare.filter((r) => !last.bare.includes(r)).map((r) => `${r} (${f.t}ms)`)))];
            if (bare.length) bad.push(`${tab}: a label with nothing beside it: ${bare.slice(0, 6).join(", ")}`);
            const first = new Set(frames[0].rows);
            const late = [...new Set(frames.flatMap((f) => f.rows.filter((r) => !first.has(r))))];
            if (late.length) bad.push(`${tab}: rows in after the tab showed: ${late.join(", ")}`);
            // the modules that drew General's rows a beat late, asked for
            // after the settings came in (navorder.js a round trip later
            // still, under navpages.js)
            for (const m of ["appearance.js", "navpages.js", "navorder.js", "generalmore.js"]) {
              if (!(seen.mods[m] < seen.settingsAt)) bad.push(`${tab}: ${m} asked for ${seen.mods[m] ? seen.mods[m] - seen.settingsAt + "ms after" : "never, before"} the settings came in`);
            }
            assert.deepEqual(errors, [], tab);
            await page.context().close();
          }
          assert.deepEqual(bad, []);
        });
      }
    }

    // Eight parts out of sight were drawn before the one opened could show:
    // it showed in half the time once they came after it
    await t.test("the parts out of sight are drawn after the shown one, or at once for who looks", async () => {
      const open = async (then) => {
        const page = await (await browser.newContext({ viewport: { width: 980, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        recordNavigationErrors(page, engine, errors);
        await page.route("**/*", server("en", false, { mods: {} }));
        await page.addInitScript((then) => {
          // the controls of each part, as General first shows
          window.__drawn = () => Object.fromEntries([...document.querySelectorAll(".set-page")].map((p) => [p.id.slice(8), p.querySelectorAll("button, input, textarea").length]));
          // and as they stay: Sync's come with an answer of its own
          window.__settled = async () => {
            for (let was = "", same = 0; same < 6; ) {
              await new Promise((r) => setTimeout(r, 100));
              const now = JSON.stringify(__drawn());
              same = now === was && !setDue.length ? same + 1 : 0; was = now;
            }
            return __drawn();
          };
          const tick = () => {
            const v = document.getElementById("view-settings");
            if (!v || v.hidden || v.classList.contains("set-wait") || typeof prefs === "undefined" || !prefs) return requestAnimationFrame(tick);
            window.__first = __drawn();
            if (then) (0, eval)(then), window.__then = __drawn();
          };
          requestAnimationFrame(tick);
        }, then);
        await page.goto("http://magpie.test/?view=settings&tab=general");
        await page.waitForFunction(() => window.__first);
        const at = await page.evaluate(() => [window.__first, window.__then]);
        const end = await page.evaluate(() => __settled());
        assert.deepEqual(await page.evaluate(() => { renderSettings(); return __settled(); }), end, "nothing is left out");
        assert.deepEqual(errors, []);
        await page.context().close();
        return [...at, end];
      };
      const [first, , end] = await open("");
      assert.equal(first.general, end.general, "General shows whole");
      for (const part of ["network", "models", "privacy", "otel", "about"]) assert(first[part] < end[part], `${part} is drawn after: ${first[part]} of ${end[part]} as General shows`);
      const [, clicked, all] = await open('document.querySelector("#setTab-otel").click()');
      assert.equal(clicked.otel, all.otel, "a tab clicked shows whole");
      const [, borrowed] = await open("rowsStale()");
      assert(borrowed.otel === all.otel && borrowed.privacy > first.privacy, "and a sheet that borrows rows finds them drawn");
    });
  });
}
