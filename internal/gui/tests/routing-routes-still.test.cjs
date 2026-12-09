// Run with Node's test runner and Playwright on the module path; see README.md.
// unscientific-9 on Discord (Windows 11, 3-4 providers, 20+ accounts, about
// five requests at once): the Routing page jumps up and down. With several
// providers and models in use the routes on it come and go with the requests, each a section of the
// accounts' list: each time one went the list shrank by its fold and its
// cards, and the agents, magpie and the requests under the stage went up
// with it, 100 to 400px a few times a minute. The list now keeps its
// tallest of the last minute (holdList in client.js):
// with requests going to a group of 20 accounts and to single providers of
// 5 at once, what is under the stage never moves up, and down at most once.
// #9509: on a busy machine, with the requests coming late and bunched, a
// try's answer and a line of words took turns in the caption under the
// stage, and at 560px the answer is 55px taller: what is under it went
// down and up each time. The caption now keeps its tallest too (capHold in
// client.js). "late" answers the page's polls on a beat, as a busy machine
// does. The list and the caption each grow once to their tallest at most,
// as the first route or answer that tall can come after the warm-up there.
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

function serve(lang, f, late) {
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
      if (late) await new Promise((res) => setTimeout(res, late - Date.now() % late));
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

// each frame: where the requests' list under the stage is on the page,
// and the route the stage tells of
const record = () => {
  const v = document.querySelector("#view-routing");
  const rec = window.__rec = [];
  const tick = () => {
    if (window.__rec !== rec) return;
    const log = document.querySelector("#view-routing .rt-log");
    rec.push({ y: Math.round(log.getBoundingClientRect().top + v.scrollTop), route: document.querySelector("#view-routing .rt-what b")?.textContent || "", cards: document.querySelectorAll(".rt-accts > li").length,
      list: document.querySelector("#view-routing .rt-accts").offsetHeight, foot: document.querySelector("#view-routing .rt-foot").offsetHeight });
    requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
};
const stop = () => { const r = window.__rec; window.__rec = null; return r; };

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["zh", "en", "zh-TW", "ja", "de"];
for (const engine of engines) for (const lang of langs) for (const [width, late] of [[1280, 0], [560, 0], [560, 1200]]) {
  test(`${engine} ${lang} ${width}px${late ? ", the requests coming late" : ""}: requests to routes of more cards and fewer at once, what is under the stage holds still`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const context = await browser.newContext({ viewport: { width, height: 860 } });
    await context.addInitScript(() => localStorage.setItem("magpie.routingDepth", "accounts"));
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
    await page.route("**/*", serve(lang, f, late));
    let halt = () => {};
    t.after(async () => {
      halt();
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-routes-still.png`) }).catch(() => {});
      }
      await browser.close();
    });
    await page.goto("http://magpie.test/?view=routing");
    await page.waitForFunction(() => document.querySelectorAll(".rt-accts > li").length >= 20 && document.querySelector("#view-routing .rt-log"), null, { timeout: 20000 });
    halt = traffic(f);
    // every route told of once, and the cards' lines come
    await page.waitForTimeout(5000);
    await page.evaluate(record);
    await page.waitForTimeout(9000);
    const rec = await page.evaluate(stop);

    const routes = new Set(rec.map((r) => r.route)), sizes = new Set(rec.map((r) => r.cards));
    t.diagnostic(`${rec.length} frames, routes ${[...routes].join(" / ")}, cards ${[...sizes].join(" / ")}`);
    assert(routes.size >= 2 && sizes.size >= 2, `the stage must have told of routes of more cards and fewer (${[...routes]}; ${[...sizes]})`);
    const up = [], down = [];
    for (let i = 1; i < rec.length; i++) {
      const a = rec[i - 1], b = rec[i], d = b.y - a.y;
      const what = b.list > a.list ? "list" : b.foot > a.foot ? "caption" : "other";
      if (d < -2) up.push([a.cards, b.cards, a.foot, b.foot, d]);
      else if (d > 2) down.push([what, a.cards, b.cards, a.foot, b.foot, d]);
    }
    assert.deepEqual(up, [], "the requests under the stage went up (cards, cards after, caption's foot, after, px)");
    const twice = ["list", "caption", "other"].filter((w) => down.filter((x) => x[0] === w).length > (w === "other" ? 0 : 1));
    assert.deepEqual(twice, [], `the requests under the stage went down ${down.length} times: ${JSON.stringify(down.slice(0, 6))}`);
    assert.deepEqual(errors, []);
  });
}
