// Run with Node's test runner and Playwright on the module path; see README.md.
// The Routing page's bars over WorkBuddy and WorkBuddy AI accounts were
// empty though their credits were mostly left (chen on Discord, v0.1.5178).
// WorkBuddy says three windows: its plan's credits and the extra ones, both
// set aside, and the Total credits, which is what stops an account. The
// fold's bar was the fullest window, the plan's credits used up, and
// aside never reached the page. Now a fold's bar and figure, and a
// group's line for the provider, are the window that stops the accounts:
// the Total credits, 5,926.3 / 8,216 and 185.89 / 510 left, as chen's
// screenshot said them. A WorkBuddy AI account with no extra credits has
// only its plan's, which stop it, and isn't added to the others' total.
// The bar is what is left or what is used, as the page's toggle says, and
// the accounts' own rows, opened, have bars too. Chen's numbers, in each
// engine, in English and Chinese, at a window's width and at 420px, with
// Expand at Models (two accounts fold). The row says that one window, not
// each of them one after another as chen's four lines did (B2); every
// window is on hover.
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
const reset = iso(now + (7 * 60 + 34) * 60e3);
const names = { workbuddy: "WorkBuddy", "workbuddy-ai": "WorkBuddy AI" };
const win = (name, amount, limit, aside) => ({ name, used: (100 * amount) / limit, amount, limit, unit: "credits", display: `${amount} / ${limit}`, resetsAt: reset, ...(aside ? { aside: true } : {}) });
// an account as the WorkBuddy plugin says it: the plan's credits and the
// extra ones set aside, the Total credits of both; with no extra credits,
// the plan's alone, which stop it
const card = (provider, user, plan, extra) => ({
  provider, name: names[provider], user, plan: "Pro", readAt: iso(now),
  windows: extra ? [win("Credits", plan, plan, true), win("Extra credits", extra[0], extra[1], true), win("Total credits", plan + extra[0], plan + extra[1])] : [win("Credits", plan, plan)],
});
// chen's: WorkBuddy 0 / 1,000 of its plan's credits left, 5,926.3 / 7,216
// extra, 5,926.3 / 8,216 in all, two accounts; WorkBuddy AI 0 / 400,
// 185.89 / 210 extra, 185.89 / 510 in all, four accounts (400 + 210 is
// 610: one of them has no extra credits)
const cards = [
  card("workbuddy", "a@example.com", 500, [1000, 5000]),
  card("workbuddy", "b@example.com", 500, [289.7, 2216]),
  card("workbuddy-ai", "c@example.com", 100, [10, 100]),
  card("workbuddy-ai", "d@example.com", 100, [4.11, 50]),
  card("workbuddy-ai", "e@example.com", 100, [10, 60]),
  card("workbuddy-ai", "f@example.com", 100),
];
// what is left of the Total credits, and its share
const want = { WorkBuddy: { left: 5926.3, of: 8216 }, "WorkBuddy AI": { left: 185.89, of: 510 } };
// the trace's accounts, each with the window that stops it, as routing reads it
const stop = (q) => q.windows.find((w) => !w.aside);
const accts = cards.map((q) => ({ id: `${q.provider}@${q.user}`, provider: q.provider, name: q.name, who: q.user, kind: "account", model: "glm-5", known: true, used: stop(q).used, amount: stop(q).amount, limit: stop(q).limit, usedWindow: stop(q).name, plan: "Pro" }));
const route = {
  id: 7, seq: 7, time: iso(now - 2000), agent: "claude", model: "glm-5", provider: "workbuddy", done: true, status: 200, ms: 900, tokens: 1500,
  order: accts, tries: [{ id: accts[0].id, model: "glm-5", start: iso(now - 2000), done: true, ms: 800, status: 200 }],
};
const models = ["workbuddy/glm-5", "workbuddy-ai/glm-5"].map((id) => ({ id, name: "glm-5", providerName: names[id.split("/")[0]], icon: "generic" }));
const groups = [{ id: "glm", name: "GLM-5", members: models.map((m) => m.id), ready: true, memberInfo: models.map((m) => ({ id: m.id, ready: true, provider: m.id.split("/")[0], name: m.providerName })) }];

function serve(lang, quotaLeft) {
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
  test(`${engine}: a fold's bar and a group's line are WorkBuddy's Total credits, not its plan's used up`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh"]) {
      for (const width of [1100, 420]) {
        for (const quotaLeft of [true, false]) {
          await t.test(`${lang} at ${width}px, ${quotaLeft ? "left" : "used"}`, async () => {
            const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
            try {
              const page = await ctx.newPage();
              page.setDefaultTimeout(5000);
              page.setDefaultNavigationTimeout(60000);
              const errors = [];
              // saved.js's read a moment after the page opens can start as
              // the Routing page goes away for the groups page; WebKit
              // reports that read as an access-control page error (#9242)
              recordNavigationErrors(page, engine, errors);
              // two accounts fold as chen's do with Expand at Models
              await page.addInitScript(() => localStorage.setItem("magpie.routingDepth", "models"));
              await page.route("**/*", serve(lang, quotaLeft));
              await page.goto("http://magpie.test/?view=routing");
              const fold = (name) => page.locator(".rt-accts > li.rt-fold", { has: page.locator(".who", { hasText: new RegExp(`^${name}$`) }) });
              for (const name of Object.keys(want)) await fold(name).waitFor({ timeout: boot });
              await page.waitForFunction("typeof quotas !== \"undefined\" && Array.isArray(quotas) && quotas.length > 0", null, { timeout: boot });
              const total = await page.evaluate(() => t("Total credits"));
              for (const name of Object.keys(want)) {
                const f = fold(name);
                // opened, each account's own row has its bar, but the one
                // with its plan's credits alone, used up
                if (!(await f.evaluate((e) => e.classList.contains("open")))) await f.click();
                await page.waitForFunction((n) => [...document.querySelectorAll(".rt-accts > li.rt-fold.open .who")].some((e) => e.textContent === n), name);
                const p = cards.find((q) => q.name === name).provider;
                await page.waitForFunction((p) => [...document.querySelectorAll(`.rt-accts > li[title^="${p}@"]`)].some((l) => l.offsetParent), p);
                const kids = await page.$$eval(`.rt-accts > li[title^="${p}@"]`, (ls) => ls.filter((l) => l.offsetParent).map((l) => [l.title.split("\n")[0], l.classList.contains("nobar"), parseFloat(l.querySelector(".bar > i").style.width)]));
                const mine = accts.filter((a) => a.provider === p);
                assert.equal(kids.length, mine.length, `${name}: its accounts opened`);
                for (const [id, nobar, w] of kids) {
                  const a = mine.find((x) => x.id === id);
                  assert.ok(!nobar && Math.abs(w - (quotaLeft ? 100 - a.used : a.used)) <= 1, `${id}: its own bar, of its ${a.usedWindow} (${w}%)`);
                }
                await f.click();
                await page.waitForFunction((n) => [...document.querySelectorAll(".rt-accts > li.rt-fold:not(.open) .who")].some((e) => e.textContent === n), name);
                const { left, of } = want[name];
                const share = (100 * left) / of;
                await page.waitForFunction(([n, w]) => [...document.querySelectorAll(".rt-accts > li.rt-fold:not(.open)")].some((l) => l.querySelector(".who")?.textContent === n && l.querySelector("em")?.textContent.startsWith(w)), [name, total]);
                const text = await f.evaluate((e) => e.querySelector("em").textContent);
                assert.ok(text.startsWith(total + " "), `${lang} ${name}: the figure is the Total credits (${text})`);
                const said = await page.evaluate(([l, o]) => countFormat.format(l) + " / " + countFormat.format(o), [quotaLeft ? left : of - left, of]);
                assert.ok(text.includes(said), `${lang} ${name}: ${text} says ${said}`);
                // one window on the row, chen's four lines of every window
                // on hover (chen on Discord, B2)
                const [plan, extra] = await page.evaluate(() => [t("Credits"), t("Extra credits")]);
                const tip = await f.evaluate((e) => e.querySelector("em").title);
                assert.ok(!text.includes(extra) && text.split(" · ").filter((p) => p.startsWith(plan + " ")).length === 0, `${lang} ${name}: one window on the row (${text})`);
                for (const w of [total, plan, extra]) assert.ok(tip.split("\n").some((l) => l.startsWith(w + " ")), `${lang} ${name}: ${w} on hover (${tip})`);
                assert.ok(!(await f.evaluate((e) => e.classList.contains("nobar"))), `${name}: a bar`);
                const got = await filled(f);
                const exp = quotaLeft ? share : 100 - share;
                assert.ok(Math.abs(got - exp) <= 1.5, `${lang} ${name}: the bar is ${exp.toFixed(1)}% (${got.toFixed(1)}%)`);
              }
              const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
              assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
              if (process.env.ARTIFACT_DIR) await page.locator(".rt-accts").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `fold-${engine}-${lang}-${width}-${quotaLeft ? "left" : "used"}.png`) });

              // the groups page: one line a provider, what is left of its Total credits
              await page.goto("http://magpie.test/?view=groups");
              await page.waitForFunction(() => document.querySelectorAll("#view-groups .rt-group .rt-gquota").length === 2, null, { timeout: boot });
              for (const p of ["workbuddy", "workbuddy-ai"]) {
                const line = page.locator(`#view-groups .rt-gquota[data-provider="${p}"]`);
                const { left, of } = want[names[p]];
                const fig = await line.locator(".fig").textContent();
                const said = await page.evaluate(([l, o]) => countFormat.format(l) + " / " + countFormat.format(o), [left, of]);
                assert.ok(fig.includes(said), `${lang} ${p}: ${fig} says ${said}`);
                const got = await filled(line);
                assert.ok(Math.abs(got - (100 * left) / of) <= 1.5, `${lang} ${p}: the bar is what is left (${got.toFixed(1)}%)`);
              }
              if (process.env.ARTIFACT_DIR) await page.locator("#view-groups .rt-group").first().screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-${engine}-${lang}-${width}-${quotaLeft ? "left" : "used"}.png`) });
              assert.deepEqual(errors, []);
            } finally {
              await ctx.close();
            }
          });
        }
      }
    }
  });
}
