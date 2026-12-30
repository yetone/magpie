// Run with Node's test runner and Playwright on the module path; see README.md.
// The sidebar's Plugins group, the plugins' own pages, folds under its
// heading (chen on Discord, 12-05): open by default with no chevron after
// the heading, a chevron after it only while folded. The heading is a
// button (Enter, a click) that says whether the group is open
// (aria-expanded). The fold is kept by magpie (nav/fold, faked
// here as settings.json is), not the browser: a fresh browser context, as
// after a Docker image pulled again or another browser, opens folded from
// the first paint. A plugin page in a built-in's place is not in the group
// and stays; the top strip of a narrow window keeps every page. The rows
// go on the ease-out curve under 250ms, and reduced motion keeps the fade
// without the movement. `MAGPIE_ASSETS` points at older assets to see it
// fail; `BROWSER` and `LANGS` narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const entry = (name) => ({ spec: "/x/" + name, name, key: "plugin-" + name, title: name, reads: [], url: `/_magpie/plugin/${"a".repeat(32)}/${name}.html` });
const pages = [...["alpha", "beta", "gamma"].map(entry), { ...entry("dash"), replaces: "usage" }];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const word = { en: "Plugin pages", zh: "插件页面", "zh-TW": "外掛頁面", ja: "プラグインのページ", de: "Erweiterungsseiten", ko: "플러그인 페이지" };

// magpie's side: settings.json's pluginPagesFolded, which boot.js lists in
// navFolded, shared by every context
function server(lang, kept) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true, ...(kept.folded ? { navFolded: ["plugins"] } : {}) })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/nav/fold") {
      const b = req.postDataJSON();
      kept.posts.push(b);
      kept.folded = b.folded;
      return json({ pluginPagesFolded: b.folded });
    }
    if (url.pathname === "/api/plugin-pages") return json(pages);
    if (url.pathname === "/api/plugin-panels") return json([]);
    if (url.pathname.startsWith("/api/") || url.pathname.startsWith("/_magpie/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function opened(browser, lang, kept, { width = 1200, layout = "", reducedMotion = "no-preference" } = {}) {
  const context = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion });
  if (layout) await context.addInitScript((l) => { try { localStorage.setItem("magpie.navLayout", l); } catch {} }, layout);
  const page = await context.newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", server(lang, kept));
  await page.goto("http://magpie.test/");
  await page.locator('#nav button[data-plugin-page][data-view="plugin-gamma"]').waitFor({ state: "attached" });
  return { context, page, errors };
}

const head = (page) => page.locator("#nav .nav-gl[data-plugin-pages] button.nav-gl-fold");
const grouped = (page) => page.locator("#nav button[data-plugin-page]:not([data-view=plugin-dash])");
const shown = (page) => grouped(page).evaluateAll((l) => l.filter((b) => b.offsetParent).length);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the sidebar's Plugins group folds under its heading, kept by magpie`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) for (const [width, layout] of [[1200, ""], [900, "side"]]) await t.test(`${lang} ${width}px`, async () => {
      const kept = { folded: false, posts: [] };
      let { context, page, errors } = await opened(browser, lang, kept, { width, layout });
      assert.ok(await page.evaluate(() => document.body.classList.contains("side-nav")), "the sidebar shows");
      const b = head(page), chev = b.locator(".nav-gl-chev");
      await b.waitFor();
      // open by default: the heading's word, nothing after it
      assert.equal((await b.innerText()).trim(), word[lang]);
      assert.equal(await b.getAttribute("aria-expanded"), "true");
      assert.equal(await chev.isVisible(), false, "no chevron while open");
      assert.equal(await shown(page), 3);

      // folded from the keyboard
      await b.focus();
      await page.keyboard.press("Enter");
      await page.waitForFunction(() => [...document.querySelectorAll("#nav button[data-grouped]")].every((r) => !r.offsetParent));
      assert.equal(await b.getAttribute("aria-expanded"), "false");
      assert.deepEqual(kept.posts, [{ group: "plugins", folded: true }]);
      await chev.waitFor({ state: "visible" });
      const [w, c] = await Promise.all([b.locator("span").boundingBox(), chev.boundingBox()]);
      assert.ok(c.x >= w.x + w.width - 1 && c.x < w.x + w.width + 16, `the chevron comes right after ${word[lang]}`);
      // the heading itself, the Plugins page and a plugin page in a built-in's place stay
      assert.ok(await b.isVisible());
      assert.ok(await page.locator('#nav button[data-view="plugins"]').isVisible());
      assert.ok(await page.locator('#nav button[data-view="plugin-dash"]').isVisible(), "a page in Usage's place is not in the group");
      assert.ok(await page.evaluate(() => document.activeElement?.classList.contains("nav-gl-fold")), "the focus stays on the heading");
      await context.close();

      // a new version or another browser: nothing in the browser kept, the
      // group folded from the first paint, nothing posted
      ({ context, page, errors: errors } = await opened(browser, lang, kept, { width, layout }));
      assert.equal(await shown(page), 0, "folded as the page draws");
      await head(page).waitFor();
      assert.equal(await head(page).getAttribute("aria-expanded"), "false");
      assert.ok(await head(page).locator(".nav-gl-chev").isVisible());
      assert.equal(kept.posts.length, 1);

      // a click opens it again
      await head(page).click();
      await page.waitForFunction(() => [...document.querySelectorAll("#nav button[data-grouped]")].every((r) => r.offsetParent));
      assert.equal(await head(page).getAttribute("aria-expanded"), "true");
      await page.waitForFunction(() => getComputedStyle(document.querySelector("#nav .nav-gl[data-plugin-pages] .nav-gl-chev")).visibility === "hidden");
      assert.deepEqual(kept.posts, [{ group: "plugins", folded: true }, { group: "plugins", folded: false }]);
      assert.deepEqual(errors, []);
      await context.close();
    });

    await t.test("a narrow window's top strip keeps the pages of a folded group", async () => {
      const kept = { folded: true, posts: [] };
      const { context, page, errors } = await opened(browser, "en", kept, { width: 820 });
      assert.equal(await page.evaluate(() => document.body.classList.contains("side-nav")), false);
      assert.deepEqual(await grouped(page).evaluateAll((l) => l.map((r) => getComputedStyle(r).display === "none")), [false, false, false]);
      assert.deepEqual(errors, []);
      await context.close();
    });

    for (const reducedMotion of ["no-preference", "reduce"]) await t.test(`motion, ${reducedMotion}`, async () => {
      const kept = { folded: false, posts: [] };
      const { context, page } = await opened(browser, "en", kept, { reducedMotion });
      await head(page).waitFor();
      for (const fold of [true, false]) {
        const motion = await page.evaluate(() => {
          document.querySelector("#nav .nav-gl[data-plugin-pages] .nav-gl-fold").click();
          const as = [...document.querySelectorAll("#nav button[data-grouped]")].flatMap((r) => r.getAnimations());
          return as.map((a) => ({ easing: a.effect.getTiming().easing, duration: a.effect.getTiming().duration, keys: a.effect.getKeyframes().map((k) => [String(k.opacity), k.transform]) }));
        });
        assert.equal(motion.length, 3, (fold ? "fold" : "open") + ": each row moves");
        for (const m of motion) {
          assert.match(m.easing.replace(/\s/g, ""), /^cubic-bezier\(0?\.23,1,0?\.32,1\)$/);
          assert.ok(m.duration > 0 && m.duration < 250, `${m.duration}ms`);
          assert.deepEqual(m.keys.map((k) => k[0]), fold ? ["1", "0"] : ["0", "1"], "it fades");
          const moves = m.keys.some((k) => k[1] && k[1] !== "none");
          assert.equal(moves, reducedMotion !== "reduce", reducedMotion === "reduce" ? "no movement" : "it moves");
        }
        await page.waitForFunction((f) => [...document.querySelectorAll("#nav button[data-grouped]")].every((r) => !r.offsetParent === f && !r.getAnimations().length), fold);
      }
      await context.close();
    });
  });
}
