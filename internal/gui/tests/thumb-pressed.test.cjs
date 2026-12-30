// Run with Node's test runner and Playwright on the module path; see README.md.
// The thumb goes to the same place however long the option was pressed. An
// option is drawn at .96 while it is pressed and grows back over .16s, and
// the thumb was placed by the left edge it had on the way: a press held for
// a tenth of a second left it up to a pixel to the right of a quick click's.
// Every tab of the header and every Theme in Settings, pressed for 0, 40 and
// 250ms. Chromium and WebKit, en and zh, the API faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

function serve(lang) {
  const settings = { lang, theme: "light", lightweight: false, searchVendors: [], searchAPIs: [] };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings" && r.request().method() === "POST") {
      Object.assign(settings, JSON.parse(r.request().postData()));
      return json(settings);
    }
    if (url.pathname.startsWith("/api/settings")) return json(settings);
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

// presses the middle of an option for ms, then gives where its control's
// thumb came to rest: the option picked and grown back, no glide under way,
// the same on two looks in a row. A pick can draw its control again, which
// has no thumb for a moment. A theme picked fades the page as one picture
// (html.theming until it is over), and a press on that picture finds no
// option: the next one waits for its end
async function press(page, option, ms) {
  const b = await option.boundingBox();
  await page.mouse.move(b.x + b.width / 2, b.y + b.height / 2);
  await page.mouse.down();
  if (ms) await page.waitForTimeout(ms);
  await page.mouse.up();
  let before = "", now = {};
  for (const end = Date.now() + 5000; Date.now() < end; await page.waitForTimeout(40)) {
    now = await option.evaluate((o) => {
      const th = o.parentElement.querySelector(":scope > .thumb");
      if (!th) return {};
      return { on: o.classList.contains("on"), at: th.style.transform, w: th.style.width, moving: document.documentElement.classList.contains("theming") || [o, th].some((e) => e.getAnimations().some((a) => a.playState === "running")) };
    });
    const said = now.on && !now.moving ? JSON.stringify(now) : "";
    if (said && said === before) break;
    before = said;
  }
  return { on: now.on, at: now.at, w: now.w };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: a thumb's place doesn't depend on how long its option was pressed`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 660, height: 1000 } })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], apart = [];
      page.on("pageerror", (e) => { if (!/ResizeObserver loop/.test(e.message)) errors.push(e.message); });
      await page.route("**/*", serve(lang));
      await watchSettingsReads(page);
      const open = async () => {
        await page.goto("http://magpie.test/?view=settings&tab=general");
        await settingsDrawn(page);
        await page.locator("#lightweightSegs .opt").first().waitFor();
        await page.waitForTimeout(300);
      };
      await open();

      for (const strip of ["#nav > button[data-view]", "#themeSegs .opt"]) {
        const n = await page.locator(strip).count(), options = [];
        for (let i = 0; i < n; i++) if (await page.locator(strip).nth(i).isVisible()) options.push(page.locator(strip).nth(i));
        assert.ok(options.length >= 3, `${strip}: ${options.length} options`);
        for (const [i, option] of options.entries()) {
          const placed = [];
          for (const ms of [0, 40, 250]) {
            await press(page, options[(i + 1) % options.length], 0);
            placed.push(await press(page, option, ms));
          }
          const said = `${strip} ${i}, pressed for 0, 40 and 250ms: ${JSON.stringify(placed)}`;
          assert.ok(placed.every((p) => p.on), said);
          if (placed.some((p) => p.at !== placed[0].at || p.w !== placed[0].w)) apart.push(said);
        }
        await open();
      }
      assert.deepEqual(apart, []);
      assert.deepEqual(errors, []);
    });
  }
}
