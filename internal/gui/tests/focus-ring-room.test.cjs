// Run with Node's test runner and Playwright on the module path; see README.md.
// The keyboard's focus ring is drawn outside its control, and a box that
// scrolls clips at its own edge. A page had 2px of room at its top, a ring
// takes 3, so the gallery's search had its ring's top cut off; a choice in
// a strip that scrolls sideways (the Plugins page's kinds) had all four.
// On every page, each control that sits whole inside a box that scrolls
// has its whole ring inside it too. The window and the web layout, every
// language, Chromium and WebKit; API mocked, nothing in the lists.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const VIEWS = ["agents", "sessions", "providers", "routing", "groups", "gallery", "gateway", "usage", "masking", "library", "artifacts", "plugins", "settings"];
// drawn with nothing in the lists, and each once cut: the test reads them
// before it reads the page, so a page drawn late fails rather than passes
const KNOWN = { gallery: ".rt-gal-q", plugins: ".pm-kinds .opt" };

function serve(lang, web) {
  return async (r) => {
    const url = new URL(r.request().url());
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return r.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.searchParams.get("wait")) return new Promise(() => {});
    if (url.pathname === "/api/groups/community") return r.fulfill({ json: { groups: [], more: false } });
    if (url.pathname.startsWith("/api/")) return r.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404 }); }
  };
}

// each control focused in turn: where its ring would reach past a box that
// scrolls and holds the control whole (one partly scrolled out is clipped
// on purpose)
function cutRings(v) {
  const view = document.querySelector("#view-" + v);
  const out = [];
  let checked = 0;
  for (const e of view.querySelectorAll("button, input, textarea, a[href], [tabindex='0']")) {
    const r = e.getBoundingClientRect();
    if (!r.width || !r.height || e.closest("[hidden]") || getComputedStyle(e).visibility === "hidden") continue;
    e.focus({ preventScroll: true });
    if (document.activeElement !== e || !e.matches(":focus-visible")) continue;
    const s = getComputedStyle(e);
    if (s.outlineStyle === "none") continue;
    const ring = parseFloat(s.outlineWidth) + parseFloat(s.outlineOffset);
    checked++;
    if (ring <= 0) continue;
    for (let a = e.parentElement; a; a = a.parentElement) {
      const cs = getComputedStyle(a);
      if (cs.overflowX === "visible" && cs.overflowY === "visible") continue;
      const ar = a.getBoundingClientRect();
      const c = { top: ar.top + parseFloat(cs.borderTopWidth), left: ar.left + parseFloat(cs.borderLeftWidth) };
      c.bottom = c.top + a.clientHeight;
      c.right = c.left + a.clientWidth;
      if (r.top < c.top - 0.5 || r.bottom > c.bottom + 0.5 || r.left < c.left - 0.5 || r.right > c.right + 0.5) break;
      const cut = [["top", c.top - (r.top - ring)], ["bottom", r.bottom + ring - c.bottom], ["left", c.left - (r.left - ring)], ["right", r.right + ring - c.right]].filter(([, d]) => d > 0.5);
      if (cut.length) {
        const name = (x) => x.tagName.toLowerCase() + (x.id ? "#" + x.id : "") + [...x.classList].map((k) => "." + k).join("");
        out.push(`${name(e)} cut by ${name(a)}: ${cut.map(([k, d]) => `${k} ${d.toFixed(1)}px`).join(", ")}`);
        break;
      }
    }
  }
  return { out, checked };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, web] of [...LANGS.map((l) => [l, false]), ["en", true]]) {
    test(`${engine} ${lang}${web ? " web" : ""}: no page cuts a focus ring at a scrolling edge`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const context = await browser.newContext(web ? { viewport: { width: 390, height: 780 }, hasTouch: true } : { viewport: { width: 1024, height: 691 } });
      const errors = [];
      const cut = [];
      for (const v of VIEWS) {
        const page = await context.newPage();
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(`${v}: ${e.message}`); });
        await page.route("**/*", serve(lang, web));
        await page.goto(`http://magpie.test/?view=${v}`);
        await page.locator(`#view-${v}`).waitFor();
        if (KNOWN[v]) await page.locator(`#view-${v} ${KNOWN[v]}`).first().waitFor();
        await page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok))));
        // a key pressed first, so a focus that follows is the keyboard's
        await page.keyboard.press("Shift");
        const { out, checked } = await page.evaluate(cutRings, v);
        if (KNOWN[v]) assert(checked > 0, `${v}: no control was read`);
        cut.push(...out.map((o) => `${v}: ${o}`));
        await page.close();
      }
      assert.deepEqual(cut, []);
      assert.deepEqual(errors, []);
    });
  }
}
