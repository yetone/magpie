// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (v0.1.5636, 2026-12-04): three Command Code accounts,
// two on the Go plan and one out of credit that Command Code says is on
// no plan, its card a $0.00 balance and no window. The Routing page's fold
// of the three lost its bar, and the account's own row had none either.
// Now the fold keeps the bar of the two that have windows (their credits
// added up, 3.94 / 20 left), and says on hover that one more has none of
// them; the account's row has an empty bar. An account whose reading
// failed is left out of the fold the same way, said as couldn't be read,
// and has no bar of its own: nothing is known of it. With the third on
// another plan, only the credits, counted alike on every plan, add up.
// In both engines, in every language, at a window's width and at 420px,
// and with what is used as well as what is left.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const M = "minimax-m4", CC = "commandcode-plan", NAME = "Command Code Plan";
const users = ["command-01@example.com", "command-02@example.com", "command-03@example.com"];
const id = (u) => `${CC}@${u}`;
const days = (n) => iso(now + n * 864e5);
// a Go account's card as the plugin reads it (allowanceOf): its 5 hours,
// week and credits, the credits counted of 10
const go = (user, week, spent) => ({
  provider: CC, name: NAME, user, plan: "Go", readAt: iso(now),
  windows: [
    { name: "5 hours", used: 0, resetsAt: iso(now + 5 * 3600e3) },
    { name: "Weekly", used: week, resetsAt: days(4) },
    { name: "Credits", used: spent * 10, display: `${spent} / 10 credits`, amount: spent, limit: 10, unit: "credits", resetsAt: days(20) },
  ],
});
// the two on Go: 1.5 and 2.44 credits left, 3.94 of 20
const two = [go(users[1], 60, 8.5), go(users[2], 70, 7.56)];
const first = {
  // as the plugin answers an account billing/subscriptions has no plan
  // for: "No plan", what it bought as a balance, no window
  noplan: { provider: CC, name: NAME, user: users[0], plan: "No plan", balance: "$0.00", windows: [], readAt: iso(now) },
  // a reading that failed
  failed: { provider: CC, name: NAME, user: users[0], error: "plugin: usage: 502 Bad Gateway" },
  // on another plan: its credits, 5 of 10 left, add to the two's
  pro: { ...go(users[0], 20, 5), plan: "Pro" },
};
// what the fold's bar is, as a share left, and how many accounts it is over
const want = { noplan: [(100 * 3.94) / 20, 2], failed: [(100 * 3.94) / 20, 2], pro: [(100 * 8.94) / 30, 3] };

function order(v) {
  const seat = (q, extra) => {
    const c = q.windows?.find((w) => w.name === "Credits");
    return { id: id(q.user), provider: CC, name: NAME, who: q.user, kind: "account", plan: q.plan, model: M,
      ...(c ? { known: true, used: c.used, usedWindow: "Credits", usedRenews: c.resetsAt, amount: c.amount, limit: c.limit, unit: "credits" } : {}), ...extra };
  };
  // the first rests out of credit, as chen's did ("余额不足 · 29 分钟后恢复")
  const rest = { rest: { why: "credit", status: 402, until: iso(now + 29 * 60e3), key: id(users[0]), error: "余额不足", for: 3600e9 } };
  return [seat(first[v], v === "pro" ? {} : rest), ...two.map((q) => seat(q))];
}

function serve(lang, quotaLeft, v) {
  const seats = order(v), cards = [first[v], ...two];
  const route = {
    id: 7, seq: 7, time: iso(now - 2000), agent: "claude", model: M, provider: CC, done: true, status: 200, ms: 900, tokens: 1500,
    order: seats, tries: [{ id: seats[1].id, model: M, start: iso(now - 2000), done: true, ms: 800, status: 200 }],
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
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const boot = 15000;
const runs = [];
for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const v of Object.keys(first)) runs.push({ lang, v, width: 1100, quotaLeft: true });
for (const v of Object.keys(first)) runs.push({ lang: "en", v, width: 420, quotaLeft: false }, { lang: "zh", v, width: 420, quotaLeft: true });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: an account on no plan, out of credit, leaves its fold's bar and has an empty one`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const { lang, v, width, quotaLeft } of runs) {
      await t.test(`${lang} at ${width}px, ${quotaLeft ? "left" : "used"}, the first ${v}`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, quotaLeft, v));
          await page.goto("http://magpie.test/?view=routing");
          const fold = page.locator(".rt-accts > li.rt-fold", { has: page.locator(".who", { hasText: new RegExp(`^${NAME}$`) }) });
          await fold.waitFor({ timeout: boot });
          await page.waitForFunction("typeof quotas !== \"undefined\" && Array.isArray(quotas) && quotas.length === 3", null, { timeout: boot });
          const seat = (u) => page.evaluate((sid) => {
            const l = [...document.querySelectorAll(".rt-accts > li")].find((e) => e.title.split("\n")[0] === sid);
            return l && { nobar: l.classList.contains("nobar"), fill: l.querySelector(".bar > i").style.width, st: l.querySelector(":scope > em").textContent };
          }, id(u));

          // open, as three accounts are: each row its own bar, the first's
          // empty when it is on no plan, none when its reading failed
          await page.waitForFunction((sid) => [...document.querySelectorAll(".rt-accts > li")].some((e) => e.title.split("\n")[0] === sid), id(users[0]), { timeout: boot });
          const s0 = await seat(users[0]);
          if (v === "noplan") {
            assert.ok(!s0.nobar, `${lang}: the account on no plan has a bar (${JSON.stringify(s0)})`);
            assert.equal(s0.fill, quotaLeft ? "0%" : "100%", `${lang}: its bar is empty`);
          } else if (v === "failed") assert.ok(s0.nobar, `${lang}: an account not read has no bar (${JSON.stringify(s0)})`);
          else assert.ok(!s0.nobar, `${lang}: an account on Pro has its bar`);
          for (const u of users.slice(1)) assert.ok(!(await seat(u)).nobar, `${lang}: ${u} has its bar`);

          // folded: the bar of what they have left together
          await fold.click();
          await page.waitForFunction(() => document.querySelector(".rt-accts > li.rt-fold:not(.open)"));
          const [share, n] = want[v];
          await page.waitForFunction(() => { const f = document.querySelector(".rt-accts > li.rt-fold:not(.open)"); return f && !f.classList.contains("nobar"); }, null, { timeout: 3000 }).catch(() => {});
          const f = await fold.evaluate((e) => ({ nobar: e.classList.contains("nobar"), fill: parseFloat(e.querySelector(".bar i").style.width), tip: e.querySelector("em").title, text: e.querySelector("em").textContent }));
          assert.ok(!f.nobar, `${lang}: the fold keeps its bar (${JSON.stringify(f)})`);
          const bar = quotaLeft ? share : 100 - share;
          assert.ok(Math.abs(f.fill - bar) <= 0.5, `${lang}: the fold's bar is the credits added up, ${bar}% (${f.fill}%)`);
          const said = await page.evaluate(([k, n]) => ({ over: t("Added up over {n} accounts", { n }), bare: t("{n} more have none of these windows: left out", { n: 1 }), unknown: t("{n} couldn't be read", { n: 1 }), k }), [v, n]);
          assert.ok(f.tip.includes(said.over), `${lang}: "${f.tip}" says ${said.over}`);
          const why = v === "noplan" ? said.bare : v === "failed" ? said.unknown : "";
          if (why) {
            assert.ok(f.tip.includes(why), `${lang}: "${f.tip}" says ${why}`);
            if (lang !== "en") assert.ok(!why.includes("left out") && !why.includes("couldn't"), `${lang}: "${why}" is translated`);
          } else assert.ok(!f.tip.includes(said.bare) && !f.tip.includes(said.unknown), `${lang}: nothing is left out (${f.tip})`);
          // no account is named in the fold's figure
          assert.ok(!/@example\.com/.test(f.text.split(" · ")[0]), f.text);
          const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
          assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
          if (process.env.ARTIFACT_DIR) await page.locator("#view-routing").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `noplan-fold-${engine}-${lang}-${width}-${quotaLeft ? "left" : "used"}-${v}.png`) });
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}
