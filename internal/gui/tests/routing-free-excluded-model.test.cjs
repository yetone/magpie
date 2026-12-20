// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (v0.1.6771, Docker): on Routing, a fold of four WorkBuddy AI
// Free accounts routed for deepseek-v4.1-flash (x0.00 free, excluded via
// notModels from Credits / Extra credits / Total credits) lost its collapsed
// fold status and bar while each expanded child row showed a fake 100% left
// full bar (from weighRouted emitting known:true, used:0 when no stopping
// window applied). Now:
// 1. With no daily free-token estimate window yet, the collapsed fold and
//    every child row say "free · costs nothing" with no bar.
// 2. When some accounts carry the model-scoped daily token estimate (aside),
//    those seats show that window and its matching bar, untouched seats say
//    "free · costs nothing" with no bar, and when 2+ carry it the collapsed
//    fold sums them with a matching bar and says the rest have none on hover.
// 3. For a paid model on the same four accounts (minimax-m4), the collapsed
//    fold and children show Total credits with the exact remaining share bar.
// In every language, at wide (1100px) and narrow (420px) viewports, both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const P = "workbuddy-ai", NAME = "WorkBuddy AI";
const FREE = "deepseek-v4.1-flash", PAID = "minimax-m4";
const USERS = ["G-04", "G-02", "G-03", "G-01"];
const month = iso(now + 12 * 86400e3), day = iso(now + 18 * 3600e3);

// Credit windows exclude FREE (notModels -> forModels has only paid models).
const creditWins = (extraLeft, extraTotal) => {
  const extraUsed = extraTotal - extraLeft;
  const totalUsed = 100 + extraUsed, totalLimit = 100 + extraTotal;
  return [
    { name: "Credits", used: 100, amount: 100, limit: 100, unit: "credits", resetsAt: month, aside: true, forModels: [PAID] },
    { name: "Extra credits", used: (100 * extraUsed) / extraTotal, amount: extraUsed, limit: extraTotal, unit: "credits", aside: true, forModels: [PAID] },
    { name: "Total credits", used: (100 * totalUsed) / totalLimit, amount: totalUsed, limit: totalLimit, unit: "credits", resetsAt: month, forModels: [PAID] },
  ];
};
// Total across the 4 accounts: 225.87 / 1,100 left (20.53% left, matching chen's 图3)
const EXTRAS = [[60, 200], [55.87, 200], [60, 150], [50, 150]];
const tokWin = (usedM) => ({
  name: `${FREE} tokens (est.)`, used: usedM, amount: usedM * 1e6, limit: 1e8,
  display: `${usedM}.0M / ~100M`, resetsAt: day, period: 86400, aside: true, forModels: [FREE, `${FREE}-sg`],
});

function buildCase(kind) {
  const cards = USERS.map((user, i) => {
    const [left, total] = EXTRAS[i];
    const wins = creditWins(left, total);
    if (kind === "partial" && i < 2) wins.push(tokWin(i === 0 ? 30 : 10)); // 70% and 90% left -> 80% fold
    return { provider: P, name: NAME, user, plan: "Free plan", readAt: iso(now), models: [FREE, PAID], freeModels: [FREE], windows: wins };
  });
  const model = kind === "paid" ? PAID : FREE;
  const order = cards.map((q) => {
    const tc = q.windows[2];
    return {
      id: `${P}@${q.user}`, provider: P, name: NAME, who: q.user, kind: "account", model, plan: "Free plan",
      ...(kind === "paid" ? { known: true, used: tc.used, usedWindow: "Total credits", usedRenews: month, amount: tc.amount, limit: tc.limit, unit: "credits" } : { known: false, used: 0 }),
    };
  });
  const route = {
    id: 7, seq: 7, time: iso(now - 2000), agent: "claude", model, provider: P, done: true, status: 200, ms: 900, tokens: 1500,
    order, tries: [{ id: order[0].id, model, start: iso(now - 2000), done: true, ms: 800, status: 200 }],
  };
  return { cards, route };
}

function serve(lang, kind) {
  const { cards, route } = buildCase(kind);
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft: true } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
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

const boot = 15000;
const RUNS = [];
for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const kind of ["free", "partial", "paid"]) RUNS.push({ lang, kind, width: 1100 });
for (const kind of ["free", "partial", "paid"]) RUNS.push({ lang: "zh", kind, width: 420 });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a free model excluded from credits shows free · costs nothing (not fake 100% left), and shows its own token window when present`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const { lang, kind, width } of RUNS) {
      await t.test(`${lang} ${kind} at ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          recordNavigationErrors(page, engine, errors);
          await page.addInitScript(() => localStorage.setItem("magpie.routingDepth", "models"));
          await page.route("**/*", serve(lang, kind));
          await page.goto("http://magpie.test/?view=routing");
          const fold = page.locator(".rt-accts > li.rt-fold", { has: page.locator(".who", { hasText: new RegExp(`^${NAME}$`) }) });
          await fold.waitFor({ timeout: boot });
          await page.waitForFunction("typeof quotas !== \"undefined\" && Array.isArray(quotas) && quotas.length === 4", null, { timeout: boot });
          const [freeSay, totalSay, bareSay] = await page.evaluate(() => [
            t("free · costs nothing"), t("Total credits"), t("{n} more have none of these windows: left out", { n: 2 }),
          ]);
          if (await fold.evaluate((e) => e.classList.contains("open"))) await fold.click();
          await page.waitForFunction(() => document.querySelector(".rt-accts > li.rt-fold:not(.open) em")?.textContent?.trim(), null, { timeout: boot });

          const lookFold = () => fold.evaluate((e) => ({
            nobar: e.classList.contains("nobar"),
            fill: parseFloat(e.querySelector(".bar > i")?.style.width || "0"),
            st: e.querySelector(":scope > em")?.textContent.trim() || "",
            tip: e.querySelector(":scope > em")?.title || "",
          }));
          const seat = (u) => page.evaluate((sid) => {
            const l = [...document.querySelectorAll(".rt-accts > li")].find((e) => e.title.split("\n")[0] === sid);
            return l && { nobar: l.classList.contains("nobar"), fill: parseFloat(l.querySelector(".bar > i")?.style.width || "0"), st: l.querySelector(":scope > em")?.textContent.trim() || "" };
          }, `${P}@${u}`);

          const f = await lookFold();
          if (kind === "free") {
            assert.equal(f.st, freeSay, `${lang}: collapsed fold says free · costs nothing (${f.st})`);
            assert.equal(f.nobar, true, `${lang}: collapsed free fold draws no bar`);
          } else if (kind === "partial") {
            assert.equal(f.nobar, false, `${lang}: partial token fold draws a bar (${JSON.stringify(f)})`);
            assert.ok(Math.abs(f.fill - 80) <= 0.5, `${lang}: fold bar is 80% left (${f.fill}%)`);
            assert.ok(f.tip.includes(bareSay), `${lang}: fold hover names the 2 accounts without the window (${f.tip})`);
          } else {
            assert.equal(f.nobar, false, `${lang}: paid fold draws its Total credits bar`);
            assert.ok(Math.abs(f.fill - 20.53) <= 1, `${lang}: paid fold bar is ~20.5% left (${f.fill}%)`);
            assert.ok(f.st.startsWith(totalSay), `${lang}: paid fold says Total credits (${f.st})`);
          }

          // Expand and verify every child seat
          await fold.click();
          await page.waitForFunction((sid) => [...document.querySelectorAll(".rt-accts > li")].some((e) => e.title.split("\n")[0] === sid && e.offsetParent), `${P}@${USERS[0]}`, { timeout: boot });
          if (kind === "free") {
            for (const u of USERS) {
              const s = await seat(u);
              assert.equal(s.st, freeSay, `${lang} ${u}: child says free · costs nothing, not 100% left (${JSON.stringify(s)})`);
              assert.equal(s.nobar, true, `${lang} ${u}: child draws no fake 100% bar (${JSON.stringify(s)})`);
            }
          } else if (kind === "partial") {
            const s0 = await seat(USERS[0]), s1 = await seat(USERS[1]);
            assert.equal(s0.nobar, false, `${lang} ${USERS[0]}: token seat draws its bar (${JSON.stringify(s0)})`);
            assert.ok(Math.abs(s0.fill - 70) <= 0.5, `${lang} ${USERS[0]}: 70% left (${s0.fill}%)`);
            assert.equal(s1.nobar, false, `${lang} ${USERS[1]}: token seat draws its bar (${JSON.stringify(s1)})`);
            assert.ok(Math.abs(s1.fill - 90) <= 0.5, `${lang} ${USERS[1]}: 90% left (${s1.fill}%)`);
            for (const u of USERS.slice(2)) {
              const s = await seat(u);
              assert.equal(s.st, freeSay, `${lang} ${u}: untouched child says free · costs nothing (${JSON.stringify(s)})`);
              assert.equal(s.nobar, true, `${lang} ${u}: untouched child draws no fake 100% bar`);
            }
          } else {
            for (const u of USERS) {
              const s = await seat(u);
              assert.equal(s.nobar, false, `${lang} ${u}: paid child draws its Total credits bar`);
              assert.ok(s.fill > 10 && s.fill < 30, `${lang} ${u}: paid child bar is ~20% left, not 100% (${s.fill}%)`);
            }
          }

          const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
          assert.ok(over <= 1, `${lang} ${kind} at ${width}: ${over}px past`);
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}
