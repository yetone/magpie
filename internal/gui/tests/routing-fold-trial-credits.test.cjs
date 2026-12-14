// Run with Node's test runner and Playwright on the module path; see README.md.
// A folded fold of Kiro accounts whose month is used up said only "Credits
// 300 / 300 · 100% used", though the accounts go on on their trial credits:
// the trial's figure was on hover alone. Now, its figure used up, the fold
// says each window with some left (Trial credits 300 / 600) on its
// windows line, under its bar, as an account's own row says its windows
// (chen on Discord: beside the figure it ran to two lines). A fold whose
// figure isn't used up says it alone beside its name, as before. In each
// language, at a window's width and at 420px, in both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { settled, reach } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const acct = (provider, who) => ({ id: `${provider}@${who}`, provider, name: provider === "spent" ? "Spent Month" : "Month Left", who, kind: "account", model: "m-1", known: true, used: 100, plan: "Pro+" });
const accts = ["a", "b", "c"].flatMap((x) => [acct("spent", `${x}@example.com`), acct("left", `${x}2@example.com`)]);
const route = {
  id: 7, seq: 7, time: iso(now - 2000), agent: "claude", model: "m-1", provider: "spent", done: true, status: 200, ms: 900, tokens: 1500,
  order: accts, tries: [{ id: accts[0].id, model: "m-1", start: iso(now - 2000), done: true, ms: 800, status: 200 }],
};
const card = (provider, user, month, trial) => ({ provider, name: provider, user, plan: "Pro+", windows: [
  { name: "Credits", used: month, amount: month, limit: 100, unit: "credits", resetsAt: iso(now + 8 * 24 * 3600e3) },
  { name: "Trial credits", used: trial / 2, amount: trial, limit: 200, unit: "credits", aside: true },
] });
const cards = [
  card("spent", "a@example.com", 100, 50), card("spent", "b@example.com", 100, 100), card("spent", "c@example.com", 100, 150),
  card("left", "a2@example.com", 40, 0), card("left", "b2@example.com", 40, 0), card("left", "c2@example.com", 40, 0),
];

function serve(lang) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft: false } };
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

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a folded fold whose figure is used up says the trial credits left beside it`, async (t) => {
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
            const fold = (name) => page.locator(".rt-accts > li.rt-fold", { has: page.locator(".who", { hasText: new RegExp(`^${name}$`) }) });
            const spent = fold("Spent Month"), left = fold("Month Left");
            await spent.waitFor();
            await left.waitFor();
            await page.waitForFunction("typeof quotas !== \"undefined\" && Array.isArray(quotas) && quotas.length > 0");
            const trial = await page.evaluate(() => quotaText({ name: "Trial credits", amount: 300, limit: 600, unit: "credits", used: 50 }));
            const credits = await page.evaluate(() => t("Credits"));
            const trialName = await page.evaluate(() => t("Trial credits"));
            const text = (li) => li.evaluate((e) => e.querySelector(":scope > em").textContent);
            const wins = (li) => li.evaluate((e) => [...e.querySelectorAll(":scope > .wins > span")].map((s) => s.textContent));
            await settled(page);
            await reach(page, spent);
            await spent.click();
            await reach(page, left);
            await left.click();
            await page.waitForFunction(() => document.querySelectorAll(".rt-accts > li.rt-fold:not(.open)").length === 2);
            await page.waitForFunction(([w]) => [...document.querySelectorAll(".rt-accts > li.rt-fold:not(.open) > .wins")].some((e) => e.textContent.includes(w)), [trial]);
            // the month used up: the trial's figure is said on the windows
            // line, and only there
            const s = await text(spent), sw = await wins(spent);
            assert.ok(s.startsWith(credits + " "), s);
            assert.ok(!s.includes(trialName) && !s.includes(trial), `${lang}: ${s} says the trial again`);
            assert.ok(sw.some((x) => x.includes(trial)), `${lang}: ${sw.join(" | ")} lacks ${trial}`);
            // a month with some left: its figure alone beside the name
            const l = await text(left);
            assert.ok(l.startsWith(credits + " "), l);
            assert.ok(!l.includes(trialName), `${lang}: ${l}`);
            assert.ok(!(await wins(left)).some((x) => x.includes(trial)), `${lang}: ${(await wins(left)).join(" | ")}`);
            // nothing runs past the list
            const over = await spent.evaluate((e) => Math.max(e.scrollWidth - e.clientWidth, document.documentElement.scrollWidth - innerWidth));
            assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
            if (process.env.ARTIFACT_DIR) await page.locator(".rt-accts").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `fold-trial-${engine}-${lang}-${width}.png`) });
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }
  });
}

