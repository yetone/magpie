// Run with Node's test runner and Playwright on the module path; see README.md.
// Reported on X by @shittosurunano (12-02): on the Routing page, with two
// agents sending at once to a provider with one key, glowing dots floated
// where no wire is, one over the stage and one down by the request's
// numbers. A dot that waits (at magpie for the next try, or at the seat
// that answers) stays on its wire as the stage is laid out again: another
// agent coming onto it, the window narrowed.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const iso = (ms) => new Date(ms).toISOString();
const M = "deepseek-v4.1-flash";
const key = { id: "ocg#k1", provider: "ocg", name: "OCG", who: "sk-o…c001", kind: "key", model: M };

// the scene: Claude Code's request was turned away 429 and waits at magpie
// to be tried again in 56s; Hermes's is with the one key now; OpenCode's
// waits at magpie for routing to pick
function scene() {
  const t0 = Date.now() - 4000;
  return [
    { id: 1, seq: 1, time: iso(t0), agent: "claude-code", model: "ocg/" + M, provider: "ocg", order: [key], done: false,
      tries: [{ id: key.id, model: M, start: iso(t0), done: true, status: 429, fail: "rate", again: 56000, error: "Rate limit exceeded. Please try again later." }] },
    { id: 2, seq: 2, time: iso(t0 + 500), agent: "hermes", model: "ocg/" + M, provider: "ocg", order: [key], done: false,
      tries: [{ id: key.id, model: M, start: iso(t0 + 500) }] },
    { id: 3, seq: 3, time: iso(t0 + 900), agent: "opencode", model: "ocg/" + M, provider: "ocg", order: [key], done: false, tries: [] },
  ];
}
// a fourth agent's request, answered: it comes onto the stage and moves magpie
function fourth() {
  const t = Date.now() - 300;
  return { id: 4, seq: 4, time: iso(t), agent: "codex", model: "ocg/" + M, provider: "ocg", order: [key], done: true, status: 200, ms: 200, tokens: 300,
    tries: [{ id: key.id, model: M, start: iso(t), done: true, status: 200, ms: 200 }] };
}

function serve(lang, feed) {
  const state = { agents: ["claude-code", "hermes", "opencode", "codex"].map((id) => ({ id, name: id, path: "/test/" + id, fields: [] })), profiles: [], settings: { lang, theme: "dark" } };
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
      return json({ mine: true, now: new Date().toISOString(), seq: feed.seq, totals: { requests: feed.routes.length, rerouted: 0, errors: 1 }, routes: feed.routes.filter((r) => r.seq > after || !url.searchParams.get("wait")), ids: feed.routes.map((r) => r.id) });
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

// a feed of the trace the test adds to: a waiting poll is answered when a
// route comes, or after a while with nothing
function feeder(routes = scene()) {
  const f = { routes, seq: routes.length ? routes[routes.length - 1].seq : 0, waiting: [] };
  f.next = (after) => f.seq > after ? Promise.resolve() : new Promise((res) => { const w = { res }; f.waiting.push(w); setTimeout(res, 1500); });
  f.add = (r) => { f.routes.push(r); f.seq = r.seq; for (const w of f.waiting.splice(0)) w.res(); };
  return f;
}

// every dot drawn: how far it is from the nearest wire, in page pixels, and
// whether it is inside the stage at all
const offWires = () => {
  const stage = document.querySelector(".rt-stage").getBoundingClientRect();
  const wires = [...document.querySelectorAll(".rt-wires path[d]")];
  const out = [];
  for (const dot of document.querySelectorAll(".rt-sky .pkt")) {
    if (dot.getAttribute("visibility") === "hidden" || getComputedStyle(dot).visibility === "hidden") continue;
    const b = dot.getBoundingClientRect();
    if (!b.width) continue;
    const x = b.left + b.width / 2, y = b.top + b.height / 2;
    let near = Infinity;
    for (const p of wires) {
      const L = p.getTotalLength(), m = p.getScreenCTM();
      if (!L || !m) continue;
      for (let s = 0; s <= L; s += 2) {
        const q = p.getPointAtLength(s), px = m.a * q.x + m.c * q.y + m.e, py = m.b * q.x + m.d * q.y + m.f;
        near = Math.min(near, Math.hypot(px - x, py - y));
      }
    }
    out.push({ x: Math.round(x), y: Math.round(y), near: Math.round(near * 10) / 10, cls: dot.getAttribute("class"),
      inStage: x >= stage.left && x <= stage.right && y >= stage.top && y <= stage.bottom });
  }
  return out;
};

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["zh", "en", "zh-TW", "ja", "de"];
for (const engine of engines) for (const lang of langs) for (const motion of ["no-preference", "reduce"]) {
  test(`${engine} ${lang} ${motion}: two agents at once on one key, the dots stay on their wires as the stage moves`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const context = await browser.newContext({ viewport: { width: 986, height: 602 }, reducedMotion: motion });
    const page = await context.newPage();
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const feed = feeder();
    await page.route("**/*", serve(lang, feed));
    t.after(async () => {
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${motion}-dots.png`) }).catch(() => {});
      }
      await browser.close();
    });
    await page.goto("http://magpie.test/?view=routing");
    // both requests' dots come to rest: one back at magpie, one at the key
    await page.waitForFunction(() => document.querySelectorAll(".rt-sky .pkt:not([visibility])").length >= 3 && document.querySelector(".rt-sky .pkt.held"), null, { timeout: 15000 });
    await page.waitForTimeout(2500);
    const check = async (when) => {
      const ds = await page.evaluate(offWires);
      assert(ds.length >= 3, `${when}: the three requests' dots must show (${JSON.stringify(ds)})`);
      for (const d of ds) assert(d.inStage && d.near <= 9, `${when}: a dot at (${d.x}, ${d.y}) is ${d.near}px from the nearest wire${d.inStage ? "" : ", outside the stage"}: ${JSON.stringify(ds)}`);
    };
    await check("all at rest");
    // a fourth agent's request: the stage gains an agent, magpie moves down
    feed.add(fourth());
    await page.waitForFunction(() => document.querySelectorAll(".rt-srcs > *").length >= 4, null, { timeout: 8000 });
    await page.waitForTimeout(2500);
    await check("a fourth agent came");
    // the window narrowed, then back
    await page.setViewportSize({ width: 560, height: 602 });
    await page.waitForTimeout(800);
    await check("the window narrowed");
    await page.setViewportSize({ width: 986, height: 602 });
    await page.waitForTimeout(800);
    await check("the window back to 986px");
    assert.deepEqual(errors, []);
  });
}

// The tray panel's Routing tab draws the same kind of stage, smaller: a
// dot waiting at the provider that answers stayed where that provider had
// been when another agent and provider took places beside it.
const panelOff = () => {
  const stage = document.querySelector(".pr-stage").getBoundingClientRect();
  const wires = [...document.querySelectorAll(".ps-wires path[d]")];
  const out = [];
  for (const dot of document.querySelectorAll(".ps-sky .ps-dot:not(.gone)")) {
    if (dot.getAttribute("visibility") === "hidden") continue;
    const b = dot.getBoundingClientRect();
    if (!b.width) continue;
    const x = b.left + b.width / 2, y = b.top + b.height / 2;
    let near = Infinity;
    for (const p of wires) {
      const L = p.getTotalLength(), m = p.getScreenCTM();
      if (!L || !m) continue;
      for (let s = 0; s <= L; s += 1) {
        const q = p.getPointAtLength(s), px = m.a * q.x + m.c * q.y + m.e, py = m.b * q.x + m.d * q.y + m.f;
        near = Math.min(near, Math.hypot(px - x, py - y));
      }
    }
    out.push({ x: Math.round(x), y: Math.round(y), near: Math.round(near * 10) / 10, cls: dot.getAttribute("class"),
      inStage: x >= stage.left && x <= stage.right && y >= stage.top && y <= stage.bottom });
  }
  return out;
};
for (const engine of engines) for (const lang of langs) {
  test(`${engine} ${lang}: the tray panel's waiting dot stays on its wire as others take places`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const context = await browser.newContext({ viewport: { width: 440, height: 640 }, reducedMotion: "no-preference" });
    const page = await context.newPage();
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const t0 = Date.now() - 6000;
    const done = { id: 1, seq: 1, time: iso(t0), agent: "claude-code", model: "ocg/" + M, provider: "ocg", order: [key], done: true, status: 200, ms: 300,
      tries: [{ id: key.id, model: M, start: iso(t0), done: true, status: 200, ms: 300 }] };
    const feed = feeder([done]);
    await page.route("**/*", serve(lang, feed));
    t.after(async () => {
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-panel-dots.png`) }).catch(() => {});
      }
      await browser.close();
    });
    await page.goto("http://magpie.test/?mode=panel");
    await page.locator('[data-ptab="routing"]').click();
    await page.locator(".pr-stage .ps-dst").first().waitFor();
    // Claude Code's next request is with OCG's one key: its dot waits there
    feed.add({ ...done, id: 2, seq: 2, time: iso(Date.now()), done: false, status: 0, tries: [{ id: key.id, model: M, start: iso(Date.now()) }] });
    await page.locator(".ps-dot.wait").waitFor({ state: "attached" });
    await page.waitForTimeout(300);
    const check = async (when) => {
      const ds = await page.evaluate(panelOff);
      assert(ds.some((d) => d.cls.includes("wait")), `${when}: the waiting dot must show (${JSON.stringify(ds)})`);
      for (const d of ds) assert(d.inStage && d.near <= 5, `${when}: a dot at (${d.x}, ${d.y}) is ${d.near}px from the nearest wire: ${JSON.stringify(ds)}`);
    };
    await check("waiting at OCG");
    // Hermes sends to another provider: an agent and a provider take places
    const other = { id: "relay#k", provider: "relay", name: "Relay", who: "sk-r…0001", kind: "key", model: M };
    feed.add({ id: 3, seq: 3, time: iso(Date.now()), agent: "hermes", model: "relay/" + M, provider: "relay", order: [other], done: false, status: 0,
      tries: [{ id: other.id, model: M, start: iso(Date.now()) }] });
    await page.waitForFunction(() => document.querySelectorAll(".pr-stage .ps-dst").length >= 2 && document.querySelectorAll(".ps-dot.wait").length >= 2, null, { timeout: 8000 });
    await page.waitForTimeout(300);
    await check("another agent and provider came");
    assert.deepEqual(errors, []);
  });
}
