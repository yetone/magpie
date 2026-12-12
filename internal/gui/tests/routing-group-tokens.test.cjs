// Run with Node's test runner and Playwright on the module path; see README.md.
// The owner (2026-12-05, a screenshot of 路由组): "给每一个Group估算出这个
// Group下有多少Token可以用，以及用了多少……以及Token的使用趋势". A group's
// card has a Tokens line under its plans' bars: what its members' plans
// hold and have left, added up (a key counted in tokens by its own limit,
// an account by its window's whole as the Usage page reckons it, one not
// reckoned yet left out and said on hover), a bar as long as what is
// left, the group's own tokens over the last 7 days with the change on
// the 7 before, and the 14 days as small bars. A group with neither has
// no line; Hide plans folds it with the bars.
//
// chen on Discord (v0.1.5760): two groups on the same WorkBuddy accounts,
// one of MiniMax M4 (~500 credits a million tokens) and one of DeepSeek
// Flash (~125), were told the same tokens left, accounts left out went
// unsaid but for one reason, windows of different lengths were summed
// without a word, and the 7 days' figure read as part of what is left. A
// window counted in credits is now reckoned at what a token of the group's
// own models costs there (/api/usage/groups' rates), so the two differ;
// the row says n of N accounts when some are left out, and the hover
// each one's reason, how each provider was reckoned, the different
// lengths, the other groups on the same accounts, and that the 7 days are
// not drawn from what is left. In each engine, every
// language, at a window's width and at 420px, with Usage's meters
// reading left and used: the row says left either way.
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

// chen's: WorkBuddy's three accounts, two with plan credits (1,800 and
// 2,700 of 3,000 left; what magpie routed would reckon 90M whole), one
// whose sign-in ran out; Codex's two, one counted by its week, one whose
// calls may have gone on credits. Group m4 is MiniMax M4 on WorkBuddy and
// GPT on Codex, group flash DeepSeek Flash on WorkBuddy
const WB = "workbuddy";
const credits = (user, amount, holds) => ({ provider: WB, name: "WorkBuddy", user, plan: "Pro", readAt: iso(now),
  windows: [{ name: "Credits", used: 100 * amount / 3000, amount, limit: 3000, unit: "credits", resetsAt: iso(now + 20 * 864e5),
    holds: { tokens: holds, used: 100 * amount / 3000, routed: { calls: 40, tokens: holds * amount / 3000 } } }] });
const chen = {
  quotas: [credits("a@example.com", 1200, 50_000_000), credits("b@example.com", 300, 40_000_000),
    { provider: WB, name: "WorkBuddy", user: "c@example.com", plan: "Pro", readAt: iso(now), error: "sign-in expired", windows: [] },
    acct, { ...acct, user: "d@example.com", windows: [{ name: "Weekly", used: 30, resetsAt: iso(now + 4 * 864e5), holdsWhy: "credits" }] }],
  models: [{ id: `${WB}/minimax-m4`, name: "MiniMax M4", providerName: "WorkBuddy", icon: "generic" },
    { id: `${WB}/deepseek-v4.1-flash`, name: "DeepSeek V4.1 Flash", providerName: "WorkBuddy", icon: "generic" },
    { id: `${AC}/gpt-5`, name: "GPT-5", providerName: names[AC], icon: "generic" }],
  groups: [
    { id: "m4", name: "M4", members: [`${WB}/minimax-m4`, `${AC}/gpt-5`], ready: true,
      memberInfo: [{ id: `${WB}/minimax-m4`, ready: true, provider: WB, name: "WorkBuddy" }, { id: `${AC}/gpt-5`, ready: true, provider: AC, name: names[AC] }] },
    { id: "flash", name: "Flash", members: [`${WB}/deepseek-v4.1-flash`], ready: true,
      memberInfo: [{ id: `${WB}/deepseek-v4.1-flash`, ready: true, provider: WB, name: "WorkBuddy" }] },
  ],
  tokens: { days: tokens.days, groups: { m4: [...Array(14)].map(() => 11_000_000) },
    rates: { m4: { [WB]: { perM: 500, models: ["minimax-m4"], byUse: true, calls: 12, fit: true } },
      flash: { [WB]: { perM: 125, models: ["deepseek-v4.1-flash"], byUse: false, calls: 30 } } } },
};

function serve(lang, quotaLeft, fx = { quotas: [key, acct, fresh], models, groups, tokens }) {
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
    if (url.pathname === "/api/usage/quotas") return json(fx.quotas);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: fx.models, pools: [], deciders: [], found: true, groups: fx.groups, templates: [] });
    if (url.pathname === "/api/usage/groups") return json(fx.tokens);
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
          recordNavigationErrors(page, engine, errors);
          await page.route("**/*", serve(lang, quotaLeft));
          // the groups magpie found shown, not folded under the user's (group-pin-found.test.cjs)
          await page.addInitScript(() => localStorage.setItem("magpie.routingFoundOpen", "1"));
          await page.goto("http://magpie.test/?view=groups");
          const line = page.locator('#view-groups .rt-group[data-id="g"] .rt-gtok');
          await line.waitFor({ timeout: boot });
          await page.waitForFunction(() => document.querySelector('#view-groups .rt-group[data-id="g"] .rt-gtok .rt-gspark'), null, { timeout: boot });
          const say = (key, vars) => page.evaluate(([k, v]) => t(k, v), [key, vars]);
          const n = (x) => page.evaluate((x) => fmtN(x), x);

          // 10M + 50M whole, 6M + 30M left; Kimi Code not reckoned
          // left whichever way the meters read, as the bar and the plan
          // rows over it say: "used" beside a bar of what is left read
          // backwards
          const want = await say("≈ {n} / {whole} left", { n: await n(36e6), whole: await n(60e6) });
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
          assert.ok(tip.includes(await say("under 5% used, too little to reckon from")), `${lang}: the hover says why Kimi Code isn't reckoned:\n${tip}`);
          assert.ok(tip.includes(await say("{n} of {total} accounts", { n: 0, total: 1 })), `${lang}: and that none of its accounts is counted:\n${tip}`);
          assert.ok(text.includes(await say("{n}/{total} accounts", { n: 2, total: 3 })), `${lang}: "${text}" says 2 of 3 accounts counted`);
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

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: two groups on the same credits accounts are told their own models' tokens, and every account left out says why`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1100, 420]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          recordNavigationErrors(page, engine, errors);
          await page.route("**/*", serve(lang, true, chen));
          await page.addInitScript(() => localStorage.setItem("magpie.routingFoundOpen", "1"));
          await page.goto("http://magpie.test/?view=groups");
          const line = (id) => page.locator(`#view-groups .rt-group[data-id="${id}"] .rt-gtok`);
          await line("flash").waitFor({ timeout: boot });
          const say = (key, vars) => page.evaluate(([k, v]) => t(k, v), [key, vars]);
          const n = (x) => page.evaluate((x) => fmtN(x), x);
          // m4: WorkBuddy's 4,500 of 6,000 credits at 500 a million, 9M of
          // 12M, and Codex's week, 30M of 50M; flash: the same credits at
          // 125, 36M of 48M. Not the 66M of 90M both were told before
          const m4 = await say("≈ {n} / {whole} left", { n: await n(39e6), whole: await n(62e6) });
          const flash = await say("≈ {n} / {whole} left", { n: await n(36e6), whole: await n(48e6) });
          await page.waitForFunction(([a, b]) => document.querySelector('#view-groups .rt-group[data-id="m4"] .rt-gtok .say')?.textContent.startsWith(a)
            && document.querySelector('#view-groups .rt-group[data-id="flash"] .rt-gtok .say')?.textContent.startsWith(b), [m4, flash], { timeout: boot })
            .catch(async () => assert.fail(`${lang}: m4 "${await line("m4").locator(".say").textContent().catch(() => "")}" wants "${m4}", flash "${await line("flash").locator(".say").textContent().catch(() => "")}" wants "${flash}"`));
          const text = { m4: await line("m4").locator(".say").textContent(), flash: await line("flash").locator(".say").textContent() };
          assert.ok(text.m4.includes(await say("{n}/{total} accounts", { n: 3, total: 5 })), `${lang}: "${text.m4}" says 3 of 5 accounts`);
          assert.ok(text.flash.includes(await say("{n}/{total} accounts", { n: 2, total: 3 })), `${lang}: "${text.flash}" says 2 of 3 accounts`);

          const tip = { m4: await line("m4").getAttribute("title"), flash: await line("flash").getAttribute("title") };
          for (const [id, perM, rule, models, calls] of [["m4", 500, "at ≈ {n} credits per 1M tokens, what {models} cost here, weighed by the group's own use ({calls} calls)", "minimax-m4", 12],
            ["flash", 125, "at ≈ {n} credits per 1M tokens, what {models} cost here, each alike ({calls} calls)", "deepseek-v4.1-flash", 30]]) {
            const how = await say(rule, { n: await n(perM), models, calls });
            assert.ok(tip[id].includes(how), `${lang} ${id}: the hover says the price it reckoned at, "${how}":\n${tip[id]}`);
            // each account left out, by name, with why
            assert.ok(tip[id].includes("c@example.com: " + await say("magpie couldn't read its usage")), `${lang} ${id}: the account that couldn't be read:\n${tip[id]}`);
            // WorkBuddy is shared with the other group
            assert.ok(tip[id].includes(await say("Another group sends through these accounts too, so what is left is shared with it.")), `${lang} ${id}: shared:\n${tip[id]}`);
          }
          assert.ok(tip.m4.includes("d@example.com: " + await say("its calls may have been paid from credits")), `${lang}: Codex's account on credits:\n${tip.m4}`);
          // chen in #help: m4's price was fitted to its calls' input,
          // output and cache reads (groupRate.fit), flash's is the ratio
          const mixed = await say("priced by the group's own mix of input, output and cache reads");
          assert.ok(tip.m4.includes(mixed), `${lang}: m4 says it is priced at its own mix:\n${tip.m4}`);
          assert.ok(!tip.flash.includes(mixed), `${lang}: flash isn't:\n${tip.flash}`);
          const holds = await say("from the tokens magpie sent through it over the share used: use outside magpie makes it low");
          assert.ok(tip.m4.includes(holds), `${lang}: Codex reckoned from magpie's calls, and says what makes that low:\n${tip.m4}`);
          assert.ok(!tip.flash.includes(holds), `${lang}: flash isn't:\n${tip.flash}`);
          // a plan's credits beside a week: windows of different lengths
          const lengths = await say("The windows run for different lengths: the sum is what each has left now, before it starts again.");
          assert.ok(tip.m4.includes(lengths), `${lang}: m4 sums windows of different lengths and says so:\n${tip.m4}`);
          assert.ok(!tip.flash.includes(lengths), `${lang}: flash has one length:\n${tip.flash}`);
          // the 7 days apart from what is left, and not from it
          assert.ok(tip.m4.includes("\n\n" + await say("The group's calls took {n} tokens in the last 7 days, {prev} in the 7 before", { n: await n(77e6), prev: await n(77e6) })), `${lang}: the 7 days in a part of their own:\n${tip.m4}`);
          assert.ok(tip.m4.endsWith(await say("That is every member's, plans or not, and isn't taken from what is left.")), `${lang}: and not drawn from what is left:\n${tip.m4}`);

          for (const id of ["m4", "flash"]) {
            const fit = await line(id).evaluate((l) => { const c = l.closest(".rt-group").getBoundingClientRect(), r = l.getBoundingClientRect();
              return { inside: r.left >= c.left - 0.5 && r.right <= c.right + 0.5, cut: l.querySelector(".say").scrollWidth > l.querySelector(".say").clientWidth + 1 }; });
            assert.ok(fit.inside, `${lang} at ${width}: ${id}'s line inside its card`);
            assert.ok(!fit.cut, `${lang} at ${width}: ${id}'s figure isn't cut`);
          }
          const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
          assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
          if (process.env.ARTIFACT_DIR) await page.locator("#view-groups").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-tokens-credits-${engine}-${lang}-${width}.png`) });
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}

// chen on Discord again (after v0.1.5769): OpenCode's and Command Code's
// plans tell only a share used, so their Tokens row said "not reckoned
// yet" for good. Their whole in money now comes from magpie's spend
// through the account at API prices over how far the share fell
// (WindowSpend), and is told in the group's tokens at what a million of
// them cost there at those prices (/api/usage/groups' costs, else the
// account's own calls'). Where the readings don't bear it out, the row
// still leaves the account out and the hover says why.
const OC = "opencode", CC = "commandcode";
const pct = {
  quotas: [
    // the provider's one key, half used: 20 a window
    { provider: OC, name: "OpenCode Go", user: "", plan: "Go", readAt: iso(now),
      windows: [{ name: "Monthly", used: 50, resetsAt: iso(now + 14 * 864e5),
        spend: { cost: 20, perM: 19.2, used: 48, outside: 2, readings: 7, calls: 5, r2: 1, sure: "high", since: iso(now - 7 * 864e5) } }] },
    // run to its end by magpie alone: 16 a window, nothing left
    { provider: CC, name: "Command Code", user: "cc@example.com", plan: "Pro", readAt: iso(now),
      windows: [{ name: "Credits", used: 100, holdsWhy: "clock",
        spend: { cost: 16, perM: 4, used: 100, readings: 6, calls: 5, r2: 1, sure: "measured", since: iso(now - 3 * 864e5) } }] },
    // too much used outside magpie
    { provider: CC, name: "Command Code", user: "dd@example.com", plan: "Pro", readAt: iso(now),
      windows: [{ name: "Credits", used: 60, holdsWhy: "clock", spendWhy: "outside" }] },
    // chen in #help (v0.1.5791): its bar, Credits, tells nothing, its
    // Weekly does, run to its end by magpie alone: 8 at 4 a million, 2M
    { provider: CC, name: "Command Code", user: "ee@example.com", plan: "Pro", readAt: iso(now),
      windows: [{ name: "Credits", used: 30, resetsAt: iso(now + 20 * 864e5), holdsWhy: "span", spendWhy: "few" },
        { name: "Weekly", used: 100, resetsAt: iso(now + 3 * 864e5),
          spend: { cost: 8, perM: 4, used: 100, readings: 6, calls: 5, r2: 1, sure: "measured", since: iso(now - 4 * 864e5) } }] },
    // a reset clock and no length: said as that, not as no reset time
    { provider: CC, name: "Command Code", user: "ff@example.com", plan: "Pro", readAt: iso(now),
      windows: [{ name: "Credits", used: 30, resetsAt: iso(now + 20 * 864e5), holdsWhy: "span" }] },
  ],
  models: [{ id: `${OC}/glm-5.3`, name: "GLM-5.3", providerName: "OpenCode Go", icon: "generic" },
    { id: `${CC}/glm-5.3`, name: "GLM-5.3", providerName: "Command Code", icon: "generic" }],
  groups: [{ id: "pct", name: "Pct", members: [`${OC}/glm-5.3`, `${CC}/glm-5.3`], ready: true,
    memberInfo: [{ id: `${OC}/glm-5.3`, ready: true, provider: OC, name: "OpenCode Go" }, { id: `${CC}/glm-5.3`, ready: true, provider: CC, name: "Command Code" }] }],
  // GLM-5.3 on OpenCode at 2 a million at API prices; none measured on Command Code
  tokens: { days: tokens.days, groups: { pct: [...Array(14)].map(() => 0) },
    costs: { pct: { [OC]: { perM: 2, models: ["glm-5.3"], byUse: true, calls: 9 } } } },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a plan that tells only a share used is told in tokens from magpie's spend against it, or says why not`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1100, 420]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          recordNavigationErrors(page, engine, errors);
          await page.route("**/*", serve(lang, true, pct));
          await page.addInitScript(() => localStorage.setItem("magpie.routingFoundOpen", "1"));
          await page.goto("http://magpie.test/?view=groups");
          const line = page.locator('#view-groups .rt-group[data-id="pct"] .rt-gtok');
          await line.waitFor({ timeout: boot });
          const say = (key, vars) => page.evaluate(([k, v]) => t(k, v), [key, vars]);
          const n = (x) => page.evaluate((x) => fmtN(x), x);
          const usd = (v) => page.evaluate((v) => { const y = costInYuan(), x = y ? v * fx.rate : v; return (y ? "¥" : "$") + (x >= 1 ? x.toFixed(2) : x.toFixed(3)); }, v);
          // OpenCode: 20 at 2 a million, 10M whole, half left; Command
          // Code's first: 16 at its calls' own 4 a million, 4M, none
          // left; ee's Weekly: 2M, none left
          const want = await say("≈ {n} / {whole} left", { n: await n(5e6), whole: await n(16e6) });
          await page.waitForFunction((a) => document.querySelector('#view-groups .rt-group[data-id="pct"] .rt-gtok .say')?.textContent.startsWith(a), want, { timeout: boot })
            .catch(async () => assert.fail(`${lang}: "${await line.locator(".say").textContent().catch(() => "")}" wants "${want}"`));
          const text = await line.locator(".say").textContent();
          assert.ok(text.includes(await say("{n}/{total} accounts", { n: 3, total: 5 })), `${lang}: "${text}" says 3 of 5 accounts`);

          const tip = await line.getAttribute("title");
          for (const [rule, vars] of [
            ["≈ {cost} a window at API prices, from magpie's spend through it against its share used", { cost: await usd(20) }],
            ["at ≈ {n} per 1M tokens, what {models} cost at API prices", { n: await usd(2), models: "glm-5.3" }],
            ["≈ {cost} a window at API prices: what magpie spent through it until it ran out", { cost: await usd(16 + 8) }],
            ["at ≈ {n} per 1M tokens, what its calls cost at API prices", { n: await usd(4) }],
          ]) {
            const how = await say(rule, vars);
            assert.ok(tip.includes(how), `${lang}: the hover says "${how}":\n${tip}`);
          }
          assert.ok(tip.includes("dd@example.com: " + await say("too much of it was used outside magpie to reckon from")), `${lang}: the account left out, and why:\n${tip}`);
          assert.ok(!tip.includes(await say("its vendor tells no reset time")), `${lang}: the spend's reason, not the reset clock's:\n${tip}`);
          assert.ok(!tip.includes("ee@example.com"), `${lang}: ee is told by its Weekly, not left out:\n${tip}`);
          assert.ok(tip.includes("ff@example.com: " + await say("its vendor doesn't tell how long its window runs")), `${lang}: a reset clock with no length says so:\n${tip}`);
          assert.ok(tip.includes(await say("≈ {n} of {whole} tokens left", { n: await n(5e6), whole: await n(10e6) })), `${lang}: OpenCode's own:\n${tip}`);

          const fit = await line.evaluate((l) => { const c = l.closest(".rt-group").getBoundingClientRect(), r = l.getBoundingClientRect();
            return { inside: r.left >= c.left - 0.5 && r.right <= c.right + 0.5, cut: l.querySelector(".say").scrollWidth > l.querySelector(".say").clientWidth + 1 }; });
          assert.ok(fit.inside, `${lang} at ${width}: the line inside its card`);
          assert.ok(!fit.cut, `${lang} at ${width}: the figure isn't cut`);
          const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
          assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
          if (process.env.ARTIFACT_DIR) await page.locator('#view-groups .rt-group[data-id="pct"]').screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-tokens-spend-${engine}-${lang}-${width}.png`) });
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}

// chen in #help: a WorkBuddy account whose plan's credits come with
// extra ones is told by its Total credits, whose limit is every extra
// package it was ever given, so "13M / 36M" had 24M in it that no window
// gives back. Its whole is now the plan's limit and what is left of the
// extra credits (1,000 + 2,000 of the 6,000), told at the group's price,
// 500 a million: 5.2M of 6M left, not of 12M, each. The hover says how
// the extra credits count, and what of them ends before the plan starts
// again: a's soonest 250 credits in 3 days, 500k tokens; b's 900 end
// after the reset and aren't said.
const split = (user, extra = {}) => ({ provider: WB, name: "WorkBuddy", user, plan: "Pro", readAt: iso(now),
  windows: [
    { name: "Credits", used: 40, amount: 400, limit: 1000, unit: "credits", resetsAt: iso(now + 20 * 864e5), aside: true },
    { name: "Extra credits", used: 60, amount: 3000, limit: 5000, unit: "credits", aside: true, ...extra },
    { name: "Total credits", used: 100 * 3400 / 6000, amount: 3400, limit: 6000, unit: "credits", resetsAt: iso(now + 20 * 864e5), ...extra },
  ] });
const extraFx = {
  quotas: [split("a@example.com", { runsOutAt: iso(now + 3 * 864e5), runsOut: 250 }), split("b@example.com", { runsOutAt: iso(now + 25 * 864e5), runsOut: 900 })],
  models: [chen.models[0]],
  groups: [{ id: "m4", name: "M4", members: [`${WB}/minimax-m4`], ready: true, memberInfo: [{ id: `${WB}/minimax-m4`, ready: true, provider: WB, name: "WorkBuddy" }] }],
  tokens: { days: tokens.days, groups: {}, rates: { m4: { [WB]: { perM: 500, models: ["minimax-m4"], byUse: true, calls: 12 } } } },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: an account's extra credits count by what is left of them, not every package it was given, and what runs out before the reset is said`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1100, 420]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          recordNavigationErrors(page, engine, errors);
          await page.route("**/*", serve(lang, true, extraFx));
          await page.addInitScript(() => localStorage.setItem("magpie.routingFoundOpen", "1"));
          await page.goto("http://magpie.test/?view=groups");
          const line = page.locator('#view-groups .rt-group[data-id="m4"] .rt-gtok');
          await line.waitFor({ timeout: boot });
          const say = (key, vars) => page.evaluate(([k, v]) => t(k, v), [key, vars]);
          const n = (x) => page.evaluate((x) => fmtN(x), x);
          const want = await say("≈ {n} / {whole} left", { n: await n(10.4e6), whole: await n(12e6) });
          await page.waitForFunction((a) => document.querySelector('#view-groups .rt-group[data-id="m4"] .rt-gtok .say')?.textContent.startsWith(a), want, { timeout: boot })
            .catch(async () => assert.fail(`${lang}: "${await line.locator(".say").textContent().catch(() => "")}" wants "${want}"`));
          const tip = await line.getAttribute("title");
          assert.ok(tip.includes(await say("extra credits don't start again with the plan's, so they count by what is left of them")), `${lang}: the hover says how the extra credits count:\n${tip}`);
          const lapse = await page.evaluate((at) => t("at least {n} of the tokens left run out before it starts again, the first {when}", { n: fmtN(5e5), when: resetClock(new Date(at)) }), now + 3 * 864e5);
          assert.ok(tip.includes(lapse), `${lang}: the hover says what runs out before the reset, "${lapse}":\n${tip}`);
          const fit = await line.evaluate((l) => { const c = l.closest(".rt-group").getBoundingClientRect(), r = l.getBoundingClientRect();
            return { inside: r.left >= c.left - 0.5 && r.right <= c.right + 0.5, cut: l.querySelector(".say").scrollWidth > l.querySelector(".say").clientWidth + 1 }; });
          assert.ok(fit.inside, `${lang} at ${width}: the line inside its card`);
          assert.ok(!fit.cut, `${lang} at ${width}: the figure isn't cut`);
          const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
          assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
          if (process.env.ARTIFACT_DIR) await page.locator("#view-groups").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-tokens-extra-${engine}-${lang}-${width}.png`) });
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}

// chen in #help: a group whose models no call has priced on a provider of
// credits fell back to what magpie routed (holds), which leaves use
// outside magpie out. It is now told at the provider's average, every
// call's credits together (average), and when too few calls said a price
// to tell even that, the account is left out and says why, never told
// from holds. avg: GLM-5 on WorkBuddy at its average of 250 a million,
// 2 × 2,600 of 6,000 credits, 20.8M of 24M. few: on a provider whose two
// calls said a price, its account (50M by holds) is left out.
const WX = "wbx";
const averageFx = {
  quotas: [split("a@example.com"), split("b@example.com"),
    { provider: WX, name: "WBX", user: "x@example.com", plan: "Pro", readAt: iso(now),
      windows: [{ name: "Credits", used: 40, amount: 400, limit: 1000, unit: "credits", resetsAt: iso(now + 20 * 864e5),
        holds: { tokens: 50_000_000, used: 40, routed: { calls: 9, tokens: 20_000_000 } } }] }],
  models: [{ id: `${WB}/glm-5`, name: "GLM-5", providerName: "WorkBuddy", icon: "generic" }, { id: `${WX}/glm-5`, name: "GLM-5", providerName: "WBX", icon: "generic" }],
  groups: [
    { id: "avg", name: "Avg", members: [`${WB}/glm-5`], ready: true, memberInfo: [{ id: `${WB}/glm-5`, ready: true, provider: WB, name: "WorkBuddy" }] },
    { id: "few", name: "Few", members: [`${WX}/glm-5`], ready: true, memberInfo: [{ id: `${WX}/glm-5`, ready: true, provider: WX, name: "WBX" }] },
  ],
  tokens: { days: tokens.days, groups: { few: [...Array(14)].map(() => 1_000_000) },
    rates: { avg: { [WB]: { perM: 250, models: ["glm-5"], byUse: false, calls: 9, average: true } },
      few: { [WX]: { perM: 0, models: ["glm-5"], byUse: false, calls: 2, average: true } } } },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a group whose models no call priced is told at the provider's average, never from what magpie routed`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1100, 420]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          recordNavigationErrors(page, engine, errors);
          await page.route("**/*", serve(lang, true, averageFx));
          await page.addInitScript(() => localStorage.setItem("magpie.routingFoundOpen", "1"));
          await page.goto("http://magpie.test/?view=groups");
          const line = (id) => page.locator(`#view-groups .rt-group[data-id="${id}"] .rt-gtok`);
          await line("few").waitFor({ timeout: boot });
          const say = (key, vars) => page.evaluate(([k, v]) => t(k, v), [key, vars]);
          const n = (x) => page.evaluate((x) => fmtN(x), x);
          const want = await say("≈ {n} / {whole} left", { n: await n(20.8e6), whole: await n(24e6) });
          await page.waitForFunction((a) => document.querySelector('#view-groups .rt-group[data-id="avg"] .rt-gtok .say')?.textContent.startsWith(a), want, { timeout: boot })
            .catch(async () => assert.fail(`${lang}: "${await line("avg").locator(".say").textContent().catch(() => "")}" wants "${want}"`));
          const tip = { avg: await line("avg").getAttribute("title"), few: await line("few").getAttribute("title") };
          const how = await say("at ≈ {n} credits per 1M tokens, what every call here cost together, as no call of {models} said its cost ({calls} calls)", { n: await n(250), models: "glm-5", calls: 9 });
          assert.ok(tip.avg.includes(how), `${lang}: avg says it is the provider's average, "${how}":\n${tip.avg}`);
          // few: no figure from holds, the account left out with why
          const few = await line("few").locator(".say").textContent();
          assert.ok(!few.includes(await n(50e6)) && !few.includes(await n(30e6)), `${lang}: few isn't told from what magpie routed: "${few}"`);
          assert.ok(tip.few.includes("x@example.com: " + await say("too few calls here said what they cost to price its tokens ({calls} of {need})", { calls: 2, need: 3 })), `${lang}: few says why:\n${tip.few}`);
          assert.ok(!tip.few.includes(await say("from the tokens magpie sent through it over the share used: use outside magpie makes it low")), `${lang}: and not holds:\n${tip.few}`);
          for (const id of ["avg", "few"]) {
            const fit = await line(id).evaluate((l) => { const c = l.closest(".rt-group").getBoundingClientRect(), r = l.getBoundingClientRect();
              return { inside: r.left >= c.left - 0.5 && r.right <= c.right + 0.5, cut: l.querySelector(".say").scrollWidth > l.querySelector(".say").clientWidth + 1 }; });
            assert.ok(fit.inside, `${lang} at ${width}: ${id}'s line inside its card`);
            assert.ok(!fit.cut, `${lang} at ${width}: ${id}'s figure isn't cut`);
          }
          const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
          assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
          if (process.env.ARTIFACT_DIR) await page.locator("#view-groups").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-tokens-average-${engine}-${lang}-${width}.png`) });
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}

// chen on Discord (v0.1.5805), checking the Tokens row against its own
// numbers. Command Code's three cards were told by their Credits, 2.7M
// of 11M left, while every card's Weekly was used up, and routing stops
// an account when any of its windows runs out (Allowance.Full);
// OpenCode was told by its Month, 4.1M of 6.9M, while its 7 days had
// 1.7M of 3.5M. Each account is now told by its window of a day or
// longer with the fewest tokens left, and the hover says so. A group
// priced at the provider's average said "what glm-5.3 cost at API
// prices"; the readings, since when and r² the fit stands on weren't
// said; and the vendor's own credits weren't beside the dollars. These
// are chen's cards as /api/usage/quotas gave them (anon-data.json),
// every time moved by the same amount so they stand where they stood
// against the read, and its groups' costs as /api/usage/groups gave
// them.
const CCP = "commandcode-plan", OCG = "opencode-go";
const chenCards = [
  { provider: CCP, name: "Command Code", plan: "Go", user: "卡A", readAt: "2026-12-06T14:16:35.757+08:00", windows: [
    { name: "5 hours", used: 0, holdsWhy: "low", period: 18000, heldBy: "Weekly" },
    { name: "Credits", used: 60.591797740000004, resetsAt: "2026-12-25T14:22:57Z", display: "6.06 / 10.00 credits", amount: 6.06, limit: 10, unit: "credits", holdsWhy: "span", spendWhy: "few" },
    { name: "Weekly", used: 100, resetsAt: "2026-12-09T08:25:14.392Z", holdsWhy: "none", startsAt: "2026-12-02T08:25:14.392Z", period: 604800 }] },
  { provider: CCP, name: "Command Code", plan: "Go", user: "卡B", readAt: "2026-12-06T14:16:35.506+08:00", windows: [
    { name: "5 hours", used: 0, holdsWhy: "low", period: 18000, heldBy: "Weekly" },
    { name: "Credits", used: 60.591797740000004, resetsAt: "2026-12-25T14:22:57Z", display: "6.06 / 10.00 credits", amount: 6.06, limit: 10, unit: "credits", holdsWhy: "span",
      spend: { cost: 6.207050281151225, perM: 0.9324208839042815, used: 60.11, readings: 59, calls: 626, r2: 0.996, sure: "high", since: "2026-12-02T08:44:08Z" } },
    { name: "Weekly", used: 100, resetsAt: "2026-12-09T08:25:14.392Z", startsAt: "2026-12-02T08:25:14.392Z", period: 604800,
      holds: { tokens: 4048415, cost: 3.740488082000001, priced: true, used: 100, routed: { calls: 631, tokens: 4048415, cacheRead: 54455268, cost: 3.740488082000001 }, since: "2026-12-02T08:25:14.392Z" } }] },
  { provider: CCP, name: "Command Code", plan: "Go", user: "卡C", readAt: "2026-12-06T14:16:35.712+08:00", windows: [
    { name: "5 hours", used: 0, holdsWhy: "low", period: 18000, heldBy: "Weekly" },
    { name: "Credits", used: 89.09320421800001, resetsAt: "2026-12-06T10:34:46Z", display: "8.91 / 10.00 credits", amount: 8.91, limit: 10, unit: "credits", holdsWhy: "span", heldBy: "Weekly",
      spend: { cost: 6.681277052391802, perM: 0.620901433072243, used: 43.89999999999999, outside: 0.6799999999999997, readings: 83, calls: 698, r2: 0.986, sure: "high", since: "2026-12-03T01:03:26Z" } },
    { name: "Weekly", used: 100, resetsAt: "2026-12-08T07:59:22.636Z", startsAt: "2026-12-01T07:59:22.636Z", period: 604800,
      holds: { tokens: 4723907, cost: 2.933080626000002, priced: true, used: 100, routed: { calls: 698, tokens: 4723907, cacheRead: 64679584, cost: 2.933080626000002 }, since: "2026-12-03T01:03:26Z" } }] },
  { provider: OCG, name: "Opencode", user: "", readAt: "2026-12-06T14:17:16.878+08:00", windows: [
    { name: "5 hours", used: 0, spendWhy: "short", period: 18000 },
    { name: "7 days", used: 53, resetsAt: "2026-12-07T00:00:00Z", startsAt: "2026-11-30T00:00:00Z", period: 604800,
      spend: { cost: 7.623970638297872, perM: 2.29415957918136, used: 47, outside: 3, readings: 12, calls: 206, r2: 1, sure: "high", since: "2026-12-04T07:11:49Z" } },
    { name: "Month", used: 40, resetsAt: "2026-12-23T17:42:57Z", startsAt: "2026-11-23T17:42:57Z", period: 2592000,
      spend: { cost: 14.818094999999998, perM: 2.2648553685242687, used: 26, outside: 1, readings: 13, calls: 236, r2: 0.999, sure: "high", since: "2026-12-04T06:56:40Z" } }] },
];
// chenAt: a time of chen's as it stands against now, the read now
const chenRead = Date.parse("2026-12-06T14:17:16.878+08:00");
const chenAt = (s) => iso(now + Date.parse(s) - chenRead);
const moved = (x) => (Array.isArray(x) ? x.map(moved) : x && typeof x === "object"
  ? Object.fromEntries(Object.entries(x).map(([k, v]) => [k, ["readAt", "resetsAt", "startsAt", "since"].includes(k) ? chenAt(v) : moved(v)])) : x);
const chenModels = [{ id: `${CCP}/minimax/minimax-m4`, name: "MiniMax M4", providerName: "Command Code", icon: "generic" },
  { id: `${OCG}/minimax-m4`, name: "MiniMax M4", providerName: "Opencode", icon: "generic" },
  { id: `${CCP}/zai-org/GLM-5.3`, name: "GLM-5.3", providerName: "Command Code", icon: "generic" },
  { id: `${OCG}/glm-5.3`, name: "GLM-5.3", providerName: "Opencode", icon: "generic" }];
const chenGroup = (id, ms) => ({ id, name: id, members: ms, ready: true,
  memberInfo: ms.map((m) => ({ id: m, ready: true, provider: m.split("/")[0], name: m.startsWith(CCP) ? "Command Code" : "Opencode" })) });
const chenFx = (cards) => ({
  quotas: moved(cards), models: chenModels,
  groups: [chenGroup("minimax-m4-cc", [`${CCP}/minimax/minimax-m4`, `${OCG}/minimax-m4`]), chenGroup("auto-glm-5-3", [`${CCP}/zai-org/GLM-5.3`, `${OCG}/glm-5.3`])],
  tokens: { days: tokens.days, groups: {}, rates: {}, costs: {
    "minimax-m4-cc": { [CCP]: { perM: 1.1730155401137081, models: ["minimax/minimax-m4"], byUse: true, calls: 456, fit: true }, [OCG]: { perM: 2.1596520257468814, models: ["minimax-m4"], byUse: true, calls: 234, fit: true } },
    "auto-glm-5-3": { [CCP]: { perM: 0.3123277959888846, models: ["zai-org/GLM-5.3"], byUse: false, calls: 6496, average: true }, [OCG]: { perM: 0.3764349416040042, models: ["glm-5.3"], byUse: false, calls: 5402, average: true } } } },
});
// the day after, as it would be: 卡B's Weekly started again, so its
// Credits are what hold it
const chenAfter = chenFx([{ ...chenCards[1], windows: [chenCards[1].windows[0], chenCards[1].windows[1],
  { name: "Weekly", used: 0, holdsWhy: "low", resetsAt: "2026-12-16T08:25:14.392Z", startsAt: "2026-12-09T08:25:14.392Z", period: 604800 }] }]);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: each account is told by its window with the fewest tokens left, said with how sure, the vendor's own count and an average price as such`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1100, 420]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          recordNavigationErrors(page, engine, errors);
          const open = async (fx) => {
            await page.unrouteAll();
            await page.route("**/*", serve(lang, true, fx));
            await page.addInitScript(() => localStorage.setItem("magpie.routingFoundOpen", "1"));
            await page.goto("http://magpie.test/?view=groups");
          };
          const line = (id) => page.locator(`#view-groups .rt-group[data-id="${id}"] .rt-gtok`);
          const say = (key, vars) => page.evaluate(([k, v]) => t(k, v), [key, vars]);
          const n = (x) => page.evaluate((x) => fmtN(x), x);
          const usd = (v) => page.evaluate((v) => { const y = costInYuan(), x = y ? v * fx.rate : v; return (y ? "¥" : "$") + (x >= 1 ? x.toFixed(2) : x.toFixed(3)); }, v);
          const when = (s) => page.evaluate((ms) => dateFmt({ month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", ...hourClock() }).format(new Date(ms)), Date.parse(chenAt(s)));
          const shows = async (id, want) => page.waitForFunction(([id, a]) => document.querySelector(`#view-groups .rt-group[data-id="${id}"] .rt-gtok .say`)?.textContent.startsWith(a), [id, want], { timeout: boot })
            .catch(async () => assert.fail(`${lang}: ${id} "${await line(id).locator(".say").textContent().catch(() => "")}" wants "${want}"`));
          const fits = async (id) => {
            const fit = await line(id).evaluate((l) => { const c = l.closest(".rt-group").getBoundingClientRect(), r = l.getBoundingClientRect();
              return { inside: r.left >= c.left - 0.5 && r.right <= c.right + 0.5, cut: l.querySelector(".say").scrollWidth > l.querySelector(".say").clientWidth + 1 }; });
            assert.ok(fit.inside, `${lang} at ${width}: ${id}'s line inside its card`);
            assert.ok(!fit.cut, `${lang} at ${width}: ${id}'s figure isn't cut`);
          };

          await open(chenFx(chenCards));
          await line("minimax-m4-cc").waitFor({ timeout: boot });
          // OpenCode by its 7 days, 7.62 at 2.16 a million: 1,659,187 of
          // 3,530,185; 卡B and 卡C by their Weekly, used up: none of
          // 4,048,415 and 4,723,907; 卡A, Weekly used up and no figure, out
          await shows("minimax-m4-cc", await say("≈ {n} / {whole} left", { n: await n(1659187), whole: await n(3530185 + 4048415 + 4723907) }));
          const text = await line("minimax-m4-cc").locator(".say").textContent();
          assert.ok(text.includes(await say("{n}/{total} accounts", { n: 3, total: 4 })), `${lang}: "${text}" says 3 of 4 accounts`);
          const tip = await line("minimax-m4-cc").getAttribute("title");
          for (const [rule, vars] of [
            ["Each account is counted by its window with the fewest tokens left, of those a day or longer: routing stops it when any runs out.", {}],
            ["≈ {n} of {whole} tokens left", { n: await n(1659187), whole: await n(3530185) }],
            ["≈ {n} of {whole} tokens left", { n: await n(0), whole: await n(4048415 + 4723907) }],
            ["at ≈ {n} per 1M tokens, what {models} cost at API prices", { n: await usd(2.1596520257468814), models: "minimax-m4" }],
            ["from {n} readings since {when}, r² {r2}", { n: 12, when: await when("2026-12-04T07:11:49Z"), r2: "1.000" }],
            ["from {n} calls since {when}", { n: 631 + 698, when: await when("2026-12-02T08:25:14.392Z") }],
          ]) {
            const how = await say(rule, vars);
            assert.ok(tip.includes(how), `${lang}: the hover says "${how}":\n${tip}`);
          }
          // and why its Weekly has no figure, beside its being used up
          const [spent, why] = await page.evaluate(() => [shortWindow("Weekly") + " " + t("used up"), t("magpie sent nothing through it in this window")]);
          const lineA = tip.split("\n").find((l) => l.includes("卡A: ")) || "";
          assert.ok(lineA.includes("卡A: " + spent) && lineA.endsWith(" · " + why), `${lang}: 卡A out, its Weekly used up, and why:\n${tip}`);
          assert.ok(!tip.includes(await n(4116801)) && !tip.includes(await n(6861335)), `${lang}: not OpenCode's Month:\n${tip}`);
          assert.ok(!tip.includes(await n(2705708)), `${lang}: not Command Code's Credits:\n${tip}`);
          await fits("minimax-m4-cc");

          // auto-glm-5-3: no call of glm-5.3 priced on OpenCode, its 5,402 calls' average
          const avg = await line("auto-glm-5-3").getAttribute("title");
          const said = await say("at ≈ {n} per 1M tokens, what every call here cost together at API prices, as no call of {models} was priced here ({calls} calls)", { n: await usd(0.3764349416040042), models: "glm-5.3", calls: 5402 });
          assert.ok(avg.includes(said), `${lang}: the average said as such, "${said}":\n${avg}`);
          assert.ok(!avg.includes(await say("at ≈ {n} per 1M tokens, what {models} cost at API prices", { n: await usd(0.3764349416040042), models: "glm-5.3" })), `${lang}: not glm-5.3's own price:\n${avg}`);
          await fits("auto-glm-5-3");
          const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
          assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
          if (process.env.ARTIFACT_DIR) await page.locator('#view-groups .rt-group[data-id="minimax-m4-cc"]').screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-tokens-chen5805-${engine}-${lang}-${width}.png`) });

          // the day after: 卡B by its Credits, 6.21 at 1.17 a million,
          // 5,291,533 whole and 39.4% left, its vendor's 3.94 of 10 credits beside
          await open(chenAfter);
          await shows("minimax-m4-cc", await say("≈ {n} / {whole} left", { n: await n(2084864), whole: await n(5291533) }));
          const after = await line("minimax-m4-cc").getAttribute("title");
          const count = await page.evaluate(() => countFormat.format(3.94) + " / " + countFormat.format(10) + " " + t("credits"));
          for (const [rule, vars] of [
            ["{count} left by its vendor's own count. The dollars are magpie's calls at API prices, not a price of its credits.", { count }],
            ["from {n} readings since {when}, r² {r2}", { n: 59, when: await when("2026-12-02T08:44:08Z"), r2: "0.996" }],
          ]) {
            const how = await say(rule, vars);
            assert.ok(after.includes(how), `${lang}: the hover says "${how}":\n${after}`);
          }
          await fits("minimax-m4-cc");
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}

// chen on Discord (v0.1.5847): Meoo's four accounts, each "积分用量"
// window used up (0 / 22,795 credits, no reset; a daily login grants
// more), said only "积分用量 used up", which read as why none was
// reckoned. An account whose window is used up and has a whole reckoned
// is counted with none left; one with no whole says why beside its
// being used up.
const MEOO = "meoo";
const meooCard = (user, w) => ({ provider: MEOO, name: "Meoo", user, readAt: iso(now),
  windows: [{ name: "积分用量", used: 100, display: "22,795 / 22,795 积分", amount: 22795, limit: 22795, unit: "积分", ...w }] });
const meoo = {
  quotas: [meooCard("m1@example.com", { spendWhy: "few" }), meooCard("m2@example.com", { spendWhy: "still" }), meooCard("m3@example.com", {}),
    meooCard("m4@example.com", { spend: { cost: 4.5, perM: 1.5, used: 100, readings: 40, calls: 300, r2: 0.99, sure: "measured", since: iso(now - 6 * 864e5) } })],
  models: [{ id: `${MEOO}/qwen3-coder`, name: "Qwen3 Coder", providerName: "Meoo", icon: "generic" }],
  groups: [{ id: "meoo", name: "meoo", members: [`${MEOO}/qwen3-coder`], ready: true, memberInfo: [{ id: `${MEOO}/qwen3-coder`, ready: true, provider: MEOO, name: "Meoo" }] }],
  tokens: { days: tokens.days, groups: {}, rates: {}, costs: { meoo: { [MEOO]: { perM: 1.5, models: ["qwen3-coder"], byUse: true, calls: 300, fit: true } } } },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a used-up window counts at none left when its whole is reckoned, and says why when it isn't`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1100, 420]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          recordNavigationErrors(page, engine, errors);
          await page.route("**/*", serve(lang, true, meoo));
          await page.addInitScript(() => localStorage.setItem("magpie.routingFoundOpen", "1"));
          await page.goto("http://magpie.test/?view=groups");
          const line = page.locator('#view-groups .rt-group[data-id="meoo"] .rt-gtok');
          await line.waitFor({ timeout: boot });
          const say = (key, vars) => page.evaluate(([k, v]) => t(k, v), [key, vars]);
          const n = (x) => page.evaluate((x) => fmtN(x), x);
          // m4: $4.50 whole at $1.50 a million, 3M, none left
          const want = await say("≈ {n} / {whole} left", { n: await n(0), whole: await n(3e6) });
          await page.waitForFunction((a) => document.querySelector('#view-groups .rt-group[data-id="meoo"] .rt-gtok .say')?.textContent.startsWith(a), want, { timeout: boot })
            .catch(async () => assert.fail(`${lang}: "${await line.locator(".say").textContent().catch(() => "")}" wants "${want}"`));
          const text = await line.locator(".say").textContent();
          assert.ok(text.includes(await say("{n}/{total} accounts", { n: 1, total: 4 })), `${lang}: "${text}" says 1 of 4 accounts`);
          const tip = await line.getAttribute("title");
          const spent = await page.evaluate(() => shortWindow("积分用量") + " " + t("used up") + " · ");
          for (const [user, why] of [["m1@example.com", "too few readings of its share used to reckon from"], ["m2@example.com", "its share used has moved too little to reckon from"], ["m3@example.com", "not reckoned yet"]]) {
            const said = user + ": " + spent + (await say(why));
            assert.ok(tip.includes(said), `${lang}: the hover says "${said}":\n${tip}`);
          }
          const fit = await line.evaluate((l) => { const c = l.closest(".rt-group").getBoundingClientRect(), r = l.getBoundingClientRect();
            return { inside: r.left >= c.left - 0.5 && r.right <= c.right + 0.5, cut: l.querySelector(".say").scrollWidth > l.querySelector(".say").clientWidth + 1 }; });
          assert.ok(fit.inside && !fit.cut, `${lang} at ${width}: the line fits`);
          if (process.env.ARTIFACT_DIR) await page.locator('#view-groups .rt-group[data-id="meoo"]').screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-tokens-meoo-${engine}-${lang}-${width}.png`) });
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}

// chen on Discord (v0.1.5874): four Meoo accounts said "not reckoned
// yet" for good. Each card tells a balance, "0 积分", which is its
// 积分用量 window's own left told again, and magpie left every card with
// a balance out of its reckoning without a word. Now it reckons them and
// they say what stands in the way, and an account that still can't be
// reckoned says why, whatever the reason: a balance of its own beside
// its windows (Codex's credits), another magpie's account, a model
// family's window, a window whose using up doesn't stop the account, a
// key that names no account beside another. "not reckoned yet" is left
// for a card magpie hasn't reckoned at all.
const chenMeoo = { provider: MEOO, name: "Meoo", plan: "个人版", user: "m1@example.com",
  windows: [{ name: "积分用量", used: 100, display: "5,533 / 5,533 积分", amount: 5533, limit: 5533, unit: "积分", trayKind: "name:积分用量", holdsWhy: "clock", spendWhy: "few" },
    { name: "每日登录", used: 0, display: "500 积分/日", text: true, aside: true }],
  balance: "0 积分", readAt: "2026-12-07T14:00:09.701499223+08:00", lastServedAt: "2026-12-01T11:49:42.885127085Z" };
const whyFx = {
  quotas: [acct, chenMeoo,
    { provider: AC, name: names[AC], user: "b@example.com", plan: "Plus", readAt: iso(now), balance: "12 credits",
      windows: [{ name: "Weekly", used: 30, resetsAt: iso(now + 3 * 864e5), holdsWhy: "balance", spendWhy: "balance" }] },
    { provider: "office/zai", name: "Z.ai · Office", user: "r@example.com", from: "Office", plan: "Pro", readAt: iso(now),
      windows: [{ name: "Weekly", used: 30, resetsAt: iso(now + 3 * 864e5) }] },
    { provider: "agy", name: "Antigravity", user: "g@example.com", plan: "Pro", readAt: iso(now),
      windows: [{ name: "Gemini 3.1 Pro", family: "Gemini", used: 30, resetsAt: iso(now + 3 * 864e5) }, { name: "Gemini 3 Flash", family: "Gemini", used: 20, resetsAt: iso(now + 3 * 864e5) }] },
    { provider: "cp", name: "Completions", user: "cp@example.com", plan: "Pro", readAt: iso(now),
      windows: [{ name: "Monthly", used: 30, resetsAt: iso(now + 20 * 864e5), aside: true }] },
    { provider: "kk", name: "Key one", user: "", plan: "Pro", readAt: iso(now), windows: [{ name: "Monthly", used: 30, resetsAt: iso(now + 20 * 864e5) }] },
    { provider: "kk", name: "Key two", user: "", plan: "Pro", readAt: iso(now), windows: [{ name: "Monthly", used: 30, resetsAt: iso(now + 20 * 864e5) }] }],
  models: [AC, MEOO, "office", "agy", "cp", "kk"].map((p) => ({ id: `${p}/glm-5`, name: "GLM-5", providerName: p, icon: "generic" })),
  groups: [{ id: "why", name: "Why", members: [AC, MEOO, "office", "agy", "cp", "kk"].map((p) => `${p}/glm-5`), ready: true,
    memberInfo: [AC, MEOO, "office", "agy", "cp", "kk"].map((p) => ({ id: `${p}/glm-5`, ready: true, provider: p, name: p, ...(p === "office" ? { cards: "office/zai" } : {}) })) }],
  tokens: { days: tokens.days, groups: {}, rates: {}, costs: {} },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: every account the Tokens row leaves out says why, a card with a balance too`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1100, 420]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          recordNavigationErrors(page, engine, errors);
          await page.route("**/*", serve(lang, true, whyFx));
          await page.addInitScript(() => localStorage.setItem("magpie.routingFoundOpen", "1"));
          await page.goto("http://magpie.test/?view=groups");
          const line = page.locator('#view-groups .rt-group[data-id="why"] .rt-gtok');
          await line.waitFor({ timeout: boot });
          const say = (key, vars) => page.evaluate(([k, v]) => t(k, v), [key, vars]);
          await page.waitForFunction(() => document.querySelector('#view-groups .rt-group[data-id="why"] .rt-gtok')?.title.includes("cp@example.com"), null, { timeout: boot })
            .catch(async () => assert.fail(`${lang}: no reasons yet:\n${await line.getAttribute("title")}`));
          const tip = await line.getAttribute("title");
          const spent = await page.evaluate(() => shortWindow("积分用量") + " " + t("used up") + " · ");
          for (const [who, why] of [
            ["m1@example.com: " + spent, "too few readings of its share used to reckon from"],
            ["b@example.com: ", "it has a balance beside its plan, so which of them paid for magpie's calls isn't known"],
            ["r@example.com: ", "its calls go through another magpie, whose log this one doesn't have"],
            ["g@example.com: ", "its window counts only some models' calls"],
            ["cp@example.com: ", "using its window up doesn't stop the account"],
            ["Key one: ", "it names no account, so which of its provider's calls are its own isn't known"],
            ["Key two: ", "it names no account, so which of its provider's calls are its own isn't known"],
          ]) {
            const said = who + await say(why);
            assert.ok(tip.includes(said), `${lang}: the hover says "${said}":\n${tip}`);
          }
          // the account lines, under each provider's: none says "not reckoned yet"
          const nr = await say("not reckoned yet"), vague = tip.split("\n").filter((l) => /^\s+\S/.test(l) && l.trim().endsWith(nr));
          assert.deepEqual(vague, [], `${lang}: no account left at "not reckoned yet":\n${tip}`);
          const fit = await line.evaluate((l) => { const c = l.closest(".rt-group").getBoundingClientRect(), r = l.getBoundingClientRect();
            return { inside: r.left >= c.left - 0.5 && r.right <= c.right + 0.5, cut: l.querySelector(".say").scrollWidth > l.querySelector(".say").clientWidth + 1 }; });
          assert.ok(fit.inside && !fit.cut, `${lang} at ${width}: the line fits`);
          const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
          assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
          if (process.env.ARTIFACT_DIR) await page.locator('#view-groups .rt-group[data-id="why"]').screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-tokens-why-${engine}-${lang}-${width}.png`) });
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}

// chen on Discord (v0.1.5987, "现在是越修复越差, 能反推出Token总量的供应商
// 数量越来越少"), with the Routing page's own data as the attachment
// (fixtures/chen-group-tokens.json, its bytes): a group of the user's
// counted the members it has switched off. minimax-m4-cc, WorkBuddy and
// WorkBuddy AI off, said 4/14 accounts where 6 are its own; and
// deepseek-v4.1-flash-cc, its four plans that could be reckoned all off,
// said ≈4.0M / 17M left and 4/22, where none of its 9 accounts can be
// reckoned and the total isn't known. The row is now told over the
// members the gateway sends to (provider.Group.routes), as
// /api/usage/groups prices them: one switched off in the group is no
// account of it, named apart on hover; a group whose every plan account
// can't be reckoned says total unknown, 0/N, not nothing or the old
// figure; the other groups sharing its accounts are those that send
// through them. Open Design's 7 days, with "$1.00" beside it, says that
// which of the two paid isn't known, not that the balance did.
const ev = require("./fixtures/chen-group-tokens.json");
const shift = now - Date.parse(ev.capturedAt); // its clock to the test's
function shifted(x) {
  if (Array.isArray(x)) return x.map(shifted);
  if (!x || typeof x !== "object") return x;
  return Object.fromEntries(Object.entries(x).map(([k, v]) => [k, ["startsAt", "resetsAt", "since", "readAt"].includes(k) && typeof v === "string" ? iso(Date.parse(v) + shift) : shifted(v)]));
}
// the evidence names each account A1, A2 by provider, and tells a
// balance only as there being one, but for Open Design's, read again
const evBalance = { opendesign: ev.openDesignAdditionalEvidence.balance, meoo: "250 积分" };
const evQuotas = ev.accounts.map((a) => ({ provider: a.provider, name: a.provider, user: a.account, plan: a.plan || "", readAt: iso(Date.parse(a.readAt) + shift),
  ...(a.hasError ? { error: "read failed" } : {}), ...(a.hasBalance ? { balance: evBalance[a.provider] } : {}), windows: shifted(a.windows) }));
const evModels = [...new Set(ev.groups.flatMap((g) => g.members))].map((id) => ({ id, name: id.slice(id.indexOf("/") + 1), providerName: id.slice(0, id.indexOf("/")), icon: "generic" }));
const evGroup = (g) => ({ ...g, name: g.id, ready: true, memberInfo: g.memberInfo.map((i) => ({ ...i, ready: true })) });
const evTokens = { days: tokens.days, groups: {}, rates: Object.fromEntries(ev.groups.filter((g) => g.rates).map((g) => [g.id, g.rates])), costs: Object.fromEntries(ev.groups.map((g) => [g.id, g.costs])) };
const chenOff = { quotas: evQuotas, models: evModels, groups: ev.groups.map(evGroup), tokens: evTokens };
// what minimax-m4-cc's four are told, by windowTokens' own sums: OpenCode
// Go's 7 days and Command Code's Weekly windows, the ones with the fewest
// tokens left (A1's Weekly is used up, with no figure)
const acc = (p, n) => ev.accounts.find((a) => a.account === `${p}-A${n}`), win = (a, name) => a.windows.find((w) => w.name === name);
const costM4 = ev.groups.find((g) => g.id === "minimax-m4-cc").costs;
const oc7 = win(acc("opencode-go", 1), "7 days"), ocPer = 1e6 / costM4["opencode-go"].perM;
const weeks = [2, 3, 4].map((n) => win(acc("commandcode-plan", n), "Weekly"));
const m4Whole = Math.round(oc7.spend.cost * ocPer) + weeks.reduce((a, w) => a + w.holds.tokens, 0);
const m4Left = Math.round(oc7.spend.cost * (1 - oc7.used / 100) * ocPer) + weeks.reduce((a, w) => a + Math.round(w.holds.tokens * (1 - w.used / 100)), 0);
// and the edges beside it: every member off; a manual group, which sends
// to its pick alone; one provider's two models, one off; a found group
// with a provider switched off
const OCm = "opencode-go/minimax-m4", CCm = "commandcode-plan/minimax/minimax-m4", OCd = "opencode-go/deepseek-v4.1-flash";
const info2 = (id) => ({ id, ready: true, provider: id.slice(0, id.indexOf("/")) });
const chenEdge = { quotas: evQuotas, models: evModels, tokens: { ...evTokens, costs: { alloff: costM4, manual: costM4, part: costM4, found: costM4 } },
  groups: [
    { id: "alloff", name: "alloff", members: [OCm, CCm], off: [OCm, CCm], ready: true, memberInfo: [OCm, CCm].map(info2) },
    { id: "manual", name: "manual", members: [OCm, CCm], routing: "manual", pick: OCm, ready: true, memberInfo: [OCm, CCm].map(info2) },
    { id: "part", name: "part", members: [OCd, OCm], off: [OCd], ready: true, memberInfo: [OCd, OCm].map(info2) },
    { id: "found", name: "found", auto: true, members: [OCm, CCm], ready: true, memberInfo: [info2(OCm), { ...info2(CCm), providerOff: true }] },
  ] };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a group's Tokens row counts only the members it sends to, and a row none of whose accounts can be reckoned says the total isn't known`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1100, 420]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          recordNavigationErrors(page, engine, errors);
          await page.route("**/*", serve(lang, true, chenOff));
          await page.addInitScript(() => localStorage.setItem("magpie.routingFoundOpen", "1"));
          await page.goto("http://magpie.test/?view=groups");
          const line = (id) => page.locator(`#view-groups .rt-group[data-id="${id}"] .rt-gtok`);
          await line("minimax-m4-cc").waitFor({ timeout: boot });
          const say = (key, vars) => page.evaluate(([k, v]) => t(k, v), [key, vars]);
          const n = (x) => page.evaluate((x) => fmtN(x), x);
          const m4 = await say("≈ {n} / {whole} left", { n: await n(m4Left), whole: await n(m4Whole) });
          await page.waitForFunction((a) => document.querySelector('#view-groups .rt-group[data-id="minimax-m4-cc"] .rt-gtok .say')?.textContent.startsWith(a), m4, { timeout: boot })
            .catch(async () => assert.fail(`${lang}: "${await line("minimax-m4-cc").locator(".say").textContent().catch(() => "")}" wants "${m4}"`));
          // the same four counted, of its own 6, not 14
          const text = { m4: await line("minimax-m4-cc").locator(".say").textContent() };
          assert.ok(text.m4.includes(await say("{n}/{total} accounts", { n: 4, total: 6 })), `${lang}: "${text.m4}" says 4 of 6 accounts`);
          // none of the 9 can be reckoned: total unknown, 0/9, never the 17M of the members switched off
          await line("deepseek-v4.1-flash-cc").waitFor()
            .catch(async () => assert.fail(`${lang}: deepseek-v4.1-flash-cc has no Tokens row`));
          text.flash = await line("deepseek-v4.1-flash-cc").locator(".say").textContent();
          assert.ok(text.flash.startsWith(await say("total unknown")), `${lang}: "${text.flash}" says the total isn't known`);
          assert.ok(text.flash.includes(await say("{n}/{total} accounts", { n: 0, total: 9 })), `${lang}: "${text.flash}" says 0 of 9 accounts`);
          assert.ok(!text.flash.includes(await n(m4Whole)), `${lang}: "${text.flash}" tells no figure`);
          assert.equal(await line("deepseek-v4.1-flash-cc").locator(".rt-pbar.none").count(), 1, `${lang}: an empty bar for no figure`);

          const tip = { m4: await line("minimax-m4-cc").getAttribute("title"), flash: await line("deepseek-v4.1-flash-cc").getAttribute("title") };
          const unknown = await say("None of them can be reckoned yet, so the total isn't known. That doesn't mean none is left.");
          assert.ok(tip.flash.includes(await say("Left now in its members' plans, pay-as-you-go aside: {n} of {total} accounts counted", { n: 0, total: 9 })), `${lang}: 0 of 9:\n${tip.flash}`);
          assert.ok(tip.flash.includes(unknown), `${lang}: unknown is not none:\n${tip.flash}`);
          assert.ok(!tip.m4.includes(unknown), `${lang}: m4 has a figure:\n${tip.m4}`);
          // the members switched off, named apart; none of their accounts in a count
          const offSay = (names) => say("Switched off in this group, so not counted: {names}", { names });
          assert.ok(tip.m4.includes(await offSay("workbuddy, workbuddy-ai")), `${lang}: m4 names its members off:\n${tip.m4}`);
          assert.ok(tip.flash.includes(await offSay("opencode-go, commandcode-plan, workbuddy, workbuddy-ai")), `${lang}: flash names its members off:\n${tip.flash}`);
          for (const [id, off] of [["m4", ["workbuddy-A", "workbuddy-ai-A"]], ["flash", ["opencode-go-A", "commandcode-plan-A", "workbuddy-A", "workbuddy-ai-A"]]]) {
            const bad = tip[id].split("\n").filter((l) => off.some((p) => l.trim().startsWith(p)));
            assert.deepEqual(bad, [], `${lang} ${id}: no account of a member switched off:\n${tip[id]}`);
          }
          // each account left out says which case it is
          for (const [who, why] of [
            ["opendesign-A1: ", ["it has a balance beside its plan, so which of them paid for magpie's calls isn't known"]],
            ["meoo-A1: ", ["too few readings of its share used to reckon from"]],
            ["raccoon-A1: ", ["under 5% used, too little to reckon from"]],
            ["codearts-A3: ", ["under 5% used, too little to reckon from"]],
          ]) {
            const said = who + (await Promise.all(why.map((k) => say(k)))).join(" · ");
            assert.ok(tip.flash.includes(said), `${lang}: "${said}":\n${tip.flash}`);
          }
          assert.ok(!tip.flash.includes(await say("its calls may have been paid from credits")), `${lang}: no member on says credits:\n${tip.flash}`);
          // shared only with the groups that send through its accounts:
          // flash's Open Design with minimax-m4-cc and two found groups,
          // not auto-gpt-6-2-sol, whose Command Code flash has off
          const shared = (k) => say("{n} other groups send through these accounts too, so what is left is shared with them.", { n: k });
          assert.ok(tip.flash.includes(await shared(3)), `${lang}: flash shares with 3:\n${tip.flash}`);
          assert.ok(tip.m4.includes(await shared(4)), `${lang}: m4 shares with 4:\n${tip.m4}`);

          for (const id of ["minimax-m4-cc", "deepseek-v4.1-flash-cc"]) {
            const fit = await line(id).evaluate((l) => { const c = l.closest(".rt-group").getBoundingClientRect(), r = l.getBoundingClientRect();
              return { inside: r.left >= c.left - 0.5 && r.right <= c.right + 0.5, cut: l.querySelector(".say").scrollWidth > l.querySelector(".say").clientWidth + 1 }; });
            assert.ok(fit.inside, `${lang} at ${width}: ${id}'s line inside its card`);
            assert.ok(!fit.cut, `${lang} at ${width}: ${id}'s figure isn't cut`);
          }
          const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
          assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
          if (process.env.ARTIFACT_DIR) await page.locator("#view-groups").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-tokens-off-${engine}-${lang}-${width}.png`) });

          // the edges
          await page.unrouteAll({ behavior: "ignoreErrors" });
          await page.route("**/*", serve(lang, true, chenEdge));
          await page.addInitScript(() => localStorage.setItem("magpie.routingFoundOpen", "1"));
          await page.goto("http://magpie.test/?view=groups");
          await line("manual").waitFor({ timeout: boot });
          const oc = await say("≈ {n} / {whole} left", { n: await n(Math.round(oc7.spend.cost * (1 - oc7.used / 100) * ocPer)), whole: await n(Math.round(oc7.spend.cost * ocPer)) });
          for (const id of ["manual", "part"]) {
            const s = await line(id).locator(".say").textContent();
            assert.ok(s.startsWith(oc) && !s.includes("/5"), `${lang} ${id}: OpenCode Go's alone, "${s}" wants "${oc}"`);
          }
          assert.ok((await line("part").getAttribute("title")).includes(await offSay("opencode-go")), `${lang}: part names its model off`);
          assert.ok(!(await line("manual").getAttribute("title")).includes(await offSay("commandcode-plan")), `${lang}: a manual group's other members aren't off`);
          // OpenCode Go is shared with part and found, not alloff, which has it off
          assert.ok((await line("manual").getAttribute("title")).includes(await shared(2)), `${lang}: manual shares with 2:\n${await line("manual").getAttribute("title")}`);
          assert.ok((await line("found").getAttribute("title")).includes(await offSay("commandcode-plan")), `${lang}: a found group names its provider off`);
          // every member off: nothing it sends through, no row
          assert.equal(await line("alloff").count(), 0, `${lang}: a group with every member off has no row`);
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}
