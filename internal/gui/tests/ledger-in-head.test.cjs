// Run with Node's test runner and Playwright on the module path; see README.md.
// supermc5657 on Discord: the Requests list sometimes showed In and the
// cache apart, and after a refresh In with the cache added in, under the
// same header; a change of the window's width changed the columns. Where
// the cache columns are left out In is the whole prompt, and its header
// now says In + cache there; where they show, In. A window made narrow and
// wide again, and a refresh at one width that brings a row too wide for
// every column and then takes it away: the header always names the
// number under it, and a refresh never puts the cache columns back while
// the width stays. With In without cache on, In is the vendor's in, and
// says In, at every width. The page is at most about 1200px wide, where
// every column fits in Chinese only, so the refresh is tried there. Every
// language, Chromium and WebKit; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = Date.now();
const row = (i, extra) => ({
  t: new Date(now - (i + 1) * 60e3).toISOString(), agent: "claude", agentName: "Claude Code", icon: "claudecode-color",
  provider: "claude", providerName: "Claude", providerAccount: "a@example.com", req: "claude-opus-5", model: "claude-opus-5", served: "claude-opus-5",
  ms: 3000, status: 200, rid: "r-" + i, ep: "/v1/messages", cost: 0.01, priced: true, source: "log", ...extra,
});
const BASE = [row(1, { in: 2, out: 900, cache_read: 52000, cache_write: 8400 }), row(2, { in: 1234, out: 50, cache_read: 0, cache_write: 0 })];
// a request whose model names run long: its row is wider than the rest
const LONG = "claude-opus-5-20261201-extended-thinking-preview-long-name";
const WIDE = [row(0, { req: LONG, model: LONG, served: LONG, in: 10, out: 20, cache_read: 100, cache_write: 0, rid: "r-wide" }), ...BASE];

function serve(lang, settings, rows) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", ...settings } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: new Date(now).toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/requests") {
      const r = rows.now;
      return json({ period: url.searchParams.get("period"), rows: r, offset: 0, total: r.length, calls: r.length, errors: 0, input: 1236, output: 950, cache_read: 52000, cache_write: 8400, reasoning: 0, cost: 0.02, unpriced: 0, agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color" }] });
    }
    if (url.pathname === "/api/usage/requests/content") return json({ found: false, why: "read" });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 2, errors: 0, input: 1236, output: 950, cache_read: 52000, cache_write: 8400, reasoning: 0, unpriced: 0, cost: 0.02, bucket: "day", series: [], agents: [], models: [], path: "~/.config/magpie/usage.jsonl" });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// what the window shows: In's header, the number under it in the cached
// row (its text, then what app.css draws after it), whether the cache
// columns show, and the words it should be
const shown = (page) => page.evaluate(() => {
  const table = document.querySelector(".led"), heads = [...table.tHead.rows[0].cells];
  // the room the table has to spare with every column in: it is as wide as
  // its wrap, so it is measured at its own width
  const room = () => {
    const cls = table.className;
    table.classList.remove("tight", "tighter", "tight2");
    table.style.width = "max-content";
    const w = table.offsetWidth;
    table.style.width = "";
    table.className = cls;
    return document.querySelector("#ledWrap").clientWidth - w;
  };
  const i = heads.findIndex((h) => [t("In"), t("In + cache")].includes(h.textContent));
  // the request of 2 new tokens over a cached prompt of 60,402
  const cached = [...table.tBodies[0].rows].find((r) => r.classList.contains("led-row") && r.cells[i].textContent === fmtN(2));
  const c = cached.cells[i];
  const says = (c.innerText + (getComputedStyle(c, "::after").content.match(/^"(.*)"$/)?.[1] || "")).trim();
  const read = heads.findIndex((h) => h.textContent === t("Cache read"));
  return {
    head: heads[i].textContent, says, cacheShown: heads[read].getClientRects().length > 0, tight: table.classList.contains("tight"),
    rows: table.tBodies[0].rows.length, slack: room(),
    words: { own: t("In"), whole: t("In + cache") }, n: { own: fmtN(2), whole: fmtN(60402) },
  };
});

// the header names the number: In beside the cache columns, In + cache
// where they are left out and In holds them
function agrees(s, where) {
  if (s.cacheShown) {
    assert.equal(s.head, s.words.own, where + ": the header beside the cache columns");
    assert.equal(s.says, s.n.own, where + ": In beside the cache columns is the vendor's in");
  } else {
    assert.equal(s.head, s.words.whole, where + ": the header where the cache columns are left out");
    assert.equal(s.says, s.n.whole, where + ": In there is the whole prompt");
  }
}

async function fitted(page, tight) {
  await page.waitForFunction((on) => document.querySelector(".led")?.classList.contains("tight") === on, tight, { timeout: 10000 });
  // the fit runs on the next frame after a resize: let it settle
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Requests' In header names its number at every width and through a refresh`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      for (const uncached of [false, true]) {
        await t.test(lang + (uncached ? ", In without cache" : ""), async () => {
          const rows = { now: BASE };
          const context = await browser.newContext({ viewport: { width: 1700, height: 760 }, reducedMotion: "reduce" });
          const page = await context.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, uncached ? { inUncached: true } : {}, rows));
          try {
            await page.goto("http://magpie.test/?view=usage");
            await page.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
            await page.locator(".led tbody tr.led-row").nth(BASE.length - 1).waitFor({ timeout: 15000 });
            // as wide as the page grows: in Chinese every column fits, in
            // the other languages' longer words In holds the cache already
            await page.waitForFunction(() => document.querySelector("#ledWrap").style.getPropertyValue("--ledw"));
            await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
            const wide = await shown(page);
            if (lang === "zh") assert(wide.cacheShown, "a wide window shows the cache columns");
            if (uncached) {
              assert.equal(wide.head, wide.words.own, "In without cache: In at every width");
              assert.equal(wide.says, wide.n.own, "In without cache: the vendor's in at every width");
            } else agrees(wide, "wide");
            if (lang !== "en") assert.notEqual(wide.words.whole, "In + cache", "translated");

            // narrow, then wide again
            await page.setViewportSize({ width: 390, height: 760 });
            await fitted(page, true);
            const narrow = await shown(page);
            assert(!narrow.cacheShown, "a narrow window leaves the cache columns out");
            if (uncached) {
              assert.equal(narrow.head, narrow.words.own, "In without cache: In at every width");
              assert.equal(narrow.says, narrow.n.own, "In without cache: the vendor's in at every width");
            } else agrees(narrow, "narrow");
            await page.setViewportSize({ width: 1700, height: 760 });
            await fitted(page, wide.tight);
            const again = await shown(page);
            assert.equal(again.head, wide.head, "wide again: the header it had");
            if (!uncached) agrees(again, "wide again");
            if (uncached || wide.tight) return void assert.deepEqual(errors, []);

            // a width where every column just fits: a little room to spare
            for (let i = 0; i < 6; i++) {
              const s = await shown(page);
              if (!s.tight && s.slack >= 4 && s.slack <= 40) break;
              const vw = page.viewportSize().width;
              await page.setViewportSize({ width: Math.round(vw - (s.tight ? -60 : s.slack - 24)), height: 760 });
              await page.waitForFunction(() => { const w = document.querySelector("#ledWrap"); return w.style.getPropertyValue("--ledw") === w.clientWidth + "px"; });
              await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
            }
            const fits = await shown(page);
            assert(!fits.tight && fits.slack >= 4 && fits.slack <= 40, `the table just fits: ${fits.slack}px to spare`);
            agrees(fits, "just fits");

            // the timer's refresh brings a row too wide for every column
            rows.now = WIDE;
            await page.waitForFunction((n) => document.querySelectorAll(".led tbody tr.led-row").length === n, WIDE.length, { timeout: 15000 });
            await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
            const grown = await shown(page);
            assert(grown.tight, "the wide row is too wide for every column");
            agrees(grown, "a wide row refreshed in");
            const level = grown.tight;
            // and the next takes it away: the width is the same, so the
            // columns stay as they were rather than coming back
            rows.now = BASE;
            await page.waitForFunction((n) => document.querySelectorAll(".led tbody tr.led-row").length === n, BASE.length, { timeout: 15000 });
            await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
            const back = await shown(page);
            agrees(back, "the wide row refreshed out");
            assert.equal(back.tight, level, "a refresh at the same width left the columns as they were");
            assert.equal(back.head, grown.head, "a refresh at the same width kept In's header");
            assert.deepEqual(errors, []);
          } finally {
            await context.close();
          }
        });
      }
    }
  });
}
