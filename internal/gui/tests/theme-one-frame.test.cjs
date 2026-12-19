// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (v0.1.6698, magpie web in Chrome): with the light/dark
// switch shown at the click, most of the page changed at once, but the
// top bar (the "Settings / General" row and the search) and the sidebar
// around Settings' own pages came a few tenths of a second later. Their
// colours were fading: app.js put .theming on the page for the switch, and
// app.css gave every element a quarter-second colour transition under it,
// while the regions that show the page's own background changed at once.
// In both engines, with the sidebar shown (magpie web, 1400px) on Settings
// › General:
// - picked on Settings, light to dark and back, every element shown (the
//   top bar, the sidebar and Settings' own pages in it included) has its
//   final background, text and border colour in the first frame drawn
//   after the click;
// - the same when the system's appearance changes under "System";
// - a hover's own transition still runs once the switch is done.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));

function serve(st) {
  const settings = () => ({ lang: "en", theme: st.theme, searchVendors: [], searchAPIs: [] });
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, status = 200) => r.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"en",theme:${JSON.stringify(st.theme)},web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: settings() });
    if (url.pathname === "/api/settings") {
      if (r.request().method() === "POST") st.theme = JSON.parse(r.request().postData()).theme;
      return json(settings());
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

// switched reads every shown element's colours, runs flip (a click, or
// the system's appearance) and reads them again in each of the next 40
// frames, then once all has settled. It gives what differed from the
// settled colours `grace` frames after the first frame that changed, named
// by where it is, the regions it changed, and how long the last element
// took after that first frame.
const regions = ["#side", "#side .nav-sub", "header.top", "#crumb", "#view-settings .set-head"];
async function switched(page, flip, grace = 0) {
  await page.evaluate(() => {
    const els = [...document.querySelectorAll("body, body *")].filter((e) => {
      const r = e.getBoundingClientRect();
      return r.width > 0 && r.height > 0 && r.bottom > 0 && r.top < innerHeight && r.right > 0 && r.left < innerWidth && getComputedStyle(e).visibility !== "hidden";
    });
    const read = () => els.map((e) => { const c = getComputedStyle(e); return [c.backgroundColor, c.color, c.borderTopColor, c.borderRightColor].join("|"); });
    window.__flip = { els, read, base: read(), frames: [] };
  });
  // the frames are read in the page from here on, so a slow test machine
  // can't miss one
  const watching = page.evaluate(() => new Promise((done) => {
    const f = window.__flip, t0 = performance.now();
    const tick = () => {
      f.frames.push({ at: performance.now() - t0, v: f.read() });
      if (f.frames.length < 40) requestAnimationFrame(tick); else done();
    };
    requestAnimationFrame(tick);
  }));
  await flip();
  await watching;
  // settled: well past any fade there was
  await page.waitForTimeout(700);
  return page.evaluate(([regions, grace]) => {
    const { els, read, base, frames } = window.__flip;
    const end = read();
    const name = (e) => {
      const parts = [];
      for (let n = e; n && n !== document.body && parts.length < 4; n = n.parentElement) parts.unshift(n.id ? "#" + n.id : n.tagName.toLowerCase() + (n.classList[0] ? "." + n.classList[0] : ""));
      return parts.join(" > ") || "body";
    };
    // counted from the frame the page's own colour changed (body is first):
    // a pick fades (theme-fade), and the segment the click moved shows a
    // frame before the fade's new picture; what showed it doesn't count
    let at = frames.findIndex((f) => f.v[0] !== base[0]);
    if (at < 0) at = frames.findIndex((f) => f.v.some((v, i) => v !== base[i]));
    const first = frames[at], shown = frames[at + grace];
    // a colour of its own that moves without the switch (a spinner), a row
    // drawn again once the save answered and the save's own "Saved" going
    // are no part of it
    const moved = els.map((e, i) => i).filter((i) => end[i] !== base[i] && els[i].isConnected && els[i].getAnimations().length === 0 && !els[i].closest("#status"));
    const late = [];
    let lastMs = 0;
    for (const i of moved) {
      const n = frames.findLastIndex((f) => f.v[i] !== end[i]) + 1;
      const ms = n > at + 1 ? Math.round(frames[Math.min(n, frames.length - 1)].at - first.at) : 0;
      lastMs = Math.max(lastMs, ms);
      if (shown && shown.v[i] !== end[i]) late.push(`${name(els[i])}: ${first.v[i]} then ${end[i]} (${ms}ms later)`);
    }
    return {
      after: document.documentElement.dataset.theme || "system", changed: moved.length, late, lastMs,
      // the regions chen pointed at are among those it changed
      regions: regions.filter((q) => moved.some((i) => els[i].matches(`${q}, ${q} *`))),
    };
  }, [regions, grace]);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a theme switch reaches every region in the same frame`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const context = await browser.newContext({ viewport: { width: 1400, height: 860 }, colorScheme: "light" });
    const page = await context.newPage();
    page.setDefaultTimeout(15000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const st = { theme: "light" };
    await page.route("**/*", serve(st));
    await watchSettingsReads(page);
    await page.goto("http://magpie.test/?view=settings&tab=general");
    await settingsDrawn(page);
    await page.waitForFunction(() => document.body.classList.contains("side-nav") && !document.querySelector("#side").hidden);
    // Settings' own pages under it in the sidebar, as in chen's screenshot
    await page.waitForFunction(() => document.querySelector("#side .nav-sub button"));
    await page.waitForTimeout(500);

    const pick = (theme) => () => page.evaluate((theme) => document.querySelector(`#themeSegs .opt[data-seg="${theme}"]`).click(), theme);
    // light to dark and back on Settings, then "System" (light, as the
    // system is), and the system's appearance changing under it
    const flips = [["picked dark", "dark", pick("dark")], ["picked light", "light", pick("light")], ["picked system", "system", pick("system")],
      ["system dark", "system", () => page.emulateMedia({ colorScheme: "dark" })], ["system light", "system", () => page.emulateMedia({ colorScheme: "light" })]];
    for (const [what, theme, flip] of flips) {
      // Chromium can draw a frame of the system's change before it tells the
      // page (its change event comes a frame after the style has it), with
      // the colours that fade in normal use still at their old values; the
      // next frame has every one. A pick on Settings has no such frame.
      const r = await switched(page, flip, what.startsWith("system") && engine === "chromium" ? 1 : 0);
      assert.equal(r.after, theme);
      console.log(`${engine} ${what}: ${r.changed} elements changed, the last ${r.lastMs}ms after the first frame`);
      if (what !== "picked system") assert.deepEqual(r.regions, regions, `${what} changed ${r.changed} elements`);
      assert.deepEqual(r.late.slice(0, 12), [], `${what}: ${r.late.length} of ${r.changed} elements changed after frame ${1 + (what.startsWith("system") && engine === "chromium")}`);
    }

    // a hover's own fade is still there once the switch is done
    const nav = page.locator("#side .nav-sub button:not(.on)").first();
    await page.mouse.move(1300, 800);
    await page.waitForTimeout(400);
    const fades = await nav.evaluate((e) => getComputedStyle(e).transitionDuration);
    assert.notEqual(fades.split(",").map((d) => parseFloat(d)).filter((d) => d > 0).length, 0, `the sidebar's own transition is gone: ${fades}`);
    assert.equal(await page.evaluate(() => document.documentElement.classList.contains("theming")), false);
    assert.deepEqual(errors, []);
  });
}
