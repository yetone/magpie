// Run with Node's test runner and Playwright on the module path; see README.md.
// Kevin8 on Discord: with agents chatting through different routes the
// Routing page lists each route's accounts; when one conversation ended its
// route left, but the page stayed stretched with blank room under the list
// until another page and back. The list keeps its room while routes come
// and go with the requests (routing-routes-still), and gives it back once
// the routes on the stage have stayed the same for a while (ROOM_QUIET in
// client.js): sliding shut, ease-out and under 300ms, or at once with
// reduced motion. Here one agent's request is under way on one provider
// and another's, on another provider, ended seconds before: it
// leaves the stage, the list holds its room, then lets it go while the
// first is still answering. Both engines, two languages, wide and narrow.
// MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const iso = (ms) => new Date(ms).toISOString();
const provs = [{ id: "p0", name: "Plan Zero", model: "model-0" }, { id: "p1", name: "Plan One", model: "model-1" }];
const accts = provs.flatMap((p, pi) => Array.from({ length: 5 }, (_, i) => ({ id: `${p.id}#a${i}`, provider: p.id, name: p.name, who: `user${pi}-${i}@example.com`, kind: "account", model: p.model, known: true, used: 10 + i * 9, plan: "Pro" })));
const agents = ["codex", "claude-code"];

// LINGER (12s) after its end a route leaves the stage: claude-code's ended
// 6.5s before the page first asks, so it leaves 5.5s on, room for a slow
// load on a busy machine (the routes are made at that first ask, and kept)
function routes(t0) {
  const own = (p) => accts.filter((a) => a.provider === p);
  const open = { id: 2, seq: 2, time: iso(t0 - 1000), agent: "codex", model: "model-0", provider: "p0", done: false, status: 0, ms: 0, tokens: 0,
    order: own("p0").map((w) => ({ ...w })), tries: [{ id: "p0#a0", model: "model-0", start: iso(t0 - 900) }] };
  const ended = { id: 1, seq: 1, time: iso(t0 - 8000), agent: "claude-code", model: "model-1", provider: "p1", done: true, status: 200, ms: 1500, tokens: 3000,
    order: own("p1").map((w) => ({ ...w })), tries: [{ id: "p1#a0", model: "model-1", start: iso(t0 - 7900), done: true, status: 200, ms: 1400 }] };
  return [ended, open];
}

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
      return json({ mine: true, now: new Date().toISOString(), seq: 2, totals: { requests: 2, rerouted: 0, errors: 0 }, routes: live, ids: live.map((r) => r.id) });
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

// each frame: the list's held room, its cards' own height, and where the
// requests under the stage are
const record = () => {
  const rec = window.__rec = [];
  const tick = () => {
    if (window.__rec !== rec) return;
    const list = document.querySelector("#view-routing .rt-accts"), last = list.lastElementChild;
    rec.push({ at: performance.now(), held: list.style.minHeight, h: list.offsetHeight, own: last ? last.offsetTop + last.offsetHeight : 0,
      y: Math.round(document.querySelector("#view-routing .rt-log").getBoundingClientRect().top), cards: list.querySelectorAll(":scope > li:not(.rt-sub):not(.rt-fold):not(.rt-gap)").length });
    requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
};

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
for (const engine of engines) for (const lang of ["zh", "en"]) for (const [width, motion] of [[1280, "no-preference"], [560, "no-preference"], [1280, "reduce"]]) {
  test(`${engine} ${lang} ${width}px${motion === "reduce" ? ", reduced motion" : ""}: a route that left gives its room back while another answers`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const context = await browser.newContext({ viewport: { width, height: 1400 }, reducedMotion: motion });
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
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `room-${engine}-${lang}-${width}-${motion}.png`), fullPage: true }).catch(() => {});
      }
      await browser.close();
    });
    await page.goto("http://magpie.test/?view=routing");
    // both routes' accounts listed
    await page.waitForFunction(() => document.querySelectorAll("#view-routing .rt-accts > li:not(.rt-sub):not(.rt-fold):not(.rt-gap)").length >= 10 && document.querySelector("#view-routing .rt-log"), null, { timeout: 20000 });
    await page.evaluate(record);
    // the ended one leaves the stage, 5.5s after the first ask
    await page.waitForFunction(() => document.querySelectorAll("#view-routing .rt-accts > li:not(.rt-sub):not(.rt-fold):not(.rt-gap)").length <= 5, null, { timeout: 15000 });
    // then its room is held for a while, and given back: the list is its
    // cards' height again, with the other still answering
    await page.waitForFunction(() => {
      const list = document.querySelector("#view-routing .rt-accts"), last = list.lastElementChild;
      return !list.style.minHeight && Math.abs(list.offsetHeight - (last.offsetTop + last.offsetHeight)) < 30;
    }, null, { timeout: 14000, polling: 200 });
    await page.waitForTimeout(400);
    const rec = await page.evaluate(() => { const r = window.__rec; window.__rec = null; return r; });
    const gone = rec.findIndex((r) => r.cards <= 5);
    assert.ok(gone > 0, "the ended route never left");
    // held at first (the routes-still guard's room), not shrunk the frame it went
    assert.ok(rec[gone].held, "the room went the frame the route did");
    const end = rec[rec.length - 1], fell = rec[gone].y - end.y;
    t.diagnostic(`room given back: ${fell}px, ${Math.round(end.at - rec[gone].at)}ms after the route left`);
    assert.ok(fell > 100, `what is under the list came up ${fell}px`);
    assert.ok(end.at - rec[gone].at < 12000, "held too long");
    // sliding up, never down, and ease-out over a few frames; at once with
    // reduced motion
    const ys = rec.slice(gone).map((r) => r.y), steps = ys.slice(1).map((y, i) => y - ys[i]).filter((d) => d);
    assert.ok(steps.every((d) => d < 0), `moved down on the way: ${steps}`);
    if (motion === "reduce") assert.equal(steps.length, 1, `slid with reduced motion: ${steps}`);
    else {
      assert.ok(steps.length >= 3, `jumped instead of sliding: ${steps}`);
      // ease-out: the first step is the biggest part
      assert.ok(-steps[0] >= -steps[steps.length - 1], `not ease-out: ${steps}`);
      const first = rec.slice(gone).find((r, i, a) => i && r.y !== a[i - 1].y), last = rec.slice(gone).reverse().find((r, i, a) => i < a.length - 1 && r.y !== a[i + 1].y);
      assert.ok(last.at - first.at < 330, `slid for ${Math.round(last.at - first.at)}ms`);
    }
    assert.deepEqual(errors, []);
  });
}
