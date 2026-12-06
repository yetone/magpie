// Run with Node's test runner and Playwright on the module path; see README.md.
// What a routed request saved floats up on the Routing stage (the owner,
// 12-04: 一旦我们检测到这个路由行为导致省钱了，就会有一个金钱飘出来…告诉用户这一次
// 路由省了多少钱). A route of a routing group whose calls cost less than
// they would have on the group's priciest member (the trace's `alone`)
// has a coin and "Saved $…" rise from its agent as the answer comes home,
// gone in under two seconds. A route that saved nothing, or isn't priced
// whole, has none; with motion reduced the coin fades where it is.
// English, Chinese (simplified and traditional), Japanese and German, in
// Chromium and WebKit; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = new Date();
// a request's time is when it is sent: the stage plays only a fresh one
const ago = (s) => new Date(Date.now() - s * 1e3).toISOString();
const M = "m-cheap";
const order = [{ id: "cheap#c1", provider: "cheap", name: "Cheap", who: "cheap-1", kind: "key", model: M }];
const group = { id: "mix", name: "Mix", routing: "", members: ["cheap/" + M, "dear/m-dear"] };
// seq: the gateway's count when the request came, past every answer before
const route = (id, done, money = {}) => ({ id, seq: id * 10, time: ago(1), agent: "zcode", model: "group/mix", provider: "cheap", done,
  status: done ? 200 : 0, ms: done ? 900 : 0, tokens: 1200, group, order,
  tries: [{ id: "cheap#c1", model: M, start: ago(1), done, ...(done ? { status: 200, ms: 900 } : {}) }], ...(done ? money : {}) });

function serve(lang, live) {
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "zcode", name: "ZCode", path: "/test/config.json", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) {
        if (live.queued.length) return json(live.queued.shift());
        live.pending.push(request);
        return;
      }
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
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

async function open(t, engine, lang, opts = {}) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width: 1100, height: 800 }, ...opts });
  page.setDefaultTimeout(15000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  const live = { pending: [], queued: [], seq: 1 };
  await page.route("**/*", serve(lang, live));
  const send = (...routes) => {
    live.seq = Math.max(live.seq + 1, ...routes.map((r) => r.seq));
    const d = { mine: true, now: new Date().toISOString(), seq: live.seq, totals: { requests: live.seq }, routes };
    const r = live.pending.shift();
    if (r) r.fulfill({ json: d }); else live.queued.push(d);
  };
  await page.goto("http://magpie.test/?view=routing");
  await page.locator(".rt-stage .rt-hub").waitFor();
  // every coin the sky is given, kept: what it said, and how it moved
  await page.evaluate(() => {
    window.coins = [];
    new MutationObserver((ms) => {
      for (const m of ms) for (const n of m.addedNodes) {
        if (!n.classList?.contains("rt-coin")) continue;
        const up = n.querySelector(".rt-coin-up");
        window.coins.push({ at: performance.now(), text: n.textContent, calm: n.classList.contains("calm"), anim: getComputedStyle(up).animationName, n });
      }
    }).observe(document.querySelector(".rt-sky"), { childList: true });
  });
  // one request, in flight and then answered: the stage flies it home
  const play = async (id, money) => {
    send(route(id, false));
    await page.waitForFunction(() => document.querySelector(".rt-sky .pkt.held"));
    send(route(id, true, money));
    // the answer brought home: nothing of it is left in the sky
    await page.waitForFunction(() => !document.querySelector(".rt-sky .pkt, .rt-sky .rt-flier"));
  };
  return { page, errors, play };
}

const say = (page, lang, key, vars = {}) => page.evaluate(([lang, key, vars]) => {
  const s = (lang !== "en" && I18N[lang]?.[key]) || key;
  return s.replace(/\{(\w+)\}/g, (_, k) => vars[k] ?? `{${k}}`);
}, [lang, key, vars]);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: a request a group made cheaper floats up what it saved`, async (t) => {
      const { page, errors, play } = await open(t, engine, lang);
      // $0.0021 spent where its priciest member would have cost $0.0147
      await play(2, { cost: 0.0021, priced: true, unpriced: 0, alone: 0.0147 });
      await page.waitForFunction(() => window.coins.length === 1);
      const c = await page.evaluate(() => {
        const { text, calm, anim, n } = window.coins[0];
        const b = n.getBoundingClientRect(), hub = document.querySelector(".rt-hub").getBoundingClientRect();
        return { text, calm, anim, left: b.left < hub.left, face: n.querySelectorAll(".face circle").length };
      });
      assert.equal(c.text, "$" + (await say(page, lang, "Saved {cost}", { cost: "$0.013" })));
      assert.equal(c.calm, false);
      assert.equal(c.anim, "rtcoin");
      assert.equal(c.face, 2);
      assert(c.left, "it rises from the agent, left of magpie");
      // and goes
      await page.waitForFunction(() => !document.querySelector(".rt-sky .rt-coin"), null, { timeout: 3000 });
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: nothing saved, or not priced whole, floats nothing`, async (t) => {
    const { page, errors, play } = await open(t, engine, "en");
    await play(2, { cost: 0.0147, priced: true, unpriced: 0, alone: 0.0147 });
    await play(3, { cost: 0.0021, priced: true, unpriced: 0 });
    await play(4, { cost: 0, priced: false, unpriced: 1, alone: 0.0147 });
    await page.waitForTimeout(300); // what would have followed the last landing
    assert.equal(await page.evaluate(() => window.coins.length), 0);
    // and one that did save, after them, does
    await play(5, { cost: 0.5, priced: true, unpriced: 0, alone: 2.25 });
    await page.waitForFunction(() => window.coins.length === 1);
    assert.equal(await page.evaluate(() => window.coins[0].text), "$Saved $1.75");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: with motion reduced, the coin fades where it is`, async (t) => {
    const { page, errors, play } = await open(t, engine, "en", { reducedMotion: "reduce" });
    await play(2, { cost: 0.0021, priced: true, unpriced: 0, alone: 0.0147 });
    await page.waitForFunction(() => window.coins.length === 1);
    assert.deepEqual(await page.evaluate(() => ({ calm: window.coins[0].calm, anim: window.coins[0].anim, turn: getComputedStyle(window.coins[0].n.querySelector(".face")).animationName })), { calm: true, anim: "rtcoinfade", turn: "none" });
    assert.deepEqual(errors, []);
  });
}
