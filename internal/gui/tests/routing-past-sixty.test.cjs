// Run with Node's test runner and Playwright on the module path; see README.md.
// Routing with more than 60 requests in flight (9Unscientific on X:
// "并发上来卡的要命"). The page keeps the 60 newest; while a reply
// streams the gateway sends its request again with each write, so the
// oldest under way came back in every answer as new, were let go of at
// once, and were played: play threw on a request already gone, thousands
// of times a minute. Chromium and WebKit; no backend, the API is faked.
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

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: more than 60 under way, the ones let go of aren't played`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const context = await browser.newContext({ viewport: { width: 1280, height: 900 } });
    const page = await context.newPage();
    page.setDefaultTimeout(8000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const feed = { q: [], closed: false };
    const live = Array.from({ length: 80 }, (_, i) => 1 + i);
    let seq = 80, bytes = 2048;
    await page.route("**/*", serve("en", feed, live.map((id) => req(id, id, bytes))));
    t.after(async () => { feed.closed = true; await browser.close(); });
    await page.goto("http://magpie.test/?view=routing");
    await page.locator(".rt-req").first().waitFor();
    await page.waitForTimeout(1000);
    for (let i = 0; i < 8; i++) {
      bytes += 40;
      feed.q.push(live.map((id) => req(id, ++seq, bytes)));
      await page.waitForTimeout(250);
    }
    await page.waitForTimeout(500);
    assert.deepEqual(errors, []);
    assert.equal(await page.locator(".rt-req").count() > 0, true);
  });
}
