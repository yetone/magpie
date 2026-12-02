// Run with Node's test runner and Playwright on the module path; see README.md.
// Reported on X by @shittosurunano (12-02): scrolling the Routing page while
// the magpies fly, the page jumped up and down. Each request coming in (a
// magpie setting off) draws the request list again with its row on top;
// the list was then put back to the scrollTop it had, so the row the
// reader was at went down one row's height each request, and scrolling
// down through the list the rows jumped back against the wheel. The row
// read stays where it is on the screen now, and a list at its top stays at
// its top, the newest showing there. The tray panel's Routing tab, drawn
// again on each request too, keeps its scroll.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const iso = (ms) => new Date(ms).toISOString();
const M = "deepseek-v4.1-flash";
const key = { id: "ocg#k1", provider: "ocg", name: "OCG", who: "sk-o…c001", kind: "key", model: M };
const agents = ["claude-code", "hermes", "opencode", "codex"];
const done = (i, t) => ({ id: i, seq: i, time: iso(t), agent: agents[i % 4], model: "ocg/" + M, provider: "ocg", order: [key], done: true, status: 200, ms: 300, tokens: 300,
  tries: [{ id: key.id, model: M, start: iso(t), done: true, status: 200, ms: 300 }] });

function serve(lang, feed) {
  const state = { agents: agents.map((id) => ({ id, name: id, path: "/test/" + id, fields: [] })), profiles: [], settings: { lang, theme: "dark" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data }).catch(() => {});
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"dark",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      const after = Number(url.searchParams.get("after") || 0);
      if (url.searchParams.get("wait")) await feed.next(after);
      return json({ mine: true, now: new Date().toISOString(), seq: feed.seq, totals: { requests: feed.routes.length, rerouted: 0, errors: 0 }, routes: feed.routes.filter((r) => r.seq > after || !url.searchParams.get("wait")), ids: feed.routes.map((r) => r.id) });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/usage") return json({ calls: 0, input: 0, output: 0, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0, series: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname === "/api/providers") return json({ providers: [{ id: "ocg", name: "OCG", keyList: [{ id: "k1", name: "sk-o…c001", on: true }] }], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3425" } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// a feed of the trace: a waiting poll is answered when something changes
function feeder(routes) {
  const f = { routes, seq: routes[routes.length - 1].seq, waiting: [] };
  f.next = (after) => f.seq > after ? Promise.resolve() : new Promise((res) => { f.waiting.push({ res }); setTimeout(res, 1500); });
  f.bump = () => { for (const w of f.waiting.splice(0)) w.res(); };
  f.add = (r) => { f.routes.push(r); f.seq = Math.max(f.seq, r.seq); f.bump(); };
  return f;
}

// traffic: a new request every 600ms (a magpie sets off), answered 700ms
// later; stopped by the function it gives back
function traffic(feed) {
  let n = 1000, seq = 1000;
  const timers = new Set();
  const iv = setInterval(() => {
    const id = ++n, t = Date.now();
    const r = { ...done(id, t), seq: ++seq, done: false, status: 0, tries: [{ id: key.id, model: M, start: iso(t) }] };
    feed.add(r);
    const a = setTimeout(() => {
      timers.delete(a);
      Object.assign(r, { done: true, status: 200, seq: ++seq, tries: [{ id: key.id, model: M, start: iso(t), done: true, status: 200, ms: 700 }] });
      feed.seq = r.seq;
      feed.bump();
    }, 700);
    timers.add(a);
  }, 600);
  return () => { clearInterval(iv); for (const a of timers) clearTimeout(a); };
}

// each frame: a row in sight in the list, where it is on the screen, and
// the list's and the view's scroll. The row followed is chosen again when it
// leaves the list's sight (marked new, its move not counted)
const record = () => {
  const rq = document.querySelector(".rt-reqs"), v = document.querySelector("#view-routing");
  const rec = window.__rec = [];
  let row = null;
  const tick = () => {
    if (window.__rec !== rec) return; // stopped (and maybe started again)
    const b = rq.getBoundingClientRect();
    let fresh = false;
    if (!row || !row.isConnected || row.getBoundingClientRect().top < b.top + 2 || row.getBoundingClientRect().bottom > b.bottom - 2) {
      row = [...rq.querySelectorAll(":scope > .rt-req")].find((e) => { const r = e.getBoundingClientRect(); return r.top > b.top + 40 && r.bottom < b.bottom - 2; }) || null;
      fresh = true;
    }
    rec.push({ t: performance.now(), y: row ? row.getBoundingClientRect().top : null, id: row?.dataset.id || row?.textContent.slice(0, 30), fresh, list: rq.scrollTop, view: v.scrollTop, box: Math.round(b.top), h: rq.scrollHeight, n: rq.childElementCount, first: rq.querySelector(":scope > .rt-req")?.getBoundingClientRect().top - b.top });
    requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
};
const stop = () => { const r = window.__rec; window.__rec = null; return r; };

// a row moving down on the screen, by itself or while the wheel scrolls the
// list down, is a jump against the reader
const jumps = (rec) => {
  const out = [];
  for (let i = 1; i < rec.length; i++) {
    const a = rec[i - 1], b = rec[i];
    if (b.fresh || a.y == null || b.y == null) continue;
    if (b.y - a.y >= 2) out.push({ t: Math.round(b.t - rec[0].t), from: Math.round(a.y), to: Math.round(b.y), list: [a.list, b.list], view: [a.view, b.view], box: [a.box, b.box], h: [a.h, b.h], n: [a.n, b.n], id: [a.id, b.id] });
  }
  return out;
};

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["zh", "en", "zh-TW", "ja", "de"];
for (const engine of engines) for (const lang of langs) for (const width of [986, 560]) {
  test(`${engine} ${lang} ${width}px: scrolling the request list while the magpies fly, the rows never jump back`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const context = await browser.newContext({ viewport: { width, height: 602 } });
    const page = await context.newPage();
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const t0 = Date.now() - 600000;
    const routes = [];
    for (let i = 1; i <= 60; i++) routes.push(done(i, t0 + i * 5000));
    const feed = feeder(routes);
    await page.route("**/*", serve(lang, feed));
    let halt = () => {};
    t.after(async () => {
      halt();
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-scroll-flying.png`) }).catch(() => {});
      }
      await browser.close();
    });
    await page.goto("http://magpie.test/?view=routing");
    await page.waitForFunction(() => document.querySelectorAll(".rt-reqs > .rt-req").length >= 30, null, { timeout: 15000 });
    // the requests coming: each agent on the stage once they have all asked
    halt = traffic(feed);
    await page.waitForFunction(() => document.querySelectorAll(".rt-srcs > *").length >= 4, null, { timeout: 8000 });
    await page.waitForTimeout(1200);
    // the list in sight, the pointer over it
    // (by the wheel over the stage: a scroll the reader didn't make is put back)
    const by = await page.evaluate(() => { const v = document.querySelector("#view-routing"), r = document.querySelector(".rt-reqs"); return Math.round(r.getBoundingClientRect().top - v.getBoundingClientRect().top - 40); });
    await page.mouse.move(width / 2, 120);
    await page.mouse.wheel(0, by);
    await page.waitForTimeout(1000);
    const box = await page.locator(".rt-reqs").boundingBox();
    await page.mouse.move(box.x + box.width / 2, box.y + Math.min(box.height / 2, 150));
    const before = feed.routes.length;
    // the reader scrolls the list down through it, a little at a time,
    // while the requests come
    await page.evaluate(record);
    for (let i = 0; i < 24; i++) { await page.mouse.wheel(0, 30); await page.waitForTimeout(110); }
    const down = await page.evaluate(stop);
    // then reads a row, the list still, as more come
    await page.evaluate(record);
    await page.waitForTimeout(2600);
    const still = await page.evaluate(stop);
    const flights = feed.routes.length - before;
    assert(flights >= 6, `requests must have come in meanwhile (${flights})`);
    const listMoved = down[down.length - 1].list - down[0].list;
    assert(listMoved >= 300, `the wheel must have scrolled the list down (${listMoved}px, the list at ${JSON.stringify(box)}, the page at ${down[0].view})`);
    const a = jumps(down), b = jumps(still);
    assert.deepEqual(a, [], `scrolling the list down while requests came, a row jumped back down ${a.length} times`);
    assert.deepEqual(b, [], `the list still while requests came, the row read moved ${b.length} times`);
    // the page itself never moved under the list's wheel
    const views = new Set([...down, ...still].map((r) => r.view));
    assert.equal(views.size, 1, `the page moved while the list was scrolled: ${[...views]}`);
    // back at the list's top, the newest request shows first as it comes
    for (let i = 0; i < 30 && await page.evaluate(() => document.querySelector(".rt-reqs").scrollTop) > 0; i++) {
      const at = await page.locator(".rt-reqs").boundingBox();
      await page.mouse.move(at.x + at.width / 2, at.y + Math.min(at.height / 2, 100));
      await page.mouse.wheel(0, -400);
      await page.waitForTimeout(100);
    }
    assert.equal(await page.evaluate(() => document.querySelector(".rt-reqs").scrollTop), 0, "the wheel must bring the list back to its top");
    await page.evaluate(record);
    await page.waitForTimeout(1500);
    const atTop = Math.max(...(await page.evaluate(stop)).map((r) => r.list));
    assert.equal(atTop, 0, "a list at its top must stay at its top as requests come");
    assert.deepEqual(errors, []);
  });
}

// The tray panel's Routing tab is drawn again on each request: scrolled
// down, it stays where the reader left it.
for (const engine of engines) for (const lang of langs) {
  test(`${engine} ${lang}: the tray panel's Routing tab keeps its scroll while the magpies fly`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const context = await browser.newContext({ viewport: { width: 440, height: 360 } });
    const page = await context.newPage();
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const routes = [];
    for (let i = 1; i <= 8; i++) routes.push(done(i, Date.now() - 60000 + i * 5000));
    const feed = feeder(routes);
    await page.route("**/*", serve(lang, feed));
    let halt = () => {};
    t.after(async () => { halt(); await browser.close(); });
    await page.goto("http://magpie.test/?mode=panel");
    await page.locator('[data-ptab="routing"]').click();
    await page.locator(".pr-list .pr-row, .pr-list > *").first().waitFor();
    await page.waitForTimeout(800);
    const v = page.locator("#view-agents");
    const room = await v.evaluate((e) => e.scrollHeight - e.clientHeight);
    const box = await v.boundingBox();
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
    await page.mouse.wheel(0, Math.min(room, 120));
    await page.waitForTimeout(400);
    const at = await v.evaluate((e) => e.scrollTop);
    halt = traffic(feed);
    await page.evaluate(() => { window.__tops = []; const e = document.querySelector("#view-agents"); const f = () => { if (!window.__tops) return; window.__tops.push(e.scrollTop); requestAnimationFrame(f); }; requestAnimationFrame(f); });
    await page.waitForTimeout(2600);
    const tops = await page.evaluate(() => { const r = window.__tops; window.__tops = null; return r; });
    assert(feed.routes.length - 8 >= 3, "requests must have come in meanwhile");
    assert.deepEqual([...new Set(tops)], [at], `the panel's scroll moved while requests came (from ${at}, room ${room})`);
    assert.deepEqual(errors, []);
  });
}
