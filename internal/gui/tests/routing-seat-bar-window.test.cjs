// Run with Node's test runner and Playwright on the module path; see README.md.
// chet030714 on X: a Google AI Pro account's seat on the Routing stage said
// "Gemini · 5h 剩余 98.3% · 5 小时后重置" beside its name, over a bar
// filled to 23.7%, the week's ("Gemini · 7d 剩余 23.7%" on the line under
// it). An account routing hadn't weighed said its card's first window
// while its bar was the plan's (barWindow, the longest). Now the window
// beside its name is its bar's, and the others are on the line under the
// bar, as a weighed seat's are (routing-seat-wins): a pool's (Gemini) and
// a plain 5 hours and week (Claude) alike. Left as the reporter had it,
// in every language, at a window's width and at 420px, in both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const accts = [
  { id: "claude@work", provider: "claude", name: "Claude", who: "work@example.com", kind: "account", agent: "claude", model: "claude-opus-5", known: false, plan: "Max" },
  { id: "agy@pro", provider: "agy", name: "Antigravity", who: "pro@example.com", kind: "account", agent: "agy", model: "gemini-helium", known: false, plan: "Google AI Pro" },
];
const route = {
  id: 7, seq: 7, time: iso(now - 2000), agent: "claude", model: "claude-opus-5", provider: "claude", done: true, status: 200, ms: 900, tokens: 1500,
  order: accts, tries: [{ id: "claude@work", model: "claude-opus-5", start: iso(now - 2000), done: true, ms: 800, status: 200 }],
};
const cards = [
  { provider: "claude", name: "Claude", kind: "subscription", user: "work@example.com", plan: "Max", windows: [
    { name: "5 hours", used: 10, resetsAt: iso(now + 130 * 60e3) },
    { name: "7 days", used: 70, resetsAt: iso(now + 73 * 3600e3) },
  ] },
  // the reporter's: the pool's 5 hours all but untouched, its week mostly spent
  { provider: "agy", name: "Antigravity", kind: "subscription", user: "pro@example.com", plan: "Google AI Pro", windows: [
    { name: "5 hours", pool: "Gemini", used: 1.7, resetsAt: iso(now + 5 * 3600e3 - 60e3) },
    { name: "7 days", pool: "Gemini", used: 76.3, resetsAt: iso(now + 5 * 24 * 3600e3 - 60e3) },
  ] },
];

function serve(lang) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft: true } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 7, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route] });
    }
    if (url.pathname === "/api/usage/quotas") return json(cards);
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

// each seat: its figure's window (the bar's) and what it has left, the
// bar's width, and the window under the bar
const seats = [
  { who: "pro@example.com", k: "Gemini · 7d", left: "23.7%", bar: 23.7, under: ["Gemini · 5h", "98.3%"] },
  { who: "work@example.com", k: "7d", left: "30%", bar: 30, under: ["5h", "90%"] },
];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a seat routing didn't weigh names the window its bar is`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) {
      for (const width of [1100, 420]) {
        await t.test(`${lang} at ${width}px`, async () => {
          const ctx = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
          try {
            const page = await ctx.newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", serve(lang));
            await page.goto("http://magpie.test/?view=routing");
            const seat = (who) => page.locator(".rt-accts li", { has: page.locator(".who", { hasText: who }) }).first();
            await page.waitForFunction(() => [...document.querySelectorAll(".rt-accts li .wins span")].length >= 2);
            for (const x of seats) {
              const li = seat(x.who);
              const figure = (await li.locator(":scope > em").textContent()).trim();
              assert.ok(figure.startsWith(x.k + " "), `${lang} ${x.who}: ${figure}`);
              assert.ok(figure.includes(x.left), `${lang} ${x.who}: ${figure}`);
              assert.ok(!figure.includes(x.under[1]), `${lang} ${x.who}: the other window is said under the bar only: ${figure}`);
              // the bar is the window the words name
              const bar = await li.locator(".bar.quota-track > i").evaluate((i) => i.style.width);
              assert.equal(bar, x.bar + "%", `${lang} ${x.who}`);
              const wins = await li.locator(".wins > span").evaluateAll((es) => es.map((e) => [e.querySelector(".k").textContent, e.querySelector("b").textContent]));
              assert.equal(wins.length, 1, `${lang} ${x.who}: ${JSON.stringify(wins)}`);
              assert.equal(wins[0][0], x.under[0], `${lang} ${x.who}`);
              assert.ok(wins[0][1].includes(x.under[1]), `${lang} ${x.who}: ${wins[0][1]}`);
              const over = await li.evaluate((e) => e.scrollWidth > e.clientWidth + 1);
              assert.equal(over, false, `${lang} ${x.who} runs off its seat at ${width}`);
            }
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }
  });
}
