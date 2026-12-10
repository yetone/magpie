// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (#help, 2026-12-02): three Command Code accounts in the
// group "DeepSeek V4.1 Flash cc", each with a 5 hours window, the month's
// credits and a week. One had its 5 hours used up: its row said so in red
// ("额度用尽 · 13:58 恢复 · 还有 3 小时 59 分钟"), and its bar was empty, as
// the bar was the 5 hours, though 3.59 / 10 of its credits (35.9%) and
// 39.1% of its week were left. The others' bars said their credits,
// 24.8% and 100% left. A plan's bar is now its longest window that stops
// the account, its credits here, not a short one used up; the red words
// stay as they were. The fold's bar is the three accounts' credits added
// up (16.07 / 30 left), and the row's words name the window its bar is.
// A second set has the third account's 5 hours its fullest (10% used, the
// window routing went by): its row names its credits and its bar is
// theirs. The groups page's line is the credits too. Chen's numbers, in
// each engine, in English and Chinese, at a window's width and at 420px,
// what is left and what is used.
// ARTIFACT_DIR=<dir> keeps a screenshot of each.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const P = "commandcode-plan", NAME = "Command Code", M = "deepseek/deepseek-v4.1-flash";
// the used-up 5 hours is back in 3h 59m, as chen's row said
const back = iso(now + (3 * 60 + 59) * 60e3 + 30e3);
const credits = iso(now + 4 * 24 * 3600e3), week = iso(now + 5 * 24 * 3600e3);
// an account as the Command Code plugin says it: its 5 hours, the month's
// credits (spent of 10) and its week, in that order
const card = (user, five, spent, weekly, fiveAt) => ({
  provider: P, name: NAME, user, plan: "Pro", readAt: iso(now),
  windows: [
    { name: "5 hours", used: five, resetsAt: fiveAt || iso(now + 2 * 3600e3) },
    { name: "Credits", used: spent * 10, display: `${spent} / 10 credits`, amount: spent, limit: 10, unit: "credits", resetsAt: credits },
    { name: "Weekly", used: weekly, resetsAt: week },
  ],
});
// chen's: a 5 hours used up, 3.59 / 10 credits left, 39.1% of its week;
// 2.48 / 10 credits left (24.8%); all 10 left (100%). sets.five has the
// third's 5 hours its fullest
const sets = {
  chen: [card("a@example.com", 100, 6.41, 60.9, back), card("b@example.com", 60, 7.52, 40), card("c@example.com", 0, 0, 0)],
  five: [card("a@example.com", 100, 6.41, 60.9, back), card("b@example.com", 60, 7.52, 40), card("c@example.com", 10, 0, 2)],
};
// what the trace says of each: the window routing went by (its fullest),
// and the first resting till its 5 hours is back
function order(cards) {
  return cards.map((q, i) => {
    const w = q.windows.reduce((a, b) => (b.used > a.used ? b : a));
    return {
      id: `${P}@${q.user}`, provider: P, name: NAME, who: q.user, kind: "account", model: M, known: true, plan: "Pro",
      used: w.used, usedWindow: w.name, usedRenews: w.resetsAt, ...(w.limit ? { amount: w.amount, limit: w.limit, unit: w.unit } : {}),
      ...(i === 0 ? { rest: { why: "quota", status: 429, until: back, key: `${P}@${q.user}`, for: 3600e9 } } : {}),
    };
  });
}
const models = [{ id: `${P}/${M}`, name: "DeepSeek V4.1 Flash", providerName: NAME, icon: "generic" }];
const groups = [{ id: "dsf", name: "DeepSeek V4.1 Flash cc", members: models.map((m) => m.id), ready: true, memberInfo: [{ id: models[0].id, ready: true, provider: P, name: NAME }] }];

function serve(lang, quotaLeft, cards) {
  const accts = order(cards);
  const route = {
    id: 7, seq: 7, time: iso(now - 2000), agent: "claude", model: M, provider: P, done: true, status: 200, ms: 900, tokens: 1500,
    order: accts, tries: [{ id: accts[1].id, model: M, start: iso(now - 2000), done: true, ms: 800, status: 200 }],
  };
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft } };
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
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;
const filled = (li) => li.evaluate((e) => { const b = e.querySelector(".rt-pbar") || e.querySelector(".bar"); const i = b.querySelector("i"); return (100 * i.getBoundingClientRect().width) / b.getBoundingClientRect().width; });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a Command Code account's bar is its credits, not its 5 hours used up, and the fold's their total`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh"]) {
      for (const width of [1100, 420]) {
        for (const quotaLeft of [true, false]) {
          for (const set of Object.keys(sets)) {
            await t.test(`${lang} at ${width}px, ${quotaLeft ? "left" : "used"}, ${set}`, async () => {
              const cards = sets[set];
              const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
              try {
                const page = await ctx.newPage();
                page.setDefaultTimeout(5000);
                page.setDefaultNavigationTimeout(60000);
                const errors = [];
                recordNavigationErrors(page, engine, errors);
                // the accounts fold under their provider with Expand at Models
                await page.addInitScript(() => localStorage.setItem("magpie.routingDepth", "models"));
                await page.route("**/*", serve(lang, quotaLeft, cards));
                await page.goto("http://magpie.test/?view=routing");
                const fold = page.locator(".rt-accts > li.rt-fold", { has: page.locator(".who", { hasText: new RegExp(`^${NAME}$`) }) });
                await fold.waitFor({ timeout: boot });
                await page.waitForFunction("typeof quotas !== \"undefined\" && Array.isArray(quotas) && quotas.length > 0", null, { timeout: boot });
                const [creditsName, usedUp] = await page.evaluate(() => [t("Credits"), t("quota used up")]);

                // opened: each account's own row, its bar its credits
                if (!(await fold.evaluate((e) => e.classList.contains("open")))) await fold.click();
                await page.waitForFunction((p) => [...document.querySelectorAll(`.rt-accts > li[title^="${p}@"]`)].filter((l) => l.offsetParent).length === 3, P);
                // the rows' words are drawn on the trace's next pass: wait for the rest
                await page.waitForFunction(([p, w]) => [...document.querySelectorAll(`.rt-accts > li[title^="${p}@a@"] > em`)].some((e) => e.textContent.startsWith(w)), [P, usedUp]);
                const rows = await page.$$eval(`.rt-accts > li[title^="${P}@"]`, (ls) => ls.filter((l) => l.offsetParent).map((l) => ({
                  id: l.title.split("\n")[0], rest: l.classList.contains("rest"), nobar: l.classList.contains("nobar"),
                  w: parseFloat(l.querySelector(".bar > i").style.width), st: l.querySelector(":scope > em").textContent })));
                assert.equal(rows.length, 3, "its three accounts opened");
                for (const q of cards) {
                  const row = rows.find((x) => x.id === `${P}@${q.user}`), c = q.windows[1];
                  const want = quotaLeft ? 100 - c.used : c.used;
                  assert.ok(row && !row.nobar && Math.abs(row.w - want) <= 0.5, `${lang} ${q.user}: its bar is its credits, ${want}% (${row?.w}%)`);
                  if (q === cards[0]) {
                    // the 5 hours used up is said in red, as before
                    assert.ok(row.rest && row.st.startsWith(usedUp + " · "), `${lang} ${q.user}: "${row.st}" is its rest, ${usedUp}`);
                    continue;
                  }
                  // the second answered the request, and its row says so
                  if (q === cards[1]) continue;
                  // the words name the window the bar is: "Credits 10 / 10 · 100% left"
                  const count = await page.evaluate(([n, o]) => countFormat.format(n) + " / " + countFormat.format(o), [quotaLeft ? 10 - c.amount : c.amount, 10]);
                  assert.ok(row.st.startsWith(creditsName + " " + count), `${lang} ${q.user}: "${row.st}" names its credits, ${count}`);
                }
                if (process.env.ARTIFACT_DIR) await page.locator(".rt-accts").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `rows-${engine}-${lang}-${width}-${quotaLeft ? "left" : "used"}-${set}.png`) });

                // folded: the three accounts' credits added up, 16.07 / 30 left
                await fold.click();
                await page.waitForFunction((n) => [...document.querySelectorAll(".rt-accts > li.rt-fold:not(.open)")].some((l) => l.querySelector(".who")?.textContent === n && l.querySelector("em")?.textContent), NAME);
                const left = cards.reduce((n, q) => n + 10 - q.windows[1].amount, 0), share = (100 * left) / 30;
                const text = await fold.evaluate((e) => e.querySelector("em").textContent);
                const said = await page.evaluate(([n, o]) => countFormat.format(n) + " / " + countFormat.format(o), [quotaLeft ? left : 30 - left, 30]);
                assert.ok(text.startsWith(creditsName + " " + said), `${lang}: the fold says the credits, ${said} (${text})`);
                assert.ok(!(await fold.evaluate((e) => e.classList.contains("nobar"))), "the fold has a bar");
                const got = await filled(fold), exp = quotaLeft ? share : 100 - share;
                assert.ok(Math.abs(got - exp) <= 1.5, `${lang}: the fold's bar is ${exp.toFixed(1)}% (${got.toFixed(1)}%)`);
                const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
                assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
                if (process.env.ARTIFACT_DIR) await page.locator(".rt-accts").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `fold-${engine}-${lang}-${width}-${quotaLeft ? "left" : "used"}-${set}.png`) });

                // the groups page: the provider's line is its credits left too
                await page.goto("http://magpie.test/?view=groups");
                await page.waitForFunction(() => document.querySelectorAll("#view-groups .rt-group .rt-gquota").length === 1, null, { timeout: boot });
                const line = page.locator(`#view-groups .rt-gquota[data-provider="${P}"]`);
                const fig = await line.locator(".fig").textContent();
                const total = await page.evaluate((l) => countFormat.format(l) + " / " + countFormat.format(30), left);
                assert.ok(fig.includes(total), `${lang}: the group's line ${fig} says ${total}`);
                assert.ok(Math.abs((await filled(line)) - share) <= 1.5, `${lang}: the group's bar is what is left of the credits`);
                assert.deepEqual(errors, []);
              } finally {
                await ctx.close();
              }
            });
          }
        }
      }
    }
  });
}
