// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (v0.1.5477): a minimax-m4 route through WorkBuddy AI
// accounts said, beside each account's credits, "deepseek-v4.1-flash
// tokens (est.) 65,230,295 / 100,000,000 · 65.2% left · renews in 7h", a
// window the plugin binds to deepseek-v4.1-flash alone. The card now
// says which of its models each window counts (models, forModels), and
// a seat shows only the windows of the model it was weighed for and the
// account's own: the fold of two minimax-m4 accounts, closed (its figure
// and every window on hover) and open (each seat's lines and hover). A
// seat weighed for deepseek-v4.1-flash keeps its window, and so does one
// for a model the card doesn't list, which isn't known. The Accounts and
// keys list, an account's whole card across models, still lists it, as
// the Usage page and the provider's editor do. In every language, at a
// window's width and at 420px, in both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const credits = (name, amount, limit, aside) => ({ name, used: (100 * amount) / limit, amount, limit, unit: "credits", resetsAt: iso(now + 5 * 86400e3), ...(aside ? { aside: true } : {}) });
// an account as the WorkBuddy plugin says it on a Free plan: its credits,
// and the day's tokens of the one model they are counted for
const card = (user) => ({
  provider: "workbuddy-ai", name: "WorkBuddy AI", user, plan: "Free", readAt: iso(now),
  models: ["minimax-m4", "deepseek-v4.1-flash", "glm-5"],
  windows: [
    credits("Credits", 120, 400, true),
    credits("Total credits", 120, 400),
    { name: "deepseek-v4.1-flash tokens (est.)", used: 65.230295, amount: 65230295, limit: 100000000, unit: "tokens", resetsAt: iso(now + 7 * 3600e3), aside: true, forModels: ["deepseek-v4.1-flash"] },
  ],
});
const users = ["c@example.com", "d@example.com", "e@example.com", "g@example.com"];
const cards = users.map(card);
// c and d weighed for the route's minimax-m4 (a fold of two, with Expand
// at Models), e for deepseek-v4.1-flash, g for a model its card doesn't list
const modelOf = { "c@example.com": "minimax-m4", "d@example.com": "minimax-m4", "e@example.com": "deepseek-v4.1-flash", "g@example.com": "kimi-k3" };
const accts = users.map((who) => ({ id: `workbuddy-ai@${who}`, provider: "workbuddy-ai", name: "WorkBuddy AI", who, kind: "account", model: modelOf[who], known: true, used: 30, amount: 120, limit: 400, usedWindow: "Total credits", plan: "Free" }));
const route = {
  id: 7, seq: 7, time: iso(now - 2000), agent: "claude", model: "minimax-m4", provider: "workbuddy-ai", done: true, status: 200, ms: 900, tokens: 1500,
  order: accts, tries: [{ id: accts[0].id, model: "minimax-m4", start: iso(now - 2000), done: true, ms: 800, status: 200 }],
};

function serve(lang) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft: true } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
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

// the page's boot under the whole suite's load (#3478)
const boot = 15000;
const deepseek = /deepseek/i;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a seat shows the windows of the model it was weighed for, not another model's`, async (t) => {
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
            // two accounts fold, closed, as chen's do with Expand at Models
            await page.addInitScript(() => localStorage.setItem("magpie.routingDepth", "models"));
            await page.route("**/*", serve(lang));
            await page.goto("http://magpie.test/?view=routing");
            await page.waitForFunction("typeof quotas !== \"undefined\" && Array.isArray(quotas) && quotas.length > 0", null, { timeout: boot });
            const total = await page.evaluate(() => t("Total credits"));
            // the fold, closed: its figure is the Total credits, and its
            // hover every window the two accounts' minimax-m4 counts
            const fold = page.locator(".rt-accts > li.rt-fold").first();
            await page.waitForFunction((w) => [...document.querySelectorAll(".rt-accts > li.rt-fold:not(.open) em")].some((e) => e.textContent.startsWith(w + " ") && e.title), total, { timeout: boot });
            const [text, tip] = await fold.evaluate((e) => [e.querySelector("em").textContent, e.querySelector("em").title]);
            assert.ok(!deepseek.test(text) && !deepseek.test(tip), `${lang}: the fold says another model's window: ${text} / ${tip}`);
            assert.ok(tip.split("\n").some((l) => l.startsWith(total + " ")), `${lang}: the Total credits on hover (${tip})`);
            // opened, each account's seat: its lines and its hover
            await fold.click();
            await page.waitForFunction(() => document.querySelector(".rt-accts > li.rt-fold.open"));
            const seat = (who) => page.locator(`.rt-accts > li[title^="workbuddy-ai@${who}"]`);
            await page.waitForFunction(() => [...document.querySelectorAll('.rt-accts > li[title^="workbuddy-ai@"]')].filter((l) => l.offsetParent).length === 4, null, { timeout: boot });
            const said = (who) => seat(who).evaluate((li) => [li.title, ...[...li.querySelectorAll(".wins > span")].map((s) => s.textContent + "\n" + s.title), li.querySelector(".st")?.textContent || ""]);
            for (const who of ["c@example.com", "d@example.com"]) {
              const got = await said(who);
              assert.deepEqual(got.filter((s) => deepseek.test(s)), [], `${lang} ${who}: a minimax-m4 seat says deepseek-v4.1-flash's window`);
              assert.ok(got[0].split("\n").some((l) => l.startsWith(total + " ")), `${lang} ${who}: its Total credits on hover (${got[0]})`);
            }
            // weighed for deepseek-v4.1-flash, the window is its own; for a
            // model the card doesn't list, which it counts isn't known
            for (const who of ["e@example.com", "g@example.com"]) {
              const got = await said(who);
              assert.ok(deepseek.test(got[0]), `${lang} ${who}: the deepseek-v4.1-flash window on hover (${got[0]})`);
            }
            // the Accounts and keys list is the account's whole card
            const act = page.locator(".rt-act", { hasText: "c@example.com" }).first();
            await act.waitFor({ timeout: boot });
            await page.waitForFunction(() => [...document.querySelectorAll(".rt-act")].some((a) => a.textContent.includes("c@example.com") && a.querySelector(".wq")));
            assert.ok(deepseek.test(await act.locator(".wq").evaluate((e) => e.textContent + "\n" + (e.title || ""))), `${lang}: the Accounts list keeps the account's every window`);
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
