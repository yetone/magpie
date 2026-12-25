// Run with Node's test runner and Playwright on the module path; see README.md.
// The group gallery's first page on its way (the owner: "这里没有骨骼动画"):
// the page shows cards of bars where a group's card puts its parts, not a
// line of "Loading…", and the real cards take their place, about as tall,
// so nothing jumps. The bars show against the card in light and dark, and
// shimmer unless motion is reduced. A skeleton card is never a
// .rt-gal-card, which tests and code take for a group. In every language,
// Chromium and WebKit, at the window's width and its least (560px);
// `MAGPIE_ASSETS` selects older assets to see it fail, `BROWSER`, `LANGS`
// narrow a run, and `ARTIFACT_DIR` keeps a screenshot of each.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const card = (i) => ({ id: "g" + String(i).padStart(11, "0"), url: `https://usemagpie.ai/g/${i}`, title: `Group ${i}`, author: "ZYY", description: "x first, then y", version: 1, members: ["a/x", "b/y"], routing: "order", rules: 2, likes: 0, here: 1, of: 2 });
const GROUPS = Array.from({ length: 6 }, (_, i) => card(i));

function serve(lang, theme, hold) {
  const state = { agents: [], profiles: [], settings: { lang, theme } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, status = 200) => r.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], pools: [], deciders: [], found: true, groups: [], links: {}, from: {} });
    if (url.pathname === "/api/groups/community") {
      await hold.promise;
      return json({ groups: GROUPS, more: false });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const CASES = [
  { name: "window", width: 1024, height: 691, theme: "light", reducedMotion: "no-preference" },
  { name: "narrow-dark", width: 560, height: 700, theme: "dark", reducedMotion: "reduce" },
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    for (const c of CASES) {
      test(`${engine} ${lang} ${c.name}: the gallery's first page waits behind skeleton cards`, async (t) => {
        const errors = [];
        let let_go;
        const hold = { promise: new Promise((r) => { let_go = r; }) };
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width: c.width, height: c.height }, reducedMotion: c.reducedMotion })).newPage();
        const snap = async (what) => {
          if (!process.env.ARTIFACT_DIR) return;
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `gallery-skeleton-${engine}-${lang}-${c.name}-${what}.png`) }).catch(() => {});
        };
        t.after(async () => { let_go(); await browser.close(); });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
        await page.route("**/*", serve(lang, c.theme, hold));
        await page.goto("http://magpie.test/?view=gallery");
        const view = page.locator("#view-gallery");
        const sk = view.locator(".rt-gal-sk .rt-gal-skcard");
        await sk.first().waitFor();

        // the skeleton, not a line of text, and no card taken for a group
        assert.equal(await view.locator(".rt-gal-none").count(), 0, "a Loading… line is shown");
        assert.equal(await view.locator(".rt-gal-card").count(), 0, "a skeleton card reads as a group");
        assert(await sk.count() >= 4);
        const box = view.locator(".rt-gal-sk");
        assert.equal(await box.getAttribute("aria-busy"), "true");
        assert.equal(await box.getAttribute("aria-label"), await page.evaluate(() => t("Loading…")));
        // each bar shows against its card, and shimmers unless motion is reduced
        const look = await sk.first().evaluate((card) => {
          const bar = card.querySelector(".sk-title"), cs = getComputedStyle(bar);
          const r = bar.getBoundingClientRect();
          return { cardBg: getComputedStyle(card).backgroundColor, barBg: cs.backgroundImage, anim: cs.animationName, w: r.width, h: r.height };
        });
        assert(look.w > 20 && look.h >= 10, `the title bar is ${look.w}x${look.h}`);
        assert(/gradient/.test(look.barBg), `the bar has no skeleton fill: ${look.barBg}`);
        const stops = [...look.barBg.matchAll(/rgba?\([^)]+\)/g)].map((m) => m[0]);
        assert(stops.length && stops.every((s) => s !== look.cardBg), `a bar's colour ${stops} is the card's ${look.cardBg}`);
        if (c.reducedMotion === "reduce") assert.equal(look.anim, "none");
        else assert.equal(look.anim, "skeleton-shift");
        const skH = await sk.first().evaluate((e) => e.getBoundingClientRect().height);
        await snap("waiting");

        // the page comes in: the cards take the skeleton's place, about as tall
        let_go();
        const cards = view.locator(".rt-gal-card");
        await cards.nth(GROUPS.length - 1).waitFor();
        assert.equal(await view.locator(".rt-gal-sk").count(), 0, "the skeleton stays under the list");
        await snap("in");
        // a skeleton stands for a card whose parts take a line each; a
        // part the language wraps (ja's facts) makes that card taller
        const cardH = await cards.first().evaluate((card) => {
          let h = card.getBoundingClientRect().height;
          for (const p of card.querySelectorAll(":scope > *")) {
            const lh = parseFloat(getComputedStyle(p).lineHeight) || parseFloat(getComputedStyle(p).fontSize) * 1.25;
            const ph = p.getBoundingClientRect().height - (parseFloat(getComputedStyle(p).paddingTop) || 0);
            h -= Math.max(0, Math.round(ph / lh) - 1) * lh;
          }
          return h;
        });
        assert(Math.abs(cardH - skH) <= 6, `a skeleton card is ${skH}px, a group's of one line a part ${cardH}px`);
        assert.deepEqual(errors, []);
      });
    }
  }
}
