// Run with Node's test runner and Playwright on the module path; see README.md.
// kdEdw5K1b842289 on X: with Codex signed in on its own, the Routing
// page's Accounts and keys list said "what's left not known yet" on the
// OpenAI heading's "Codex's own sign-in" row, while the Usage page showed
// the same account's 7-day window. The row is named for what it is, not
// whose, so its Usage card (provider codex, user the account's address)
// was looked for under the name "Codex's own sign-in" and never found.
// The gateway now says whose sign-in it is (Weighed.User, kept in the
// day's tallies too), and the row shows the card's windows, as an
// account added in magpie does: from a request live on the page, and from
// the day's tallies alone (the gateway keeps only later requests). In every
// language, at a window's width and at 420px, in both engines.
// MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
// the seat as codexUpstreamOn weighs a turn on Codex's own sign-in
const seat = { id: "codex", provider: "openai", name: "OpenAI", icon: "openai", who: "Codex's own sign-in", user: "me@example.com", kind: "account", agent: "codex", model: "gpt-5.5", routing: "" };
const route = {
  id: 7, seq: 7, time: iso(now - 2000), agent: "codex", model: "gpt-5.5", provider: "openai", done: true, status: 200, ms: 900, tokens: 1500,
  order: [seat], tries: [{ id: "codex", model: "gpt-5.5", start: iso(now - 2000), done: true, ms: 800, status: 200 }],
};
const tally = { ...seat, tried: 3, ok: 3, last: now - 60e3, models: ["gpt-5.5"] };
// the gateway keeps only a later request on a key: Codex's turns are in
// the day's tallies alone
const key = { id: "deepseek@k", provider: "deepseek", name: "DeepSeek", icon: "deepseek-color", who: "sk-…abcd", kind: "key", model: "deepseek-chat" };
const other = {
  id: 8, seq: 8, time: iso(now - 1000), agent: "claude", model: "deepseek-chat", provider: "deepseek", done: true, status: 200, ms: 500, tokens: 900,
  order: [key], tries: [{ id: "deepseek@k", model: "deepseek-chat", start: iso(now - 1000), done: true, ms: 400, status: 200 }],
};
// the Usage page's card of the account Codex is signed in to, by its address
const cards = [
  { provider: "codex", name: "Codex", icon: "codex-color", user: "Me@Example.com", plan: "plus", windows: [
    { name: "5 hours", used: 30, resetsAt: iso(now + 130 * 60e3) },
    { name: "7 days", used: 12, resetsAt: iso(now + 73 * 3600e3) },
  ] },
];

function serve(lang, live) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft: false } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: live ? 7 : 8, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [live ? route : other] });
    }
    if (url.pathname === "/api/usage/quotas") return json(cards);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/gateway/history") {
      return json({ cut: false, days: [{ day: new Date(now).toISOString().slice(0, 10), requests: 3 }], routes: [], tallies: { '["openai","codex\'s own sign-in"]': tally } });
    }
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// each window's line: its short name, what is used and when it resets
const lines = {
  en: [["5h", "30% used", "resets in 2h"], ["7d", "12% used", "resets in 3d"]],
  zh: [["5h", "已用 30%", "2 小时后重置"], ["7d", "已用 12%", "3 天后重置"]],
  "zh-TW": [["5h", "已用 30%", "2 小時後重置"], ["7d", "已用 12%", "3 天後重置"]],
  ja: [["5h", "使用済み 30%", "2 時間後にリセット"], ["7d", "使用済み 12%", "3 日後にリセット"]],
  de: [["5h", "30% verbraucht", "Reset in 2 Std."], ["7d", "12% verbraucht", "Reset in 3 T."]],
};
const unknown = { en: "what's left not known yet", zh: "剩余额度未知", "zh-TW": "剩餘額度未知" };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Codex's own sign-in shows what Usage read of its account`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(lines)) {
      for (const live of [true, false]) {
        for (const width of [1100, 420]) {
          await t.test(`${lang}, ${live ? "a request live" : "the day's tallies"}, at ${width}px`, async () => {
            const ctx = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
            try {
              const page = await ctx.newPage();
              page.setDefaultTimeout(5000);
              page.setDefaultNavigationTimeout(60000);
              const errors = [];
              page.on("pageerror", (e) => errors.push(e.message));
              await page.route("**/*", serve(lang, live));
              await page.goto("http://magpie.test/?view=routing");
              const row = page.locator(".rt-act", { hasText: "Codex's own sign-in" }).first();
              await row.waitFor();
              // its windows, a line each, as an account added in magpie
              await page.waitForFunction(() => [...document.querySelectorAll(".rt-act")].some((e) => e.querySelectorAll(".wq > div").length === 2), null, { timeout: 5000 })
                .catch(async () => assert.fail(`${lang}: the row says ${JSON.stringify(await row.innerText())}`));
              const said = await row.locator(".wq > div").evaluateAll((ls) => ls.map((l) => [...l.querySelectorAll("span.k, span.v, span.r")].map((e) => e.textContent)));
              assert.deepEqual(said, lines[lang]);
              assert.deepEqual(await row.locator(".wq .quota-track i").evaluateAll((is) => is.map((i) => i.style.width)), ["30%", "12%"]);
              const text = await row.innerText();
              for (const w of Object.values(unknown)) assert.ok(!text.includes(w), `${lang}: ${text}`);
              // the row is still named for what it is, never by the address
              assert.ok(!text.toLowerCase().includes("me@example.com"), text);
              // nothing in a line is cut short, nothing runs past the list
              const cut = await row.locator(".wq span").evaluateAll((ss) => ss.filter((s) => s.scrollWidth > s.clientWidth + 1).map((s) => s.textContent));
              assert.deepEqual(cut, [], `${lang} at ${width}: cut ${cut.join(", ")}`);
              const over = await row.evaluate((e) => Math.max(e.scrollWidth - e.clientWidth, document.documentElement.scrollWidth - innerWidth));
              assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
              assert.deepEqual(errors, []);
            } finally {
              if (process.env.ARTIFACT_DIR && lang === "zh") {
                await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
                const p = ctx.pages()[0];
                const box = await p?.locator(".rt-acts").first().evaluate((e) => { const r = e.getBoundingClientRect(); return { x: Math.max(0, r.left - 8), y: Math.max(0, r.top - 8), width: r.width + 16, height: r.height + 16 }; }).catch(() => null);
                if (box) await p.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `codex-own-${engine}-${live ? "live" : "tally"}-${width}.png`), clip: box }).catch(() => {});
              }
              await ctx.close();
            }
          });
        }
      }
    }
  });
}
