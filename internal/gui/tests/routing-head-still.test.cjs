// Run with Node's test runner and Playwright on the module path; see README.md.
// Reported on Discord by unscientific-9 (12-08): with several providers,
// the Routing page jumped up and down. The line under the head says how
// the route routes, one line for a provider's keys and three for a
// group's accounts at a narrow width, and it was held only as tall as the
// last three requests told it: with requests taking turns between a
// provider and a group, three short ones in a row let it shrink, and the
// next group's grew it again, moving the stage, the story and the
// history under it 36px each time. Now it holds the tallest it said in
// the last minute, and nothing under the head moves as requests come.
// Chinese and English, Chromium and WebKit, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const iso = (ms) => new Date(ms).toISOString();
// two subscriptions of three accounts each in one group, and a provider
// of four keys used on its own
const provs = [0, 1].map((p) => ({ id: `p${p}`, name: `Plan ${p}`, model: `model-${p}` }));
const accts = provs.flatMap((p, pi) => [0, 1, 2].map((i) => ({ id: `${p.id}#a${i}`, provider: p.id, name: p.name, who: `user${pi}-${i}@example.com`, kind: "account", model: p.model, known: true, used: 10 + i * 20, plan: "Pro" })));
const keys = [0, 1, 2, 3].map((i) => ({ id: `k0#k${i}`, provider: "k0", name: "Keys", kind: "key", model: "key-model" }));
const group = { id: "pool", name: "Pool", routing: "", members: provs.map((p) => `${p.id}/${p.model}`) };
const agents = ["claude-code", "codex", "opencode"];

function feeder() {
  const f = { seq: 0, routes: new Map(), waiting: [] };
  // the gateway gathers a burst for 250ms after a change wakes a wait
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
// a request through the group, or to the provider's keys
const mk = (f, id, t, inGroup) => {
  const order = inGroup ? accts.map((w) => ({ ...w })) : keys.map((w) => ({ ...w }));
  return { id, time: iso(t), agent: agents[id % 3], model: inGroup ? "pool" : "key-model", provider: order[0].provider, group: inGroup ? group : undefined, order, tries: [], done: false, status: 0, ms: 0, tokens: 0 };
};

// one request at a time, every 400ms, one in five through the group: the
// head tells of each in turn
function traffic(f) {
  let n = 1000;
  const timers = new Set();
  const later = (ms, fn) => { const a = setTimeout(() => { timers.delete(a); fn(); }, ms); timers.add(a); };
  const iv = setInterval(() => {
    const id = ++n, r = mk(f, id, Date.now(), id % 5 === 0), w = r.order[id % r.order.length];
    f.put(r);
    later(50, () => {
      r.tries = [{ id: w.id, model: w.model, start: iso(Date.now()) }];
      f.put(r);
      later(250, () => {
        r.tries = r.tries.map((x) => ({ ...x, done: true, status: 200, ms: 250 }));
        Object.assign(r, { done: true, status: 200, ms: 300, tokens: 3000 });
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
      const live = [...f.routes.values()];
      return json({ mine: true, now: new Date().toISOString(), seq: f.seq, totals: { requests: live.length, rerouted: 0, errors: 0 }, routes: live.filter((r) => r.seq > after), ids: live.map((r) => r.id) });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/usage") return json({ calls: 0, input: 0, output: 0, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0, series: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname === "/api/providers") return json({ providers: [...provs.map((p) => ({ id: p.id, name: p.name, account: true, accounts: accts.filter((a) => a.provider === p.id).map((a) => ({ user: a.who, on: true })) })), { id: "k0", name: "Keys", keys: keys.map((k, i) => ({ name: "key " + i, on: true })) }], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3425" } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// the head's line, and where what is under it is, each frame
const record = () => {
  const rec = window.__rec = [];
  const tick = () => {
    if (window.__rec !== rec) return;
    const m = document.querySelector(".rt-mode"), under = document.querySelector(".rt-stage");
    rec.push({ words: m?.textContent || "", line: m ? Math.round(m.getBoundingClientRect().height) : 0, under: under ? Math.round(under.getBoundingClientRect().top) : 0 });
    requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
};
const stop = () => { const r = window.__rec; window.__rec = null; return r; };

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["zh", "en"];
for (const engine of engines) for (const lang of langs) for (const width of [1280, 560]) {
  test(`${engine} ${lang} ${width}px: requests taking turns between a provider and a group, nothing under the head moves`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const context = await browser.newContext({ viewport: { width, height: 900 } });
    const page = await context.newPage();
    page.setDefaultTimeout(8000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const f = feeder();
    await page.route("**/*", serve(lang, f));
    let halt = () => {};
    t.after(async () => { halt(); await browser.close(); });
    await page.goto("http://magpie.test/?view=routing");
    await page.locator(".rt-mode").waitFor({ state: "attached" });
    halt = traffic(f);
    // until the keys' line is held as tall as the group's it said: the
    // first of a taller line grows it once, as the page has never said it.
    // Each routing's line is one short sentence now, so the two may be as
    // tall, and then nothing is held: until both have been said, as tall
    // (what the line said before the requests, the empty page's, left out)
    await page.evaluate(() => {
      const m = document.querySelector(".rt-mode"), seen = window.__said = new Map();
      const note = () => { if (!m.style.minHeight) seen.set(m.textContent, Math.round(m.getBoundingClientRect().height)); };
      new MutationObserver(note).observe(m, { childList: true, characterData: true, subtree: true });
    });
    await page.waitForFunction(() => document.querySelector(".rt-mode").style.minHeight || (window.__said.size >= 2 && new Set(window.__said.values()).size === 1), null, { timeout: 15000 });
    await page.evaluate(record);
    await page.waitForTimeout(7000);
    const rec = await page.evaluate(stop);
    let turns = 0;
    for (let i = 1; i < rec.length; i++) if (rec[i].words !== rec[i - 1].words) turns++;
    const lines = new Set(rec.map((r) => r.line)), unders = new Set(rec.map((r) => r.under));
    t.diagnostic(`${rec.length} frames, the line took ${turns} turns, line heights ${[...lines]}, under the head at ${[...unders]}`);
    assert(turns >= 4, `the line must have taken turns between the group's words and the keys' (${turns})`);
    assert.equal(lines.size, 1, `the head's line changed height as requests came: ${[...lines].join(", ")}px`);
    assert.equal(unders.size, 1, `what is under the head moved as requests came: ${[...unders].join(", ")}px`);
    assert.deepEqual(errors, []);
  });
}
