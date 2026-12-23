// Run with Node's test runner and Playwright on the module path; see README.md.
// 煮酒 on Discord: in a Windows window about 820px wide the header's tabs stood
// halfway between the magpie and the icons while Update's arrow was up, and
// 97px further right, in the middle of the window, when it went. fitTop asked
// whether the middle has room with the arrow's own room in or out. Here, at
// each width from 1000 to 560, the arrow or the busy mark comes and goes: the
// tabs stay where they are, in the middle or in the row, and in the row move
// by no more than half of what came. Both at once can still take the tabs from
// the middle, never into it. With every tab and with three left out;
// Windows, Linux and a Mac, English and Chinese, Chromium and WebKit; no
// backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const BASE = "http://magpie.test/";
const page1 = (name) => ({ spec: "/x/" + name, name, key: "plugin-" + name, title: name, reads: [], url: `/_magpie/plugin/${"a".repeat(32)}/${name}.html` });

function server(lang, own) {
  return async (route) => {
    const url = new URL(route.request().url()), json = (d) => route.fulfill({ json: d });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/settings") return json({ theme: "light", lang, version: "0.1.400", gateway: "http://127.0.0.1:3425", visionModels: [], imageGenModels: [], lanURLs: [] });
    if (url.pathname === "/api/update") return json({ state: "ready", version: "0.1.590", latest: "0.1.592" });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname === "/api/plugin-pages") return json(own.map(page1));
    if (url.pathname === "/api/plugin-panels") return json([]);
    if (url.pathname.startsWith("/_magpie/")) return route.fulfill({ contentType: "text/html", body: "<!doctype html><p>page</p>" });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const settled = (page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
const header = (page) => page.evaluate(() => {
  const n = document.querySelector("#nav").getBoundingClientRect(), a = document.querySelector(".actions").getBoundingClientRect();
  const c = document.querySelector(".top").classList;
  return { row: c.contains("inrow"), cls: [...c].sort().join(" "), mid: +(n.left + n.width / 2).toFixed(1), gap: +(a.left - n.right).toFixed(1), off: +(n.left + n.width / 2 - innerWidth / 2).toFixed(1) };
});
// the marks as they come and go: Update's pill and a page's busy mark
const marks = (page, update, busy) => page.evaluate(([u, b]) => { document.querySelector("#update").hidden = !u; document.querySelector("#pageBusy").hidden = !b; }, [update, busy]).then(() => settled(page));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Update's arrow comes and goes and the tabs stay", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const platform of ["Win32", "Linux x86_64", "MacIntel"]) for (const lang of ["zh", "en"]) for (const out of [[], ["gateway", "library", "sessions"]]) {
      await t.test(`${platform} ${lang}${out.length ? ", three tabs left out" : ""}`, async () => {
        const ctx = await browser.newContext({ viewport: { width: 1000, height: 640 }, reducedMotion: "reduce" });
        await ctx.addInitScript((p) => { Object.defineProperty(Navigator.prototype, "platform", { get: () => p }); }, platform);
        const page = await ctx.newPage(), errors = [];
        page.setDefaultTimeout(60000);
        // a stop of the sweep between fitTop's steps lays the header out twice in
        // a frame, which WebKit alone calls an error (#3479)
        page.on("pageerror", (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) errors.push(e.message); });
        await page.route("**/*", server(lang, []));
        await page.goto(BASE + "?view=settings");
        await page.waitForFunction(() => !document.querySelector("#update").hidden);
        await page.evaluate((out) => { localStorage.setItem("magpie.navHidden", JSON.stringify(out)); navHides(); }, out);
        let row = 0, middle = 0;
        const apart = [];
        for (let w = 1000; w >= 560; w -= 10) {
          await page.setViewportSize({ width: w, height: 640 });
          await marks(page, false, false);
          const none = await header(page);
          none.row ? row++ : middle++;
          assert(none.gap >= 7.5, `${w}px: the tabs touch the buttons: ${JSON.stringify(none)}`);
          if (!none.row) assert(Math.abs(none.off) <= 0.5, `${w}px: the tabs aren't in the middle: ${JSON.stringify(none)}`);
          for (const [update, busy] of [[true, false], [false, true], [true, true]]) {
            await marks(page, update, busy);
            const got = await header(page), what = [update && "Update", busy && "busy"].filter(Boolean).join(" and ");
            assert(got.gap >= 7.5, `${w}px, ${what}: the tabs touch the buttons: ${JSON.stringify(got)}`);
            const moved = Math.abs(got.mid - none.mid), most = none.row ? 14 * (update + busy) + 1 : 0.5;
            // narrower than the row has room for, the tabs draw in and the name goes
            if (update && busy && !none.row) continue;
            if (got.row !== none.row || !/crowded/.test(got.cls + none.cls) && moved > most) apart.push(`${w}px, ${what}: ${moved.toFixed(0)}px, ${none.cls || "whole"} to ${got.cls || "whole"}`);
          }
        }
        assert.deepEqual(apart, [], "the tabs went elsewhere when a mark came");
        // Windows' caption buttons leave English no width under the sidebar's
        // where all its tabs fit in the middle beside a mark, and Linux has
        // room there for Chinese with three left out down to 560px
        assert((row > 0 || platform === "Linux x86_64" && lang === "zh" && out.length > 0) && (middle > 0 || platform === "Win32" && lang === "en" && !out.length), `the sweep met both places (${middle} in the middle, ${row} in the row)`);
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
