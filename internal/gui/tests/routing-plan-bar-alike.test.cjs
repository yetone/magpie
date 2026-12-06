// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (v0.1.5564, 2026-12-04): one group's members, each with
// a bar of a different kind. On the Routing page an OpenCode Go key's bar
// was its 5 hours, while Command Code's three accounts and WorkBuddy's
// said their credits. On the Routing Groups page each line picked its own
// window: Opencode "5h 0% left" (its 7 days 55% and month 64% on hover),
// Command Code "Weekly 9.1% left" (the Routing page said its credits,
// 20.7%), WorkBuddy "10,201.61 / 13,630 credits left". Now every member's
// bar is its plan's longest window or its credits, on both pages: the
// key's month, as an account's (planSeat). Its words list every window in
// one short run, shortest first ("5h 18% · 7d 62% · Month 68% left"), and
// a shorter window used up is named with when it is back ("5h used up ·
// back in 3 h 30 min"). On the Routing page a card says its figure beside
// its name and its other windows on the line under its bar, none twice
// (chen on Discord, v0.1.5800). Chen's numbers, his 5 hours used up and not, in
// each engine, in every language, at a window's width and at 420px, and
// what is used as well as what is left. ARTIFACT_DIR=<dir> keeps a
// screenshot of each.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const M = "minimax-m4";
const OC = "opencode-go", CC = "commandcode-plan", WB = "workbuddy";
const names = { [OC]: "Opencode", [CC]: "Command Code Plan", [WB]: "WorkBuddy" };
// the 5 hours is back in 3 h 30 min, as chen's row said
const five = iso(now + (3 * 60 + 30) * 60e3 + 15e3);
const days = (n) => iso(now + n * 864e5);
// Opencode's one key (an OpenCode Go plan, PlanQuotas: no user with one
// key): chen's groups page tooltip (5 hours 0%, 7 days 55%, month 64%
// left) and his Providers card a while before (18%, 62%, 68%)
const oc = (used) => ({
  provider: OC, name: names[OC], user: "", plan: "Go", readAt: iso(now),
  windows: [
    { name: "5 hours", used: used[0], resetsAt: five },
    { name: "7 days", used: used[1], resetsAt: days(3) },
    { name: "Month", used: used[2], resetsAt: days(19) },
  ],
});
const variants = { usedUp: oc([100, 45, 36]), some: oc([82, 38, 32]) };
// Command Code Plan's three accounts: credits 6.2 / 30 left (20.7%), the
// week 9.1% left over them, the 5 hours 73.3%
const cc = [[40, 100, 10], [30, 92.7, 8.8], [10, 80, 5]].map(([h5, wk, spent], i) => ({
  provider: CC, name: names[CC], user: `${i}@example.com`, plan: "Pro", readAt: iso(now),
  windows: [
    { name: "5 hours", used: h5, resetsAt: iso(now + 2 * 3600e3) },
    { name: "Weekly", used: wk, resetsAt: days(5) },
    { name: "Credits", used: spent * 10, display: `${spent} / 10 credits`, amount: spent, limit: 10, unit: "credits", resetsAt: days(4) },
  ],
}));
// WorkBuddy: its plan's and extra credits set aside, its Total credits
// 10,201.61 / 13,630 left
const wbWin = (name, amount, limit, aside) => ({ name, used: (100 * amount) / limit, amount, limit, unit: "credits", resetsAt: days(27), ...(aside ? { aside: true } : {}) });
const wb = { provider: WB, name: names[WB], user: "w@example.com", plan: "Pro", readAt: iso(now),
  windows: [wbWin("Credits", 1000, 1000, true), wbWin("Extra credits", 2428.39, 12630, true), wbWin("Total credits", 3428.39, 13630)] };

// the trace's seats, each with the window routing went by (its fullest)
function order(ocCard) {
  const top = (q) => q.windows.filter((w) => !w.aside).reduce((a, b) => (b.used > a.used ? b : a));
  const seat = (q, extra) => { const w = top(q); return { provider: q.provider, name: q.name, model: M, known: true, used: w.used, usedWindow: w.name, usedRenews: w.resetsAt, ...(w.limit ? { amount: w.amount, limit: w.limit, unit: w.unit } : {}), ...extra }; };
  return [
    seat(ocCard, { id: OC, kind: "provider" }),
    ...cc.map((q) => seat(q, { id: `${CC}@${q.user}`, who: q.user, kind: "account", plan: "Pro" })),
    seat(wb, { id: `${WB}@${wb.user}`, who: wb.user, kind: "account", plan: "Pro" }),
  ];
}
const models = [OC, CC, WB].map((p) => ({ id: `${p}/${M}`, name: "MiniMax-M4", providerName: names[p], icon: "generic" }));
const groups = [{ id: "mm", name: "MiniMax-M4 cc", members: models.map((m) => m.id), ready: true, memberInfo: [OC, CC, WB].map((p) => ({ id: `${p}/${M}`, ready: true, provider: p, name: names[p] })) }];

function serve(lang, quotaLeft, ocCard) {
  const seats = order(ocCard), cards = [ocCard, ...cc, wb];
  const route = {
    id: 7, seq: 7, time: iso(now - 2000), agent: "claude", model: M, provider: OC, done: true, status: 200, ms: 900, tokens: 1500,
    order: seats, tries: [{ id: OC, model: M, start: iso(now - 2000), done: true, ms: 800, status: 200 }],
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
    // the 5 hours' reset made when it is read, 3 h 30 min and 20 s off,
    // so the page says "3 h 30 min" for its first 50 s however late in a
    // loaded run it opens (the trace's now is the real clock too)
    if (url.pathname === "/api/usage/quotas") return json(JSON.parse(JSON.stringify(cards).replaceAll(five, iso(Date.now() + (3 * 60 + 30) * 60e3 + 20e3))));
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
// the page's own words for chen's windows, in its language
const words = (page) => page.evaluate(() => {
  const n = (x) => countFormat.format(x);
  return {
    gone: shortWindow("5 hours") + " " + t("used up") + " · " + t("back in {d}", { d: t("{h} h {m} min", { h: 3, m: 30 }) }),
    d330: t("{h} h {m} min", { h: 3, m: 30 }),
    k5: shortWindow("5 hours"), k7: shortWindow("7 days"), mo: shortWindow("Month"), wk: shortWindow("Weekly"),
    ccCredits: n(6.2) + " / " + n(30) + " " + t("credits"), wbCredits: n(10201.61) + " / " + n(13630) + " " + t("credits"),
    leftOf: t("{n} left", { n: "\u0000" }), usedOf: t("{n} used", { n: "\u0000" }),
  };
});
const fillIn = (pattern, n) => pattern.replace("\u0000", n);

const runs = [];
for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1100, 420]) for (const v of Object.keys(variants)) runs.push({ lang, width, v, quotaLeft: true });
for (const v of Object.keys(variants)) runs.push({ lang: "en", width: 1100, v, quotaLeft: false }, { lang: "zh", width: 420, v, quotaLeft: false });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: every member's bar is its plan's longest window, its words every window, a used-up one named`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const { lang, width, v, quotaLeft } of runs) {
      await t.test(`${lang} at ${width}px, ${quotaLeft ? "left" : "used"}, 5 hours ${v}`, async () => {
        const ocCard = variants[v], [h5, d7, mo] = ocCard.windows.map((w) => 100 - w.used);
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.addInitScript(() => localStorage.setItem("magpie.routingDepth", "models"));
          await page.route("**/*", serve(lang, quotaLeft, ocCard));
          await page.goto("http://magpie.test/?view=routing");
          const row = page.locator(".rt-accts > li", { has: page.locator(".who", { hasText: new RegExp(`^${names[OC]}$`) }) }).first();
          await row.waitFor({ timeout: boot });
          await page.waitForFunction("typeof quotas !== \"undefined\" && Array.isArray(quotas) && quotas.length > 0", null, { timeout: boot });
          const w = await words(page);

          // the Routing page: the key's bar is its month, as an account's is
          await page.waitForFunction((want) => { const i = [...document.querySelectorAll(".rt-accts > li")].find((l) => l.title.split("\n")[0] === "opencode-go")?.querySelector(".bar > i"); return i && Math.abs(parseFloat(i.style.width) - want) <= 0.5; }, quotaLeft ? mo : 100 - mo, { timeout: boot }).catch(() => {});
          const oc = await page.$$eval(".rt-accts > li", (ls) => ls.filter((l) => l.title.split("\n")[0] === "opencode-go").map((l) => ({
            nobar: l.classList.contains("nobar"), w: parseFloat(l.querySelector(".bar > i").style.width), st: l.querySelector(":scope > em").textContent,
            wn: l.querySelector(".wins")?.textContent || "" }))[0]);
          assert.ok(oc, "Opencode's seat is on the stage");
          const wantBar = quotaLeft ? mo : 100 - mo;
          assert.ok(!oc.nobar && Math.abs(oc.w - wantBar) <= 0.5, `${lang}: Opencode's bar is its month, ${wantBar}% (${oc.w}%)`);
          if (v === "usedUp") {
            // the 5 hours held it: it is named, with when it is back, beside
            // the name or on the windows line, and only once
            const named = (x) => x.includes(w.k5 + " ") && x.includes(w.d330);
            assert.ok(named(oc.st) !== named(oc.wn), `${lang}: "${oc.st}" / "${oc.wn}" names its 5 hours used up once, back in ${w.d330}`);
            assert.ok(!(oc.st.includes(w.k5 + " ") && oc.wn.includes(w.k5 + " ")), `${lang}: its 5 hours isn't listed again (${oc.st} / ${oc.wn})`);
          } else {
            assert.ok(!oc.st.includes(w.gone), `${lang}: "${oc.st}" has its 5 hours left`);
            assert.ok(oc.wn.includes(w.k5) && oc.wn.includes(w.k7), `${lang}: its windows are listed in the seat (${oc.wn})`);
          }
          // Command Code's fold: its credits, 20.7%, and its other windows in a short run
          const fold = page.locator(".rt-accts > li.rt-fold", { has: page.locator(".who", { hasText: new RegExp(`^${names[CC]}$`) }) });
          await fold.waitFor();
          const [ftext, fwins] = await fold.evaluate((e) => [e.querySelector(":scope > em").textContent, e.querySelector(":scope > .wins").textContent]);
          const share = (100 * 6.2) / 30;
          assert.ok(Math.abs((await filled(fold)) - (quotaLeft ? share : 100 - share)) <= 1.5, `${lang}: Command Code's bar is its credits`);
          // beside its name its credits, its other windows on the line under its bar
          for (const [k, n] of [[w.k5, quotaLeft ? "73.3" : "26.7"], [w.wk, quotaLeft ? "9.1" : "90.9"]]) {
            const said = k + " " + fillIn(quotaLeft ? w.leftOf : w.usedOf, n + "%");
            assert.ok(fwins.includes(said), `${lang}: Command Code's fold's windows "${fwins}" list ${said}`);
            assert.ok(!ftext.includes(k + " "), `${lang}: Command Code's fold "${ftext}" says ${k} again`);
          }
          const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
          assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
          if (process.env.ARTIFACT_DIR) await page.locator("#view-routing").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `routing-${engine}-${lang}-${width}-${quotaLeft ? "left" : "used"}-${v}.png`) });

          // the groups page: the same bars, every window in its words
          await page.goto("http://magpie.test/?view=groups");
          await page.waitForFunction(() => document.querySelectorAll("#view-groups .rt-group .rt-gquota").length === 3, null, { timeout: boot });
          const line = (p) => page.locator(`#view-groups .rt-gquota[data-provider="${p}"]`);
          const fig = async (p) => (await line(p).locator(".fig").textContent()).trim();
          const ocWant = v === "usedUp"
            ? fillIn(w.leftOf, `${w.k7} ${d7}% · ${w.mo} ${mo}%`) + " · " + w.gone
            : fillIn(w.leftOf, `${w.k5} ${h5}% · ${w.k7} ${d7}% · ${w.mo} ${mo}%`);
          assert.equal(await fig(OC), ocWant, `${lang}: Opencode's line`);
          assert.ok(Math.abs((await filled(line(OC))) - mo) <= 1.5, `${lang}: Opencode's bar is its month, ${mo}%`);
          assert.equal(await fig(CC), fillIn(w.leftOf, `${w.k5} 73.3% · ${w.wk} 9.1% · ${w.ccCredits}`), `${lang}: Command Code's line`);
          assert.ok(Math.abs((await filled(line(CC))) - share) <= 1.5, `${lang}: Command Code's bar is its credits, 20.7%`);
          assert.equal(await fig(WB), fillIn(w.leftOf, w.wbCredits), `${lang}: WorkBuddy's line`);
          assert.ok(Math.abs((await filled(line(WB))) - 74.8) <= 1.5, `${lang}: WorkBuddy's bar is its total credits`);
          const over2 = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
          assert.ok(over2 <= 1, `${lang} at ${width}: the groups page is ${over2}px past`);
          if (process.env.ARTIFACT_DIR) await page.locator("#view-groups").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `groups-${engine}-${lang}-${width}-${quotaLeft ? "left" : "used"}-${v}.png`) });
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}
