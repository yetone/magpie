// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (v0.1.5564): in a routing group of three Command Code
// accounts, the one held at the 90% usage cap set on it said "held at its
// 90% usage cap" and lost its bar, while 8.4% of its credits were still
// there; the two beside it, all but used up, kept theirs. A seat held at
// its cap keeps its bar, of what its plan has left as every seat's bar
// is, and its words say it is held. One whose plan doesn't list the
// model, with no figure, still has none. In every language, at a
// window's width and at 420px, in both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const P = "commandcode-plan";
const acct = (who, extra = {}) => ({ id: `${P}@${who}`, provider: P, name: "Command Code", who, kind: "account", model: "minimax-m4", plan: "Pro", ...extra });
// the Usage page's reading of each: its five hours, its credits, its week
const card = (user, credits, week) => ({
  provider: P, name: "Command Code", user, plan: "Pro", readAt: iso(now),
  windows: [
    { name: "5h", used: 8.5, resetsAt: iso(now + 3 * 3600e3) },
    { name: "Credits", used: 100 - credits * 10, amount: 10 - credits, limit: 10, unit: "credits", resetsAt: iso(now + 7 * 3600e3) },
    { name: "Weekly", used: 100 - week, resetsAt: iso(now + 4 * 86400e3) },
  ],
});
const cards = [card("a@example.com", 0.84, 27.2), card("b@example.com", 4.5, 1), card("c@example.com", 1.4, 1)];
const group = { id: "minimax-m4-cc", name: "MiniMax-M4 cc", routing: "order", members: [`${P}/minimax-m4`] };
const route = {
  id: 1, seq: 1, time: iso(now - 30e3), agent: "claude", model: "minimax-m4-cc", provider: P, done: true, status: 200, ms: 900, tokens: 1200, group,
  order: [acct("b@example.com", { known: true, used: 99, usedWindow: "Weekly" }), acct("c@example.com", { known: true, used: 99, usedWindow: "Weekly" })],
  left: [
    acct("a@example.com", { unlisted: true, capped: 90, used: 91.6 }),
    // its plan doesn't list the model: never asked, never drawn
    acct("free@example.com", { unlisted: true }),
  ],
  tries: [{ id: `${P}@b@example.com`, model: "minimax-m4", start: iso(now - 30e3), done: true, status: 200, ms: 900 }],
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

// the page's boot under the whole suite's load (#3478)
const boot = 15000;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a seat held at its usage cap keeps its bar, saying it is held`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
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
            await page.waitForFunction("typeof quotas !== \"undefined\" && Array.isArray(quotas) && quotas.length > 0", null, { timeout: boot });
            const held = await page.evaluate(() => t("held at its {cap}% usage cap", { cap: 90 }));
            const seat = (who) => page.locator(`.rt-accts > li[title^="${P}@${who}"]`);
            await page.waitForFunction(([p, w]) => [...document.querySelectorAll(`.rt-accts > li[title^="${p}@"]`)].some((l) => l.offsetParent && l.querySelector("em")?.textContent.startsWith(w)), [P, held], { timeout: boot });
            const look = (who) => seat(who).evaluate((li) => ({ st: li.querySelector("em")?.textContent.trim(), nobar: li.classList.contains("nobar"), left: li.classList.contains("left"), fill: parseFloat(li.querySelector(".bar i")?.style.width || "0"), shown: !!li.querySelector(".bar")?.getClientRects().length }));
            const a = await look("a@example.com");
            assert.ok(a.st.startsWith(held), `${lang}: the held seat says so (${a.st})`);
            assert.ok(a.left, `${lang}: the held seat is drawn faded`);
            assert.ok(!a.nobar && a.shown, `${lang}: the held seat keeps its bar (${JSON.stringify(a)})`);
            // what its plan has left, its credits' 8.4%
            assert.ok(Math.abs(a.fill - 8.4) < 0.01, `${lang}: its bar is what is left (${a.fill}%)`);
            for (const who of ["b@example.com", "c@example.com"]) {
              const b = await look(who);
              assert.ok(!b.nobar && b.shown && b.fill > 0, `${lang} ${who}: its bar (${JSON.stringify(b)})`);
            }
            assert.equal(await seat("free@example.com").count(), 0, `${lang}: a seat whose plan doesn't list the model isn't drawn`);
            if (width < 560) await page.locator(".rt.max560 .rt-accts.max460").waitFor();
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
