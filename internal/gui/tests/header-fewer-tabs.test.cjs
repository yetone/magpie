// Run with Node's test runner and Playwright on the module path; see README.md.
// 煮酒 on Discord: with some pages left out in Settings, the header's tabs
// stood about 90px left of the middle in a Windows window 826px wide. With
// all of them the tabs only fit in the row, between the magpie and the
// icons (fitTop's inrow), and leaving some out didn't fit the header again,
// so the fewer tabs stayed there though the middle had room. Here the pages
// are left out from Settings' own menu at that width, then put back; and at
// each width from 1000 to 560 the tabs left out, and back, stand as a fresh
// fit stands them, with a plugin's page's tab taken away too. Windows and
// Linux, English and Chinese, Chromium and WebKit; no backend, the API is
// faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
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
  const th = document.querySelector("#nav > .thumb")?.getBoundingClientRect(), on = document.querySelector("#nav > button.on")?.getBoundingClientRect();
  return { thumb: th && on && on.width ? +(th.left - on.left).toFixed(0) : null, cls: [...document.querySelector(".top").classList].sort().join(" "), off: +(n.left + n.width / 2 - innerWidth / 2).toFixed(1), left: +n.left.toFixed(1), right: +(a.left - n.right).toFixed(1) };
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the header is fitted to the tabs left in it", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const open = async (platform, lang, own = []) => {
      const ctx = await browser.newContext({ viewport: { width: 826, height: 640 }, reducedMotion: "reduce" });
      await ctx.addInitScript((p) => { Object.defineProperty(Navigator.prototype, "platform", { get: () => p }); }, platform);
      const page = await ctx.newPage(), errors = [];
      page.setDefaultTimeout(15000);
      page.setDefaultNavigationTimeout(60000);
      // a stop of the sweep between fitTop's steps lays the header out twice in
      // a frame, which WebKit alone calls an error (#3479)
      page.on("pageerror", (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) errors.push(e.message); });
      await page.route("**/*", server(lang, own));
      await page.goto(BASE + "?view=settings");
      await page.waitForSelector("#navPagesRow:not([hidden]) .nav-pages-pick", { state: "attached" });
      await page.waitForFunction(() => !document.querySelector("#update").hidden);
      return { ctx, page, errors };
    };

    await t.test("left out in Settings, in a Windows window 826px wide", async () => {
      const { ctx, page, errors } = await open("Win32", "zh");
      await settled(page);
      const all = await header(page);
      assert.match(all.cls, /inrow/, "with every tab the header has no room in its middle: " + JSON.stringify(all));
      const pick = page.locator(".nav-pages-pick"), item = (v) => page.locator(".nav-pages-menu .pm-item").nth(v);
      const names = await page.evaluate(() => [...document.querySelectorAll("#nav > button[data-view]")].filter((b) => !gatewayHides(b.dataset.view) && !featureHides(b)).map((b) => b.dataset.view));
      const toggle = async (views) => {
        await reach(page, pick);
        await pick.click();
        for (const v of views) {
          await item(names.indexOf(v)).evaluate((e) => e.scrollIntoView({ block: "nearest" }));
          await item(names.indexOf(v)).click();
        }
        await page.keyboard.press("Escape");
        await settled(page);
      };
      // the six in the report's screenshot are left
      const out = ["gateway", "library", "sessions"];
      await toggle(out);
      assert.deepEqual(await page.evaluate(() => navMine().sort()), out);
      const fewer = await header(page);
      assert(Math.abs(fewer.off) <= 0.5, "the fewer tabs aren't in the middle: " + JSON.stringify(fewer));
      await toggle(out);
      assert.deepEqual(await header(page), all, "put back, the tabs stand as they did");
      assert.deepEqual(errors, []);
      await ctx.close();
    });

    for (const platform of ["Win32", "Linux x86_64"]) for (const lang of ["zh", "en"]) {
      await t.test(`${platform} ${lang}: as a fresh fit, at every width`, async () => {
        const { ctx, page, errors } = await open(platform, lang, ["alpha"]);
        await page.waitForSelector('#nav button[data-view="plugin-alpha"]', { state: "attached" });
        let moved = 0;
        for (let w = 1000; w >= 560; w -= 20) {
          await page.setViewportSize({ width: w, height: 640 });
          await settled(page);
          for (const out of [["library"], ["library", "sessions", "plugin-alpha"], []]) {
            const was = await header(page);
            await page.evaluate((out) => { localStorage.setItem("magpie.navHidden", JSON.stringify(out)); navHides(); }, out);
            await settled(page);
            const got = await header(page);
            await page.evaluate(() => fitTop());
            const fresh = await header(page);
            assert.deepEqual(got, fresh, `${w}px, without ${out.join(", ") || "none"}`);
            if (was.cls !== got.cls) moved++;
          }
        }
        assert(moved > 0, "no width where the tabs left out changed the header");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
