// Run with Node's test runner and Playwright on the module path; see README.md.
// Jiabubu on Discord: scrolled to the bottom of the Routing page and left
// there, the page often jumped and flickered. The stage, its story and its
// figures above the lists grow and shrink as requests come and go (the
// stage's room given back once its routes stay the same, the story box
// giving back the height of stories gone), and each change above moved the
// scroll to keep the lists in place, while at the page's end a list
// shrinking pulled the page up to its new end. Scrolled to the end, with
// requests coming and then none, the view's scrollTop never goes back,
// what is above the lists never shrinks, and once the requests stop the
// page doesn't move at all. They also asked to fold the stage away and
// read the requests alone: the Routing head folds it, the fold is kept
// over a reload, and the requests' list goes on filling meanwhile. Both
// engines; the fold in every language at a desk's width and a narrow one,
// the scroll in English and Chinese, wide and narrow. MAGPIE_ASSETS
// selects older assets to see it fail; BROWSER narrows a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const iso = (ms) => new Date(ms).toISOString();
// four subscriptions of five accounts in one group, and a provider's keys
const provs = [0, 1, 2, 3].map((p) => ({ id: `p${p}`, name: `Plan ${p}`, model: `model-${p}` }));
const accts = provs.flatMap((p, pi) => [0, 1, 2, 3, 4].map((i) => ({ id: `${p.id}#a${i}`, provider: p.id, name: p.name, who: `user${pi}-${i}@example.com`, kind: "account", model: p.model, known: true, used: 10 + i * 15, plan: "Pro" })));
const keys = [0, 1, 2, 3].map((i) => ({ id: `k0#k${i}`, provider: "k0", name: "Keys", kind: "key", model: "key-model" }));
const group = { id: "pool", name: "Pool", routing: "", members: provs.map((p) => `${p.id}/${p.model}`) };
const agents = ["claude-code", "codex", "opencode"];
const titles = {
  en: ["Fold the live routing away", "Show the live routing"],
  zh: ["收起实时路由", "展开实时路由"],
  "zh-TW": ["收起即時路由", "展開即時路由"],
  ja: ["ライブのルーティングを折りたたむ", "ライブのルーティングを表示"],
  de: ["Live-Weiterleitung einklappen", "Live-Weiterleitung anzeigen"],
  ko: ["실시간 라우팅 접기", "실시간 라우팅 표시"],
};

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
const mk = (id, t, inGroup) => {
  const order = (inGroup ? accts : keys).map((w) => ({ ...w }));
  return { id, time: iso(t), agent: agents[id % 3], model: inGroup ? "pool" : "key-model", provider: order[0].provider, group: inGroup ? group : undefined, order, tries: [], done: false, status: 0, ms: 0, tokens: 0 };
};
// a request every 700ms, a third through the group, some of those refused
// three times before one answers
function traffic(f) {
  let n = 1000;
  const timers = new Set();
  const later = (ms, fn) => { const a = setTimeout(() => { timers.delete(a); fn(); }, ms); timers.add(a); };
  const iv = setInterval(() => {
    const id = ++n, g = id % 3 === 0, r = mk(id, Date.now(), g), w = r.order[id % r.order.length];
    f.put(r);
    later(50, () => {
      r.tries = [];
      for (let h = 0; h < (g && id % 7 === 0 ? 3 : 0); h++) { const x = r.order[(id + h * 5) % r.order.length]; r.tries.push({ id: x.id, model: x.model, start: iso(Date.now()), done: true, status: 429, fail: "rate", ms: 80 }); }
      r.tries.push({ id: w.id, model: w.model, start: iso(Date.now()) });
      f.put(r);
      later(600, () => {
        r.tries = r.tries.map((x) => x.done ? x : ({ ...x, done: true, status: 200, ms: 600 }));
        Object.assign(r, { done: true, status: 200, ms: 650, tokens: 3000 });
        f.put(r);
      });
    });
  }, 700);
  return () => { clearInterval(iv); for (const a of timers) clearTimeout(a); };
}
function seed(f) {
  const t0 = Date.now() - 300000;
  for (let i = 1; i <= 40; i++) {
    const r = mk(i, t0 + i * 5000, i % 2 === 0), w = r.order[0];
    Object.assign(r, { done: true, status: 200, ms: 400, tokens: 300, tries: [{ id: w.id, model: w.model, start: iso(t0 + i * 5000), done: true, status: 200, ms: 400 }] });
    f.put(r);
  }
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
    if (url.pathname === "/api/providers") return json({ providers: [...provs.map((p) => ({ id: p.id, name: p.name, account: true, accounts: accts.filter((a) => a.provider === p.id).map((a) => ({ user: a.who, on: true })) })), { id: "k0", name: "Keys", keys: keys.map((k, i) => ({ name: "key " + i, on: true })) }], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3425" } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function open(browser, lang, width, f, errors) {
  const context = await browser.newContext({ viewport: { width, height: 800 } });
  // the stage opened to its accounts: the tallest it gets
  await context.addInitScript(() => { if (!sessionStorage.getItem("seeded")) { sessionStorage.setItem("seeded", "1"); localStorage.setItem("magpie.routingDepth", "accounts"); } });
  const page = await context.newPage();
  page.on("pageerror", (e) => errors.push(`${lang} ${width}: ${e.message}`));
  await page.route("**/*", serve(lang, f));
  await page.goto("http://magpie.test/?view=routing");
  await page.waitForSelector(".rt-req", { timeout: 20000 });
  return { context, page };
}

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
for (const engine of engines) {
  test(`${engine}: scrolled to the Routing page's end, it stays still`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch());
    t.after(() => browser.close());
    const errors = [];
    for (const [lang, width] of [["en", 1280], ["en", 560], ["zh", 560]]) {
      await t.test(`${lang}, ${width}px`, async () => {
        const f = feeder();
        seed(f);
        const { context, page } = await open(browser, lang, width, f, errors);
        await page.waitForSelector(".rt-accts > li", { timeout: 20000 });
        const halt = traffic(f);
        try {
          await page.waitForTimeout(2500);
          // down to the end, by the wheel over the page's own gutter: the
          // requests' list keeps the wheel at its ends
          const view = page.locator("#view-routing");
          const box = await view.boundingBox();
          await page.mouse.move(box.x + 3, box.y + box.height / 2);
          for (let i = 0; i < 30; i++) { await page.mouse.wheel(0, 400); await page.waitForTimeout(40); }
          await page.waitForFunction(() => { const v = document.querySelector("#view-routing"); return v.scrollTop > 0 && v.scrollTop >= v.scrollHeight - v.clientHeight - 1; });
          // each frame: where the view is, and how tall what is above the
          // lists is
          await page.evaluate(() => {
            const v = document.querySelector("#view-routing"), rt = document.querySelector("#rt");
            const rec = window.__frames = [];
            const tick = () => {
              if (window.__frames !== rec) return;
              rec.push({ at: Math.round(performance.now()), top: v.scrollTop, end: v.scrollHeight - v.clientHeight, rt: Math.round(rt.getBoundingClientRect().height), more: Math.round(document.querySelector("#rtMore").getBoundingClientRect().height) });
              requestAnimationFrame(tick);
            };
            requestAnimationFrame(tick);
          });
          await page.waitForTimeout(6000);
          halt();
          const quietAt = await page.evaluate(() => performance.now() + 1500);
          // the stage gives its room back once its routes stay the same
          // (ROOM_QUIET, 8s): past it
          await page.waitForTimeout(11000);
          const frames = await page.evaluate(() => { const r = window.__frames; window.__frames = null; return r; });
          assert(frames.length > 100, `frames recorded: ${frames.length}`);
          const said = (x) => `${x.at}: top ${x.top} of ${x.end}, above ${x.rt}, lists ${x.more}`;
          const back = frames.flatMap((x, i) => i && x.top < frames[i - 1].top - .5 ? [`${said(frames[i - 1])} -> ${said(x)}`] : []);
          assert.deepEqual(back, [], "the view never scrolls back");
          const shrank = frames.filter((x, i) => i && x.rt < frames[i - 1].rt).map((x) => `${x.at}: ${x.rt}`);
          assert.deepEqual(shrank, [], "what is above the lists never shrinks");
          const quiet = frames.filter((x) => x.at > quietAt);
          assert(quiet.length > 60, `quiet frames: ${quiet.length}`);
          assert.deepEqual([...new Set(quiet.map((x) => Math.round(x.top)))], [Math.round(quiet[0].top)], "no request coming, the page doesn't move");
        } finally {
          halt();
          await context.close();
        }
      });
    }
    assert.deepEqual(errors, []);
  });

  test(`${engine}: the Routing head folds the stage away, and it stays folded`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch());
    t.after(() => browser.close());
    const errors = [];
    for (const lang of Object.keys(titles)) for (const width of [1280, 420]) {
      await t.test(`${lang}, ${width}px`, async () => {
        const f = feeder();
        seed(f);
        const { context, page } = await open(browser, lang, width, f, errors);
        const halt = traffic(f);
        try {
          const fold = page.locator("#rtFold");
          await fold.waitFor();
          assert.equal(await fold.getAttribute("aria-expanded"), "true");
          assert.equal(await fold.getAttribute("title"), titles[lang][0]);
          assert.equal(await page.locator("#rt").isVisible(), true);
          // the head's word whole, inside the window
          const fits = await fold.evaluate((b) => {
            const r = b.getBoundingClientRect(), l = b.querySelector(".label");
            return r.left >= 0 && r.right <= innerWidth && l.scrollWidth <= l.clientWidth + 1 && l.getBoundingClientRect().width > 0;
          });
          assert.equal(fits, true, "the fold's word fits");
          await fold.click();
          assert.equal(await fold.getAttribute("aria-expanded"), "false");
          assert.equal(await fold.getAttribute("title"), titles[lang][1]);
          assert.equal(await page.locator("#rt").isVisible(), false);
          // folded, the requests go on coming in the list
          const first = await page.locator(".rt-req").first().textContent();
          await page.waitForFunction((s) => document.querySelector(".rt-req")?.textContent !== s, first, { timeout: 8000 });
          // kept over a reload
          await page.reload();
          await page.waitForSelector(".rt-req", { timeout: 20000 });
          assert.equal(await fold.getAttribute("aria-expanded"), "false");
          assert.equal(await page.locator("#rt").isVisible(), false);
          // opened again, the stage is drawn, and it stays open
          await fold.click();
          assert.equal(await page.locator("#rt").isVisible(), true);
          await page.waitForSelector(".rt-accts > li", { timeout: 8000 });
          await page.reload();
          await page.waitForSelector(".rt-req", { timeout: 20000 });
          assert.equal(await fold.getAttribute("aria-expanded"), "true");
          assert.equal(await page.locator("#rt").isVisible(), true);
        } finally {
          halt();
          await context.close();
        }
      });
    }
    assert.deepEqual(errors, []);
  });
}
