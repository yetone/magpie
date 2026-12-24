// Run with Node's test runner and Playwright on the module path; see README.md.
// With motion reduced, by the system or by Settings → General, a pill sits
// under the new pick at once: it glided there all the same, in the top bar,
// the tray panel's tabs, every segmented switch, and the icon rail of the
// model picker. With motion allowed it glides as before: 280 ms on its own
// curve (the rail's 220 ms), from where it was to the pick. Each movement
// started on a pill is written down, and its place against the pick's at
// every frame. In every language, 900 and 440px and the 420px panel, on
// Chromium and WebKit, with the API faked. MAGPIE_ASSETS selects older
// assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const options = [["OpenAI", "openai", "gpt-6-sol"], ["Kimi", "kimi", "k3"], ["DeepSeek", "deepseek-color", "v4"]]
  .map(([group, icon, id]) => ({ value: icon + "/" + id, ref: icon + "/" + id, label: id, group, icon }));

// how motion is reduced: not at all, by the system, by Settings' own switch
const WAYS = { allowed: {}, "reduced by the system": { system: true }, "reduced in Settings": { own: true } };
// a width each, so that every language is measured and both widths are
const LANGS = [["en", 900], ["zh", 440], ["zh-TW", 900], ["ja", 440], ["de", 900], ["ko", 440]];

function serve(lang, own) {
  const settings = { lang, theme: "light", searchVendors: [], searchAPIs: [], lightweight: false, guideHidden: true, ...(own && { reduceMotion: true }) };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: false, ...(own && { reduceMotion: true }) })};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", icon: "codex-color", wired: false,
      fields: [{ key: "model", label: "model", value: options[0].value, options }] }], profiles: [], settings });
    if (url.pathname.startsWith("/api/settings")) {
      if (r.request().method() === "POST") Object.assign(settings, JSON.parse(r.request().postData()));
      return json(settings);
    }
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999", calls: [], groups: [] } });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/window/")) return r.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404 }); }
  };
}

// every movement started on a pill: a glide is an animation, the rail's a transition
function watch() {
  window.glides = [];
  const animate = Element.prototype.animate;
  Element.prototype.animate = function (frames, how) {
    if (this.classList.contains("thumb")) window.glides.push({ strip: this.closest("[id]").id, ms: how.duration, ease: how.easing });
    return animate.call(this, frames, how);
  };
  addEventListener("transitionrun", (e) => {
    if (!e.target.classList?.contains("rail-thumb") || e.propertyName === "opacity") return;
    const cs = getComputedStyle(e.target), i = cs.transitionProperty.split(", ").indexOf(e.propertyName);
    window.glides.push({ strip: e.target.closest("[id]").id, ms: parseFloat(cs.transitionDuration.split(", ")[i]) * 1000, ease: cs.transitionTimingFunction.split(/, (?=[a-z])/)[i].replace(/\b0\./g, ".") });
  }, true);
  // how far a strip's pill is from its pick now; a save's answer draws the strip again
  window.off = (strip) => {
    const b = document.querySelector(strip), th = b.querySelector(":scope > .thumb, :scope > .rail-thumb"), on = b.querySelector(":scope > .on");
    const t = th.getBoundingClientRect(), o = on.getBoundingClientRect();
    return Math.max(Math.abs(t.left - o.left), Math.abs(t.top + t.height / 2 - o.top - o.height / 2), Math.abs(t.width - o.width));
  };
  // rest: once nothing in the strip or round it has moved for 15 frames and
  // the pill is under its pick, or 5 s have gone; how far off it is then
  window.rest = async (strip, near) => {
    for (let still = 0, t0 = performance.now(); still < 15 && performance.now() - t0 < 5000;) {
      await new Promise(requestAnimationFrame);
      const b = document.querySelector(strip);
      const moves = (a) => a.playState === "running" && a.effect?.target && a.effect.getTiming().iterations !== Infinity && (a.effect.target.contains(b) || b.contains(a.effect.target));
      still = !document.getAnimations().some(moves) && window.off(strip) < near ? still + 1 : 0;
    }
    return window.off(strip);
  };
}

// a pill's place and width are whole pixels, its pick's needn't be
const NEAR = 1.5;

// what the pill of a strip does as the option is clicked: the movements
// started on it, and at each frame how far it is from the option picked
async function pick(page, strip, option) {
  const to = page.locator(`${strip} ${option}`);
  await to.waitFor();
  assert(!(await to.evaluate((e) => e.classList.contains("on"))), `${strip} ${option} is picked already`);
  // at rest first: a picker opens growing, and the panel leaves out a tab
  // with nothing in it, its pill gliding after its own
  const before = await page.evaluate(async ([strip, near]) => {
    const off = await window.rest(strip, near);
    window.glides.length = 0;
    window.offs = [];
    const tick = () => { window.offs.push(window.off(strip)); window.frame_ = requestAnimationFrame(tick); };
    window.frame_ = requestAnimationFrame(tick);
    return off;
  }, [strip, NEAR]);
  assert(before < NEAR, `${strip}: ${before}px off its pick before the click`);
  await to.click();
  const got = await page.evaluate(async ([strip, near]) => {
    const end = await window.rest(strip, near), b = document.querySelector(strip);
    cancelAnimationFrame(window.frame_);
    return { end, offs: window.offs, on: b.querySelector(":scope > .on")?.outerHTML.slice(0, 120),
      glides: window.glides.filter((g) => g.strip === b.closest("[id]").id).map(({ ms, ease }) => ({ ms, ease })) };
  }, [strip, NEAR]);
  assert(await to.evaluate((e) => e.classList.contains("on")), `${strip}: ${got.on} is picked, not ${option}`);
  assert(got.offs.length > 2 && got.end < NEAR, `${strip}: ends ${got.end}px off its pick (${got.offs.length} frames)`);
  return got;
}

function check(got, strip, moves, ms, ease) {
  const most = Math.max(...got.offs);
  if (!moves) {
    assert.deepEqual(got.glides, [], `${strip}: a movement was started`);
    assert(most < NEAR, `${strip}: ${most}px from its pick on the way`);
    return;
  }
  assert.deepEqual(got.glides, [{ ms, ease }], `${strip}: one glide`);
  assert(most > 4, `${strip}: never seen on its way (${got.offs.length} frames)`);
}
const GLIDE = [280, "cubic-bezier(.2, .8, .2, 1)"], RAIL = [220, "cubic-bezier(.23, 1, .32, 1)"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [way, { system, own }] of Object.entries(WAYS)) {
    test(`${engine}, motion ${way}: a pill ${system || own ? "is under the pick at once" : "glides to the pick"}`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const moves = !system && !own;
      for (const [lang, width] of LANGS) await t.test(`${lang} ${width}px`, async () => {
        const errors = [];
        const open = async (url, w, height) => {
          const context = await browser.newContext({ viewport: { width: w, height }, reducedMotion: system ? "reduce" : "no-preference" });
          const page = await context.newPage();
          page.setDefaultTimeout(10000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => { if (!/ResizeObserver loop/.test(e.message)) errors.push(e.message); });
          await page.route("**/*", serve(lang, own));
          await page.addInitScript(watch);
          await page.goto(url);
          assert.equal(await page.evaluate(() => calm()), !moves, "calm()");
          return page;
        };

        const page = await open("http://magpie.test/", width, 800);
        try {
          await page.locator('#agents [data-key="model"]').first().waitFor();
          check(await pick(page, "#nav", 'button[data-view="providers"]'), "the top bar", moves, ...GLIDE);
          check(await pick(page, "#nav", 'button[data-view="agents"]'), "the top bar, back", moves, ...GLIDE);

          await page.locator('#agents [data-key="model"]').first().click();
          check(await pick(page, "#pickerRail", '.rail-item[aria-label="Kimi"]'), "the picker's rail", moves, ...RAIL);
        } finally { await page.context().close(); }

        const set = await open("http://magpie.test/?view=settings", width, 800);
        try {
          await reach(set, set.locator("#lightweightSegs .opt").nth(1));
          check(await pick(set, "#lightweightSegs .segs", ".opt:last-child"), "a switch in Settings", moves, ...GLIDE);
        } finally { await set.context().close(); }

        const panel = await open("http://magpie.test/?mode=panel", 420, 560);
        try {
          check(await pick(panel, "#ptabs", 'button[data-ptab="stats"]'), "the tray panel's tabs", moves, ...GLIDE);
        } finally { await panel.context().close(); }
        assert.deepEqual(errors, []);
      });
    });
  }
}
