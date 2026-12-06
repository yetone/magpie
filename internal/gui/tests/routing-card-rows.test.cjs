// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (v0.1.5800): on the Routing page's stage a provider with
// one account read cleanly, its name and model and one short figure on
// its first line ("Month 60% left · renews in 18 days"), its bar, then
// each window small under it. A provider's accounts folded into one row
// (WorkBuddy's four, Command Code's three) put all of it beside the name,
// two lines of figure, windows, who answered and how many are there, and
// said "renews in 25 days" twice. Now every member is the same card: the
// name and one figure, the bar, the other windows, and a third line, on
// the card the latest request was picked for only, of what it did
// ("<account>: answered this request"). It stays there with nothing
// routed, and moves when the next request goes elsewhere. The other cards
// hold no empty line for it: each ends under its windows as far as it
// starts above its name (chen, v0.1.5834). The card the line left keeps
// its room only while lines move (li.hold), and gives it back once they
// have been still a while. No card says a
// window twice: the one its figure is of is not on the windows line
// (Opencode's month was on both). Chen's group: Opencode's one account
// (5 hours, 7 days, month), Command Code's three, WorkBuddy's four on
// credits (picked) and WorkBuddy AI's four. Every language, at 1600px (the
// list wide, as chen's) and at 420px, in both engines. ARTIFACT_DIR keeps a screenshot of each;
// MAGPIE_ASSETS runs it on other assets.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const H = 3600e3, D = 24 * H;
const M = "minimax-m4";

// a provider's accounts, each with its Usage card and what the trace says
// of it: the window routing went by (usedWindow)
const providers = [
  ["opencode-go", "Opencode", [["one@example.com", [
    { name: "5 hours", used: 0, resetsAt: iso(now + 4 * H) },
    { name: "7 days", used: 53, resetsAt: iso(now + 19 * H + 20 * 60e3) },
    { name: "Month", used: 40, resetsAt: iso(now + 18 * D + 2 * H) },
  ], "Month"]]],
  ["commandcode-plan", "Command Code Plan", [1, 2, 3].map((i) => [`cc${i}@example.com`, [
    { name: "5 hours", used: 100, resetsAt: iso(now + (5 + i) * H) },
    { name: "Credits", used: 70 + i, display: `${(30 - 7 - i).toFixed(2)} / 30 credits`, amount: 7 + i, limit: 30, unit: "credits", resetsAt: iso(now + 9 * D) },
    { name: "Weekly", used: 100, resetsAt: iso(now + 2 * D + i * H) },
  ], "Credits"])],
  ["workbuddy", "WorkBuddy", [1, 2, 3, 4].map((i) => [`wb${i}@example.com`, [
    { name: "Credits", used: 60 + i * 2, limit: 3500 + i * 10, amount: (3500 + i * 10) * (60 + i * 2) / 100, unit: "credits", resetsAt: iso(now + 25 * D + i * H) },
  ], "Credits"])],
  ["workbuddy-ai", "WorkBuddy AI", [1, 2, 3, 4].map((i) => [`wa${i}@example.com`, [
    { name: "Credits", used: 70 + i * 2, limit: 220, amount: 220 * (70 + i * 2) / 100, unit: "credits", resetsAt: iso(now + 25 * D + 3 * i * H) },
  ], "Credits"])],
];
const cards = [], accts = {};
for (const [p, name, as] of providers) {
  accts[p] = as.map(([who, windows, by]) => {
    cards.push({ provider: p, name, kind: "subscription", user: who, plan: "Pro", readAt: iso(now), windows });
    const w = windows.find((x) => x.name === by);
    return { id: `${p}@${who}`, provider: p, name, who, kind: "account", model: M, known: true, plan: "Pro",
      used: w.used, usedWindow: w.name, usedRenews: w.resetsAt, ...(w.limit ? { amount: w.amount, limit: w.limit, unit: w.unit } : {}) };
  });
}
const order = Object.values(accts).flat();
const group = { id: "mm", name: "MiniMax-M4 cc", routing: "", members: providers.map(([p]) => `${p}/${M}`) };
// a request answered by one account: WorkBuddy's second, then Opencode's
const route = (id, by) => ({
  id, seq: id, time: iso(now - (10 - id) * 1000), agent: "claude", model: "group/mm", provider: by.provider, done: true, status: 200, ms: 900, tokens: 1500,
  group, order, tries: [{ id: by.id, model: M, start: iso(now - (10 - id) * 1000), done: true, status: 200, ms: 800 }],
});
const names = Object.fromEntries(providers.map(([p, name]) => [p, name]));
const models = providers.map(([p, name]) => ({ id: `${p}/${M}`, name: "MiniMax M4", providerName: name, icon: "generic" }));

function serve(lang, live) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft: true } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) { live.pending.push(r); return; }
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route(1, accts.workbuddy[1])] });
    }
    if (url.pathname === "/api/usage/quotas") return json(cards);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups: [{ ...group, ready: true }], templates: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// each card on the stage, by its name: where its lines are, and what they say
const cardsNow = () => [...document.querySelectorAll(".rt-accts > li")].filter((li) => li.offsetParent).map((li) => {
  const box = (e) => e && getComputedStyle(e).display !== "none" && e.getBoundingClientRect().height > 0 ? e.getBoundingClientRect() : null;
  const name = li.querySelector(":scope > b"), em = li.querySelector(":scope > em"), bar = li.querySelector(":scope > .bar");
  const wins = li.querySelector(":scope > .wins"), pick = li.querySelector(":scope > .pick");
  const n = box(name), e = box(em), b = box(bar), w = box(wins), p = box(pick);
  const lh = em && parseFloat(getComputedStyle(em).lineHeight) || 16;
  return {
    // a fold by its provider's name, an account alone by its id (its title)
    who: li.classList.contains("rt-fold") ? li.querySelector(".who")?.textContent : li.title.split("\n")[0], fold: li.classList.contains("rt-fold"), on: li.classList.contains("on"),
    em: em?.textContent || "", emLines: e ? Math.round(e.height / lh) : 0, beside: !!(n && e && e.top < n.bottom - 1),
    bar: !!b, wins: w ? [...wins.children].map((s) => ({ k: s.querySelector(".k")?.textContent || "", v: s.querySelector("b")?.textContent || "", r: s.querySelector(".r")?.textContent || "", text: s.textContent })) : [],
    pick: p ? pick.textContent : "",
    // room for that line, said or not, and how far the card's edge is
    // from its words at the top and at the bottom
    pickRoom: !!p,
    top: Math.round(Math.min(...[n, e].filter(Boolean).map((x) => x.top)) - li.getBoundingClientRect().top),
    bottom: Math.round(li.getBoundingClientRect().bottom - Math.max(...[n, e, b, w, pick?.textContent && p].filter(Boolean).map((x) => x.bottom))),
    // top to bottom: the name, its bar, its windows, what it did
    order: [n, b, w, p].filter(Boolean).every((x, i, a) => i === 0 || x.top >= a[i - 1].bottom - 1),
    over: Math.max(li.scrollWidth - li.clientWidth, document.documentElement.scrollWidth - innerWidth),
  };
});

const langs = ["en", "zh", "zh-TW", "ja", "de"];
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: one account or several folded, every member is the same card, and only the one picked says what it did`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) {
      for (const width of [1600, 420]) {
        await t.test(`${lang} at ${width}px`, async () => {
          const ctx = await browser.newContext({ viewport: { width, height: 1000 }, reducedMotion: "reduce" });
          try {
            const page = await ctx.newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.addInitScript(() => localStorage.setItem("magpie.routingDepth", "models"));
            const live = { pending: [], seq: 1 };
            await page.route("**/*", serve(lang, live));
            await page.goto("http://magpie.test/?view=routing");
            const say = (key, vars = {}) => page.evaluate(([lang, key, vars]) => {
              const s = (lang !== "en" && I18N[lang]?.[key]) || key;
              return s.replace(/\{(\w+)\}/g, (_, k) => vars[k] ?? `{${k}}`);
            }, [lang, key, vars]);
            // four cards, the folds folded, their figures read
            await page.waitForFunction(() => {
              const lis = [...document.querySelectorAll(".rt-accts > li")].filter((li) => li.offsetParent);
              return lis.length === 4 && lis.filter((li) => li.classList.contains("rt-fold") && !li.classList.contains("open") && !li.classList.contains("nobar")).length === 3
                && lis.every((li) => li.querySelector(":scope > em")?.textContent);
            }, null, { timeout: 15000 });
            const answered = await say("answered this request");
            if (process.env.ARTIFACT_DIR) await page.locator(".rt-accts").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `card-rows-${engine}-${lang}-${width}.png`) });
            const check = async (picked, when, holding = []) => {
              const cs = (await page.evaluate(cardsNow)).map((c) => ({ ...c, who: c.fold ? c.who : names[c.who.split("@")[0]] }));
              const at = `${lang} at ${width}px, ${when}`;
              assert.deepEqual(cs.map((c) => c.who), ["Opencode", "Command Code Plan", "WorkBuddy", "WorkBuddy AI"], at);
              for (const c of cs) {
                const of = `${at}, ${c.who}: ${JSON.stringify(c)}`;
                // the same card, one account or folded: name and figure, the
                // bar, the windows, then what it did, in that order
                assert.ok(c.em && c.bar && c.order, of);
                assert.equal(c.over <= 1, true, of);
                // the figure is short: one line beside the name, wide
                if (width === 1600) assert.ok(c.beside && c.emLines === 1, of);
                // only the picked card has the third line, saying who did what
                if (c.who === picked) {
                  assert.ok(c.on, of);
                  assert.ok(c.pick.includes(answered), of);
                  if (c.fold) assert.match(c.pick, /^w[ba]\d@example\.com: /, of);
                } else if (holding.includes(c.who)) {
                  // the line just left it: its room kept, empty, a while
                  assert.equal(c.pick, "", of);
                  assert.equal(c.pickRoom, true, of);
                } else {
                  assert.equal(c.pick, "", of);
                  // and no empty line held for it: the card ends under its
                  // windows as far as it starts above its name (chen on
                  // Discord: a blank row under every card)
                  assert.equal(c.pickRoom, false, of);
                  assert.ok(Math.abs(c.bottom - c.top) <= 2, of);
                }
                // nothing on the card twice: no window on the windows line
                // twice, none of them the figure's, and the figure's reset
                // not said again under it (it was, on the picked fold)
                const ks = c.wins.map((w) => w.k).filter(Boolean);
                assert.equal(new Set(ks).size, ks.length, of);
                const segs = [...c.em.split(" · "), ...c.pick.split(" · ")];
                assert.equal(new Set(segs).size, segs.length, of);
                for (const w of c.wins) {
                  assert.ok(!w.v || !c.em.includes(w.v), `${of}: ${w.v} said twice`);
                  assert.ok(!w.r || !c.em.includes(w.r), `${of}: ${w.r} said twice`);
                }
                // its account's figure is never said beside what it did
                assert.ok(!c.pick || !c.pick.includes(c.em.split(" · ").pop()), of);
              }
              return cs;
            };
            const cs = await check("WorkBuddy", "WorkBuddy's second account answered");
            // Opencode's month is its figure, its 5 hours and 7 days under it
            assert.equal(cs[0].wins.length, 2, JSON.stringify(cs[0]));
            // Command Code's credits are its figure, its used-up 5 hours and week under it
            assert.equal(cs[1].wins.length, 2, JSON.stringify(cs[1]));
            // WorkBuddy's accounts have their credits only: no windows line
            assert.equal(cs[2].wins.length, 0, JSON.stringify(cs[2]));
            // nothing routed for a while: the card picked last keeps it
            await page.evaluate(() => new Promise((r) => setTimeout(r, 400)));
            await check("WorkBuddy", "idle");
            // the next request goes to Opencode: the line goes with it
            const d = { mine: true, now: new Date().toISOString(), seq: ++live.seq, totals: { requests: live.seq }, routes: [route(2, accts["opencode-go"][0])] };
            for (let i = 0; i < 100 && !live.pending.length; i++) await page.waitForTimeout(50);
            assert.ok(live.pending.length, "the page waits on the trace");
            await live.pending.shift().fulfill({ json: d });
            await page.waitForFunction(() => document.querySelector(".rt-accts > li.on[title^='opencode-go@']"));
            await check("Opencode", "Opencode answered next", ["WorkBuddy"]);
            // no line moved since: WorkBuddy gives its room back
            await page.waitForFunction(() => !document.querySelector(".rt-accts > li.hold"), null, { timeout: 5000 });
            await check("Opencode", "the lines still since");
            if (process.env.ARTIFACT_DIR) await page.locator(".rt-accts").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `card-rows-next-${engine}-${lang}-${width}.png`) });
            // opened, the fold's accounts say it on their own rows, and the
            // fold has no third line of its own
            const cc = page.locator(".rt-accts > li.rt-fold", { has: page.locator(".who", { hasText: /^Command Code Plan$/ }) });
            await cc.click();
            await page.waitForFunction(() => document.querySelectorAll(".rt-accts > li[title^='commandcode-plan@']").length === 3);
            assert.equal(await cc.locator(":scope > .pick").textContent(), "");
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }
  });
}
