// Run with Node's test runner and Playwright on the module path; see README.md.
// The sidebar's "Saved by routing" card, folded and opened by pressing it
// (chen on Discord, 12-05, web GUI v0.1.5692): its × had come to sit on
// its fold chevron, so a folded card couldn't be opened again. A press
// anywhere on the card but its × folds it and opens it, Enter and Space
// too, with aria-expanded saying which; the chevron only shows which way;
// the × sits on the card's corner, over neither, shown while the pointer
// is over the card or focus is in it, and hides the card alone (chen,
// 12-05: Routing savings, the page's panel, kept). Every language,
// Chromium and WebKit, the sidebar at its normal and its narrow width.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test, after } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const dayOf = (back) => {
  const d = new Date();
  d.setDate(d.getDate() - back);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
};
// chen's figures: $10.03 saved, 14% less
const saved = (p) => {
  const days = Array.from({ length: 30 }, (_, i) => ({ day: dayOf(29 - i), cost: 2.0533, alone: 2.3877 }));
  return { period: p || "30d", cost: 61.6, alone: 71.63, calls: 40, unpriced: 0, groups: [], days };
};

function serve(lang, log) {
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true })};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", searchVendors: [], searchAPIs: [] } });
    if (url.pathname === "/api/settings/savings") {
      log.push(["savings", JSON.parse(r.request().postData() || "{}")]);
      return json({ lang, theme: "light", noSavingsCard: true });
    }
    if (url.pathname === "/api/settings") return json({ lang, theme: "light" });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], pools: [], deciders: [], found: true, groups: [], templates: [] });
    if (url.pathname === "/api/groups/saved") return json(saved(url.searchParams.get("period")));
    if (url.pathname === "/api/window/fit") return r.fulfill({ status: 204 });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;
const browsers = {};
const browserFor = (engine) => (browsers[engine] ||= engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
after(async () => { for (const b of Object.values(browsers)) await (await b).close(); });

// 1280: the sidebar at 212px; 820: at 184px, kept on by the user's layout
async function open(t, engine, lang, width) {
  const ctx = await (await browserFor(engine)).newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
  t.after(() => ctx.close());
  await ctx.addInitScript(() => localStorage.setItem("magpie.navLayout", "side"));
  const page = await ctx.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], log = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, log));
  await page.goto("http://magpie.test/?view=agents");
  return { page, errors, log };
}

const overlap = (a, b) => a.x < b.x + b.width - 0.5 && b.x < a.x + a.width - 0.5 && a.y < b.y + b.height - 0.5 && b.y < a.y + a.height - 0.5;
const inside = (a, c) => a.x >= c.x - 0.5 && a.x + a.width <= c.x + c.width + 0.5 && a.y >= c.y - 0.5 && a.y + a.height <= c.y + c.height + 0.5;
const opacity = (l) => l.evaluate((n) => +getComputedStyle(n).opacity);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1280, 820]) {
      test(`${engine} ${lang} ${width}: the sidebar's savings card folds and opens when pressed, its × over neither row`, async (t) => {
        const { page, errors, log } = await open(t, engine, lang, width);
        const box = page.locator("#side .side-foot > .sv-sidebox");
        const card = box.locator(".sv-side"), go = card.locator(".sv-go"), x = box.locator(".sv-x");
        await card.locator(".sv-spark").waitFor({ timeout: boot });
        assert.equal(await go.getAttribute("aria-expanded"), "true");

        // where each thing is, the pointer over the card so the × shows,
        // all measured in one frame: the sidebar's foot can still move as
        // the page fills in under load, so a card that moved between two
        // reads is measured again once it stands still
        const measure = () => {
          const q = (s) => document.querySelector(s), r = (n) => { const b = n.getBoundingClientRect(); return { x: b.x, y: b.y, width: b.width, height: b.height }; };
          const card = q("#side .sv-side"), x = q("#side .sv-x");
          const hit = (b) => ((n) => n?.closest("#side .sv-x") ? "x" : n?.closest("#side .sv-go") ? "card" : String(n?.className?.baseVal ?? n?.className))(document.elementFromPoint(b.x + b.width / 2, b.y + b.height / 2));
          const m = { cb: r(card), xb: r(x), fb: r(card.querySelector(".sv-head .sv-fold")), vb: r(card.querySelector(".sv-v")), pb: r(card.querySelector('[data-m="pct"]')), op: +getComputedStyle(x).opacity };
          return { ...m, hitF: hit(m.fb), hitX: hit(m.xb) };
        };
        const look = async (state) => {
          let m, prev = "";
          for (let i = 0; ; i++) {
            await card.hover({ position: { x: 20, y: 20 } });
            m = await page.evaluate(measure);
            const at = JSON.stringify([m.cb, m.xb]);
            if (m.op === 1 && at === prev) break;
            assert(i < 100, `${state}: the card never stood still with its × shown: ${JSON.stringify(m)}`);
            prev = at;
            await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
          }
          const { cb, xb, fb, vb, pb } = m;
          const at = JSON.stringify(m);
          assert(!overlap(xb, fb), `${state}: the × clear of the chevron: ${at}`);
          assert(inside(fb, cb), `${state}: the chevron inside the card: ${at}`);
          // in German at the narrow sidebar the folded row has room for
          // "Gespart: $10.03" alone: the percent is in the card's tooltip
          const alone = state === "folded" && lang === "de" && width === 820;
          assert.equal(pb.width > 0, !alone, `${state}: the percent shown: ${at}`);
          if (alone) assert.match(await card.getAttribute("title"), /^14 % weniger\n/);
          for (const b of alone ? [vb] : [vb, pb]) {
            assert(inside(b, cb), `${state}: the figures inside the card: ${at}`);
            assert(!overlap(xb, b), `${state}: the × clear of the figures: ${at}`);
          }
          // what the pointer meets at the chevron is the card, at the × the ×
          assert.equal(m.hitF, "card", `${state}: the chevron is part of the card: ${at}`);
          assert.equal(m.hitX, "x", `${state}: the × is on top: ${at}`);
          return { cb, fb };
        };

        const open0 = await look("open");
        // a press in the card's middle folds it
        await page.mouse.click(open0.cb.x + open0.cb.width / 2, open0.cb.y + open0.cb.height / 2);
        await page.waitForFunction(() => document.querySelector("#side .sv-side")?.classList.contains("folded"));
        assert.equal(await go.getAttribute("aria-expanded"), "false");
        assert.equal(await card.locator(".sv-spark").count(), 0, "folded to one row");
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.savedSideFolded")), "1");
        const folded = await look("folded");
        // and a press where the chevron is opens it again
        await page.mouse.click(folded.fb.x + folded.fb.width / 2, folded.fb.y + folded.fb.height / 2);
        await card.locator(".sv-spark").waitFor();
        assert.equal(await go.getAttribute("aria-expanded"), "true");
        assert.equal(await page.locator("#view-agents").isVisible(), true, "the page stays where it was");

        // the keyboard: the card is a button, Space and Enter fold and open
        // it, focus stays on it, and the × shows while focus is in the card
        await page.mouse.move(width - 20, 880);
        await page.evaluate(() => document.activeElement?.blur());
        await page.waitForFunction(() => +getComputedStyle(document.querySelector("#side .sv-x")).opacity === 0);
        assert.equal(await x.evaluate((n) => getComputedStyle(n).pointerEvents), "none", "out of reach while away");
        await go.focus();
        // shown while focus is in the card (after its .15s fade)
        await page.waitForFunction(() => +getComputedStyle(document.querySelector("#side .sv-x")).opacity === 1);
        await page.keyboard.press("Space");
        await page.waitForFunction(() => document.querySelector("#side .sv-side .sv-go")?.getAttribute("aria-expanded") === "false");
        assert.equal(await page.evaluate(() => document.activeElement?.matches("#side .sv-go")), true, "focus kept on the card");
        await page.keyboard.press("Enter");
        await page.waitForFunction(() => document.querySelector("#side .sv-side .sv-go")?.getAttribute("aria-expanded") === "true");
        await card.locator(".sv-spark").waitFor();
        // Tab reaches the × after the card (WebKit on macOS tabs to a
        // button only with Option)
        await page.keyboard.press(engine === "webkit" && process.platform === "darwin" ? "Alt+Tab" : "Tab");
        assert.equal(await page.evaluate(() => document.activeElement?.matches("#side .sv-x")), true, "the × next");
        assert.equal(await opacity(x), 1, "still shown on its own focus");

        // the × hides the card alone, and folds nothing on the way
        await page.keyboard.press("Enter");
        await page.waitForFunction(() => document.documentElement.dataset.savingsCard === "off");
        assert.deepEqual(log.filter(([k]) => k === "savings").map(([, b]) => b), [{ card: false }]);
        assert.equal(await page.evaluate(() => document.documentElement.dataset.savings), undefined, "Routing savings still on");
        assert.equal(await box.isVisible(), false, "the card gone");
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.savedSideFolded")), null);
        assert.deepEqual(errors, []);
      });
    }
  }
}
