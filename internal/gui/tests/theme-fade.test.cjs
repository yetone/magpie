// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (v0.1.6742, magpie web): with the theme shown in one
// frame (theme-one-frame), switching light and dark was a hard flip. The
// old look now fades into the new as one picture, 300ms on the strong
// ease-out (chen asked for half a second, then 320ms; UI motion here stays
// within 300ms), with no element's own colour moving under it. In both engines:
// - a theme picked on Settings starts one view transition, the whole page
//   with nothing named in it, whose old and new pictures fade over 300ms on
//   cubic-bezier(.23, 1, .32, 1) (app.js THEME_FADE as app.css has it),
//   with every element's transitions held off (html.theming) until it ends;
// - the system's appearance changing under "System" fades too, from the
//   old look, and the page is left following the system. The old look is
//   never drawn again once the new one was: Chromium can draw a frame of the
//   system's change before it tells the page, and that change shows at once;
// - Reduce motion keeps the fade (it moves nothing);
// - in the Linux app (WebKitGTK, which crashed in a view transition) no
//   view transition starts, and the theme is on the page in the click's
//   own task, as before;
// - the Mac panel's tint is asked to fade with the page, over the same
//   300ms, and Windows' title bar is painted as the fade starts.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));

function serve(st, asked) {
  const settings = () => ({ lang: "en", theme: st.theme, reduceMotion: !!st.reduceMotion, searchVendors: [], searchAPIs: [] });
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, status = 200) => r.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"en",theme:${JSON.stringify(st.theme)},reduceMotion:${!!st.reduceMotion},web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: settings() });
    if (url.pathname === "/api/settings") {
      if (r.request().method() === "POST") st.theme = JSON.parse(r.request().postData()).theme;
      return json(settings());
    }
    if (url.pathname === "/api/window/tint" || url.pathname === "/api/window/titlebar") {
      asked.push({ what: url.pathname.slice(12), c: url.searchParams.get("c"), ms: url.searchParams.get("ms"), at: Date.now() });
      return json({ ok: true });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// every view transition the page starts, and what its fade is
const watchFades = () => {
  window.__fades = [];
  const start = document.startViewTransition?.bind(document);
  if (!start) return;
  document.startViewTransition = (cb) => {
    const vt = start(cb);
    const f = { theming: [], theme: null };
    window.__fades.push(f);
    vt.ready.then(() => {
      f.theme = document.documentElement.dataset.theme || "system";
      f.anims = document.documentElement.getAnimations({ subtree: true }).filter((a) => /view-transition-(old|new)\(root\)/.test(a.effect?.pseudoElement || ""))
        .map((a) => ({ on: a.effect.pseudoElement, ms: Number(a.effect.getComputedTiming().duration), ease: getComputedStyle(document.documentElement, a.effect.pseudoElement).animationTimingFunction }));
      const look = () => { f.theming.push(document.documentElement.classList.contains("theming")); if (!f.done) requestAnimationFrame(look); };
      look();
    }, () => { f.skipped = true; });
    vt.finished.then(() => { f.done = true; });
    return vt;
  };
};

// the Mac app unless told: on Linux magpie fades nothing (WebKitGTK), and
// the test runs there too
async function open(engine, t, { platform = "MacIntel", query = "?view=settings&tab=general", reduceMotion, width = 1000 } = {}) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const context = await browser.newContext({ viewport: { width, height: 760 }, colorScheme: "light" });
  const page = await context.newPage();
  page.setDefaultTimeout(15000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.addInitScript((p) => Object.defineProperty(Navigator.prototype, "platform", { get: () => p }), platform);
  await page.addInitScript(watchFades);
  const st = { theme: "light", reduceMotion }, asked = [];
  await page.route("**/*", serve(st, asked));
  await watchSettingsReads(page);
  await page.goto("http://magpie.test/" + query);
  return { page, errors, st, asked };
}

const fadesDone = (page) => page.waitForFunction(() => window.__fades.every((f) => f.done || f.skipped) && !document.documentElement.classList.contains("theming"));
const pick = (page, theme) => page.evaluate((theme) => document.querySelector(`#themeSegs .opt[data-seg="${theme}"]`).click(), theme);
const bg = (page) => page.evaluate(() => getComputedStyle(document.body).backgroundColor);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [reduce, width] of [[false, 1000], [false, 420], [true, 1000]]) {
    test(`${engine}${reduce ? " (reduce motion)" : ""} ${width}px: a theme switch fades the old look into the new over 300ms`, async (t) => {
      const { page, errors, st } = await open(engine, t, { reduceMotion: reduce, width });
      await settingsDrawn(page);
      await page.waitForTimeout(300);
      const light = await bg(page);

      // picked on Settings
      await pick(page, "dark");
      await page.waitForFunction(() => document.documentElement.dataset.theme === "dark");
      await fadesDone(page);
      let fades = await page.evaluate(() => window.__fades);
      assert.equal(fades.length, 1, "a theme picked started no view transition (or more than one)");
      const [f] = fades;
      assert.equal(f.theme, "dark", "the fade's new picture isn't the theme picked");
      // each picture's fade and its blend, both on the curve
      const ons = [...new Set(f.anims.map((a) => a.on))].sort();
      assert.deepEqual(ons, ["::view-transition-new(root)", "::view-transition-old(root)"], `the fade's pictures: ${JSON.stringify(f.anims)}`);
      for (const a of f.anims) {
        assert.equal(a.ms, 300, `${a.on} runs ${a.ms}ms`);
        for (const e of a.ease.replace(/\s/g, "").split(/,(?![^(]*\))/)) assert.equal(e, "cubic-bezier(0.23,1,0.32,1)", `${a.on} eases ${a.ease}`);
      }
      assert.ok(f.theming.length > 0 && f.theming.every(Boolean), `an element's own transition could run under the fade: ${f.theming}`);
      const dark = await bg(page);
      assert.notEqual(dark, light);
      console.log(`${engine}${reduce ? " reduce" : ""} ${width}px picked: ${JSON.stringify(f.anims)} over ${f.theming.length} frames`);

      // "System" (light, as the system is), then the system goes dark and
      // light under it
      await pick(page, "system");
      await fadesDone(page);
      assert.equal(await page.evaluate(() => document.documentElement.dataset.theme || "system"), "system");
      assert.equal(await bg(page), light);
      // (Chromium on Linux draws the new look a frame early and schemeProbe
      // doesn't tell; magpie never fades there, so there is nothing to hold)
      const follows = engine === "chromium" && process.platform === "linux" ? [] : [["dark", dark], ["light", light]];
      for (const [scheme, want] of follows) {
        const before = await page.evaluate(() => window.__fades.length);
        // each frame: the look the page has (its own theme, else the
        // system's) and whether the page was told of the change yet
        await page.evaluate(() => {
          const mq = matchMedia("(prefers-color-scheme: dark)"), w = (window.__sys = { frames: [], told: false, from: mq.matches });
          mq.addEventListener("change", () => { w.told = true; }, { once: true });
          const tick = () => {
            const theme = document.documentElement.dataset.theme;
            w.frames.push({ look: theme || (mq.matches ? "dark" : "light"), told: w.told, fading: window.__fades.some((f) => !f.done && !f.skipped) });
            if (w.frames.length < 40) requestAnimationFrame(tick);
          };
          requestAnimationFrame(tick);
        });
        await page.emulateMedia({ colorScheme: scheme });
        await page.waitForFunction(() => window.__sys.frames.length >= 40);
        await fadesDone(page);
        const sys = await page.evaluate(() => window.__sys);
        fades = await page.evaluate(() => window.__fades);
        // drawn in the new look, then the old again
        const first = sys.frames.findIndex((f) => f.look === scheme);
        const back = sys.frames.slice(first).findIndex((f) => f.look !== scheme);
        const early = sys.frames[first]?.told === false;
        console.log(`${engine}${reduce ? " reduce" : ""} ${width}px system ${scheme} (${early ? "drawn before told" : "told first"}): ${sys.frames.slice(0, 12).map((f) => (f.look === scheme ? "N" : "o") + (f.told ? "t" : "") + (f.fading ? "f" : "")).join(" ")}`);
        assert.equal(back, -1, `the new look was drawn ${back} frames before the fade from the old one: ${JSON.stringify(sys.frames.slice(0, 10))}`);
        // a fade from the old look when the page heard first; when the new
        // look was drawn before the page was told (Chromium can), it shows
        // at once, as before, and the old is never put back (above)
        const fade = fades.slice(before);
        if (!early) {
          assert.equal(fade.length, 1, `the system going ${scheme} started no fade`);
          assert.ok(!fade[0].skipped && fade[0].anims.length && fade[0].anims.every((a) => a.ms === 300), JSON.stringify(fade[0]));
        }
        assert.equal(await page.evaluate(() => document.documentElement.dataset.theme || "system"), "system", "the page no longer follows the system");
        assert.equal(await bg(page), want);
      }
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: the Linux app switches at once, with no view transition`, async (t) => {
    const { page, errors } = await open(engine, t, { platform: "Linux x86_64" });
    await settingsDrawn(page);
    assert.equal(await page.evaluate(() => document.body.classList.contains("linux")), true);
    const at = await page.evaluate(() => {
      document.querySelector('#themeSegs .opt[data-seg="dark"]').click();
      return document.documentElement.dataset.theme;
    });
    assert.equal(at, "dark", "the theme waited for a frame in the Linux app");
    await page.emulateMedia({ colorScheme: "dark" });
    await pick(page, "system");
    await page.emulateMedia({ colorScheme: "light" });
    await page.waitForFunction(() => !document.documentElement.classList.contains("theming"));
    assert.equal(await page.evaluate(() => window.__fades.length), 0, "a view transition started in the Linux app");
    assert.equal(await page.evaluate(() => document.documentElement.dataset.theme || "system"), "system");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: the Mac panel's tint fades with the page`, async (t) => {
    const { page, errors, asked } = await open(engine, t, { query: "?mode=panel" });
    await page.waitForFunction(() => typeof applyPrefs === "function" && applyPrefs.ready);
    await page.waitForTimeout(300);
    const n = asked.length;
    await page.evaluate(() => paintTheme("dark"));
    await fadesDone(page);
    const tint = asked.slice(n).filter((a) => a.what === "tint");
    assert.equal(tint.length, 1, `tints asked: ${JSON.stringify(asked)}`);
    assert.equal(tint[0].ms, "300", "the panel's tint doesn't fade with the page");
    const [r, g, b] = tint[0].c.split(",").map(Number);
    assert.ok(r + g + b < 3 * 128, `the tint isn't the dark theme's: ${tint[0].c}`);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: Windows' title bar takes the new theme as the fade starts`, async (t) => {
    const { page, errors, asked } = await open(engine, t, { platform: "Win32" });
    await settingsDrawn(page);
    await page.waitForTimeout(300);
    const n = asked.length, t0 = Date.now();
    await pick(page, "dark");
    await page.waitForFunction((n) => window.__fades.length > 0, n);
    await fadesDone(page);
    const bar = asked.slice(n).filter((a) => a.what === "titlebar");
    assert.equal(bar.length, 1, `title bars asked: ${JSON.stringify(asked)}`);
    const [r, g, b] = bar[0].c.split(",").map(Number);
    assert.ok(r + g + b < 3 * 128, `the bar isn't the dark theme's: ${bar[0].c}`);
    assert.ok(bar[0].at - t0 < 1000, `the bar came ${bar[0].at - t0}ms after the pick`);
    assert.deepEqual(errors, []);
  });
}
