// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord asked for a provider past its monthly budget to say so on
// the Routing page: one held at its budget (#1410) or a key at its spend cap
// said "held at its 100% usage cap", and its tooltip that "a usage window is
// at 100%, past the 100% cap set on the account", a cap nobody set and a
// window it doesn't have. Each says what it spent of what in the currency it
// was typed in (tokens for a budget of tokens), and when it is back; a spend
// that can't be read says so; a real usage cap's words are as they were. In
// every language, at a window's width and at 420px, in both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const key = (id, extra = {}) => ({ id, provider: id, name: id, kind: "key", model: "glm-5.4", unlisted: true, capped: 100, used: 101, ...extra });
const budget = { budget: true, spendPeriod: "month", capBack: iso(now + 5 * 86400e3 + 60e3) };
// what each row says (en), and what its tooltip has to hold
const rows = [
  { row: key("dollars", { ...budget, spendCap: 50, spent: 50.5, spendFlight: 0.25 }), says: "budget used up · $50.50 of $50.00 this month", why: ["its provider's budget is used up ($50.50 of $50.00 this month)", "Requests under way hold $0.25 more.", "It is back in 5 d"] },
  { row: key("yuan", { ...budget, spendPeriod: "week", spendCap: 70, spent: 71, spendAmount: 500, spendCur: "cny", spendRate: 7.1 }), says: "budget used up · ¥504.10 of ¥500.00 this week", why: ["(¥504.10 of ¥500.00 this week)", "It is back in 5 d"] },
  { row: key("counted", { ...budget, spendPeriod: "day", budgetTokens: 2e6, tokensUsed: 2.1e6 }), says: "budget used up · 2.1M of 2M tokens today", why: ["(2.1M of 2M tokens today)"] },
  { row: key("capkey", { spendCap: 20, spent: 20, spendPeriod: "total", spendSince: iso(now - 9 * 86400e3) }), says: "spend cap used up · $20.00 of $20.00 in all", why: ["the spend cap set on it is reached ($20.00 of $20.00 in all)", "It is back once you raise it under Providers."] },
  { row: key("unread", { ...budget, spendCap: 50, spendUnread: "the usage log can't be read", capBack: iso(now + 30e3) }), says: "usage not known", why: ["so the provider is held rather than spend past its budget"] },
  // a usage cap the user did set
  { row: key("window", { capped: 90, used: 91.6 }), says: "held at its 90% usage cap", why: ["past the 90% cap set on the account"] },
];
const group = { id: "glm", name: "GLM", routing: "order", members: ["last/glm-5.4", ...rows.map((r) => r.row.id + "/glm-5.4")] };
const last = { id: "last", provider: "last", name: "last", kind: "key", model: "glm-5.4" };
const route = {
  id: 1, seq: 1, time: iso(now - 30e3), agent: "claude", model: "glm", provider: "last", done: true, status: 200, ms: 900, tokens: 1200, group,
  order: [last], left: rows.map((r) => r.row),
  tries: [{ id: "last", model: "glm-5.4", start: iso(now - 30e3), done: true, status: 200, ms: 900 }],
};

function serve(lang) {
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route] });
    }
    if (url.pathname === "/api/usage/quotas" || url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a member held at its budget or spend cap says that`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
      for (const width of [1100, 420]) {
        await t.test(`${lang} at ${width}px`, async () => {
          const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          try {
            const page = await ctx.newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", serve(lang));
            await page.goto("http://magpie.test/?view=routing");
            await page.waitForFunction(() => [...document.querySelectorAll(".rt li em")].some((e) => e.offsetParent && /\$50\.50|100/.test(e.textContent)), null, { timeout: boot });
            const said = await page.evaluate(() => [...document.querySelectorAll(".rt li")].filter((li) => li.offsetParent && li.querySelector("em")).map((li) => ({ em: li.querySelector("em").textContent.trim(), title: li.title || li.querySelector("em").title || "", text: li.textContent })));
            for (const { row, says, why } of rows) {
              const l = said.find((x) => x.title.startsWith(row.id) || x.text.includes(row.id));
              assert.ok(l, `${lang}: ${row.id} is drawn (${JSON.stringify(said).slice(0, 900)})`);
              if (row.id !== "window") {
                assert.ok(!/100 ?%/.test(l.em), `${lang}: ${row.id} names no usage cap (${l.em})`);
              }
              if (lang === "en") assert.ok(l.em.startsWith(says), `${row.id} says "${says}" (${l.em})`);
              else assert.ok(!/budget used|spend cap|this week|this month|today|in all|not known|usage cap/.test(l.em), `${lang}: ${row.id} is in the page's language (${l.em})`);
              for (const f of says.match(/[$¥][\d.]+|[\d.]+M/g) || []) assert.ok(l.em.includes(f), `${lang}: ${row.id} says ${f} (${l.em})`);
            }
            // the story of the route: why each was passed over
            const story = await page.evaluate(() => document.querySelector(".rt").innerText + "\n" + [...document.querySelectorAll(".rt [title]")].map((e) => e.title).join("\n"));
            if (lang === "en") for (const { row, why } of rows) for (const w of why) assert.ok(story.includes(w), `${row.id}: "${w}" is told`);
            else assert.ok(!/left out|this week|this month|in all|once you raise|under way/.test(story), `${lang}: the story is in the page's language`);
            assert.ok(!/100 ?%/.test(story.replace(/\d+\.\d+/g, "")), `${lang}: no 100% cap is told`);
            if (process.env.SHOTS) await page.screenshot({ path: path.join(process.env.SHOTS, `budget-held-${engine}-${lang}-${width}.png`), fullPage: true });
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
