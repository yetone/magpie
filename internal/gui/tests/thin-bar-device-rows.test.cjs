// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (#help, Windows): on the Routing page the bar of the
// row routing had, often a fold of his three Command Code accounts, was
// thinner than the other rows' bars, and normal again once routing moved
// on. At a screen scale or text size that isn't whole, a 3px bar is a
// fraction of device pixels tall (4.5 at 150%), and Chromium draws it 4 or
// 5 rows tall by where it falls. A lit row says more (which account
// answered), so it and every bar below it moved, and the lit fold's bar
// painted 4 rows where the others painted 5. Now every thin bar is a whole
// number of device pixels tall (app.css, --px3; layout.js, --dpx), so it
// paints as many rows wherever it is.
//
// Chromium is run at a real device scale (--force-device-scale-factor):
// Playwright's deviceScaleFactor in Chromium lays out at scale 1 and
// scales the picture, so every bar blurs alike and nothing can be counted.
// Playwright's WebKit does the same at a scale that isn't whole, so there
// each bar's height is checked to be a whole number of device pixels, and
// rows are counted at scales 1 and 2. CHANNEL=msedge runs Chromium's part
// in Edge, WebView2's engine.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now(), iso = (ms) => new Date(ms).toISOString();
const M = "deepseek/deepseek-v4.1-flash";
const card = (provider, name, user, five, weekly) => ({
  provider, name, user, plan: "Pro", readAt: iso(now),
  windows: [{ name: "5 hours", used: five, resetsAt: iso(now + 2 * 3600e3) }, { name: "Weekly", used: weekly, resetsAt: iso(now + 5 * 864e5) }],
});
// chen's: three Command Code accounts (they fold together), Opencode and
// two WorkBuddy rows below them; the one that answers has a long address,
// which the lit fold names
const cards = [
  card("commandcode-plan", "Command Code", "a@example.com", 90, 60.9),
  card("commandcode-plan", "Command Code", "chen.routing.second.account@example-company.com", 60, 40),
  card("commandcode-plan", "Command Code", "c@example.com", 10, 5),
  card("opencode", "Opencode", "o@example.com", 30, 20),
  card("workbuddy", "WorkBuddy", "w1@example.com", 50, 45),
  card("workbuddy-ai", "WorkBuddy AI", "w2@example.com", 70, 25),
];
const order = cards.map((q) => {
  const w = q.windows.reduce((a, b) => (b.used > a.used ? b : a));
  return { id: `${q.provider}@${q.user}`, provider: q.provider, name: q.name, who: q.user, kind: "account", model: M, known: true, plan: "Pro", used: w.used, usedWindow: w.name, usedRenews: w.resetsAt };
});
const models = [...new Set(cards.map((c) => c.provider))].map((p) => ({ id: `${p}/${M}`, name: "DeepSeek V4.1 Flash", providerName: p, icon: "generic" }));
const groups = [{ id: "dsf", name: "DeepSeek V4.1 Flash", members: models.map((m) => m.id), ready: true, memberInfo: models.map((m) => ({ id: m.id, ready: true, provider: m.providerName, name: m.providerName })) }];
const FOLD = 1, OPENCODE = 3; // the account that answered: one of the fold's, or Opencode

// every thin bar a page draws in a list, in the place its rule asks for,
// and the CSS pixels it is tall
const BARS = [
  ["Usage's .quota-track", 4, `<div class="quota-track" data-m><i></i></div>`],
  ["Routing's account bar", 3, `<ul class="rt-accts"><li><div class="bar quota-track" data-m><i></i></div></li></ul>`],
  ["Routing's .rt-act bar", 2, `<div class="rt-act"><div class="bar quota-track" data-m><i></i></div></div>`],
  ["Routing's window bar", 3, `<div class="rt-act"><div class="wq"><div><span class="k">5h</span><span class="b quota-track" data-m><i></i></span><span class="v">1</span><span class="r">2</span></div></div></div>`],
  ["Routing's context stack", 4, `<div class="rt-ctx-s"><div class="ctx-stack" data-m><i style="width:30%"></i></div></div>`],
  ["Routing's time bar", 6, `<div class="rt-time-bar" data-m><i></i></div>`],
  ["Routing's plan bar", 6, `<div class="rt-gplan"><span class="rt-pbar" data-m><i></i></span></div>`],
  ["Routing's flow bar", 4, `<div class="rt-gf bars"><ul class="rt-gf-rows"><li><i class="bar" data-m><i></i></i></li></ul></div>`],
  ["Usage's .quota-all-bar", 3, `<div class="quota-all-bar" data-m><i></i></div>`],
  ["an account's .aq-track", 4, `<div class="acc"><div class="aq-track" data-m><i></i></div></div>`],
  ["the ledger's meter", 5, `<div class="led-strip"><div class="meter" data-m><i></i></div></div>`],
  ["the ledger's up meter", 2, `<span class="led-up-meter" data-m></span>`],
  ["the ledger's rank bar", 4, `<div class="led-rank"><div class="rk-bar" data-m><i></i></div></div>`],
  ["Sessions' bar", 6, `<div class="sess-bar"><span></span><div class="track" data-m><i></i></div></div>`],
  ["Sessions' skill bar", 6, `<div class="sess-skill"><div class="track" data-m><i></i></div></div>`],
  ["Context's bar", 6, `<div class="ctx-bar" data-m><i></i></div>`],
  ["Context's score bar", 4, `<div class="ctx-score"><div class="ctx-bar" data-m><i></i></div></div>`],
  ["Context's stack", 6, `<div class="ctx-card shut"><div class="ctx-head"><div class="ctx-stack" data-m><i style="width:50%"></i></div></div></div>`],
  ["the Library's MCP meter", 4, `<div class="lib-mcpmeter" data-m><i></i></div>`],
];
const SPOTS = 16; // each bar 1/16 of a CSS pixel lower than the one before
// a bar in solid black, so its rows are told from the ground in any theme;
// its size and place are its rule's
const INK = `[data-m], [data-m] * { background: #000 !important; box-shadow: none !important; opacity: 1 !important; transition: none !important; }`;
function barsPage() {
  const css = ["app.css", "plugins/routing/routing.css", "plugins/routing/shared.css", "plugins/library/shared.css", "plugins/library/library.css", "context.css"].map((f) => `<link rel="stylesheet" href="/${f}">`).join("");
  let body = "";
  BARS.forEach(([, , html], b) => {
    for (let i = 0; i < SPOTS; i++) body += `<div class="spot" data-bar="${b}" style="position:absolute;left:${10 + i * 24}px;top:${10 + b * 40 + i / SPOTS}px;width:20px">${html}</div>`;
  });
  return `<!doctype html><html data-theme="light"><head><meta charset="utf-8">${css}<style>${INK} body{margin:0;background:#fff} .spot *{min-width:0;margin:0} .spot :is(ul, li, .rt-ctx-s, .ctx-card){display:block;padding:0;border:0;background:none;content-visibility:visible} .spot [data-m]{flex:none;width:20px;min-width:0;max-width:none}</style></head><body>${body}<script src="/layout.js"></script></body></html>`;
}

function serve(lang, routed) {
  const route = {
    id: 7, seq: 7, time: iso(now - 2000), agent: "claude", model: M, provider: order[routed].provider, done: true, status: 200, ms: 900, tokens: 1500,
    order, tries: [{ id: order[routed].id, model: M, start: iso(now - 2000), done: true, ms: 800, status: 200 }],
  };
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft: true } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/bars.html") return r.fulfill({ contentType: "text/html", body: barsPage() });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 7, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route] });
    }
    if (url.pathname === "/api/usage/quotas") return json(cards);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// a page at a device scale: Chromium's for real, WebKit's as Playwright
// emulates it
async function open(engine, scale, width, height) {
  if (engine === "webkit") {
    const browser = await webkit.launch();
    const ctx = await browser.newContext({ viewport: { width, height }, deviceScaleFactor: scale, reducedMotion: "reduce" });
    return { browser, page: await ctx.newPage() };
  }
  const browser = await chromium.launch({ channel: process.env.CHANNEL || "chromium", args: [`--force-device-scale-factor=${scale}`] });
  const ctx = await browser.newContext({ viewport: null, reducedMotion: "reduce" });
  const page = await ctx.newPage();
  // the window's size, its scale left as the flag set it
  await (await ctx.newCDPSession(page)).send("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 0, mobile: false });
  return { browser, page };
}

// each bar's height in device pixels and the rows it paints: down its
// middle, a row counted when it is at least half as far from the ground
// (the row three device pixels over the bar) as the bar's darkest
async function measure(page, sel) {
  const boxes = await page.$$eval(sel, (els) => els.filter((e) => e.offsetParent || e.getClientRects().length).map((e) => {
    const r = e.getBoundingClientRect();
    return { x: r.x + r.width / 2, y: r.y, h: r.height, dpr: devicePixelRatio, key: e.closest("[data-bar]")?.dataset.bar ?? e.closest("li")?.title ?? "", on: !!e.closest("li.on") };
  }));
  const png = await page.screenshot({ scale: "device" });
  const rows = await page.evaluate(async ([b64, boxes]) => {
    const img = new Image();
    img.src = "data:image/png;base64," + b64;
    await img.decode();
    const c = document.createElement("canvas");
    c.width = img.width; c.height = img.height;
    const g = c.getContext("2d");
    g.drawImage(img, 0, 0);
    return boxes.map((b) => {
      const x = Math.floor(b.x * b.dpr), y0 = Math.floor(b.y * b.dpr) - 3, n = Math.ceil(b.h * b.dpr) + 6;
      const col = g.getImageData(x, y0, 1, n).data, off = [];
      for (let y = 0; y < n; y++) off.push(Math.max(...[0, 1, 2].map((k) => Math.abs(col[y * 4 + k] - col[k]))));
      const top = Math.max(...off);
      return top < 3 ? 0 : off.filter((d) => d >= top / 2).length;
    });
  }, [png.toString("base64"), boxes]);
  return boxes.map((b, i) => ({ ...b, dev: b.h * b.dpr, rows: rows[i] }));
}

// Chromium paints at these for real; WebKit's are checked by height alone
// at the ones that aren't whole. 1.1 and 1.15 are 110% and 115% text size
// at a 100% screen, 1.25 to 1.75 Windows' usual scales
const SCALES = [1, 1.1, 1.15, 1.25, 1.5, 1.75, 2];
const whole = (s) => Number.isInteger(s);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Routing's bars, the lit fold's and every other row's, paint as many device rows`, async (t) => {
    for (const lang of ["en", "zh"]) {
      for (const scale of [1, 1.25, 1.5, 1.75, 2]) {
        for (const routed of [FOLD, OPENCODE]) await t.test(`${lang} at ${scale}x, answered by ${routed === FOLD ? "one of the fold's accounts" : "Opencode"}`, async () => {
          const { browser, page } = await open(engine, scale, 1100, 900);
          try {
            page.setDefaultTimeout(15000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.addInitScript((ink) => {
              localStorage.setItem("magpie.routingDepth", "models");
              addEventListener("DOMContentLoaded", () => document.head.append(Object.assign(document.createElement("style"), { textContent: ink })));
            }, `.rt-accts > li > .bar, .rt-accts > li > .bar i { background: #000 !important; transition: none !important; }`);
            await page.route("**/*", serve(lang, routed));
            await page.goto("http://magpie.test/?view=routing");
            await page.waitForFunction(() => [...document.querySelectorAll(".rt-accts > li.rt-fold")].some((l) => !l.classList.contains("nobar")), null, { timeout: 20000 });
            await page.waitForFunction((n) => document.querySelectorAll(".rt-accts > li:not(.nobar) > .bar").length >= n, 4);
            const fold = page.locator(".rt-accts > li.rt-fold");
            assert.equal(await fold.evaluate((l) => l.classList.contains("on")), routed === FOLD, "the fold is lit only while routing has it");
            // read until two readings agree with every bar drawn: a row the
            // trace has just redrawn may not have painted yet
            let bars, last;
            for (let i = 0; i < 10; i++) {
              bars = await measure(page, ".rt-accts > li:not(.nobar) > .bar");
              const now = JSON.stringify(bars.map((b) => [b.key, b.dev, b.rows]));
              if (now === last && bars.every((b) => b.rows > 0)) break;
              last = now;
              await page.waitForTimeout(200);
            }
            assert.ok(bars.length >= 4, `${bars.length} bars`);
            const say = bars.map((b) => `${b.key || "fold"}${b.on ? " (lit)" : ""}: ${b.dev.toFixed(2)}px, ${b.rows} rows`).join("; ");
            for (const b of bars) assert.ok(Math.abs(b.dev - Math.round(b.dev)) < 0.05, `a bar is a whole number of device pixels tall: ${say}`);
            if (engine === "chromium" || whole(scale)) {
              const rows = new Set(bars.map((b) => b.rows));
              assert.equal(rows.size, 1, `every bar paints as many rows: ${say}`);
              assert.ok(Math.abs(bars[0].rows - 3 * scale) < 1, `a 3px bar paints about ${3 * scale} rows: ${say}`);
              if (whole(scale)) assert.equal(bars[0].rows, 3 * scale, `as before at ${scale}x: ${say}`);
            }
            if (process.env.ARTIFACT_DIR) await page.locator(".rt-accts").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `thin-bar-${engine}-${lang}-${scale}-${routed}.png`) });
            assert.deepEqual(errors, []);
          } finally {
            await browser.close();
          }
        });
      }
    }
  });

  test(`${engine}: every thin bar paints as many device rows wherever it falls`, async (t) => {
    for (const scale of SCALES) await t.test(`at ${scale}x`, async () => {
      const { browser, page } = await open(engine, scale, 600, BARS.length * 40 + 40);
      try {
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve("en", FOLD));
        await page.goto("http://magpie.test/bars.html");
        await page.waitForFunction(() => getComputedStyle(document.documentElement).getPropertyValue("--dpx"));
        const all = await measure(page, "[data-m]");
        for (const [b, [name, px]] of BARS.entries()) {
          const bars = all.filter((m) => m.key === String(b));
          assert.equal(bars.length, SPOTS, `${name}: ${bars.length} drawn`);
          const say = `${name} (${px}px) at ${scale}x: ` + bars.map((m) => `${m.dev.toFixed(2)}/${m.rows}`).join(" ");
          for (const m of bars) assert.ok(Math.abs(m.dev - Math.round(m.dev)) < 0.05, `a whole number of device pixels tall: ${say}`);
          assert.ok(Math.abs(bars[0].dev - px * scale) < 1, `about ${px * scale} device pixels: ${say}`);
          // its rows are its height wherever it falls. A rounded clip
          // (overflow: hidden) half a CSS pixel down shades one more row at
          // any scale, 1 too (Routing's context stack), so a row more is let
          // by; a bar a fraction of a device pixel tall paints one less too,
          // and the check above catches it
          if (engine === "chromium" || whole(scale)) {
            const h = Math.round(bars[0].dev);
            for (const m of bars) assert.ok(m.rows === h || m.rows === h + 1, `its rows are its height wherever it falls: ${say}`);
            assert.ok(bars.filter((m) => m.rows === h).length > SPOTS / 2, `its rows are its height wherever it falls: ${say}`);
            if (whole(scale)) assert.equal(h, px * scale, `as before at ${scale}x: ${say}`);
          }
        }
        assert.deepEqual(errors, []);
      } finally {
        await browser.close();
      }
    });
  });
}
