// Run with Node's test runner and Playwright on the module path; see README.md.
// 噜噜噜~ on Discord: an account's week was reset, Refresh read its card at
// 0%, and Routing's row went on saying "7d 95% used", the last request's
// figure, till the next request. A card read after the request has the
// newer figure: the row, its bar and its tier (kept for last, all but used
// up) follow it. One read before the request, or whose last reading failed,
// has nothing newer to say, and more used since is said without a claim that
// routing kept the account back for it. In every language, at a window's
// width and at 420px, in both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const H = 3600e3;
const asked = now - 10 * 60e3; // the last request, ten minutes ago

const seat = (u, used) => ({ id: `claude#${u}`, provider: "claude", name: "Claude", who: `${u}@example.com`, user: `${u}@example.com`, kind: "account", agent: "claude", model: "claude-opus-5-5",
  known: true, used, usedWindow: "7 days", renews: [iso(now + 48 * H)], usedRenews: iso(now + 48 * H) });
const card = (u, week, { readAt = iso(now - 60e3), five = 0, ...more } = {}) => ({ provider: "claude", name: "Claude", user: `${u}@example.com`, readAt, ...more,
  windows: [{ name: "5 hours", used: five, resetsAt: iso(now + 4 * H) }, { name: "7 days", used: week, resetsAt: iso(now + 160 * H) }] });

const words = {
  en: { last: "kept for last", out: "all but used up" },
  zh: {}, "zh-TW": {}, ja: {}, de: {},
};
// who: the request's figure, the card, what the row says by then, and
// whether it is a row kept back
const cases = [
  ["first", 5, card("first", 5), "5%", false],
  ["reset", 95, card("reset", 0), "0%", false],
  ["spent", 100, card("spent", 1), "1%", false],
  ["eased", 99, card("eased", 93, { five: 95 }), "95%", true],
  ["older", 95, card("older", 0, { readAt: iso(asked - 60e3) }), "95%", true],
  ["failed", 96, card("failed", 2, { readAt: undefined, asOf: iso(now - 30e3) }), "96%", true],
  ["more", 12, card("more", 97), "97%", false],
];
const route = {
  id: 3, seq: 3, time: iso(asked), agent: "claude", model: "claude/claude-opus-5-5", provider: "claude", done: true, status: 200, ms: 900, tokens: 10,
  order: cases.map(([u, used]) => seat(u, used)),
  tries: [{ id: "claude#first", model: "claude-opus-5-5", start: iso(asked), done: true, status: 200, ms: 900 }],
};

function serve(lang) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft: false } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 3, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route] });
    }
    if (url.pathname === "/api/usage/quotas") return json(cases.map((c) => c[2]));
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a row says what its account's card read since the request`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(words)) {
      for (const width of [1100, 420]) {
        await t.test(`${lang} at ${width}px`, async () => {
          const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          try {
            const page = await ctx.newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [];
            page.on("pageerror", (e) => errors.push(e.message));
            // every account on its own row, whatever their number
            await page.addInitScript(() => localStorage.setItem("magpie.routingDepth", "accounts"));
            await page.route("**/*", serve(lang));
            await page.goto("http://magpie.test/?view=routing");
            const read = () => page.evaluate(() => Object.fromEntries([...document.querySelectorAll(".rt-accts > li")].map((l) => [
              (l.textContent.match(/([a-z]+)@/) || [])[1], { says: l.querySelector(".st, em")?.textContent || "", low: l.classList.contains("low") }])));
            // the cards come after the request's row is drawn
            await page.waitForFunction((n) => document.querySelectorAll(".rt-accts > li").length >= n, cases.length);
            await page.waitForFunction(() => typeof quotas !== "undefined" && quotas.length > 0);
            await page.waitForTimeout(1500); // the stage is drawn anew every second
            const rows = await read();
            const got = cases.map(([u]) => [u, (rows[u]?.says.match(/\d+%/) || [])[0], rows[u]?.low]);
            assert.deepEqual(got, cases.map(([u, , , says, low]) => [u, says, low]), `${lang} ${width}: ${JSON.stringify(rows)}`);
            if (words[lang].last) {
              for (const [u, say] of [["reset", ""], ["spent", ""], ["more", ""], ["eased", "last"], ["older", "last"], ["failed", "last"]]) {
                assert.equal(rows[u].says.includes(words[lang].last), say === "last", `${u}: "${rows[u].says}"`);
                assert.ok(!rows[u].says.includes(words[lang].out), `${u}: "${rows[u].says}"`);
              }
            }
            const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
            assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }
  });
}
