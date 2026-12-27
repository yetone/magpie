// Run with Node's test runner and Playwright on the module path; see README.md.
// Plugins switched off fold below the ones on, as Providers' do
// (swang20201 on X: "Can you add grouping for turned-off plugins, just like
// how you group turned-off providers in the Provider tab?"). Installed's
// list holds the ones on; the ones off sit under the same head Providers
// has (its word, how many, the chevron), folded at first. Opening it leaves
// the page where it is and is remembered across a reload; a plugin switched
// off moves under it and one switched on comes back, the page not scrolled.
// A kind picked whose plugins are all off shows them as the list, with no
// fold over nothing. Thirteen plugins, three off (a subscription and two pages);
// the API is faked and no request leaves the page. Every language, both
// engines, 980px and 420px.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { intoSight } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const sub = (n, off) => ({ spec: "opencode-" + n + "-auth", ownName: n, providers: [], version: "1.0.0", moved: [], off });
const pg = (n, off) => ({ spec: "magpie-" + n.toLowerCase() + "-page", ownName: n, providers: [], version: "0.1.0", moved: [], off, isPage: true, page: { title: n, reads: [] } });
const fixture = () => [
  sub("Alpha", false), sub("Bravo", true), sub("Charlie", false), sub("Delta", false), sub("Echo", false),
  sub("Foxtrot", false), sub("Golf", false), pg("Hotel", true), pg("India", true), sub("Juliet", false),
  sub("Kilo", false), sub("Lima", false), sub("Mike", false),
];

function server(lang, list, fetched) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.4.2", plugins: list, picker: false, movable: [] });
    if (url.pathname === "/api/plugins/off") {
      const { spec, off } = route.request().postDataJSON();
      for (const e of list) if (e.spec === spec) e.off = off;
      return json({});
    }
    if (url.pathname === "/api/plugins/listings") return json({ listings: [] });
    if (url.pathname === "/api/plugins/npm") return json({ npm: {} });
    if (url.pathname === "/api/plugins/github") return json({ repos: [] });
    if (url.pathname === "/api/plugin-pages") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test" || !/^\/[\w./-]*$/.test(url.pathname)) { fetched.push(url.href); return route.fulfill({ status: 404, body: "" }); }
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// the head's word in each language: Plugins' own, not Providers' 供应商
const WORD = { en: "Turned off", zh: "已关闭的插件", "zh-TW": "已關閉的外掛", ja: "オフのプラグイン", de: "Ausgeschaltet", ko: "꺼진 플러그인" };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": plugins switched off fold away below the ones on", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(WORD)) for (const width of [980, 420]) {
      await t.test(`${lang} ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 560 }, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(6000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], fetched = [], list = fixture();
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, list, fetched));
        try {
          await page.goto("http://magpie.test/?view=plugins");
          const view = page.locator("#view-plugins");
          const tr = (s, v) => page.evaluate(([s, v]) => t(s, v), [s, v]);
          // the tabs are in the sidebar's list on some widths
          const tab = async (s) => page.locator(":is(.lib-tabs .opt, .nav-s):visible", { hasText: await tr(s) }).first().click();
          await view.locator(".lib-tabs").waitFor({ state: "attached" });
          await tab("Installed");
          const onList = view.locator(".pm-list:not(.pm-offlist)").first();
          await onList.locator(".pm-row").first().waitFor();
          const names = (l) => l.locator(".pm-row .who .name > span:first-child").allInnerTexts().then((ns) => ns.map((s) => s.trim()));
          const fold = view.locator(".pm-offhead .fold"), offList = view.locator("#pmOffList");
          const top = (l) => l.evaluate((e) => e.getBoundingClientRect().top);
          const scroll = () => view.evaluate((v) => v.scrollTop);

          // the list holds the ones on; the ones off are under the fold, folded
          assert.deepEqual(await names(onList), ["Alpha", "Charlie", "Delta", "Echo", "Foxtrot", "Golf", "Juliet", "Kilo", "Lima", "Mike"]);
          assert(await fold.isVisible(), "the fold shows");
          assert.equal((await fold.locator(".label").textContent()).trim(), WORD[lang]);
          assert.equal((await fold.locator(".note").textContent()).trim(), "3");
          assert.equal(await fold.getAttribute("aria-expanded"), "false", "folded at first");
          assert.equal(await fold.getAttribute("title"), await tr("Show the plugins turned off"));
          assert(await offList.evaluate((l) => l.hidden), "folded, the ones off are hidden");
          // Providers' own word is left as it was
          if (lang === "zh") assert.equal(await tr("Turned off"), "已关闭的供应商");
          const listBottom = await onList.evaluate((e) => e.getBoundingClientRect().bottom);
          const headTop = await top(view.locator(".pm-offhead"));
          assert(headTop >= listBottom, "the fold is below the list");
          // the same head as Providers': the global .fold and .label, the chevron
          assert.equal(await fold.locator("svg").count(), 1);
          assert.equal(await fold.locator(".label").evaluate((e) => getComputedStyle(e).textTransform), "uppercase");
          // the gap once the page has settled (a late font can still move it)
          const gapOver = () => view.evaluate((v) => v.querySelector(".pm-offhead").getBoundingClientRect().top - v.querySelector(".pm-list:not(.pm-offlist)").getBoundingClientRect().bottom);
          await page.waitForFunction(() => {
            const v = document.querySelector("#view-plugins");
            return Math.abs(v.querySelector(".pm-offhead").getBoundingClientRect().top - v.querySelector(".pm-list:not(.pm-offlist)").getBoundingClientRect().bottom - 14) <= 1;
          }, null, { timeout: 3000 }).catch(() => {});
          { const g = await gapOver(); assert(Math.abs(g - 14) <= 1, `14px over the head, as Providers': ${g}`); }

          // opened with the page scrolled to it, the head stays where it is
          await view.evaluate((v) => { v.scrollTop = v.scrollHeight; });
          await page.waitForTimeout(200);
          const scrolled = await scroll();
          assert(scrolled > 20, "the page scrolled to the fold");
          const was = await top(fold);
          // from the keyboard, so the head has the focus in WebKit too (a
          // click there focuses no button); the mouse folds it again below
          await fold.focus();
          await page.keyboard.press("Enter");
          assert.equal(await fold.getAttribute("aria-expanded"), "true");
          assert.equal(await fold.getAttribute("title"), await tr("Fold the plugins turned off away"));
          assert(await offList.isVisible());
          assert.deepEqual(await names(offList), ["Bravo", "Hotel", "India"]);
          assert(Math.abs(await top(fold) - was) <= 1, "opening moved the head");
          assert(Math.abs(await scroll() - scrolled) <= 1, "opening scrolled the page");
          assert(await fold.evaluate((b) => document.activeElement === b), "the head keeps its focus");
          const gap = (await top(offList)) - (await fold.evaluate((b) => b.parentElement.getBoundingClientRect().bottom));
          assert(Math.abs(gap - 6) <= 1, `6px under the head, as Providers': ${gap}`);

          // remembered across a reload
          await page.reload();
          await view.locator(".lib-tabs").waitFor({ state: "attached" });
          await onList.locator(".pm-row").first().waitFor();
          assert.equal(await fold.getAttribute("aria-expanded"), "true", "the fold is remembered");
          assert.deepEqual(await names(offList), ["Bravo", "Hotel", "India"]);

          // a plugin switched off moves under it, the page where it was:
          // what is over the row clicked stays on the screen where it is
          const button = (spec, word) => view.locator(`.pm-row[data-spec="${spec}"] .val button`, { hasText: new RegExp("^" + word + "$") });
          // each button is put on screen first, so the click itself scrolls
          // nothing and any move is the page's
          const delta = button("opencode-Delta-auth", await tr("Switch off"));
          await intoSight(delta);
          await page.waitForTimeout(150);
          const row = (spec) => view.locator(`.pm-row[data-spec="${spec}"]`);
          let at = await top(row("opencode-Charlie-auth"));
          await delta.click();
          await page.waitForFunction(() => document.querySelector('#pmOffList .pm-row[data-spec="opencode-Delta-auth"]'));
          assert.equal((await fold.locator(".note").textContent()).trim(), "4");
          assert.deepEqual(await names(onList), ["Alpha", "Charlie", "Echo", "Foxtrot", "Golf", "Juliet", "Kilo", "Lima", "Mike"]);
          assert.deepEqual(await names(offList), ["Bravo", "Delta", "Hotel", "India"]);
          { const now = await top(row("opencode-Charlie-auth")); assert(Math.abs(now - at) <= 1, `switching off moved the row over it: ${at} → ${now}`); }
          // and one switched on comes back, the head over it where it was
          // (the browser lowers the scroll by the row it took in above)
          const bravo = button("opencode-Bravo-auth", await tr("Switch on"));
          await intoSight(bravo);
          await page.waitForTimeout(150);
          at = await top(fold);
          await bravo.click();
          await page.waitForFunction(() => document.querySelector('.pm-list:not(.pm-offlist) .pm-row[data-spec="opencode-Bravo-auth"]'));
          assert.equal((await fold.locator(".note").textContent()).trim(), "3");
          assert.deepEqual(await names(offList), ["Delta", "Hotel", "India"]);
          { const now = await top(fold); assert(Math.abs(now - at) <= 1, `switching on moved the head: ${at} → ${now}`); }

          // folds again, the head where it was
          const before = await top(fold);
          await fold.click();
          assert.equal(await fold.getAttribute("aria-expanded"), "false");
          assert(await offList.evaluate((l) => l.hidden));
          await page.waitForTimeout(400);
          { const now = await top(fold); assert(Math.abs(now - before) <= 1, `folding moved the head: ${before} → ${now}, scroll ${await scroll()}, room ${await view.evaluate((v) => v.querySelector(":scope > .view-room")?.offsetHeight ?? "none")}`); }

          // a kind whose plugins are all off: they are the list, no fold
          // over nothing; All puts the fold back
          const kinds = view.locator(".pm-listhead .pm-kinds .opt");
          await kinds.filter({ hasText: await tr("Pages") }).click();
          assert.deepEqual(await names(onList), ["Hotel", "India"]);
          assert(await view.locator(".pm-offhead").evaluate((h) => h.hidden), "no fold for a list that is all off");
          assert.equal(await view.locator("#pmOffList .pm-row").count(), 0);
          await kinds.nth(0).click();
          assert(await fold.isVisible());
          assert.equal((await fold.locator(".note").textContent()).trim(), "3");

          const overflow = await page.evaluate(() => {
            const v = document.querySelector("#view-plugins");
            return [v.scrollWidth - v.clientWidth, document.documentElement.scrollWidth - innerWidth].map((x) => Math.max(0, x));
          });
          assert.deepEqual(overflow, [0, 0], "nothing wider than the page");
          if (process.env.ARTIFACT_DIR) {
            await fold.click();
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-plugin-off-fold.png`) });
          }
          assert.deepEqual(errors, []);
          assert.deepEqual(fetched, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}
