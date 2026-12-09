// Run with Node's test runner and Playwright on the module path; see README.md.
// unscientific-9 on Discord (Windows 11, 3-4 providers, 20+ accounts, about
// five requests at once): scrolling Routing stutters. A trace in Edge
// showed the wires' layer painted on every frame while requests were in
// flight: 3 or 4 wires marked live had no d (an end of theirs isn't laid
// out: a key folded away), drew nothing, and their dashes still moved (rtflow), so Chromium
// painted .rt-wires 546 times in 10s. A live wire with no d is still.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const iso = (ms) => new Date(ms).toISOString();
// four subscriptions of five accounts each, members of one smart group
const provs = Array.from({ length: 4 }, (_, p) => ({ id: `p${p}`, name: `Plan ${p}`, model: `model-${p}` }));
const accts = provs.flatMap((p, pi) => Array.from({ length: 5 }, (_, i) => ({ id: `${p.id}#a${i}`, provider: p.id, name: p.name, who: `user${pi}-${i}@example.com`, kind: "account", model: p.model, known: true, used: (i * 7 + pi * 13) % 90, plan: "Pro" })));
const group = { id: "smart", name: "Smart", routing: "", members: provs.map((p) => `${p.id}/${p.model}`) };
const agents = ["claude-code", "codex", "opencode", "hermes", "pi"];

function feeder() {
  const f = { seq: 0, routes: new Map(), waiting: [] };
  f.next = (after) => new Promise((res) => {
    const go = () => setTimeout(res, 250);
    if (f.seq > after) go(); else { f.waiting.push(go); setTimeout(res, 1500); }
  });
  f.put = (r) => {
    r.seq = ++f.seq;
    f.routes.set(r.id, r);
    for (const id of [...f.routes.keys()].sort((a, b) => a - b).slice(0, -60)) f.routes.delete(id);
    for (const w of f.waiting.splice(0)) w();
  };
  return f;
}
// a request through the group (every member's accounts in its order) or
// straight to one provider's model (its own five), the first picked
const mk = (f, id, t, via, k) => {
  const own = via === "smart" ? accts : accts.filter((x) => x.provider === via);
  const a = own[k % own.length];
  return {
    id, time: iso(t), agent: agents[id % agents.length], model: via === "smart" ? "smart" : a.model, provider: a.provider,
    ...(via === "smart" ? { group } : {}),
    order: [a, ...own.filter((x) => x !== a)].map((w) => ({ ...w })), tries: [], done: false, status: 0, ms: 0, tokens: 0, pick: a,
  };
};
const ways = ["smart", "p1", "smart", "p2", "p3"];

// a request every 400ms, by turns through the group and to one provider,
// each answering for 1-2.4s: about five under way at once
function traffic(f) {
  let n = 1000, k = 0;
  const timers = new Set();
  const later = (ms, fn) => { const a = setTimeout(() => { timers.delete(a); fn(); }, ms); timers.add(a); };
  const iv = setInterval(() => {
    const id = ++n, r = mk(f, id, Date.now(), ways[id % ways.length], k += 7);
    f.put(r);
    later(120, () => {
      r.tries = [{ id: r.pick.id, model: r.pick.model, start: iso(Date.now()) }];
      f.put(r);
      const dur = 1000 + (id * 53) % 1400;
      later(dur, () => {
        r.tries = r.tries.map((x) => ({ ...x, done: true, status: 200, ms: dur }));
        Object.assign(r, { done: true, status: 200, ms: dur + 120, tokens: 3000 });
        f.put(r);
      });
    });
  }, 400);
  return () => { clearInterval(iv); for (const a of timers) clearTimeout(a); };
}

function serve(lang, f) {
  const state = { agents: agents.map((id) => ({ id, name: id, path: "/test/" + id, fields: [] })), profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data }).catch(() => {});
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      const after = Number(url.searchParams.get("after") || 0);
      if (url.searchParams.get("wait")) await f.next(after);
      const live = [...f.routes.values()].map(({ pick, ...r }) => r);
      return json({ mine: true, now: new Date().toISOString(), seq: f.seq, totals: { requests: live.length, rerouted: 0, errors: 0 }, routes: live.filter((r) => r.seq > after), ids: live.map((r) => r.id) });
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

// every 150ms: the live wires with no d, and the animations running on them
const look = () => {
  const dead = [...document.querySelectorAll(".rt-wires path.live")].filter((p) => !p.getAttribute("d"));
  return { dead: dead.length, moving: dead.filter((p) => p.getAnimations().some((a) => a.playState === "running")).length, flowing: document.querySelectorAll(".rt-flows path").length };
};

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
for (const engine of engines) for (const width of [1280, 560]) {
  test(`${engine} ${width}px: a live wire with no path drawn has no dashes moving`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const context = await browser.newContext({ viewport: { width, height: 860 } });
    const page = await context.newPage();
    page.setDefaultTimeout(8000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const f = feeder(), t0 = Date.now() - 300000;
    for (let i = 1; i <= 20; i++) {
      const r = mk(f, i, t0 + i * 5000, "smart", i);
      Object.assign(r, { done: true, status: 200, ms: 400, tokens: 300, tries: [{ id: r.pick.id, model: r.pick.model, start: iso(t0 + i * 5000), done: true, status: 200, ms: 400 }] });
      f.put(r);
    }
    await page.route("**/*", serve("en", f));
    let halt = () => {};
    t.after(async () => { halt(); await browser.close(); });
    await page.goto("http://magpie.test/?view=routing");
    await page.waitForFunction(() => document.querySelector("#view-routing .rt-accts"), null, { timeout: 20000 });
    halt = traffic(f);
    // each provider's five accounts folded into one row
    await page.waitForFunction(() => document.querySelector(".rt-accts > li.rt-fold"), null, { timeout: 30000 });
    await page.waitForTimeout(2000);
    const seen = [];
    for (let i = 0; i < 40; i++) { seen.push(await page.evaluate(look)); await page.waitForTimeout(150); }
    const dead = Math.max(...seen.map((s) => s.dead)), moving = Math.max(...seen.map((s) => s.moving)), flowing = Math.max(...seen.map((s) => s.flowing));
    t.diagnostic(`live wires with no d: up to ${dead}, moving up to ${moving}; flowing copies up to ${flowing}`);
    assert(flowing > 0, "requests must have been in flight, their wires flowing");
    assert(dead > 0, "the fixture must give live wires with no d, or this tests nothing");
    assert.equal(moving, 0, "a live wire with no d drew nothing and still had its dashes moving, painting the wires every frame");
    assert.deepEqual(errors, []);
  });
}
