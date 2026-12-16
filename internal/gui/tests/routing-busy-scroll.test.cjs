// Run with Node's test runner and Playwright on the module path; see README.md.
// Reported on X by @shittosurunano (12-06): with many accounts open on the
// Routing page and many requests at once, the page stuttered, and scrolling
// it then flickered back and forth, worst as the magpies set off and, with
// smart routing, flew from account to account. Every request set off a
// magpie of its own (some fifty in the air, each beating its wings), each
// tick a row or agent took rewound its animation through getAnimations,
// which works out the whole page's style anew, and each answer read and
// moved every row twice. Now at most eight magpies carry at once (one
// making room for a newer request's flies off, unscientific-9) and none
// is drawn while the page scrolls: they are tucked away, those already up
// too, and fly on with their dots once the scroll stops (left out, two in
// three requests made while scrolling never got one, unscientific-9;
// tucking only those, the ones up stuttered Edge's scroll), a tick plays on,
// an answer places the rows once, and the page draws at most a third of
// its time. The page never moves by itself while the reader scrolls it,
// and the rows hold still while it doesn't: a card the requests reached
// first took its line's room then, one card after another, and the rows
// under it slid down by it (unscientific-9: the page jumps up and down).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const iso = (ms) => new Date(ms).toISOString();
// four subscriptions of twelve accounts each, members of one smart group
const provs = Array.from({ length: 4 }, (_, p) => ({ id: `p${p}`, name: `Plan ${p}`, model: `model-${p}` }));
const accts = provs.flatMap((p, pi) => Array.from({ length: 12 }, (_, i) => ({ id: `${p.id}#a${i}`, provider: p.id, name: p.name, who: `user${pi}-${i}@example.com`, kind: "account", model: p.model, known: true, used: (i * 7 + pi * 13) % 90, plan: "Pro" })));
const group = { id: "smart", name: "Smart", routing: "", members: provs.map((p) => `${p.id}/${p.model}`) };
const agents = ["claude-code", "codex", "opencode", "hermes"];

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
// a request through the group, every member's accounts in its order (the
// gateway's planGroup), the one picked first
const mk = (f, id, t, a) => ({ id, time: iso(t), agent: agents[id % 4], model: "smart", provider: a.provider, group, order: [a, ...accts.filter((x) => x !== a)].map((w) => ({ ...w })), tries: [], done: false, status: 0, ms: 0, tokens: 0 });

// a request every 90ms, smart routing picking an account across the
// members, a third refused and handed to another member's account; each
// streams for 1.2-3s
function traffic(f) {
  let n = 1000, k = 0;
  const timers = new Set();
  const later = (ms, fn) => { const a = setTimeout(() => { timers.delete(a); fn(); }, ms); timers.add(a); };
  const iv = setInterval(() => {
    const id = ++n, a = accts[(k += 13) % accts.length], b = accts[(k + 19) % accts.length], r = mk(f, id, Date.now(), a);
    f.put(r);
    later(120, () => {
      r.tries = [{ id: a.id, model: a.model, start: iso(Date.now()) }];
      f.put(r);
      if (id % 3 === 0) later(400, () => { r.tries = [{ ...r.tries[0], done: true, status: 429, fail: "rate", ms: 400 }, { id: b.id, model: b.model, start: iso(Date.now()) }]; f.put(r); });
      const dur = 1200 + (id * 37) % 1800;
      for (let s = 250; s < dur; s += 250) later(s, () => { if (!r.done) { r.bytes = (r.bytes || 0) + 900; f.put(r); } });
      later(dur, () => {
        r.tries = r.tries.map((x) => x.done ? x : { ...x, done: true, status: 200, ms: dur });
        Object.assign(r, { done: true, status: 200, ms: dur + 120, tokens: 3000 });
        f.put(r);
      });
    });
  }, 90);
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
    if (url.pathname === "/api/providers") return json({ providers: provs.map((p) => ({ id: p.id, name: p.name, account: true, accounts: accts.filter((a) => a.provider === p.id).map((a) => ({ user: a.who, on: true })) })), excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3425" } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// counts of what the page does while the requests come: magpies set off
// (and when), the page's scrolls, getAnimations asked, and each frame the
// view's scroll and where the rows in sight are on the screen
const init = () => {
  window.drawn = (e) => getComputedStyle(e).display !== "none";
  localStorage.setItem("magpie.routingDepth", "accounts");
  const n = window.__n = { anims: 0, birds: [], made: 0, scrolls: [], on: false };
  const ga = Element.prototype.getAnimations;
  // a row's slide read where it is (rebuild's transform transition,
  // 386383bfd1) asks once a move and isn't a tick rewound: not counted
  Element.prototype.getAnimations = function (...a) {
    const got = ga.apply(this, a);
    if (n.on && !(got.length && got.every((x) => x instanceof CSSTransition && x.transitionProperty === "transform"))) n.anims++;
    return got;
  };
  const watch = () => {
    const sky = document.querySelector(".rt-sky"), v = document.querySelector("#view-routing");
    if (!sky || !v) return requestAnimationFrame(watch);
    new MutationObserver((ms) => { if (!n.on) return; for (const m of ms) for (const e of m.addedNodes) if (e.classList?.contains("rt-flier")) { n.made++; if (drawn(e)) n.birds.push(performance.now()); } }).observe(sky, { childList: true });
    v.addEventListener("scroll", () => { if (n.on) n.scrolls.push(performance.now()); }, { passive: true });
  };
  document.addEventListener("DOMContentLoaded", watch);
};
const record = () => {
  const v = document.querySelector("#view-routing");
  const rec = window.__rec = [];
  const tick = () => {
    if (window.__rec !== rec) return;
    const ys = {}, dup = new Set();
    for (const e of document.querySelectorAll(".rt-accts > li")) {
      const r = e.getBoundingClientRect();
      if (r.top < 120 || r.bottom > innerHeight - 20) continue;
      const k = (e.title || "") + "|" + e.textContent.slice(0, 60);
      if (k in ys) dup.add(k);
      ys[k] = r.top;
    }
    for (const k of dup) delete ys[k];
    rec.push({ top: v.scrollTop, ys, fliers: document.querySelectorAll(".rt-sky .rt-flier:not(.away)").length, drawn: [...document.querySelectorAll(".rt-sky .rt-flier:not(.away)")].filter(drawn).length, at: performance.now(), all: document.querySelectorAll(".rt-sky .rt-flier").length });
    requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
};
const stop = () => { const r = window.__rec; window.__rec = null; return r; };
// the rows in sight, frame to frame: how far they moved on the screen (the
// middle one of them, so a row sliding to its new place isn't counted)
const moves = (rec) => {
  const out = [];
  for (let i = 1; i < rec.length; i++) {
    const a = rec[i - 1].ys, b = rec[i].ys, d = Object.keys(b).filter((k) => k in a).map((k) => b[k] - a[k]).sort((x, y) => x - y);
    if (d.length) out.push({ i, dy: d[d.length >> 1], scrolled: rec[i].top - rec[i - 1].top });
  }
  return out;
};

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["zh", "en", "zh-TW", "ja", "de"];
for (const engine of engines) {
  test(`${engine}: a burst keeps at most 24 magpies on the Routing stage`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    const page = await browser.newPage({ viewport: { width: 1280, height: 860 } });
    await page.addInitScript(() => localStorage.setItem("magpie.routingDepth", "accounts"));
    const f = feeder();
    const prior = mk(f, 1, Date.now() - 10000, accts[0]);
    Object.assign(prior, { done: true, status: 200, ms: 400, tries: [{ id: accts[0].id, model: accts[0].model, start: prior.time, done: true, status: 200 }] });
    f.put(prior);
    await page.route("**/*", serve("en", f));
    await page.goto("http://magpie.test/?view=routing");
    await page.waitForFunction(() => document.querySelectorAll(".rt-accts > li").length >= 40, null, { timeout: 20000 });
    await page.locator("#view-routing .rt-sky").evaluate((sky) => {
      const observer = new MutationObserver(() => {
        const packets = sky.querySelectorAll(".pkt").length;
        if (packets < 30) return;
        observer.disconnect();
        window.stageBurst = { packets, stage: sky.querySelectorAll(".rt-flier").length, aloft: sky.querySelectorAll(".rt-flier:not(.away)").length };
      });
      observer.observe(sky, { childList: true });
    });
    // The next trace poll delivers all the new requests in one answer:
    // new flights are admitted before the departing birds' timers run.
    for (let i = 0; i < 30; i++) f.put(mk(f, 1000 + i, Date.now(), accts[i]));
    const burst = await page.waitForFunction(() => window.stageBurst, null, { timeout: 12000 });
    assert.deepEqual(await burst.jsonValue(), { packets: 30, stage: 24, aloft: 8 });
  });
}

for (const engine of engines) for (const lang of langs) for (const width of [1280, 560]) {
  test(`${engine} ${lang} ${width}px: many accounts open and many requests at once, the page keeps few magpies aloft and holds still under the reader`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const context = await browser.newContext({ viewport: { width, height: 860 } });
    await context.addInitScript(init);
    const page = await context.newPage();
    page.setDefaultTimeout(8000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const f = feeder(), t0 = Date.now() - 300000;
    for (let i = 1; i <= 30; i++) {
      const a = accts[i % accts.length], r = mk(f, i, t0 + i * 5000, a);
      Object.assign(r, { done: true, status: 200, ms: 400, tokens: 300, tries: [{ id: a.id, model: a.model, start: iso(t0 + i * 5000), done: true, status: 200, ms: 400 }] });
      f.put(r);
    }
    await page.route("**/*", serve(lang, f));
    let halt = () => {};
    t.after(async () => {
      halt();
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-busy-scroll.png`) }).catch(() => {});
      }
      await browser.close();
    });
    await page.goto("http://magpie.test/?view=routing");
    await page.waitForFunction(() => document.querySelectorAll(".rt-accts > li").length >= 40, null, { timeout: 20000 });
    halt = traffic(f);
    await page.waitForFunction(() => document.querySelectorAll(".rt-sky .rt-flier").length > 0, null, { timeout: 8000 });
    await page.waitForTimeout(1500);

    // the page still, the requests coming
    await page.evaluate(() => { window.__n.on = true; });
    await page.evaluate(record);
    await page.waitForTimeout(3000);
    const still = await page.evaluate(stop);
    const n1 = await page.evaluate(() => { const n = window.__n; n.on = false; const o = { anims: n.anims, birds: n.birds.length }; n.anims = 0; n.birds = []; n.made = 0; n.scrolls = []; return o; });
    // then the reader scrolls the page down over the stage, a notch at a time
    await page.mouse.move(Math.round(width * .7), 400);
    await page.evaluate(() => { window.__n.on = true; });
    await page.evaluate(record);
    for (let i = 0; i < 30; i++) { await page.mouse.wheel(0, 40); await page.waitForTimeout(80); }
    const down = await page.evaluate(stop);
    const n2 = await page.evaluate(() => { const n = window.__n; n.on = false; return { anims: n.anims, birds: n.birds, made: n.made, scrolls: n.scrolls }; });
    // the scroll over, the magpies made during it are drawn, with their dots
    await page.waitForTimeout(700);
    const after = await page.evaluate(() => { const all = [...document.querySelectorAll(".rt-sky .rt-flier")]; return { all: all.length, hidden: all.filter((e) => !drawn(e)).length }; });
    t.diagnostic(`still: ${n1.birds} magpies set off, ${n1.anims} getAnimations, at most ${Math.max(...still.map((r) => r.fliers))} aloft; scrolling: ${n2.birds.length} set off drawn, ${n2.made} made, ${n2.anims} getAnimations`);

    const sent = f.seq;
    assert(sent > 60, `requests must have come in meanwhile (${sent})`);
    assert(n1.birds > 0, "magpies must still set off while the page is still");
    // a few magpies in the air at once, however many requests are
    const aloft = Math.max(...still.map((r) => r.fliers), ...down.map((r) => r.fliers));
    assert(aloft <= 8, `${aloft} magpies in the air at once`);
    // one making room for a newer request's flies off (.away) and is gone
    // in under half a second: on the stage at all, still a few
    const stage = Math.max(...still.map((r) => r.all), ...down.map((r) => r.all));
    assert(stage <= 24, `${stage} magpies on the stage at once`);
    // none is drawn while the page scrolls under the reader
    const scrollEnd = n2.scrolls.length ? n2.scrolls[n2.scrolls.length - 1] : -Infinity;
    const during = n2.birds.filter((b) => n2.scrolls.some((s) => b >= s && b - s < 250) && b <= scrollEnd);
    assert(n2.scrolls.length > 10, `the wheel must have scrolled the page (${n2.scrolls.length} scrolls)`);
    assert.deepEqual(during.length, 0, `${during.length} magpies set off while the page scrolled`);
    // nor are the ones already up: a frame drawn within 250ms of a scroll
    // shows none
    const shownWhile = down.filter((r) => r.drawn > 0 && n2.scrolls.some((s) => r.at > s + 20 && r.at - s < 250));
    assert.deepEqual(shownWhile.length, 0, `${shownWhile.length} frames drew magpies while the page scrolled (up to ${Math.max(0, ...shownWhile.map((r) => r.drawn))})`);
    // but the requests made then get theirs, drawn once it stops
    assert(n2.made > 0, "requests made while the page scrolled got no magpie at all");
    assert.equal(after.hidden, 0, `${after.hidden} of ${after.all} magpies still tucked away after the scroll stopped`);
    // a tick (a row hit, an agent asking) plays on instead of asking the
    // page for its animations: that works the whole page's style out anew
    assert(n1.anims + n2.anims <= 20, `${n1.anims} + ${n2.anims} getAnimations while the requests came`);
    // the page went down with the wheel and never back up by itself, and
    // the rows in sight moved only with it
    const back = [];
    for (let i = 1; i < down.length; i++) if (down[i].top < down[i - 1].top) back.push([down[i - 1].top, down[i].top]);
    assert(down[down.length - 1].top - down[0].top >= 300, `the wheel must have scrolled the page down (${down[0].top} to ${down[down.length - 1].top})`);
    assert.deepEqual(back, [], "the page went back up while the reader scrolled it down");
    const stillTops = new Set(still.map((r) => r.top));
    assert.equal(stillTops.size, 1, `the page moved by itself while still: ${[...stillTops]}`);
    const jumpedStill = moves(still).filter((m) => Math.abs(m.dy) > 2);
    assert.deepEqual(jumpedStill, [], `rows in sight moved on the screen while the page was still: ${JSON.stringify(jumpedStill.slice(0, 6))}`);
    const jumpedDown = moves(down).filter((m) => m.dy > 2);
    assert.deepEqual(jumpedDown, [], "rows in sight went down the screen while the reader scrolled up through them");
    assert.deepEqual(errors, []);
  });
}
