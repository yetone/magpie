// Run with Node's test runner and Playwright on the module path; see README.md.
// A Usage card dragged to a new place stays there (义博Bioinfo on Discord:
// 「Mac端的 用量-概览，里面的卡片，拖动修改顺序，无效。总是自己跳回去」).
// Two ways it went back:
// - The window read magpie's state as it came to the front (its focus),
//   and the card was dragged while that read was on its way. The read was
//   from before the drag, and drawn when it came in it put the old order
//   back: the save of the order wasn't counted as a write of the settings
//   (writingPrefs), as the Settings page's are.
// - A provider merged into one with no card of its own (Merge into…) is
//   shown on a card made for that one. Dragged, that card was saved by
//   its own id, but the cards were put in order by the merged provider's,
//   so it went back to where the merged one was.
// Each card lands where it was let go, stays there when the state read
// comes in and the allowances are read again, and is there after the page
// is opened anew. Chromium and WebKit, every language, a wide and a narrow
// window; no backend, the API is faked here. MAGPIE_ASSETS runs it on
// older assets to see it fail; BROWSER, LANGS and WIDTHS narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];
const H = 3600e3;
const iso = (ms) => new Date(ms).toISOString();

function fixtures(now, kind) {
  const w = (name, used, h) => ({ name, used, resetsAt: iso(now + h * H) });
  const quotas = [
    { provider: "kimi", name: "Kimi", icon: "kimi", windows: [w("Weekly", 55, 90)] },
    { provider: "zai", name: "Z.ai", icon: "zai", windows: [w("5 hours", 5, 2), w("7 days", 15, 50)] },
    { provider: "codex", name: "Codex", icon: "codex-color", user: "me@example.com", plan: "Plus", windows: [w("5 hours", 8, 2)] },
  ];
  // a relay's own quota source, merged into the relay, which has no card
  if (kind === "merged") quotas.push({ provider: "relay-quota", name: "Relay quota", icon: "generic", windows: [w("Month", 12.5, 200)] });
  else quotas.push({ provider: "claude", name: "Claude Code", icon: "claude-color", user: "me@example.com", plan: "Max 5x", windows: [w("5 hours", 23, 3)] });
  return quotas;
}
const PROVIDERS = [
  { id: "relay", name: "Relay", icon: "generic" },
  { id: "relay-quota", name: "Relay quota", icon: "generic" },
  { id: "kimi", name: "Kimi", icon: "kimi" },
  { id: "zai", name: "Z.ai", icon: "zai" },
  { id: "codex", name: "Codex", icon: "codex-color" },
];

// serve: the fake magpie. A state read asked while `hold` is set answers
// with the settings as they were when it was asked, once released.
function serve(lang, kind, srv) {
  const settings = srv.settings = { theme: "light", lang, tray: "panel", currency: "usd", usageOrder: [], ...(kind === "merged" && { usageBound: { "relay-quota": "relay" } }) };
  const quotas = fixtures(Date.now(), kind);
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") {
      const asked = { agents: [], profiles: [], settings: structuredClone(settings) };
      if (srv.hold) { srv.held?.(); await srv.hold; }
      return json(asked);
    }
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/usage/arrange") {
      const { order } = route.request().postDataJSON();
      if (order) { srv.saved.push(order); settings.usageOrder = order; }
      return json(settings);
    }
    if (url.pathname === "/api/providers") return json({ providers: PROVIDERS, presets: [], excluded: [], models: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") { srv.reads++; return json(quotas); }
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 0, cost: 0, days: [], agents: [], models: [], keys: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function open(browser, lang, width, kind) {
  const srv = { saved: [], reads: 0, hold: null }, errors = [];
  const ctx = await browser.newContext({ viewport: { width, height: 900 } });
  const page = await ctx.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, kind, srv));
  await page.goto("http://magpie.test/?view=usage");
  return { ctx, page, srv, errors };
}

const order = (page) => page.evaluate(() => [...document.querySelectorAll("#subscriptionUsage > .subscription-card")].map((c) => c.dataset.key));
const handle = (page, key) => page.locator(`#subscriptionUsage > [data-key="${key}"] > .subscription-head .us-handle`);
async function settle(page) {
  await page.waitForFunction(() => document.querySelector("#subscriptionUsage")?.classList.contains("packed"));
  await page.evaluate(() => document.fonts.ready);
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
}
// drag: key's card pressed by its logo and let go over target's card
async function drag(page, srv, key, target) {
  const n = srv.saved.length;
  const h = await handle(page, key).boundingBox();
  const to = await page.locator(`#subscriptionUsage > [data-key="${target}"]`).boundingBox();
  await page.mouse.move(h.x + h.width / 2, h.y + h.height / 2);
  await page.mouse.down();
  const ex = to.x + to.width / 2, ey = to.y + Math.min(30, to.height / 3);
  for (let i = 1; i <= 12; i++) await page.mouse.move(h.x + (ex - h.x) * i / 12, h.y + (ey - h.y) * i / 12);
  await page.locator("#subscriptionUsage > .drag-slot").waitFor();
  await page.mouse.up();
  await page.waitForFunction(() => !document.querySelector("#subscriptionUsage > .drag-slot, #subscriptionUsage .dragging"));
  for (let i = 0; i < 100 && srv.saved.length === n; i++) await page.waitForTimeout(50);
  assert.equal(srv.saved.length, n + 1, `${key} let go over ${target} saves an order`);
  return srv.saved.at(-1);
}
// requeried: the allowances read again (coming back to the page reads
// them), the cards drawn from that read
async function requeried(page, srv) {
  const n = srv.reads;
  for (let i = 0; i < 100 && srv.reads === n; i++) await page.waitForTimeout(50);
  assert.ok(srv.reads > n, "the allowances were read again");
  await page.waitForLoadState("networkidle");
  await settle(page);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a Usage card dragged while the window's state is read stays where it was let go`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of WIDTHS) await t.test(`${lang} ${width}px`, async (st) => {
      const { ctx, page, srv, errors } = await open(browser, lang, width, "plain");
      st.after(() => ctx.close());
      await handle(page, "claude").waitFor();
      await page.waitForLoadState("networkidle");
      await settle(page);
      assert.deepEqual(await order(page), ["kimi", "zai", "codex", "claude"]);

      // the window comes to the front: it reads its state, which is slow
      // to come, and the card is dragged meanwhile
      let release;
      const held = new Promise((r) => { srv.held = r; });
      srv.hold = new Promise((r) => { release = r; });
      await page.evaluate(() => window.dispatchEvent(new Event("focus")));
      await held;
      const saved = await drag(page, srv, "claude", "kimi");
      assert.deepEqual(saved.slice(0, 4), ["claude", "kimi", "zai", "codex"]);
      assert.deepEqual(await order(page), ["claude", "kimi", "zai", "codex"], "it lands where it was let go");

      // the read from before the drag comes in, and the page is drawn
      // from it: the card stays
      srv.hold = null;
      release();
      await requeried(page, srv);
      assert.deepEqual(await order(page), ["claude", "kimi", "zai", "codex"], "the state read from before the drag doesn't put it back");

      // and it is there when the page is opened again
      await page.reload();
      await handle(page, "claude").waitFor();
      await settle(page);
      assert.deepEqual(await order(page), ["claude", "kimi", "zai", "codex"]);
      assert.deepEqual(errors, []);
    });
  });

  test(`${engine}: the card made for a provider others are merged into stays where it was dragged`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of WIDTHS) await t.test(`${lang} ${width}px`, async (st) => {
      const { ctx, page, srv, errors } = await open(browser, lang, width, "merged");
      st.after(() => ctx.close());
      await handle(page, "relay").waitFor();
      await page.waitForLoadState("networkidle");
      await settle(page);
      // the relay's card, made for it, where its quota source was
      assert.deepEqual(await order(page), ["kimi", "zai", "codex", "relay"]);
      assert.equal(await page.locator('#subscriptionUsage > [data-key="relay"] [data-bound="relay-quota"]').count(), 1, "the quota source is on the relay's card");

      const saved = await drag(page, srv, "relay", "kimi");
      assert.deepEqual(saved.slice(0, 4), ["relay", "kimi", "zai", "codex"]);
      assert.deepEqual(await order(page), ["relay", "kimi", "zai", "codex"], "it lands where it was let go");

      // the allowances read again, coming back to the window
      await page.evaluate(() => window.dispatchEvent(new Event("focus")));
      await requeried(page, srv);
      assert.deepEqual(await order(page), ["relay", "kimi", "zai", "codex"], "drawn again, it stays");

      // dragged on down the page: it lands in the slot shown, the order
      // saved is the one shown
      const later = (await drag(page, srv, "relay", "codex")).slice(0, 4);
      assert.notEqual(later[0], "relay", "it moved down");
      assert.deepEqual(await order(page), later);
      await page.evaluate(() => window.dispatchEvent(new Event("focus")));
      await requeried(page, srv);
      assert.deepEqual(await order(page), later, "drawn again, it stays");

      await page.reload();
      await handle(page, "relay").waitFor();
      await settle(page);
      assert.deepEqual(await order(page), later, "opened again, it is where it was put");
      assert.deepEqual(errors, []);
    });
  });
}
