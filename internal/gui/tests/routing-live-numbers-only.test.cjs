// Run with Node's test runner and Playwright on the module path; see README.md.
// Routing, with many requests in flight, draws only what changed
// (9Unscientific on X: "并发上来卡的要命，关动效卡 不关动效也卡"). While a
// reply streams, the gateway sends its request again with each write (its
// bytes, ≈ tokens, when it last wrote), so with requests under way every
// trace answer holds every one of them, about four times a second. The
// page drew itself whole for each: the request list measured and laid
// out again, the activity, the stage, all for numbers that moved. Here
// eight replies stream and only their numbers change: those numbers are
// painted where they show, the row's and the account's, and nothing else
// in the page changes. Then one more request comes, and the page is drawn
// for it as before.
// Chromium and WebKit, English, Chinese and German, motion reduced (so
// the stage's motion is not counted); no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const iso = (ms) => new Date(ms).toISOString();
const acct = (n) => ({ id: `acct-${n}`, provider: `prov${n}`, name: `Provider ${n}`, who: `user${n}@example.com`, kind: "account", model: `model-${n}`, known: true, plan: "Pro" });
const agentsOf = ["codex", "claude", "opencode"];
const t0 = Date.now() - 20000;

// a request answered, or under way with what its reply has had so far
function req(id, seq, bytes) {
  const live = bytes != null, order = [acct(id % 4), acct((id + 1) % 4)];
  return {
    id, seq, time: iso(t0 + id * 10), agent: agentsOf[id % agentsOf.length], model: order[0].model, provider: order[0].provider, order,
    tries: [{ id: order[0].id, model: order[0].model, start: iso(t0 + id * 10), done: !live, ...(live ? {} : { status: 200, ms: 300 }) }],
    done: !live, ...(live ? { bytes, contentAt: Date.now() - 1000, estTok: Math.round(bytes / 4) } : { status: 200, ms: 400, out: 900 }),
  };
}

function serve(lang, feed, first) {
  const state = { agents: agentsOf.map((id) => ({ id, name: id[0].toUpperCase() + id.slice(1), path: `/test/${id}`, fields: [] })), profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      const trace = (routes) => json({ mine: true, now: new Date().toISOString(), seq: Math.max(Number(url.searchParams.get("after")) || 0, ...routes.map((r) => r.seq)), totals: { requests: 100, rerouted: 0, errors: 0 }, routes });
      if (!url.searchParams.get("wait")) return trace(first);
      while (!feed.q.length && !feed.closed) await new Promise((r) => setTimeout(r, 20));
      return trace(feed.q.length ? feed.q.shift() : []).catch(() => {});
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// how often the page reads where its list is scrolled: each time the list
// is laid out again (placeRows), and nowhere else while nothing scrolls
const init = () => {
  const d = Object.getOwnPropertyDescriptor(Element.prototype, "scrollTop");
  window.__scrollReads = 0;
  Object.defineProperty(Element.prototype, "scrollTop", { ...d, get() { window.__scrollReads++; return d.get.call(this); } });
};
// what changes in the page, apart from the live numbers and the stage
// (its wires, dots and magpies, and the accounts' words: the stage is
// drawn again for the numbers it shows, as by the second's tick)
const watch = () => {
  const w = window.__w = { other: [], recv: 0, reads: window.__scrollReads };
  const motion = (n) => n.closest?.(".rt-stage, .rt-cap");
  new MutationObserver((ms) => {
    for (const m of ms) {
      const n = m.target.nodeType === 1 ? m.target : m.target.parentElement;
      if (!n || motion(n)) continue;
      if (n.closest(".rt-metric.recv, .rt-accts li em")) { w.recv++; continue; }
      w.other.push(`${m.type}:${m.attributeName || ""} ${n.tagName.toLowerCase()}.${[...n.classList].join(".")}`);
    }
  }).observe(document.body, { subtree: true, childList: true, attributes: true, characterData: true });
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "de"]) {
    test(`${engine} ${lang}: replies streaming paint their numbers, not the page`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const context = await browser.newContext({ viewport: { width: 1280, height: 900 }, reducedMotion: "reduce" });
      await context.addInitScript(init);
      const page = await context.newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const feed = { q: [], closed: false };
      const live = Array.from({ length: 8 }, (_, i) => 31 + i);
      let seq = 40, bytes = 2048;
      const first = [...Array.from({ length: 30 }, (_, i) => req(1 + i, 1 + i)), ...live.map((id) => req(id, id, bytes))];
      await page.route("**/*", serve(lang, feed, first));
      t.after(async () => { feed.closed = true; await browser.close(); });
      await page.goto("http://magpie.test/?view=routing");
      await page.locator(".rt-req").first().waitFor();
      await page.waitForFunction(() => document.querySelectorAll(".rt-req .rt-metric.recv").length > 0);
      await page.waitForTimeout(1500); // what the first answer started settles
      await page.evaluate(watch);

      // the gateway's answers while they stream: all eight again, each
      // with a little more of its reply, four times a second for 3s
      const recv = () => page.evaluate(() => [...document.querySelectorAll(".rt-req .rt-metric.recv .v")].map((v) => v.textContent).join("|"));
      const was = await recv();
      for (let i = 0; i < 12; i++) {
        bytes += 40; // 2.0 KiB to 2.5 KiB: the same width
        feed.q.push(live.map((id) => req(id, ++seq, bytes)));
        await page.waitForTimeout(250);
      }
      await page.waitForTimeout(400);
      const w = await page.evaluate(() => ({ ...window.__w, reads: window.__scrollReads - window.__w.reads }));
      const now = await recv();
      t.diagnostic(`${w.recv} number changes, ${w.reads} scroll reads; other changes: ${w.other.length} ${JSON.stringify([...new Set(w.other)].slice(0, 12))}`);
      assert.notEqual(now, was, "the rows' numbers moved");
      assert.match(now, /2[.,]5/, `the rows show the last bytes sent: ${now}`);
      assert(w.recv > 0, "the numbers were painted");
      // the list isn't laid out again for them: the second's tick reads
      // where it is scrolled once (4 in these 3.4s), each answer did too
      // before (16), and the list's tools were set again (84 changes)
      assert(w.reads <= 6, `the list was laid out again: ${w.reads} scroll reads while only numbers moved`);
      assert.deepEqual(w.other, [], "changed while only numbers moved");

      // one more request: the page is drawn for it
      feed.q.push([req(60, ++seq, 100)]);
      await page.waitForFunction((n) => window.__w.other.length > n, w.other.length);
      assert.deepEqual(errors, []);
    });
  }
}
