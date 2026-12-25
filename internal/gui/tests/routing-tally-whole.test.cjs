// Run with Node's test runner and Playwright on the module path; see README.md.
// cxzlw on Discord ("这里的字不全"): under Accounts and keys, a relay's keys
// that fail in several ways say so on one line, "尝试 735 应答 413 30 失败, 44
// 额度用尽, 248 迟迟…", cut at the card's edge: the last reason and when the
// key last answered were nowhere to be read. The line goes on to the next
// one now, on the keys' summary row, each key's and a lone key's. Every
// language, wide and at 420px, in both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = Date.now();
const H = 3600e3, M = 60e3;
const iso = (ms) => new Date(ms).toISOString();
const rest = (why, until, status) => ({ key: "r-" + why + until, why, until: iso(until), status, error: why === "quota" ? "You've hit your usage limit." : "" });
const key = (i, extra, tally) => ({ seat: { id: "relay#k" + i, provider: "relay", name: "Relay", who: "cxzlw-0" + i, kind: "key", model: "gpt-5.5", ...extra }, tally });
const many = { failed: 30, quota: 44, slow: 248, rate: 17, auth: 3 };
const seats = [
  key(1, {}, { tried: 735, ok: 413, fails: many, last: now - 20e3 }),
  key(2, {}, { tried: 1735, ok: 1413, fails: many, last: now - 9 * M }),
  key(3, { rest: rest("quota", now + 2 * H, 429) }, { tried: 342, ok: 0, fails: many, last: now - 5 * H }),
  key(4, {}, { tried: 5, ok: 5, fails: {}, last: now - 30 * M }),
  { seat: { id: "solo#s1", provider: "solo", name: "Solo", who: "solo-1", kind: "key", model: "gpt-5.5" }, tally: { tried: 735, ok: 413, fails: many, last: now - 40e3 } },
];
const tallies = {};
for (const { seat, tally } of seats) tallies[seat.id] = { ...seat, ...tally, models: tally.ok ? [seat.model] : [] };
const order = seats.map((s) => s.seat);
const routes = [{ id: 1, seq: 1, time: iso(now - 20e3), agent: "codex", model: "gpt-5.5", provider: "relay", done: true, status: 200, ms: 4200, order,
  tries: [{ id: "relay#k1", model: "gpt-5.5", start: iso(now - 20e3), done: true, ms: 4100, status: 200 }] }];
const langs = ["en", "zh", "zh-TW", "ja", "de", "ko"];

function serve(lang) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft: false } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 290, rerouted: 12, errors: 21 }, routes });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [{ day: new Date(now).toISOString().slice(0, 10), requests: 290 }], routes: [], tallies });
    if (url.pathname === "/api/usage/quotas" || url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: how a key fared is read whole`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const width of [1100, 700, 420]) for (const lang of langs) {
      await t.test(`${lang} at ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(8000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang));
          await page.goto("http://magpie.test/?view=routing");
          const sum = page.locator(".rt-acts .rt-act.rt-keys");
          await sum.waitFor();
          await page.evaluate(() => document.querySelector(".rt-acts .rt-act.rt-keys").click());
          await page.waitForFunction(() => document.querySelectorAll(".rt-acts .rt-act:not(.rt-keys)").length === 5);
          await page.evaluate(() => document.fonts.ready);
          // each tally shown: its words, and those past its own edge, the
          // card's or the window's
          const got = await page.evaluate(() => [...document.querySelectorAll(".rt-acts .rt-act")].map((row) => {
            const line = row.querySelector(":scope > .tally") || row.querySelector(".tally");
            const box = line.getBoundingClientRect(), card = row.getBoundingClientRect();
            const right = Math.min(box.right, card.right, innerWidth) + 1, bottom = Math.min(box.bottom, card.bottom) + 1;
            const cut = [];
            if (line.scrollWidth > line.clientWidth + 1) cut.push("line " + line.scrollWidth + " in " + line.clientWidth);
            for (const s of line.children) {
              const r = document.createRange();
              r.selectNodeContents(s);
              if (s.scrollWidth > s.clientWidth + 1 && getComputedStyle(s).overflowX !== "visible") cut.push("ends …: " + s.textContent);
              for (const b of r.getClientRects()) if (b.right > right || b.bottom > bottom) { cut.push("past the edge: " + s.textContent); break; }
            }
            return { who: row.querySelector(".nm b").textContent, shown: line.getClientRects().length > 0, words: line.children.length, cut };
          }));
          const seen = got.filter((g) => g.shown);
          assert.deepEqual(seen.flatMap((g) => g.cut.map((c) => g.who + ": " + c)), []);
          // the keys that failed show theirs, with all four parts
          assert.ok(seen.filter((g) => g.words === 4).length >= 3, JSON.stringify(got));
          assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth + 1), false, "the page scrolls sideways");
          if (process.env.SHOTS) await page.locator(".rt-acts").screenshot({ path: `${process.env.SHOTS}/tally-${engine}-${lang}-${width}.png` });
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}
