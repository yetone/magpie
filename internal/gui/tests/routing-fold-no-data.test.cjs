// Run with Node's test runner and Playwright on the module path; see README.md.
// ywxzm03 on X (#10123): WorkBuddy AI's deepseek-v4.1-flash day is a card
// on an account WorkBuddy refused it ("deepseek-v4.1-flash tokens", 100%
// used, no count), the ledger's estimate on another ("... (est.)", set
// aside), and nothing on the rest. Together it is the figure of the
// accounts that report it, and the others are said as having no data for
// it (mergeQuotas). On the Routing page a fold of five such accounts, and
// the groups page's line of them, keep their bar and figure on Credits:
// the refused accounts' day, which is all that is left of it once what is
// set aside is gone, never says the day is used up for the five, and the
// hover says how many have no data for the day. Every language, both
// engines, at a window's width and at 420px; the API is faked.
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
const P = "workbuddy-ai", NAME = "WorkBuddy AI", M = "deepseek-v4.1-flash";
const FLASH = [M, "deepseek-v4.1-flash-sg"];
const day = iso(now + 5 * 3600e3), month = iso(now + 9 * 24 * 3600e3);
const credits = (spent) => ({ name: "Credits", used: spent / 5, display: `${spent} / 500 credits`, amount: spent, limit: 500, unit: "credits", resetsAt: month });
const refused = { name: "deepseek-v4.1-flash tokens", used: 100, display: "", resetsAt: day, period: 86400, forModels: FLASH };
const est = { name: "deepseek-v4.1-flash tokens (est.)", used: 0.05, amount: 47886, limit: 1e8, display: "47.9K / ~100M", resetsAt: day, period: 86400, aside: true, forModels: FLASH };
const card = (user, windows) => ({ provider: P, name: NAME, user, plan: "Free", readAt: iso(now), windows, models: [...FLASH, "glm-5.1"] });
const CARDS = [
  card("a@example.com", [credits(100), refused]), card("b@example.com", [credits(50), refused]), card("c@example.com", [credits(0), est]),
  card("d@example.com", [credits(0)]), card("e@example.com", [credits(0)]),
];
// the five's credits together: 350 of 2,500 left... used 150 of 2,500
const SPENT = 150, ALL = 2500;
const NO_DATA = { en: "2 more have no data for it", zh: "另有 2 个账号没有这项数据", "zh-TW": "另有 2 個帳號沒有這項資料", ja: "ほかに 2 アカウントはこの項目のデータがなく", de: "2 weitere haben dazu keine Daten" };

function order() {
  return CARDS.map((q) => ({ id: `${P}@${q.user}`, provider: P, name: NAME, who: q.user, kind: "account", model: M, known: true, plan: "Free", used: q.windows[0].used, usedWindow: "Credits", usedRenews: month, amount: q.windows[0].amount, limit: 500, unit: "credits" }));
}
const models = [{ id: `${P}/${M}`, name: "DeepSeek V4.1 Flash", providerName: NAME, icon: "generic" }];
const groups = [{ id: "dsf", name: "DeepSeek V4.1 Flash wb", members: models.map((m) => m.id), ready: true, memberInfo: [{ id: models[0].id, ready: true, provider: P, name: NAME }] }];

function serve(lang) {
  const accts = order();
  const route = {
    id: 7, seq: 7, time: iso(now - 2000), agent: "claude", model: M, provider: P, done: true, status: 200, ms: 900, tokens: 1500,
    order: accts, tries: [{ id: accts[2].id, model: M, start: iso(now - 2000), done: true, ms: 800, status: 200 }],
  };
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft: false } };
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
    if (url.pathname === "/api/usage/quotas") return json(CARDS);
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
  test(`${engine}: a day some accounts have no data for is never their stop, and the hover says how many`, async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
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
            recordNavigationErrors(page, engine, errors);
            await page.addInitScript(() => localStorage.setItem("magpie.routingDepth", "models"));
            await page.route("**/*", serve(lang));
            await page.goto("http://magpie.test/?view=routing");
            const fold = page.locator(".rt-accts > li.rt-fold", { has: page.locator(".who", { hasText: new RegExp(`^${NAME}$`) }) });
            await fold.waitFor({ timeout: boot });
            await page.waitForFunction("typeof quotas !== \"undefined\" && Array.isArray(quotas) && quotas.length > 0", null, { timeout: boot });
            if (await fold.evaluate((e) => e.classList.contains("open"))) await fold.click();
            await page.waitForFunction((n) => [...document.querySelectorAll(".rt-accts > li.rt-fold:not(.open)")].some((l) => l.querySelector(".who")?.textContent === n && l.querySelector(":scope > em")?.title), NAME, { timeout: boot });
            const [creditsName, usedUp] = await page.evaluate(() => [t("Credits"), t("used up")]);
            const said = await page.evaluate(([n, o]) => countFormat.format(n) + " / " + countFormat.format(o), [SPENT, ALL]);
            const head = await fold.evaluate((e) => e.querySelector(":scope > em").textContent);
            assert.ok(head.startsWith(creditsName + " " + said), `${lang}: the fold says the credits, ${said} (${head})`);
            const share = (100 * SPENT) / ALL;
            assert.ok(Math.abs((await filled(fold)) - share) <= 1.5, `${lang}: the fold's bar is the credits used, ${share}%`);
            const wins = await fold.evaluate((e) => [...e.querySelectorAll(":scope > .wins > span")].map((s) => ({ text: s.textContent, title: s.title })));
            assert.ok(!wins.some((w) => w.text.includes(usedUp)), `${lang}: ${JSON.stringify(wins)} says a window is used up`);
            const tip = await fold.evaluate((e) => e.querySelector(":scope > em").title);
            assert.ok(tip.includes(NO_DATA[lang]), `${lang}: the fold's hover ${JSON.stringify(tip)} says ${NO_DATA[lang]}`);
            const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
            assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
            if (process.env.ARTIFACT_DIR) await page.locator(".rt-accts").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `fold-no-data-${engine}-${lang}-${width}.png`) });

            // the groups page: the provider's line is the credits too, and
            // its hover says the day's no-data accounts
            await page.goto("http://magpie.test/?view=groups");
            await page.waitForFunction(() => document.querySelectorAll("#view-groups .rt-group .rt-gquota").length === 1, null, { timeout: boot });
            const line = page.locator(`#view-groups .rt-gquota[data-provider="${P}"]`);
            const fig = await line.locator(".fig").textContent();
            assert.ok(!fig.includes(usedUp), `${lang}: the group's line ${fig}`);
            // (the line's bar is what is left, whichever the figure says)
            assert.ok(Math.abs((await filled(line)) - (100 - share)) <= 1.5, `${lang}: the group's bar is the credits left`);
            assert.ok((await line.getAttribute("title")).includes(NO_DATA[lang]), `${lang}: the group line's hover`);
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }
  });
}
