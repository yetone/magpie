// Run with Node's test runner and Playwright on the module path; see README.md.
// lcy257 on X (macOS, 12-03): in a routing group's editor, a model in the
// Add a model picker took three clicks before it was ticked. The picker's
// filter has the focus, and with Tap to click, WebKit before bug 329642
// can give the page a tap let go before it is pressed (tap-inverted.test.cjs).
// app.js's tap net clicks such a tap's control once and drops the paired
// click, but a picker row was no control to it: the first tap clicked
// nothing, the second's click was dropped, the third took. Each tap on a
// row, let go first or in order, ticks it or takes it out once, the
// filter keeps the keys, and Save sends the ones picked. Every language,
// 1100 and 390 wide, Chromium and WebKit. The API is faked;
// MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const { I18N } = require("./strings.cjs").strings();
const tr = (lang, s) => (lang === "en" ? s : I18N[lang][s]) || s;
const models = [
  { id: "a/one", name: "one", providerName: "A", icon: "generic" },
  { id: "a/two", name: "two", providerName: "A", icon: "generic" },
  { id: "b/three", name: "three", providerName: "B", icon: "generic" },
  { id: "b/four", name: "four", providerName: "B", icon: "generic" },
];

function serve(lang, web, posts) {
  const groups = () => ({
    models, pools: [],
    groups: [{ id: "g", name: "G", members: ["a/one"], off: [], routing: "order", ready: true, memberInfo: [{ id: "a/one", ready: true }] }],
  });
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname.startsWith("/api/groups/")) {
      posts.push({ path: url.pathname, body: JSON.parse(r.request().postData() || "{}") });
      return json(groups());
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a tap on a model in a group's Add a model picker ticks it at once", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      for (const width of [1100, 390]) {
        await t.test(`${lang} ${width}`, async () => {
          const w = (s) => tr(lang, s);
          const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [], posts = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, width < 600, posts));
          await page.goto("http://magpie.test/?view=groups");
          const card = page.locator('.rt-group[data-id="g"]');
          await card.waitFor();
          await card.locator("button", { hasText: new RegExp("^" + w("Edit") + "$") }).click();
          const ed = page.locator(".rt-gedit");
          await ed.locator("button.rt-gadd", { hasText: w("Add another model") }).click();
          const pop = page.locator("#pop");
          const opt = (name) => pop.locator("#list li", { has: page.locator(".v", { hasText: new RegExp(`^${name}$`) }) }).first();
          await opt("two").waitFor();
          assert.equal(await page.evaluate(() => document.activeElement?.id), "q", "the picker's filter doesn't have the keys");
          const ticked = (name) => opt(name).evaluate((li) => li.classList.contains("cur"));
          const names = () => ed.locator(".fbl").first().locator(".fbrow .n > span:first-child").allTextContents();
          // one tap, its two events in the order given, as tap-inverted.test.cjs
          const tap = async (name, order) => {
            // the list may be drawn again under the locator: ask again
            let b = null;
            for (let i = 0; !b && i < 20; i++) b = await opt(name).boundingBox().catch(() => null);
            assert.ok(b, name + " isn't in the picker");
            await page.mouse.move(b.x + b.width / 2, b.y + b.height / 2);
            await page.waitForTimeout(50);
            for (const step of order) step === "hold" ? await page.waitForTimeout(20) : await page.mouse[step]();
            await page.waitForTimeout(400);
          };
          // let go before it is pressed, with the filter focused
          await tap("two", ["up", "down"]);
          assert.equal(await ticked("two"), true, "one tap let go first didn't tick two");
          assert.deepEqual(await names(), ["one", "two"], "one tap let go first didn't add two");
          assert.equal(await pop.isHidden(), false, "the picker closed");
          assert.equal(await page.evaluate(() => document.activeElement?.id), "q", "the filter lost the keys");
          // the next such tap is one pick, not one where the two meet as well
          await tap("three", ["up", "down"]);
          assert.deepEqual(await names(), ["one", "two", "three"], "a second tap let go first didn't add three, once");
          assert.equal(await ticked("two"), true, "two was taken out by the tap on three");
          // the same row again takes it out, once
          await tap("two", ["up", "down"]);
          assert.deepEqual(await names(), ["one", "three"], "a tap on a ticked row let go first didn't take it out, once");
          // a press in order, after those: its stray release first, as
          // tap-inverted.test.cjs, then one click
          await tap("four", ["up", "down", "hold", "up"]);
          assert.deepEqual(await names(), ["one", "three", "four"], "a press in order didn't add four, once");
          assert.equal(await ticked("four"), true);
          await page.keyboard.press("Escape");
          await pop.waitFor({ state: "hidden" });

          await ed.locator("button.primary", { hasText: new RegExp("^" + w("Save") + "$") }).evaluate((b) => b.click());
          await page.waitForFunction(() => !document.querySelector(".rt-gedit"));
          assert.deepEqual(posts.find((p) => p.path === "/api/groups/save")?.body.members, ["a/one", "b/three", "b/four"]);
          assert.deepEqual(errors, []);
          await ctx.close();
        });
      }
    }
  });
}
