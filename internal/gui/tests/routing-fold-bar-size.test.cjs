// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (#help, v0.1.5332): the bar of a provider's accounts
// folded together was visibly thinner than its accounts' bars under it,
// and only while routing had it, lit: once routing went to another
// provider it was as before. Measured: every bar is 3px tall and paints
// as many rows, in both engines, wide and narrow, lit or not; what
// differed was its length. Lit, the fold also says which account answered
// ("<its address>: answered this request"), so its words take more of the
// row. The fold has a fourth column, its chevron, that its bar stopped
// short of, and with the list 460 to 560px wide (a 960px window) .max560
// held every bar to the name's column, which the longer words narrowed:
// the fold's bar ended 202px short of its row's end. Now a fold's bar, as
// an account's, runs from where its name starts to the row's end, lit or
// not. Chen's three Command Code accounts, the last request answered by
// one of them (the fold lit) or by another provider (not), in each
// engine, in English and Chinese, at 420, 960, 1100 and 1280px, at a
// Retina screen's scale: the fold's bar the same in both, and as its
// accounts' when it is opened.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const P = "commandcode-plan", NAME = "Command Code", M = "deepseek/deepseek-v4.1-flash";
// the used-up 5 hours is back in 3h 59m, as chen's row said
const back = iso(now + (3 * 60 + 59) * 60e3 + 30e3);
const credits = iso(now + 4 * 24 * 3600e3), week = iso(now + 5 * 24 * 3600e3);
// an account as the Command Code plugin says it: its 5 hours, the month's
// credits (spent of 10) and its week, in that order
const card = (user, five, spent, weekly, fiveAt) => ({
  provider: P, name: NAME, user, plan: "Pro", readAt: iso(now),
  windows: [
    { name: "5 hours", used: five, resetsAt: fiveAt || iso(now + 2 * 3600e3) },
    { name: "Credits", used: spent * 10, display: `${spent} / 10 credits`, amount: spent, limit: 10, unit: "credits", resetsAt: credits },
    { name: "Weekly", used: weekly, resetsAt: week },
  ],
});
// chen's: a 5 hours used up, 3.59 / 10 credits left, 39.1% of its week;
// 2.48 / 10 credits left (24.8%); all 10 left (100%). sets.five has the
// third's 5 hours its fullest
// chen's accounts; the one that answers signed in with a long address, as
// a work account's is: lit, the fold's words name it whole
const LONG = "chen.routing.second.account@example-company.com";
const sets = { chen: [card("a@example.com", 100, 6.41, 60.9, back), card(LONG, 60, 7.52, 40), card("c@example.com", 0, 0, 0)] };
// what the trace says of each: the window routing went by (its fullest),
// and the first resting till its 5 hours is back
function order(cards) {
  return cards.map((q, i) => {
    const w = q.windows.reduce((a, b) => (b.used > a.used ? b : a));
    return {
      id: `${P}@${q.user}`, provider: P, name: NAME, who: q.user, kind: "account", model: M, known: true, plan: "Pro",
      used: w.used, usedWindow: w.name, usedRenews: w.resetsAt, ...(w.limit ? { amount: w.amount, limit: w.limit, unit: w.unit } : {}),
      ...(i === 0 ? { rest: { why: "quota", status: 429, until: back, key: `${P}@${q.user}`, for: 3600e9 } } : {}),
    };
  });
}
const models = [{ id: `${P}/${M}`, name: "DeepSeek V4.1 Flash", providerName: NAME, icon: "generic" }];
const groups = [{ id: "dsf", name: "DeepSeek V4.1 Flash cc", members: models.map((m) => m.id), ready: true, memberInfo: [{ id: models[0].id, ready: true, provider: P, name: NAME }] }];

// another provider in the group, a key, that answers when routed is "other"
const OTHER = { id: "deepseek@main", provider: "deepseek", name: "DeepSeek", who: "main", kind: "key", model: M, known: true };
function serve(lang, quotaLeft, cards, routed = "ours") {
  const accts = order(cards);
  const other = routed === "other";
  const route = {
    id: 7, seq: 7, time: iso(now - 2000), agent: "claude", model: M, provider: other ? OTHER.provider : P, done: true, status: 200, ms: 900, tokens: 1500,
    order: other ? [OTHER, ...accts] : accts,
    tries: [{ id: other ? OTHER.id : accts[1].id, model: M, start: iso(now - 2000), done: true, ms: 800, status: 200 }],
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
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}


const boot = 15000;
const scale = 2;
// a bar's box, where its row's content ends, and how many rows of device
// pixels it paints: its middle column against the row's ground above it,
// a row counted when it is at least half as far from the ground as the
// bar's strongest (a resting account's row is faded)
async function measure(page, li) {
  await li.locator(":scope > .bar").scrollIntoViewIfNeeded();
  const m = await li.evaluate((l) => {
    const b = l.querySelector(":scope > .bar").getBoundingClientRect(), r = l.getBoundingClientRect(), cs = getComputedStyle(l);
    const end = r.right - parseFloat(cs.borderRightWidth) - parseFloat(cs.paddingRight);
    const name = l.querySelector(":scope > b").getBoundingClientRect();
    return { h: b.height, w: b.width, x: b.x, y: b.y, left: b.left - name.left, gap: end - b.right };
  });
  const png = await page.screenshot({ clip: { x: m.x + m.w / 2 - 1, y: m.y - 3, width: 2, height: m.h + 6 }, scale: "device" });
  m.rows = await page.evaluate(async (b64) => {
    const img = new Image();
    img.src = "data:image/png;base64," + b64;
    await img.decode();
    const c = document.createElement("canvas");
    c.width = img.width; c.height = img.height;
    const g = c.getContext("2d");
    g.drawImage(img, 0, 0);
    const px = (y) => g.getImageData(0, y, 1, 1).data;
    const ground = px(0), off = [];
    for (let y = 0; y < img.height; y++) { const p = px(y); off.push(Math.max(...[0, 1, 2].map((k) => Math.abs(p[k] - ground[k])))); }
    const top = Math.max(...off);
    return top < 3 ? 0 : off.filter((d) => d >= top / 2).length;
  }, png.toString("base64"));
  return m;
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a fold's bar is as tall and as long as its accounts' bars, lit by routing or not`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh"]) {
      for (const width of [420, 960, 1100, 1280]) {
        const seen = {};
        for (const routed of ["ours", "other"]) await t.test(`${lang} at ${width}px, answered by ${routed === "ours" ? "one of its accounts" : "another provider"}`, async () => {
          const ctx = await browser.newContext({ viewport: { width, height: 1000 }, deviceScaleFactor: scale, reducedMotion: "reduce" });
          try {
            const page = await ctx.newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.addInitScript(() => localStorage.setItem("magpie.routingDepth", "models"));
            await page.route("**/*", serve(lang, true, sets.chen, routed));
            await page.goto("http://magpie.test/?view=routing");
            const fold = page.locator(".rt-accts > li.rt-fold", { has: page.locator(".who", { hasText: new RegExp(`^${NAME}$`) }) });
            await fold.waitFor({ timeout: boot });
            await page.waitForFunction(() => [...document.querySelectorAll(".rt-accts > li.rt-fold")].some((l) => !l.classList.contains("nobar") && l.querySelector(":scope > em")?.textContent), null, { timeout: boot });
            const lit = routed === "ours";
            assert.equal(await fold.evaluate((l) => l.classList.contains("on")), lit, `${lang} at ${width}: the fold is lit only while routing has it`);
            const f = await measure(page, fold);
            assert.ok(f.rows >= 3 * scale - 1, `${lang} at ${width}, ${routed}: the fold's bar paints ${f.rows} rows`);
            seen[routed] = f;
            if (seen.ours && seen.other) {
              for (const k of ["h", "w", "rows"]) assert.ok(Math.abs(seen.ours[k] - seen.other[k]) < 0.5, `${lang} at ${width}: the fold's bar ${k} ${seen.ours[k]} lit, ${seen.other[k]} not`);
            }
            if (process.env.ARTIFACT_DIR) await page.locator(".rt-accts").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `fold-bar-${engine}-${lang}-${width}-${routed}.png`) });
            await fold.click();
            await page.waitForFunction((p) => [...document.querySelectorAll(`.rt-accts > li[title^="${p}@"]`)].filter((l) => l.offsetParent).length === 3, P);
            const kids = page.locator(`.rt-accts > li[title^="${P}@"]`);
            for (let i = 0; i < 3; i++) {
              const k = await measure(page, kids.nth(i));
              assert.ok(k.h > 0 && Math.abs(f.h - k.h) < 0.5, `${lang} at ${width}: the fold's bar is ${f.h}px tall, its account's ${k.h}px`);
              assert.ok(Math.abs(f.rows - k.rows) <= 1, `${lang} at ${width}: the fold's bar paints ${f.rows} rows, its account's ${k.rows}`);
              assert.ok(Math.abs(f.left - k.left) < 1, `${lang} at ${width}: each starts where its name does (${f.left}, ${k.left})`);
              assert.ok(Math.abs(f.gap) < 1 && Math.abs(k.gap) < 1, `${lang} at ${width}: each runs to its row's end (the fold's ${f.gap.toFixed(1)}px short, the account's ${k.gap.toFixed(1)}px)`);
            }
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }
  });
}
