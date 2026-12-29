// Run with Node's test runner and Playwright on the module path; see README.md.
// #11825 (skingstyle48487 on X): with requests to several routes at once the
// Routing page now and then showed two cards at its top right, blank under
// them, and wires running out of the window's bottom. The accounts' list
// keeps its room when a route leaves the stage (holdList in client.js), so
// that what is under it holds still; with several routes' lists gone at
// once that room was taller than the window, and the agents and magpie, in
// the middle of the stage, were off screen for as long as it was held. They
// stand in the middle of what of it the window shows now, and the room is
// held as before. Routes to five providers of eight accounts are drawn; all
// but the last ended seconds before and leave the stage: magpie and the agent
// are in sight from then on, joined to the card left by a wire, and what is
// under the stage is as far under the list's top as before.
// Both engines, two languages, wide and narrow.
// MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const iso = (ms) => new Date(ms).toISOString();
const provs = Array.from({ length: 5 }, (_, i) => ({ id: `p${i}`, name: `Plan ${i}`, model: `model-${i}` }));
const accts = provs.flatMap((p, pi) => Array.from({ length: 8 }, (_, i) => ({ id: `${p.id}#a${i}`, provider: p.id, name: p.name, who: `user${pi}-${i}@example.com`, kind: "account", model: p.model, known: true, used: 10 + i * 9, plan: "Pro" })));
const agents = ["codex", "claude-code", "opencode", "hermes", "pi"];

// LINGER (12s) after its end a route leaves the stage: the ended ones ended
// 6.5s before the page first asks, so they leave 5.5s on, room for a slow
// load on a busy machine (the routes are made at that first ask, and kept)
const routes = (t0) => provs.map((p, i) => {
  const own = accts.filter((a) => a.provider === p.id), open = i === provs.length - 1, start = t0 - (open ? 1000 : 8000);
  return { id: i + 1, seq: i + 1, time: iso(start), agent: agents[i], model: p.model, provider: p.id, done: !open, status: open ? 0 : 200, ms: open ? 0 : 1500, tokens: open ? 0 : 3000,
    order: own.map((w) => ({ ...w })), tries: [{ id: own[0].id, model: p.model, start: iso(start + 100), ...(open ? {} : { done: true, status: 200, ms: 1400 }) }] };
});

function serve(lang) {
  let live = null;
  const state = { agents: agents.map((id) => ({ id, name: id, path: "/test/" + id, fields: [] })), profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data }).catch(() => {});
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      live ||= routes(Date.now());
      return json({ mine: true, now: new Date().toISOString(), seq: 5, totals: { requests: 5, rerouted: 0, errors: 0 }, routes: live, ids: live.map((r) => r.id) });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/usage") return json({ calls: 0, input: 0, output: 0, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0, series: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname === "/api/providers") return json({ providers: provs.map((p) => ({ id: p.id, name: p.name, account: true, accounts: accts.filter((a) => a.provider === p.id).map((a) => ({ user: a.who, on: true })) })), excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3425" } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// each frame: how many cards the list has, its held room, where it and its
// last card end,
// and where magpie, the agent and the requests under the stage are
const record = () => {
  const rec = window.__rec = [];
  const at = (s) => { const r = document.querySelector("#view-routing " + s).getBoundingClientRect(); return [Math.round(r.top), Math.round(r.bottom)]; };
  const tick = () => {
    if (window.__rec !== rec) return;
    const list = document.querySelector("#view-routing .rt-accts");
    rec.push({ at: performance.now(), held: list.style.minHeight, list: at(".rt-accts"), hub: at(".rt-hub"), agent: at(".rt-src"), log: at(".rt-log"), last: Math.round(Math.max(...[...list.children].map((e) => e.getBoundingClientRect().bottom))), cards: list.querySelectorAll(":scope > li:not(.rt-sub):not(.rt-fold):not(.rt-gap)").length });
    requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
};
const cards = "#view-routing .rt-accts > li:not(.rt-sub):not(.rt-fold):not(.rt-gap)";

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
for (const engine of engines) for (const lang of ["zh", "en"]) for (const width of [1280, 560]) {
  test(`${engine} ${lang} ${width}px: routes gone from a tall stage leave magpie in sight`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const context = await browser.newContext({ viewport: { width, height: 900 } });
    await context.addInitScript(() => localStorage.setItem("magpie.routingDepth", "accounts"));
    const page = await context.newPage();
    page.setDefaultTimeout(8000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", serve(lang));
    t.after(async () => {
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `blank-${engine}-${lang}-${width}.png`) }).catch(() => {});
      }
      await browser.close();
    });
    await page.goto("http://magpie.test/?view=routing");
    await page.waitForFunction((cards) => document.querySelectorAll(cards).length >= 32 && document.querySelector("#view-routing .rt-log"), cards, { timeout: 20000 });
    await page.waitForTimeout(200);
    await page.evaluate(record);
    await page.waitForFunction((cards) => document.querySelectorAll(cards).length <= 8, cards, { timeout: 15000 });
    await page.waitForTimeout(500);
    if (process.env.ARTIFACT_DIR) { await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true }); await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `held-${engine}-${lang}-${width}.png`) }); }
    const rec = await page.evaluate(() => { const r = window.__rec; window.__rec = null; return r; });
    const gone = rec.findIndex((r) => r.cards <= 8), before = rec[gone - 1], after = rec.slice(gone + 1);
    assert.ok(gone > 0 && after.length > 3, "the ended routes never left");
    t.diagnostic(`list ${before.list} -> ${after.at(-1).list}, held ${after.at(-1).held}, magpie ${before.hub} -> ${after.at(-1).hub}, last card ${before.last} -> ${after.at(-1).last}, requests ${before.log[0]} -> ${after.at(-1).log[0]}`);
    assert.ok(before.list[1] - before.list[0] > 900, "the stage wasn't taller than the window");
    for (const r of after) {
      assert.ok(r.hub[0] >= 0 && r.hub[1] <= 900, `magpie at ${r.hub}, the window is 900 tall`);
      assert.ok(r.agent[0] >= 0 && r.agent[1] <= 900, `the agent at ${r.agent}, the window is 900 tall`);
      // under each other (560px), the agents who left with their routes are
      // rows over the list, so what is under it is told from the list's top
      const top = width > 900 ? 0 : before.list[0] - r.list[0];
      assert.ok(Math.abs(r.log[0] + top - before.log[0]) <= 1, `the requests under the stage went from ${before.log[0]} to ${r.log[0]}, the list's top from ${before.list[0]} to ${r.list[0]}`);
    }
    // the wires go from where magpie is now: one leaves its edge, one meets it
    const ends = await page.evaluate(() => {
      const h = document.querySelector("#view-routing .rt-hub").getBoundingClientRect();
      const near = (p, q) => { const m = p.getScreenCTM(), pt = p.getPointAtLength(q ? p.getTotalLength() : 0), x = pt.x * m.a + m.e, y = pt.y * m.d + m.f; return x > h.left - 4 && x < h.right + 4 && y > h.top - 4 && y < h.bottom + 4; };
      const all = [...document.querySelectorAll("#view-routing .rt-wires path")].filter((p) => p.getAttribute("d"));
      return { n: all.length, from: all.filter((p) => near(p, false)).length, to: all.filter((p) => near(p, true)).length };
    });
    assert.ok(ends.from > 0 && ends.to > 0, `the wires don't meet magpie: ${JSON.stringify(ends)}`);
    assert.deepEqual(errors, []);
  });
}
