// Run with Node's test runner and Playwright on the module path; see README.md.
// When a new request puts the accounts in another order, the rows slide to
// their new places and the wires to them follow (rebuild's FLIP). Each
// frame of the slide read every row and card again with
// getBoundingClientRect, after the frame's flights had already moved, so
// the page was laid out twice a frame (justforlxz on X: "路由页面好像非常
// 吃性能"). The rows' animations say how far each has come, so the frames
// of a slide read no box: counted here, frame by frame, while every wire
// still ends at its row's middle in each of them. MAGPIE_ROUTING_ASSETS
// runs it on older assets; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ROUTING_ASSETS || path.join(__dirname, "../assets"));

const ago = (s) => new Date(Date.now() - s * 1e3).toISOString();
const SEATS = ["a", "b", "c", "d", "e", "f"].map((k, i) => ({ id: `p${i}#${k}`, provider: `p${i}`, name: `Provider ${i}`, who: `key-${k}`, kind: "key", model: "glm-5.1" }));
const route = (id, order) => ({
  id, seq: id, time: ago(0), agent: "codex", model: "glm-5.1", provider: order[0].provider, done: false, order,
  tries: [{ id: order[0].id, model: order[0].model, start: ago(0), done: false }],
});

function serve(live) {
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"en",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "", fields: [] }], profiles: [], settings: { lang: "en", theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) {
        if (live.queued.length) return json(live.queued.shift());
        live.pending.push(request);
        return;
      }
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route(1, SEATS)] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await request.fulfill({ body: await fs.readFile(file), contentType });
  };
}

function send(live, routes) {
  const d = { mine: true, now: new Date().toISOString(), seq: ++live.seq, totals: { requests: live.seq }, routes };
  const r = live.pending.shift();
  if (r) r.fulfill({ json: d }); else live.queued.push(d);
}

// counts the page's own box reads in each animation frame, and after each
// frame's callbacks looks at where every sliding row is and where its wire
// ends (that look is the test's, and not counted). Where a row is in the
// frame is its slide's own: its place in the layout (its box less its
// transform, both read in the look) plus what its slide has left, the
// transition's first keyframe times (1 - progress). Its box alone is
// checked in Chromium only: WebKit moves a sliding row's box and
// transform on within a frame while the animation's time stays at the
// frame's, so a look 5ms into a frame read the row ~10px on from where
// its animation's time puts it (#9291)
function watch() {
  // a row's own slide: a transition of its transform, or an animation of it
  const moves = window.__moves = (a) => a.transitionProperty === "transform" || (!a.animationName && !a.transitionProperty && a.effect?.getKeyframes?.().some((k) => k.transform));
  const w = window.__w = { on: false, frames: new Map(), mine: false };
  const gbcr = Element.prototype.getBoundingClientRect;
  let ts = -1, left = 0;
  Element.prototype.getBoundingClientRect = function () {
    if (w.on && !w.mine && ts >= 0) w.frames.get(ts).reads++;
    return gbcr.call(this);
  };
  const raf = window.requestAnimationFrame.bind(window);
  window.requestAnimationFrame = (cb) => raf((t) => {
    if (w.on && !w.frames.has(t)) w.frames.set(t, { reads: 0, sliding: 0, off: 0, box: 0 });
    ts = t; left++;
    try { cb(t); } finally {
      left--;
      if (w.on) {
        // the last look of a frame stands: an earlier callback ran before the wires were drawn
        w.mine = true;
        const f = w.frames.get(t), stage = document.querySelector("#view-routing .rt-stage").getBoundingClientRect();
        let sliding = 0, off = 0, box = 0;
        for (const li of document.querySelectorAll(".rt-accts li")) {
          const a = li.getAnimations().find((x) => x.playState === "running" && x.currentTime > 0 && moves(x));
          if (!a) continue;
          const wire = [...document.querySelectorAll("#view-routing .rt-wires path[d]")].find((p) => p.__row === li);
          sliding++;
          if (!wire) continue;
          const n = wire.getAttribute("d").match(/-?[\d.]+(?:e-?\d+)?/g).map(Number), x = li.getBoundingClientRect();
          const mid = (x.top + x.bottom) / 2 - stage.top, moved = new DOMMatrix(getComputedStyle(li).transform).m42;
          const from = String(a.effect.getKeyframes()[0].transform).match(/-?[\d.]+(?:e-?\d+)?/g)?.map(Number).pop() || 0;
          off = Math.max(off, Math.abs(n[n.length - 1] - (mid - moved + from * (1 - a.effect.getComputedTiming().progress))));
          box = Math.max(box, Math.abs(n[n.length - 1] - mid));
        }
        f.sliding = sliding; f.off = off; f.box = box;
        w.mine = false;
      }
      if (!left) ts = -1;
    }
  });
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: rows sliding to a new order are not read again each frame, and their wires follow them`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await browser.newPage({ viewport: { width: 1100, height: 900 } });
    page.setDefaultTimeout(10000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (error) => errors.push(error.message));
    const live = { pending: [], queued: [], seq: 1 };
    await page.addInitScript(watch);
    await page.route("**/*", serve(live));
    await page.goto("http://magpie.test/?view=routing");
    await page.waitForFunction(() => document.querySelectorAll(".rt-accts li .who").length === 6);
    // the wire each row's is the one whose end is at its middle now, with nothing moving
    await page.waitForFunction(() => document.querySelectorAll("#view-routing .rt-wires path[d]").length >= 7 && ![...document.querySelectorAll(".rt-accts > li")].some((li) => li.getAnimations().some(window.__moves)));
    const wired = await page.waitForFunction(() => {
      const stage = document.querySelector("#view-routing .rt-stage").getBoundingClientRect();
      const paths = [...document.querySelectorAll("#view-routing .rt-wires path[d]")];
      const end = (p) => p.getAttribute("d").match(/-?[\d.]+(?:e-?\d+)?/g).map(Number).slice(-2);
      const found = [...document.querySelectorAll(".rt-accts li")].map((li) => {
        const x = li.getBoundingClientRect(), cy = (x.top + x.bottom) / 2 - stage.top, l = x.left - stage.left;
        return [li, paths.find((p) => { const [ex, ey] = end(p); return Math.abs(ey - cy) < 1 && Math.abs(ex - l) < 1; })];
      });
      if (found.some(([, p]) => !p)) return false;
      for (const [li, p] of found) p.__row = li;
      return found.length;
    }, null, { polling: 100 }).then((h) => h.jsonValue());
    assert.equal(wired, 6, "each row's wire is found");

    // a new request has the first three as its fallbacks, after the
    // rest: every row slides, three up and three down
    await page.evaluate(() => { window.__w.on = true; });
    send(live, [route(1, SEATS), route(2, SEATS.map((s, i) => i < 3 ? { ...s, fallback: true } : s))]);
    await page.waitForFunction(() => document.querySelector(".rt-accts li .who")?.textContent === "key-d");
    await page.waitForFunction(() => { const f = [...window.__w.frames.values()]; return f.some((x) => x.sliding) && !f[f.length - 1].sliding; }, null, { polling: 100 });
    await page.waitForTimeout(200);
    const frames = await page.evaluate(() => { window.__w.on = false; return [...window.__w.frames.values()]; });
    const sliding = frames.filter((f) => f.sliding);
    const reading = sliding.filter((f) => f.reads);
    const off = Math.max(...sliding.map((f) => f.off)), box = Math.max(...sliding.map((f) => f.box));
    console.log(`${engine}:`, JSON.stringify({ frames: frames.length, sliding: sliding.length, readingFrames: reading.length, reads: reading.map((f) => f.reads), off: +off.toFixed(2), box: +box.toFixed(2) }));
    assert.ok(sliding.length >= 8, `the rows slide over frames (${sliding.length})`);
    // the first frame may lay out what the new request changed; the rest move by the animations alone
    assert.ok(reading.length <= 2, `${reading.length} of ${sliding.length} frames of the slide read boxes`);
    // a row drawn where it was going, or where it set off, would be its
    // whole slide off
    assert.ok(off <= 4, `each wire ends at its row's middle in every frame (${off.toFixed(2)}px off at most)`);
    // and at the row's box as Chromium reads it in the frame; WebKit's
    // box has moved on by then (above)
    if (engine === "chromium") assert.ok(box <= 4, `each wire ends at its row's box in every frame (${box.toFixed(2)}px off at most)`);
    assert.deepEqual(errors, []);
  });
}
