// Run with Node's test runner and Playwright on the module path; see README.md.
// LongC24 on Discord: a ChatGPT Plus account on the Routing page showed
// its 7 days as a bar and its 5 hours only as words, and neither had the
// Providers page's tick of how much of the window's time has gone by, so
// reading where an account stood meant going to Providers. Now each of a
// stage seat's windows has a bar, the main one and a short one on its
// windows line, and every bar on the page whose window's start is known
// (startsAt) has that tick (app.js elapsedMark): the seat's and the
// accounts list's. A window with no known start has a bar and no tick; a
// kept day has neither, as it has no windows (checked at 1100). With Left shown the tick
// stands where an even pace would have left the window.
// Every language, Chromium and WebKit, at 1100 and 420 wide; no backend,
// the API is faked here. MAGPIE_ASSETS selects older assets to see it
// fail; ARTIFACT_DIR keeps screenshots.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const M = 60e3, H = 60 * M;
const me = { id: "codex", provider: "codex", name: "Codex", icon: "codex-color", who: "me@example.com", kind: "account", agent: "codex", model: "gpt-5.5", known: true, used: 30, usedWindow: "", plan: "plus" };
const spare = { ...me, id: "codex#2", who: "spare@example.com", used: 40 };
const route = {
  id: 7, seq: 7, time: iso(now - 2000), agent: "codex", model: "gpt-5.5", provider: "codex", done: true, status: 200, ms: 900, tokens: 1500,
  order: [me, spare], tries: [{ id: "codex", model: "gpt-5.5", start: iso(now - 2000), done: true, ms: 800, status: 200 }],
};
// 170 of the 5 hours' 300 minutes gone by, 95 of the week's 168 hours:
// both 56.5%
const gone5h = (100 * 170) / 300, gone7d = (100 * 95) / 168;
const cards = [
  { provider: "codex", name: "Codex", icon: "codex-color", kind: "subscription", user: "me@example.com", plan: "plus", windows: [
    { name: "5 hours", used: 30, startsAt: iso(now - 170 * M), resetsAt: iso(now + 130 * M) },
    { name: "7 days", used: 12, startsAt: iso(now - 95 * H), resetsAt: iso(now + 73 * H) },
  ] },
  // no start known: bars, and no tick
  { provider: "codex", name: "Codex", icon: "codex-color", kind: "subscription", user: "spare@example.com", plan: "plus", windows: [
    { name: "5 hours", used: 40, resetsAt: iso(now + 100 * M) },
    { name: "7 days", used: 20, resetsAt: iso(now + 50 * H) },
  ] },
];
const today = iso(now).slice(0, 10), before = iso(now - 24 * H).slice(0, 10);

function serve(lang, left) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft: left } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: iso(Date.now()), seq: 7, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route] });
    }
    if (url.pathname === "/api/usage/quotas") return json(cards);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/gateway/history") {
      const d = url.searchParams.get("day");
      return json({ cut: false, days: [{ day: today, requests: 1 }, { day: before, requests: 1 }], routes: d ? [{ ...route, time: iso(now - 24 * H) }] : [] });
    }
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// each bar of a row: its fill and its tick (null with none)
const bars = (loc, sel) => loc.evaluate((e, sel) => [...e.querySelectorAll(sel)].map((b) => {
  const m = b.querySelector(":scope > .q-elapsed");
  return { fill: b.querySelector(":scope > i")?.style.width || "", e: m ? Number(m.style.getPropertyValue("--e")) : null };
}), sel);
const near = (got, want, what) => assert(got != null && Math.abs(got - want) < 1, `${what}: tick at ${got}, want ${want.toFixed(1)}`);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 420]) {
      for (const left of lang === "en" ? [false, true] : [false]) {
        test(`${engine} ${lang} ${width}${left ? " left" : ""}: each window of a seat has a bar, and each bar its pace`, async (t) => {
          const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
          const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          const page = await context.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, left));
          t.after(async () => {
            if (process.env.ARTIFACT_DIR) {
              await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
              await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}${left ? "-left" : ""}-window-pace.png`), fullPage: true });
            }
            await browser.close();
          });
          await page.goto("http://magpie.test/?view=routing");
          const seat = (who) => page.locator(".rt-accts li", { hasText: who }).first();
          const act = (who) => page.locator(".rt-act", { hasText: who }).first();
          await act("me@example.com").locator(".wq").waitFor();
          await seat("me@example.com").locator(".bar").waitFor({ state: "attached" });
          const at = (g) => (left ? 100 - g : g);

          // the seat: its week the main bar, its 5 hours a short one beside
          // its words, each with its tick, and on screen
          await page.waitForFunction(() => document.querySelector(".rt-accts li .bar .q-elapsed")).catch(() => {});
          const main = await bars(seat("me@example.com"), ":scope > .bar");
          assert.equal(main.length, 1);
          near(main[0].e, at(gone7d), "seat's bar (7 days)");
          const short = await bars(seat("me@example.com"), ":scope > .wins .wb");
          assert.equal(short.length, 1, "the 5 hours has a bar of its own on the seat");
          assert.equal(short[0].fill, (left ? 70 : 30) + "%");
          near(short[0].e, at(gone5h), "seat's 5 hours");
          for (const sel of [":scope > .bar", ":scope > .wins .wb"]) {
            const box = await seat("me@example.com").locator(sel).first().boundingBox();
            assert(box && box.width > 0 && box.height > 0, sel + " not on screen");
          }
          // the windows line still reads as words: name, figure, reset
          const words = await seat("me@example.com").locator(".wins > span").first().textContent();
          assert.match(words, /^5h\s+\S/, words);

          // the accounts list: each window's bar has its tick
          const grid = await bars(act("me@example.com"), ".wq .quota-track");
          assert.equal(grid.length, 2);
          near(grid[0].e, at(gone5h), "list's 5 hours");
          near(grid[1].e, at(gone7d), "list's 7 days");

          // no start known: bars, no tick
          const sp = [...(await bars(seat("spare@example.com"), ":scope > .bar, :scope > .wins .wb")), ...(await bars(act("spare@example.com"), ".wq .quota-track"))];
          assert(sp.length >= 3, JSON.stringify(sp));
          assert(sp.every((b) => b.e == null), JSON.stringify(sp));

          // the tick stays put a render later (drawn in place, not again)
          const mark = seat("me@example.com").locator(":scope > .wins .wb .q-elapsed");
          await mark.evaluate((m) => { m.dataset.kept = "1"; });
          await page.waitForTimeout(1300);
          assert.equal(await mark.getAttribute("data-kept"), "1");
          assert.equal(await page.locator(".rt-accts .q-elapsed").count(), 2);

          // a kept day has no windows, so no bars of them and no tick (its
          // button is folded away at 420 in some languages)
          if (width > 420) {
            await page.locator(".rt-days .rt-day").nth(1).click();
            await page.waitForFunction(() => !document.querySelector(".rt-accts .q-elapsed, .rt-accts .wb, .rt-act .q-elapsed"));
          }
          assert.deepEqual(errors, []);
        });
      }
    }
  }
}
