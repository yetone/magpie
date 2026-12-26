// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (v0.1.6660, Docker, zh): on the Routing page the fold of
// four WorkBuddy AI accounts read its model chip, deepseek-v4.1-flash, and
// right after it "deepseek-v4.1-flash token（估算） 314,809,226 / 400,000,000":
// the model twice on one row, where every other row says its chip and then
// "积分 41.13 / 160" or "剩余 45.7%". A row that names the model in its chip
// now names the window without it ("token（估算） 314,809,226 / …"): the
// fold's figure, each account's row opened under it (its figure, the window
// a known seat went by), and a seat of the model's alias
// (deepseek-v4.1-flash-sg), which the window counts too. Where nothing
// beside the window names the model, it keeps its whole name: every row's
// hover and the Accounts and keys list. In every language, both engines, at
// a window's width and at 420px; the API is faked.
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
const P = "workbuddy-ai", NAME = "WorkBuddy AI", M = "deepseek-v4.1-flash", SG = "deepseek-v4.1-flash-sg";
const FLASH = [M, SG];
const EST = "deepseek-v4.1-flash tokens (est.)";
const day = iso(now + 7 * 3600e3);
// the plugin's window as WorkBuddy AI's card says it (FREE_WINDOW_AI): the
// ledger's count of the model's day against ~100M, set aside
const est = (amount) => ({ name: EST, used: amount / 1e6, amount, limit: 1e8, unit: "", display: "", resetsAt: day, period: 86400, aside: true, forModels: FLASH });
// chen's four: 314,809,226 together
const SPENT = [91234567, 80000000, 73574659, 70000000];
const card = (user, amount) => ({ provider: P, name: NAME, user, plan: "Free", readAt: iso(now), windows: [est(amount)], models: [...FLASH, "glm-5.1"] });
const USERS = ["a@example.com", "b@example.com", "c@example.com", "d@example.com"];
const CARDS = [...USERS.map((u, i) => card(u, SPENT[i])), card("e@example.com", 1234567)];

function order() {
  const seat = (q, model) => ({ id: `${P}@${q.user}`, provider: P, name: NAME, who: q.user, kind: "account", plan: "Free", model });
  // the four weighed by the window, as routing goes by it; the alias's
  // seat not weighed by it, so its row says its card's first window
  return [
    ...CARDS.slice(0, 4).map((q) => ({ ...seat(q, M), known: true, used: q.windows[0].used, usedWindow: EST, usedRenews: day, amount: q.windows[0].amount, limit: 1e8 })),
    { ...seat(CARDS[4], SG), known: false },
  ];
}

function serve(lang) {
  const accts = order();
  const route = (id, model, order) => ({
    id, seq: id, time: iso(now - 2000 * id), agent: "claude", model, provider: P, done: true, status: 200, ms: 900, tokens: 1500,
    order, tries: [{ id: order[0].id, model, start: iso(now - 2000 * id), done: true, ms: 800, status: 200 }],
  });
  // one request: the four, then the alias's seat as its fallback
  const routes = [route(7, M, accts)];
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
      return json({ mine: true, now: new Date().toISOString(), seq: 7, totals: { requests: 1, rerouted: 0, errors: 0 }, routes });
    }
    if (url.pathname === "/api/usage/quotas") return json(CARDS);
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
  test(`${engine}: a row that names its model in its chip doesn't name it again in its windows`, async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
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
            recordNavigationErrors(page, engine, errors);
            await page.addInitScript(() => localStorage.setItem("magpie.routingDepth", "models"));
            await page.route("**/*", serve(lang));
            await page.goto("http://magpie.test/?view=routing");
            await page.waitForFunction("typeof quotas !== \"undefined\" && Array.isArray(quotas) && quotas.length > 0", null, { timeout: boot });
            const [bare, whole] = await page.evaluate((e) => [t("tokens (est.)"), winWord(e)], EST);
            assert.ok(!deepseek.test(bare), `${lang}: "tokens (est.)" is said (${bare})`);
            const fold = page.locator(".rt-accts > li.rt-fold", { has: page.locator(".who", { hasText: new RegExp(`^${NAME}$`) }) });
            await fold.waitFor({ timeout: boot });
            if (await fold.evaluate((e) => e.classList.contains("open"))) await fold.click();
            await page.waitForFunction(() => [...document.querySelectorAll(".rt-accts > li.rt-fold:not(.open)")].some((l) => l.querySelector(":scope > em")?.title), null, { timeout: boot });

            // the fold, closed: its chip names the model, its figure the
            // window alone, the four's count together; its hover the
            // window's whole name
            const [chip, head, tip] = await fold.evaluate((e) => [e.querySelector(".mdl").textContent, e.querySelector(":scope > em").textContent, e.querySelector(":scope > em").title]);
            assert.equal(chip, M);
            const said = await page.evaluate((n) => countFormat.format(n) + " / " + countFormat.format(4e8), SPENT.reduce((a, b) => a + b));
            assert.ok(!deepseek.test(head), `${lang}: the fold says ${M} again: ${head}`);
            assert.ok(head.startsWith(bare + " " + said), `${lang}: the fold's figure is "${bare} ${said}…" (${head})`);
            assert.ok(tip.includes(whole), `${lang}: the fold's hover names the window whole (${tip})`);
            const foldWins = await fold.evaluate((e) => [...e.querySelectorAll(":scope > .wins > span")].map((s) => s.textContent));
            assert.deepEqual(foldWins.filter((s) => deepseek.test(s)), [], `${lang}: the fold's windows line`);
            if (process.env.ARTIFACT_DIR) await page.locator(".rt-accts").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `named-once-${engine}-${lang}-${width}-folded.png`) });

            // the alias's seat, a row of its own: its figure is the window
            // its card has, which counts the alias too
            const alias = page.locator('.rt-accts > li[title^="workbuddy-ai@e@example.com"]');
            await alias.waitFor({ timeout: boot });
            const [aChip, aSt, aTip] = await alias.evaluate((li) => [li.querySelector(".mdl").textContent, li.querySelector(":scope > em").textContent, li.title]);
            assert.equal(aChip, SG);
            assert.ok(aSt.startsWith(bare + " "), `${lang}: the ${SG} seat's figure is the window alone (${aSt})`);
            assert.ok(aTip.includes(whole), `${lang}: the ${SG} seat's hover names the window whole (${aTip})`);

            // opened, each account's row says its own figure the same way
            await fold.click();
            await page.waitForFunction(() => document.querySelector(".rt-accts > li.rt-fold.open"));
            await page.waitForFunction((n) => [...document.querySelectorAll('.rt-accts > li[title^="workbuddy-ai@"]')].filter((l) => l.offsetParent && l.querySelector(".mdl")?.textContent === n).length === 4, M, { timeout: boot });
            for (const [i, who] of USERS.entries()) {
              const seat = page.locator(`.rt-accts > li[title^="workbuddy-ai@${who}"]`);
              const [st, wins, title] = await seat.evaluate((li) => [li.querySelector(":scope > em").textContent, [...li.querySelectorAll(".wins > span")].map((s) => s.textContent), li.title]);
              const own = await page.evaluate((n) => countFormat.format(n) + " / " + countFormat.format(1e8), SPENT[i]);
              assert.ok(!deepseek.test(st) && !wins.some((s) => deepseek.test(s)), `${lang} ${who}: the row says ${M} again: ${st} / ${wins}`);
              assert.ok(st.startsWith(bare + " " + own), `${lang} ${who}: its figure is "${bare} ${own}…" (${st})`);
              assert.ok(title.includes(whole), `${lang} ${who}: its hover names the window whole (${title})`);
            }
            if (process.env.ARTIFACT_DIR) await page.locator(".rt-accts").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `named-once-${engine}-${lang}-${width}-open.png`) });

            // the Accounts and keys list names no model beside the window:
            // it keeps its whole name
            const act = page.locator(".rt-act", { hasText: "a@example.com" }).first();
            await act.waitFor({ timeout: boot });
            await page.waitForFunction(() => [...document.querySelectorAll(".rt-act")].some((a) => a.textContent.includes("a@example.com") && a.querySelector(".wq")));
            assert.ok((await act.locator(".wq").textContent()).includes(whole), `${lang}: the Accounts list names the window whole`);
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
