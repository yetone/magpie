// Run with Node's test runner and Playwright on the module path; see README.md.
// #6060 (LoneFireBlossom on Discord): a vendor's 200 that said no usage
// was a row of 0 in and 0 out, read as a call that cost nothing. The
// ledger now keeps such a row as usage_unknown, and its request's tokens
// say unknown, not 0: its In, Out and cache cells a dash with why on
// hover, its details the same. A counted row beside it is drawn as
// before. In Chromium and WebKit, in every language; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const reader = require("./reader.cjs");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = Date.now();
const usage = { calls: 2, errors: 0, input: 500, output: 19, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0, unpriced: 0, path: "/test/usage.jsonl", bucket: "day", agents: [], models: [], series: [] };

const req = (i, x) => ({
  t: new Date(now - (i + 1) * 60e3).toISOString(), agent: "codex", agentName: "Codex", icon: "codex",
  provider: "relay", providerName: "Relay", req: "m", model: "m", served: "m",
  ms: 3000, status: 200, rid: "r-" + i, ep: "/v1/chat/completions", cost: 0, priced: false, ...x,
});
const ROWS = [
  req(0, { in: 500, out: 19, cache_read: 0, cache_write: 0, upstream_status: 200, request_type: "sync" }),
  req(1, { in: 0, out: 0, cache_read: 0, cache_write: 0, usage_unknown: true, asked_effort: "high", upstream_status: 200, request_type: "stream" }),
];
const page = (q) => ({ period: q.get("period"), rows: ROWS, offset: 0, total: ROWS.length, calls: 2, errors: 0, input: 500, output: 19, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0, unpriced: 0,
  bucket: "day", series: [], by: { provider: [], agent: [], model: [] }, agents: [{ id: "codex", name: "Codex", icon: "codex" }] });

function serve(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: new Date(now).toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, calls: [], groups: [] } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/requests") return json(page(url.searchParams));
    if (url.pathname === "/api/usage/requests/content") return json({ found: false, why: "read" });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json(usage);
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname.startsWith("/api/window/")) return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404 }); }
  };
}

const LANGS = ["en", "zh", "zh-TW", "ja", "de", "ko"];
const UNKNOWN = "The reply didn't say how many tokens it used";

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a reply that counted nothing shows its tokens as unknown`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      await t.test(lang, async () => {
        const context = await browser.newContext({ viewport: { width: 1280, height: 900 }, reducedMotion: "reduce" });
        const errors = [];
        try {
          const p = await context.newPage();
          p.setDefaultTimeout(5000);
          p.setDefaultNavigationTimeout(60000);
          p.on("pageerror", (e) => errors.push(e.message));
          await p.route("**/*", serve(lang));
          await p.goto("http://magpie.test/?view=usage");
          const say = (s, v) => p.evaluate(([s, v]) => t(s, v), [s, v]);
          const unknown = await say(UNKNOWN);
          if (lang !== "en") assert.notEqual(unknown, UNKNOWN, "translated");

          await p.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
          const rows = p.locator(".led tbody tr.led-row");
          await rows.nth(ROWS.length - 1).waitFor({ timeout: 15000 });
          // In's header says In + cache where the table is too wide for
          // the cache columns (en, ja and de at this width)
          const cells = await p.locator(".led").evaluate((tb, [names, inAll]) => {
            const heads = [...tb.tHead.rows[0].cells].map((c) => c.textContent);
            const at = names.map((n, i) => (i || heads.includes(n) ? heads.indexOf(n) : heads.indexOf(inAll)));
            return { at, rows: [...tb.tBodies[0].rows].filter((x) => x.classList.contains("led-row")).map((x) => at.map((i) => ({ text: x.cells[i]?.textContent, title: x.cells[i]?.title }))) };
          }, [[await say("In"), await say("Out"), await say("Cache write"), await say("Cache read")], await say("In + cache")]);
          assert(!cells.at.includes(-1), "every token column is shown: " + cells.at);
          // the counted row as before
          assert.deepEqual(cells.rows[0].slice(0, 2).map((c) => c.text), [await p.evaluate(() => fmtN(500)), await p.evaluate(() => fmtN(19))]);
          // the one that counted nothing: unknown, not 0
          assert.deepEqual(cells.rows[1], Array(4).fill({ text: "—", title: unknown }));
          const tokens = await (await reader.openRequest(p, rows.nth(1))).evaluate((b) => b.querySelector(".led-tokens")?.textContent || b.textContent);
          assert(tokens.includes(unknown), tokens);
          assert(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), "the page scrolls sideways");
          assert.deepEqual(errors, []);
        } finally {
          await context.close();
        }
      });
    }
  });
}
