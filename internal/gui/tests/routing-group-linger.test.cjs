// Run with Node's test runner and Playwright on the module path; see README.md.
// A routing group in use stays on the Routing stage across the short gap
// between its requests (chen on Discord, v0.1.5916): one agent on two
// groups at once, its main model and "DeepSeek v4.1 Flash", had the Flash
// group leave the stage the moment its reply ended, its request no longer
// playing nor the agent's newest, and come back a second later with the
// next one, dozens of times in half an hour. The stage kept each agent's
// newest request alone once a reply was done; it keeps each agent's newest
// on each route now, for LINGER after it ends. Here Flash's reply ends
// while Main's is still going, and Flash's next request goes out 1.2s
// later: every frame in between still has both headings and both rows,
// each at the same place (no jump), and nothing spills at 420px. Every
// language, both engines; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const iso = (s = 0) => new Date(Date.now() - s * 1e3).toISOString();
const pro = { id: "deepseek", provider: "deepseek", name: "DeepSeek", kind: "provider", model: "deepseek-v4.1-pro", routing: "" };
const flash = { id: "deepseek", provider: "deepseek", name: "DeepSeek", kind: "provider", model: "deepseek-v4.1-flash", routing: "" };
const main = { id: "main", ref: "group/main", name: "Main", routing: "order", members: ["deepseek/deepseek-v4.1-pro"] };
const quick = { id: "flash", ref: "group/flash", name: "DeepSeek v4.1 Flash", routing: "order", members: ["deepseek/deepseek-v4.1-flash"] };
// one Claude Code, sending to both groups
const live = (id, group, w) => ({ id, seq: id, time: iso(1), agent: "claude", model: group.ref, provider: "deepseek", order: [w], group,
  tries: [{ id: w.id, model: w.model, start: iso(1), done: false }], done: false });
const done = (r, seq) => ({ ...r, seq, time: iso(3), ms: 2000, done: true, status: 200, tokens: { in: 900, out: 120 },
  tries: [{ ...r.tries[0], done: true, status: 200 }] });

function serve(lang, feed) {
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", path: "/test/claude.json", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) {
        if (feed.queued.length) return json(feed.queued.shift());
        feed.pending.push(request);
        return;
      }
      return json({ mine: true, now: iso(), seq: 2, totals: { requests: 2, rerouted: 0, errors: 0 }, routes: feed.first });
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

// what the stage lists, top to bottom, and where each stands: a heading
// ("§" its group) or a row (its model), with its top
const stage = () => [...document.querySelectorAll(".rt-accts > li")].map((li) => (li.classList.contains("rt-sub")
  ? "§" + li.querySelector("code").textContent
  : li.querySelector("code.mdl")?.textContent) + "@" + Math.round(li.getBoundingClientRect().top));

const spills = (page, sel) => page.locator(sel).evaluateAll((els) => els.filter((e) => e.scrollWidth > e.clientWidth + 1 || e.getBoundingClientRect().right > document.documentElement.clientWidth)
  .map((e) => e.className + ": " + e.textContent.trim().slice(0, 60)));

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];
for (const engine of engines) {
  for (const lang of langs) {
    for (const width of widths) {
      test(`${engine} ${lang} ${width}px: a group in use stays on the stage between its requests`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await browser.newPage({ viewport: { width, height: 1200 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(6000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        // Flash's request first, then Main's: Main's is the agent's newest
        const f1 = live(1, quick, flash), m2 = live(2, main, pro);
        const feed = { pending: [], queued: [], seq: 2, first: [f1] };
        await page.route("**/*", serve(lang, feed));
        const send = (...routes) => {
          const d = { mine: true, now: iso(), seq: ++feed.seq, totals: { requests: feed.seq }, routes };
          const r = feed.pending.shift();
          if (r) r.fulfill({ json: d }); else feed.queued.push(d);
        };
        await page.goto("http://magpie.test/?view=routing");
        await page.locator(".rt-accts > li[title]").first().waitFor();
        await new Promise((r) => setTimeout(r, 300));
        // Main's request goes out while Flash's is still answering
        send(f1, m2);
        await page.waitForFunction(() => document.querySelectorAll(".rt-accts > li.rt-sub").length === 2);
        // the long-poll is waiting, so what is sent next lands at once
        await new Promise((r) => setTimeout(r, 300));
        const before = await page.evaluate(stage);
        assert.deepEqual(before.map((s) => s.replace(/@-?\d+$/, "")), ["§group/flash", "deepseek-v4.1-flash", "§group/main", "deepseek-v4.1-pro"]);

        // every frame from Flash's reply ending until its next request,
        // 1.2s later, as agents send the next request of a turn
        await page.evaluate((stageSrc) => {
          const f = eval(stageSrc);
          window.__frames = [];
          const tick = () => { window.__frames.push(f().join("|")); window.__raf = requestAnimationFrame(tick); };
          tick();
        }, `(${stage})`);
        send(done(f1, feed.seq + 1), m2);
        await new Promise((r) => setTimeout(r, 1200));
        send(live(3, quick, flash), m2);
        await new Promise((r) => setTimeout(r, 500));
        const frames = await page.evaluate(() => { cancelAnimationFrame(window.__raf); return window.__frames; });
        assert.ok(frames.length > 10, `only ${frames.length} frames seen`);
        const want = before.join("|");
        const off = [...new Set(frames.filter((f) => f !== want))];
        assert.deepEqual(off, [], "the stage changed between Flash's requests");
        assert.equal((await page.evaluate(stage)).join("|"), want);

        assert.deepEqual(await spills(page, ".rt-accts > li"), []);
        assert.deepEqual(errors, []);
      });
    }
  }
}
