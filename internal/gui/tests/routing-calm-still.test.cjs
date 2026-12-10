// Run with Node's test runner and Playwright on the module path; see README.md.
// With motion reduced, the Routing page stands still while a request is in
// flight, and so does its work (氘氚 on Discord: animations turned off, the
// Routing page with WorkBuddy AI sending through magpie still moved and
// kept the CPU busy). Settings' Reduce motion says animations stand still
// so magpie keeps the computer less busy; the system's reduced motion is
// held the same. A request in flight still shows as it stands: its wire
// dashed in its agent's colour and its dot held at the account answering,
// at full opacity. While it answers and nothing new comes, no animation
// runs, nothing on the stage is restyled, and no timer or frame of
// magpie's comes more than once a second (the countdowns). The
// 15-a-second timer that faded the wires and the held dot in a loop did,
// and so did a frame asked for every vsync while a caption waited its
// turn, and the loading bird's look for skeletons 4 times a second.
//
// With motion on, the same request's dashes move (the timer runs), and
// once another page is shown the Routing page's timers and frames stop.
// MAGPIE_ASSETS points the page at an older asset tree, to watch this go
// red there; BROWSER narrows a run to one engine (msedge: Edge, as
// WebView2 is the Windows app's).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = new Date();
const ago = (s) => new Date(now.getTime() - s * 1e3).toISOString();
const M = "glm-5.1";
// the reporter's: WorkBuddy AI → magpie → a model, two accounts
const order = [1, 2].map((i) => ({ id: `workbuddy-ai#a${i}`, provider: "workbuddy-ai", name: "WorkBuddy AI", who: `user${i}@example.com`, kind: "account", model: M }));
const route = (id, tries) => ({ id, seq: id, time: ago(60 - id), agent: "workbuddy-ai", model: M, provider: "workbuddy-ai", done: tries.every((x) => x.done),
  status: 200, ms: 900, tokens: 1200, order, tries });
const at = (n, done) => ({ id: `workbuddy-ai#a${n}`, model: M, start: ago(5), done, ...(done ? { status: 200, ms: 900 } : {}) });

function serve(settingsCalm, live) {
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"en",theme:"light",web:true,reduceMotion:${settingsCalm}};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "workbuddy-ai", name: "WorkBuddy AI", path: "/test/models.json", fields: [] }], profiles: [], settings: { lang: "en", theme: "light", reduceMotion: settingsCalm } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) {
        if (live.queued.length) return json(live.queued.shift());
        live.pending.push(request);
        return;
      }
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route(1, [at(1, true)])] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3425" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await request.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// counts each timer's and frame's callbacks by the line of magpie's script
// that asked for it, while window.__count is on
function counting() {
  const by = window.__by = {};
  const site = () => (new Error().stack || "").split("\n").slice(2).find((l) => l.includes("magpie.test/"));
  const wrap = (k) => {
    const orig = window[k].bind(window);
    window[k] = (fn, ...rest) => {
      const at = typeof fn === "function" && site();
      if (!at) return orig(fn, ...rest);
      const key = `${k} ${at.replace(/^.*magpie\.test\//, "").replace(/\)$/, "")}`;
      return orig((...a) => { if (window.__count) by[key] = (by[key] || 0) + 1; return fn(...a); }, ...rest);
    };
  };
  for (const k of ["requestAnimationFrame", "setInterval", "setTimeout"]) wrap(k);
}

// what the page does over ms: magpie's callbacks by where they
// were asked for, the stage's restyles, and the animations running
async function watch(page, ms) {
  return page.evaluate((ms) => new Promise((res) => {
    for (const k of Object.keys(window.__by)) delete window.__by[k];
    let styled = 0;
    const o = new MutationObserver((recs) => { styled += recs.length; });
    for (const e of document.querySelectorAll(".rt-flows, .rt-sky")) o.observe(e, { attributes: true, attributeFilter: ["style", "opacity"], subtree: true });
    const running = new Set();
    const look = () => { for (const a of document.getAnimations()) if (a.playState === "running") running.add(a.animationName || a.effect?.target?.getAttribute?.("class") || "animation"); };
    window.__count = true;
    look();
    const every = setInterval(look, 100);
    setTimeout(() => {
      window.__count = false;
      clearInterval(every);
      o.disconnect();
      res({ by: { ...window.__by }, styled, running: [...running] });
    }, ms);
  }), ms);
}

async function inFlight(t, engine, calm) {
  // BROWSER=msedge is Edge, the engine of WebView2 (the Windows app)
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: engine === "msedge" ? "msedge" : "chromium" }));
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width: 1100, height: 900 }, reducedMotion: calm === "system" ? "reduce" : "no-preference" });
  page.setDefaultTimeout(10000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await page.addInitScript(counting);
  const live = { pending: [], queued: [], seq: 1 };
  await page.route("**/*", serve(calm === "settings", live));
  const send = (...routes) => {
    const d = { mine: true, now: new Date().toISOString(), seq: ++live.seq, totals: { requests: live.seq }, routes };
    const r = live.pending.shift();
    if (r) r.fulfill({ json: d }); else live.queued.push(d);
  };
  await page.goto("http://magpie.test/?view=routing");
  await page.waitForFunction(() => document.querySelector(".rt-accts li.on em")?.textContent.trim());
  // one request on its way, answering at the first account; then nothing
  // new comes (the long poll is held)
  send(route(2, [at(1, false)]));
  await page.waitForFunction(() => document.querySelector(".rt-sky .pkt.held") && document.querySelector(".rt-flows path[d]"));
  // the magpie that brought it has let go and gone
  await page.waitForFunction(() => !document.querySelector(".rt-sky .rt-flier"));
  return { page, errors, send };
}

const over = (by, n) => Object.entries(by).filter(([, v]) => v > n);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const calm of ["settings", "system"]) {
    test(`${engine} ${calm} reduced motion: a request in flight stands still, and so does the page's work`, async (t) => {
      const { page, errors, send } = await inFlight(t, engine, calm);
      assert.equal(await page.evaluate(() => calm()), true, "motion is reduced");
      // it still shows as in flight: dashed in its agent's colour, the dot
      // held at the account, whole
      const shows = await page.evaluate(() => {
        const w = getComputedStyle(document.querySelector(".rt-flows path[d]"));
        const dot = document.querySelector(".rt-sky .pkt.held");
        return { dash: w.strokeDasharray, layer: getComputedStyle(document.querySelector(".rt-flows")).opacity, held: getComputedStyle(dot.closest("g")).opacity, seen: dot.getAttribute("visibility") !== "hidden" };
      });
      assert.notEqual(shows.dash, "none", "the wire in flight is dashed");
      assert.equal(shows.seen, true, "the held dot is seen");
      const seen = await watch(page, 2200);
      assert.deepEqual(seen.running, [], "animations ran with motion reduced");
      assert.equal(seen.styled, 0, `the stage was restyled ${seen.styled} times with nothing new`);
      assert.deepEqual(over(seen.by, 3), [], `the page woke more than once a second: ${JSON.stringify(seen.by)}`);
      assert.equal(await page.evaluate(() => getComputedStyle(document.querySelector(".rt-flows")).opacity), "1", "the wires are whole");
      assert.equal(await page.evaluate(() => getComputedStyle(document.querySelector(".rt-sky .pkt.held").closest("g")).opacity), "1", "the held dot is whole");
      assert.equal(shows.layer, "1");
      assert.equal(shows.held, "1");
      // answered: it is over, and nothing is left in flight
      send(route(2, [at(1, true)]));
      await page.waitForFunction(() => !document.querySelector(".rt-flows path"));
      await page.waitForFunction(() => !document.querySelector(".rt-sky .pkt.held"));
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine} motion on: a request in flight moves, and the page stops once another is shown`, async (t) => {
    const { page, errors } = await inFlight(t, engine, "none");
    assert.equal(await page.evaluate(() => calm()), false, "motion is not reduced");
    const seen = await watch(page, 1500);
    // the dashes move and the held dot fades, from one timer
    assert(over(seen.by, 10).length >= 1, `nothing moved with motion on: ${JSON.stringify(seen.by)}`);
    assert(seen.styled > 10, `the stage was restyled only ${seen.styled} times`);
    await page.locator('#nav button[data-view="agents"]').click();
    await page.waitForFunction(() => document.querySelector("#view-routing").hidden);
    await page.waitForTimeout(300); // a tick already on its way
    const hidden = await watch(page, 1500);
    assert.deepEqual(Object.keys(hidden.by).filter((k) => k.includes("plugins/routing/")), [], "the Routing page still woke while hidden");
    assert.equal(hidden.styled, 0, "the hidden stage was restyled");
    assert.deepEqual(errors, []);
  });
}
