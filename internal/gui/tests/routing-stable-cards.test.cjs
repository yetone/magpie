// Run with Node's test runner and Playwright on the module path; see README.md.
// unscientific-9 on Discord (v0.1.5812): with WorkBuddy's eight accounts
// and WorkBuddy AI's eight in one smart group, four requests at a time,
// the Routing page still stuttered and flickered, "mainly caused by the
// window in the image being repeatedly stretched and resized": the
// member's account cards grew and shrank with every request. The last
// request's line under the picked card took a row when it came and gave
// it back when it moved, and at a narrow width the figure beside the name
// wrapped to two lines or three as each request's reason changed
// ("conversation kept on another", a failure), so every card below moved,
// and their wires and the magpies flying on them with it. And magpies
// went missing at random: at most eight fly at once, so with requests
// coming every 90ms the newest got none and only its dot flew. Now the
// figure is one line however long, and a magpie that has to make room for
// the newest request's lets go and flies off. That line is on the cards
// picked only (chen on Discord, v0.1.5834: every other card held an
// empty row for it): a card grows or shrinks by that one line and nothing
// else, and the cards under it slide there instead of jumping (nudge). A
// card the line left keeps its room while requests keep coming (li.hold),
// so with many in the air the line moves and the cards don't
// (chen: 鸟多的时候): once each has had the line, nothing moves.
// Over ten seconds of four streams at once each card has at most two
// heights, one line apart, and moves only by such lines (all Chromium
// sees shift on the cards), the line's fade starts only when it comes,
// not with each request's words, and nearly every request sets off a
// magpie though others are in the air. Both depths, zh and en, narrow and
// wide.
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
const agents = ["claude", "codex", "opencode", "hermes"];

// WorkBuddy's eight accounts (credits, and a day's allowance on some) and
// WorkBuddy AI's eight, as the reporter's
const providers = [
  ["workbuddy", "WorkBuddy", Array.from({ length: 8 }, (_, i) => [`wb${i}@example.com`, [
    { name: "Credits", used: 20 + i * 9, limit: 3500 + i * 10, amount: (3500 + i * 10) * (20 + i * 9) / 100, unit: "credits", resetsAt: iso(now + 20 * D + i * 5 * H) },
    ...(i % 2 ? [{ name: "Day", used: 10 + i * 7, resetsAt: iso(now + 6 * H + i * 600e3) }] : []),
  ], "Credits"])],
  ["workbuddy-ai", "WorkBuddy AI", Array.from({ length: 8 }, (_, i) => [`wa${i}@example.com`, [
    { name: "Credits", used: 15 + i * 10, limit: 220, amount: 220 * (15 + i * 10) / 100, unit: "credits", resetsAt: iso(now + 22 * D + i * 7 * H) },
  ], "Credits"])],
];
const cards = [], accts = [];
for (const [p, name, as] of providers) for (const [who, windows, by] of as) {
  cards.push({ provider: p, name, kind: "subscription", user: who, plan: "Pro", readAt: iso(now), windows });
  const w = windows.find((x) => x.name === by);
  accts.push({ id: `${p}@${who}`, provider: p, name, who, kind: "account", model: M, known: true, plan: "Pro",
    used: w.used, usedWindow: w.name, usedRenews: w.resetsAt, amount: w.amount, limit: w.limit, unit: w.unit });
}
const group = { id: "wb", name: "WorkBuddy pool", routing: "", members: providers.map(([p]) => `${p}/${M}`) };
const models = providers.map(([p, name]) => ({ id: `${p}/${M}`, name: "MiniMax M4", providerName: name, icon: "generic" }));

function feeder() {
  const f = { seq: 0, routes: new Map(), waiting: [], started: [] };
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
// a request through the group: every account in the order smart routing
// put them, the one picked first; half of them kept on the account that
// answered their conversation, a few new ones spread past the busiest
const mk = (f, id, t, a) => {
  const r = { id, time: iso(t), agent: agents[id % 4], model: "group/wb", provider: a.provider, group, order: [a, ...accts.filter((x) => x !== a)].map((w) => ({ ...w })), tries: [], done: false, status: 0, ms: 0, tokens: 0 };
  if (id % 2) r.affinity = { why: "session", last: a.id, at: iso(t - 60e3) };
  else if (id % 5 === 0) r.affinity = { why: "first", spread: 2 };
  return r;
};

// four streams at once, each 250-450ms, so a request every ~90ms; a fifth
// of them refused with a 429 and handed to another account
function traffic(f) {
  let n = 1000, k = 0, on = true;
  const timers = new Set();
  const later = (ms, fn) => { const a = setTimeout(() => { timers.delete(a); if (on) fn(); }, ms); timers.add(a); };
  const slot = () => {
    const id = ++n, a = accts[(k += 5) % accts.length], b = accts[(k + 7) % accts.length], r = mk(f, id, Date.now(), a);
    f.put(r);
    f.started.push({ id, at: Date.now() });
    const dur = 250 + (id * 37) % 200;
    later(40, () => {
      r.tries = [{ id: a.id, model: M, start: iso(Date.now()) }];
      f.put(r);
      if (id % 5 === 2) later(dur / 3, () => { r.tries = [{ ...r.tries[0], done: true, status: 429, fail: "rate", ms: 100 }, { id: b.id, model: M, start: iso(Date.now()) }]; f.put(r); });
      for (let s = 80; s < dur; s += 80) later(s, () => { if (!r.done) { r.bytes = (r.bytes || 0) + 1300 + (s * 7) % 900; r.estTok = Math.round(r.bytes / 4); r.contentAt = Date.now(); f.put(r); } });
      later(dur, () => {
        r.tries = r.tries.map((x) => x.done ? x : { ...x, done: true, status: 200, ms: dur });
        Object.assign(r, { done: true, status: 200, ms: dur + 40, tokens: 1800 });
        f.put(r);
        slot();
      });
    });
  };
  for (let i = 0; i < 4; i++) later(i * 90, slot);
  return () => { on = false; for (const a of timers) clearTimeout(a); };
}

function serve(lang, f) {
  const state = { agents: agents.map((id) => ({ id, name: id, path: "/test/" + id, fields: [] })), profiles: [], settings: { lang, theme: "light", quotaLeft: true } };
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
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups: [{ ...group, ready: true }], templates: [] });
    if (url.pathname === "/api/usage/quotas") return json(cards);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 0, input: 0, output: 0, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0, series: [] });
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// what the page does while it is watched: each card's height as the
// browser lays it out (a ResizeObserver) and where it is, the cards added
// or taken away, Chromium's layout shifts on the cards, and each magpie
// set off and how it went: up and away, or taken off the stage mid-flight
const init = (depth) => {
  localStorage.setItem("magpie.routingDepth", depth);
  const n = window.__n = { on: false, birds: 0, cut: 0, cards: new Map(), byLi: new WeakMap(), churn: 0, shifts: [], grew: [], fades: 0 };
  // the last request's line fading in: once each time it comes
  document.addEventListener("animationstart", (e) => { if (n.on && e.animationName.startsWith("rtpick")) n.fades++; });
  const key = (li) => li.classList.contains("rt-fold") ? "fold:" + (li.querySelector(".who")?.textContent || "")
    : li.classList.contains("rt-sub") ? "sub:" + (li.querySelector("b")?.textContent || "") : li.title.split("\n")[0];
  const ro = new ResizeObserver((es) => {
    if (!n.on) return;
    for (const e of es) {
      const li = e.target;
      if (!li.isConnected) continue;
      const c = n.byLi.get(li);
      if (c) { const h = li.getBoundingClientRect().height; c.hs.push(h); }
    }
  });
  n.watch = () => {
    for (const li of document.querySelectorAll(".rt-accts > li")) {
      if (li.classList.contains("rt-gap")) continue;
      const k = key(li);
      if (!n.cards.has(k)) { const c = { li, hs: [li.getBoundingClientRect().height], tops: [li.offsetTop] }; n.cards.set(k, c); n.byLi.set(li, c); }
      ro.observe(li);
    }
  };
  // each frame: where each card is and how tall, whether it was in sight,
  // and the first few that changed height, with their parts as they were
  // and are
  n.top = () => {
    for (const [k, c] of n.cards) {
      if (!c.li.isConnected) continue;
      const y = c.li.offsetTop, h = c.li.offsetHeight, box = c.li.getBoundingClientRect();
      if (box.bottom > 0 && box.top < innerHeight) c.seen = true;
      c.tops.push(y);
      const parts = [...c.li.children].map((e) => `${e.className || e.nodeName}:${e.offsetHeight}:${e.textContent.slice(0, 60)}`);
      if (c.h != null && h !== c.h && n.grew.length < 3) n.grew.push({ k, was: c.parts, now: parts });
      c.h = h; c.parts = parts; c.hs.push(h);
    }
    if (n.on) requestAnimationFrame(n.top);
  };
  try {
    new PerformanceObserver((l) => {
      if (!n.on) return;
      for (const e of l.getEntries()) {
        const on = (e.sources || []).filter((s) => s.node?.closest?.(".rt-accts"));
        if (on.length) n.shifts.push({ value: e.value, moves: on.filter((s) => s.previousRect.height && s.currentRect.height).map((s) => [s.currentRect.top - s.previousRect.top, s.currentRect.bottom - s.previousRect.bottom]), nodes: on.map((s) => `${s.node.className?.baseVal ?? s.node.className ?? s.node.nodeName} in ${s.node.closest?.("li") && key(s.node.closest("li"))} of ${s.node.closest(".rt-accts").parentElement.className}: ${Math.round(s.previousRect.top)}+${Math.round(s.previousRect.height)} → ${Math.round(s.currentRect.top)}+${Math.round(s.currentRect.height)}`) });
      }
    }).observe({ type: "layout-shift", buffered: false });
  } catch {}
  const watch = () => {
    const sky = document.querySelector(".rt-sky"), list = document.querySelector(".rt-accts");
    if (!sky || !list) return requestAnimationFrame(watch);
    new MutationObserver((ms) => {
      if (!n.on) return;
      for (const m of ms) {
        for (const e of m.addedNodes) if (e.classList?.contains("rt-flier") && e.classList.contains("req")) n.birds++;
        // a magpie leaves the stage by flying off (.away); one just taken
        // away was cut off mid-flight
        for (const e of m.removedNodes) if (e.classList?.contains("rt-flier") && !e.classList.contains("away")) n.cut++;
      }
    }).observe(sky, { childList: true });
    new MutationObserver((ms) => {
      if (!n.on) return;
      for (const m of ms) if (m.target.classList?.contains("rt-accts")) for (const e of [...m.addedNodes, ...m.removedNodes]) if (e.nodeName === "LI" && !e.classList.contains("rt-gap")) n.churn++;
    }).observe(document.querySelector("#view-routing"), { childList: true, subtree: true });
  };
  document.addEventListener("DOMContentLoaded", watch);
};

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["zh", "en"];
const SECONDS = Number(process.env.STABLE_SECONDS || 10);
const cases = [["accounts", 480], ["accounts", 1280], ["models", 480]];
for (const engine of engines) for (const lang of langs) for (const [depth, width] of cases) {
  test(`${engine} ${lang} ${width}px ${depth}: four requests at a time, account cards change size or place only by the line saying what they did, and the newest request gets its magpie`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const context = await browser.newContext({ viewport: { width, height: width < 600 ? 1700 : 1100 } });
    await context.addInitScript(init, depth);
    const page = await context.newPage();
    page.setDefaultTimeout(8000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const f = feeder(), t0 = Date.now() - 120000;
    for (let i = 1; i <= 20; i++) {
      const a = accts[(i * 3) % accts.length], r = mk(f, i, t0 + i * 5000, a);
      Object.assign(r, { done: true, status: 200, ms: 400, tokens: 300, tries: [{ id: a.id, model: M, start: iso(t0 + i * 5000), done: true, status: 200, ms: 400 }] });
      f.put(r);
    }
    await page.route("**/*", serve(lang, f));
    let halt = () => {};
    t.after(async () => {
      halt();
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `stable-cards-${engine}-${lang}-${width}-${depth}.png`) }).catch(() => {});
      }
      await browser.close();
    });
    await page.goto("http://magpie.test/?view=routing");
    if (depth === "models") {
      // each member folded, as the reporter's: opened, its accounts' cards
      await page.waitForFunction(() => document.querySelectorAll(".rt-accts > li.rt-fold").length === 2, null, { timeout: 20000 });
      for (const name of ["WorkBuddy", "WorkBuddy AI"]) {
        const fold = page.locator(".rt-accts > li.rt-fold:not(.open)", { has: page.locator(".who", { hasText: new RegExp(`^${name}$`) }) });
        await fold.evaluate((e) => e.click());
      }
    }
    await page.waitForFunction(() => [...document.querySelectorAll(".rt-accts > li")].filter((li) => li.title.includes("@example.com")).length === 16, null, { timeout: 20000 });
    halt = traffic(f);
    await page.waitForFunction(() => document.querySelectorAll(".rt-sky .rt-flier").length > 0, null, { timeout: 8000 });
    // the stage settled with requests flying: then watched
    await page.waitForTimeout(2500);
    await page.evaluate(() => { const n = window.__n; n.watch(); n.on = true; requestAnimationFrame(n.top); });
    const from = Date.now();
    await page.waitForTimeout(SECONDS * 1000);
    const to = Date.now();
    const got = await page.evaluate(() => {
      const n = window.__n;
      n.on = false;
      const cards = [...n.cards].map(([k, c]) => ({ k, seen: !!c.seen, gone: !c.li.isConnected, lo: Math.min(...c.hs), hi: Math.max(...c.hs), sizes: [...new Set(c.hs.map((h) => Math.round(h)))], moved: Math.max(...c.tops) - Math.min(...c.tops), moves: [...new Set(c.tops.map((y) => y - Math.min(...c.tops)))], steps: c.tops.reduce((a, y, i) => a + (i > 0 && Math.abs(y - c.tops[i - 1]) > 0.5), 0) }));
      // one line of a card: the last request's line and the gap over it
      const li = document.querySelector(".rt-accts > li[title*='@example.com']"), pk = li?.querySelector(":scope > .pick");
      const step = parseFloat(getComputedStyle(li).rowGap) + parseFloat(getComputedStyle(pk).lineHeight);
      return { cards, step, birds: n.birds, cut: n.cut, churn: n.churn, shifts: n.shifts, grew: n.grew, fades: n.fades, aloft: document.querySelectorAll(".rt-sky .rt-flier:not(.away)").length };
    });
    halt();
    // the requests that came while watched, less the last flight's worth
    // (a request at the very end sets its magpie off after)
    const came = f.started.filter((s) => s.at >= from && s.at <= to - 600).length;
    // the cards in sight: one out of it the browser doesn't lay out
    // (content-visibility, #3164) is as tall as it guesses until it comes
    // near, and what that moves under it isn't seen
    const seen = got.cards.filter((c) => c.seen);
    // a card is as tall as it is, or that and its line for the last
    // request; it moves by such lines on the cards over it only
    const lines = (d) => Math.abs(d - Math.round(d / got.step) * got.step) <= 1;
    // (heights a pixel apart are one: a card's fractional height comes
    // out either way rounded at the window's edge)
    const heights = (c) => c.sizes.toSorted((a, b) => a - b).reduce((a, h) => (a.length && h - a.at(-1).at(-1) <= 1 ? a.at(-1).push(h) : a.push([h]), a), []);
    const resized = seen.filter((c) => { const hs = heights(c); return hs.length > 2 || (hs.length === 2 && !lines(hs[1][0] - hs[0].at(-1)) && !lines(hs[1].at(-1) - hs[0][0])); });
    const moved = seen.filter((c) => !c.moves.every(lines));
    const away = got.cards.filter((c) => !c.seen && (c.hi - c.lo > 0.5 || c.moved > 0.5)).length;
    const sliding = seen.filter((c) => c.moved > 0.5).length, two = seen.filter((c) => heights(c).length === 2).length;
    const shift = got.shifts.reduce((a, s) => a + s.value, 0);
    t.diagnostic(`${seen.length} of ${got.cards.length} cards in sight: ${two} grew by a line of ${got.step}px and back, ${sliding} slid by lines; ${resized.length} changed height otherwise (${resized.slice(0, 6).map((c) => `${c.k} ${c.sizes.join("/")}`).join(", ")}), ${moved.length} moved otherwise (${moved.slice(0, 6).map((c) => `${c.k} ${c.moves.join("/")}`).join(", ")}), ${got.shifts.length} layout shifts on the cards (${shift.toFixed(4)}); ${away} out of sight changed; ${got.churn} cards added or taken away; ${came} requests, ${got.fades} fades of the line, ${seen.reduce((a, c) => a + c.steps, 0)} moves of a card, ${got.birds} magpies set off, ${got.cut} cut off mid-flight`);
    for (const g of got.grew) t.diagnostic("grew: " + JSON.stringify(g));
    assert(came > SECONDS * 6, `requests must have come in meanwhile (${came})`);
    assert.equal(got.cards.filter((c) => c.k.includes("@example.com")).length, 16, JSON.stringify(got.cards.map((c) => c.k)));
    assert(seen.filter((c) => c.k.includes("@example.com")).length >= 4, `the member's cards in sight: ${seen.map((c) => c.k)}`);
    // no card grows or shrinks with a request but by the line saying
    // what it did, and none is pushed down but by such lines over it
    assert.deepEqual(resized.map((c) => `${c.k}: ${c.sizes.join("/")}`), [], "cards changed height as the requests came");
    assert.deepEqual(moved.map((c) => `${c.k}: ${c.moves.join("/")}`), [], "cards moved as the requests came");
    // the line fades in when it comes, not again with each request's
    // words on it (a byte count every 80ms on four streams)
    assert(got.fades <= came * 2 + 16, `${got.fades} fades of the line for ${came} requests`);
    // and the cards stay put while the requests come: the line moves card
    // to card, each card having kept its room for it, not every card under
    // it with each request
    const steps = seen.reduce((a, c) => a + c.steps, 0);
    assert(steps <= 32, `cards were laid out elsewhere ${steps} times as ${came} requests came`);
    // Chromium counts a card laid out a line lower as a layout shift,
    // though it slides there (a transform it doesn't look at): only such
    // shifts, by whole lines, and none else
    // (a card at the window's edge is cut by it: by its top or its
    // bottom, whichever the edge leaves alone)
    const odd = got.shifts.filter((s) => !s.moves.every(([dt, db]) => lines(dt) || lines(db)));
    if (engine === "chromium") assert.deepEqual(odd, [], "layout shifted on the cards: " + JSON.stringify(odd.slice(0, 3)));
    // the cards are the same elements throughout: a card built again
    // takes its wires, and the flights on them, with it
    assert.equal(got.churn, 0, "cards were built again as the requests came");
    // a request coming while eight are in the air still gets its magpie,
    // and none is taken off the stage mid-flight
    assert(got.birds >= came * 0.9, `${got.birds} magpies for ${came} requests`);
    assert.equal(got.cut, 0, `${got.cut} magpies cut off mid-flight`);
    assert(got.aloft <= 8, `${got.aloft} magpies carrying at once`);
    assert.deepEqual(errors, []);
  });
}
