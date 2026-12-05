// Run with Node's test runner and Playwright on the module path; see README.md.
// The owner (2026-12-05, a screenshot of 路由组): "给每一个Group估算出这个
// Group下有多少Token可以用，以及用了多少……以及Token的使用趋势". A group's
// card has a Tokens line under its plans' bars: what its members' plans
// hold and have left, added up (a key counted in tokens by its own limit,
// an account by its window's whole as the Usage page reckons it, one not
// reckoned yet left out and said on hover), a bar as long as what is
// left, the group's own tokens over the last 7 days with the change on
// the 7 before, and the 14 days as small bars. A group with neither has
// no line; Hide plans folds it with the bars. In each engine, every
// language, at a window's width and at 420px, with bars of what is left
// and of what is used. ARTIFACT_DIR=<dir> keeps a screenshot of each.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const M = "glm-5";
const KEY = "marvis", AC = "codex", NEW = "kimi-code";
const names = { [KEY]: "Marvis", [AC]: "Codex", [NEW]: "Kimi Code" };
// a key its vendor counts in tokens: 4M of 10M spent
const key = { provider: KEY, name: names[KEY], user: "", plan: "Pro", readAt: iso(now),
  windows: [{ name: "Monthly", used: 40, amount: 4_000_000, limit: 10_000_000, unit: "token", resetsAt: iso(now + 20 * 864e5) }] };
// an account whose week holds 50M as magpie reckons it, 40% used
const acct = { provider: AC, name: names[AC], user: "a@example.com", plan: "Plus", readAt: iso(now),
  windows: [{ name: "Weekly", used: 40, resetsAt: iso(now + 3 * 864e5), holds: { tokens: 50_000_000, used: 40, routed: { calls: 9, tokens: 20_000_000 } } }] };
// one too little used to reckon
const fresh = { provider: NEW, name: names[NEW], user: "", plan: "Andante", readAt: iso(now),
  windows: [{ name: "Weekly", used: 2, resetsAt: iso(now + 5 * 864e5), holdsWhy: "low" }] };
const models = [KEY, AC, NEW, "solo"].map((p) => ({ id: `${p}/${M}`, name: "GLM-5", providerName: names[p] || p, icon: "generic" }));
const info = (p) => ({ id: `${p}/${M}`, ready: true, provider: p, name: names[p] || p });
const groups = [
  { id: "g", name: "Pool", members: [KEY, AC, NEW].map((p) => `${p}/${M}`), ready: true, memberInfo: [KEY, AC, NEW].map(info) },
  // pay as you go and never asked for: no line
  { id: "quiet", name: "Quiet", members: [`solo/${M}`], ready: true, memberInfo: [info("solo")] },
];
// the last 7 days 1M each, the 7 before 500k: 7M, up 100% on 3.5M
const day = (k) => { const d = new Date(now); d.setDate(d.getDate() - 13 + k); return d.toLocaleDateString("sv"); };
const tokens = { days: [...Array(14)].map((_, k) => day(k)), groups: { g: [...Array(14)].map((_, k) => (k < 7 ? 500_000 : 1_000_000)) } };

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
      return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/usage/quotas") return json([key, acct, fresh]);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [] });
    if (url.pathname === "/api/usage/groups") return json(tokens);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;
const runs = [];
for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1100, 420]) runs.push({ lang, width, quotaLeft: true });
runs.push({ lang: "en", width: 1100, quotaLeft: false }, { lang: "zh", width: 420, quotaLeft: false });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a group's card says the tokens its plans have left, what it used in 7 days and its 14 days`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const { lang, width, quotaLeft } of runs) {
      await t.test(`${lang} at ${width}px, ${quotaLeft ? "left" : "used"}`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, quotaLeft));
          await page.goto("http://magpie.test/?view=groups");
          const line = page.locator('#view-groups .rt-group[data-id="g"] .rt-gtok');
          await line.waitFor({ timeout: boot });
          await page.waitForFunction(() => document.querySelector('#view-groups .rt-group[data-id="g"] .rt-gtok .rt-gspark'), null, { timeout: boot });
          const say = (key, vars) => page.evaluate(([k, v]) => t(k, v), [key, vars]);
          const n = (x) => page.evaluate((x) => fmtN(x), x);

          // 10M + 50M whole, 6M + 30M left; Kimi Code not reckoned
          const want = quotaLeft ? await say("≈ {n} / {whole} left", { n: await n(36e6), whole: await n(60e6) })
            : await say("≈ {n} / {whole} used", { n: await n(24e6), whole: await n(60e6) });
          const text = await line.locator(".say").textContent();
          assert.ok(text.startsWith(want), `${lang}: "${text}" starts "${want}"`);
          assert.ok(text.includes(await say("{n} in 7 days", { n: await n(7e6) })), `${lang}: "${text}" says the 7 days`);
          assert.equal(await line.locator(".trend").textContent(), "↑100%");
          const bar = await line.locator(".rt-pbar").evaluate((b) => 100 * b.querySelector("i").getBoundingClientRect().width / b.getBoundingClientRect().width);
          assert.ok(Math.abs(bar - 60) <= 1.5, `${lang}: the bar is what is left, 60% (${bar}%)`);
          const rects = await line.locator(".rt-gspark rect").evaluateAll((rs) => rs.map((r) => ({ h: +r.getAttribute("height"), now: r.classList.contains("now"), tip: r.querySelector("title").textContent })));
          assert.equal(rects.length, 14);
          assert.deepEqual(rects.map((r) => r.now), [...Array(14)].map((_, k) => k >= 7));
          assert.ok(rects[13].h === 2 * rects[0].h, `${lang}: a day of 1M stands twice 500k's (${rects[13].h}, ${rects[0].h})`);
          assert.ok(rects[13].tip.includes(await n(1e6)), `${lang}: a day's figure on hover ("${rects[13].tip}")`);
          const tip = await line.getAttribute("title");
          assert.ok(tip.includes(names[NEW] + ": " + await say("not reckoned yet")), `${lang}: the hover names what isn't reckoned:\n${tip}`);
          assert.ok(tip.includes(await say("≈ {n} of {whole} tokens left", { n: await n(30e6), whole: await n(50e6) })), `${lang}: and each account's:\n${tip}`);

          // it fits: the line in its card, the figure whole
          const fit = await line.evaluate((l) => { const c = l.closest(".rt-group").getBoundingClientRect(), r = l.getBoundingClientRect(), s = l.querySelector(".rt-gspark").getBoundingClientRect();
            return { inside: r.left >= c.left - 0.5 && r.right <= c.right + 0.5 && s.right <= c.right + 0.5 && s.left >= c.left, cut: l.querySelector(".say").scrollWidth > l.querySelector(".say").clientWidth + 1 }; });
          assert.ok(fit.inside, `${lang} at ${width}: the line and its chart inside the card`);
          assert.ok(!fit.cut, `${lang} at ${width}: the figure isn't cut`);
          const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
          assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
          if (process.env.ARTIFACT_DIR) await page.locator('#view-groups .rt-group[data-id="g"]').screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-tokens-${engine}-${lang}-${width}-${quotaLeft ? "left" : "used"}.png`) });

          // a group with neither has none
          assert.equal(await page.locator('#view-groups .rt-group[data-id="quiet"] .rt-gtok').count(), 0);
          // Hide plans folds it with the bars
          await page.locator("#view-groups .rt-gplans").click();
          await line.waitFor({ state: "hidden" });
          await page.locator("#view-groups .rt-gplans").click();
          await line.waitFor({ state: "visible" });
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}
