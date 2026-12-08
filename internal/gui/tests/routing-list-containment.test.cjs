// Run with Node's test runner and Playwright on the module path; see README.md
// #9157: flights repeatedly laid out the requests and accounts below the
// stage on a fast display
// The list has a layout boundary, without paint clipping, and keeps the
// same boxes and its reachable foot in both engines (#1249)
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const accounts = Array.from({ length: 16 }, (_, i) => ({ id: `p${i % 4}#a${i}`, provider: `p${i % 4}`, name: `Plan ${i % 4}`, who: `user${i}@example.com`, kind: "account", model: `model-${i % 4}`, known: true, used: i * 4, plan: "Pro" }));
const routes = Array.from({ length: 32 }, (_, i) => {
  const a = accounts[i % accounts.length], time = new Date(Date.now() - (i + 1) * 60000).toISOString();
  return { id: 100 - i, seq: 100 - i, time, agent: "codex", model: a.model, provider: a.provider, order: accounts,
    tries: [{ id: a.id, model: a.model, start: time, done: true, status: 200, ms: 1200 }], done: true, status: 200, ms: 1200, tokens: 3000 };
});

function serve(lang) {
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data }).catch(() => {});
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((ok) => setTimeout(ok, 200));
      return json({ mine: true, now: new Date().toISOString(), seq: 100, totals: { requests: routes.length, rerouted: 0, errors: 0 }, routes });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return r.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1055, 1600];
for (const engine of engines) {
  test(`${engine}: Routing's list isolates layout without moving boxes or shortening its scroll`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) for (const width of widths) {
      await t.test(`${lang}, ${width}px`, async (t) => {
        const ctx = await browser.newContext({ viewport: { width, height: 635 }, reducedMotion: "reduce" });
        t.after(() => ctx.close());
        const page = await ctx.newPage();
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=routing");
        await page.locator(".rt-req").nth(31).waitFor();
        await page.waitForTimeout(500);

        const boxes = await page.locator("#rtMore").evaluate((more) => {
          const view = document.querySelector("#view-routing");
          const snapshot = () => ({ height: view.scrollHeight, width: view.scrollWidth, boxes: [...view.querySelectorAll("*")].map((e) => {
            const r = e.getBoundingClientRect();
            return [r.x, r.y, r.width, r.height];
          }) });
          const contain = getComputedStyle(more).contain.split(/\s+/);
          const current = snapshot();
          more.style.contain = "none";
          const without = snapshot();
          more.style.removeProperty("contain");
          return { contain, current, without, wide: more.classList.contains("min1150") };
        });
        assert.deepEqual(boxes.current, boxes.without, "layout isolation leaves every box and the page's scroll range alone");
        assert.equal(boxes.wide, width === 1600, "both the stacked and side-by-side lists were exercised");
        assert(boxes.contain.includes("layout"), "the requests and accounts have a layout boundary");
        assert(boxes.contain.includes("style"), "the list establishes style containment");
        assert(!boxes.contain.includes("paint"), "the list's overflow is not clipped");

        const view = page.locator("#view-routing"), box = await view.boundingBox();
        await page.mouse.move(box.x + 3, box.y + box.height / 2);
        for (let i = 0; i < 5; i++) { await page.mouse.wheel(0, 3000); await page.waitForTimeout(80); }
        await page.waitForTimeout(400);
        const foot = await view.evaluate((v) => ({ range: v.scrollHeight - v.clientHeight, top: v.scrollTop }));
        assert(foot.range > 0, "the list makes the page taller than the window");
        assert(Math.abs(foot.top - foot.range) <= 1, `the wheel reaches the foot: ${JSON.stringify(foot)}`);
        await view.evaluate((v) => { v.scrollTop = 99999; });
        await page.waitForTimeout(600);
        const held = await view.evaluate((v) => ({ range: v.scrollHeight - v.clientHeight, top: v.scrollTop }));
        assert(Math.abs(held.top - held.range) <= 1, `the page stays at its foot after a redraw: ${JSON.stringify(held)}`);
        assert.deepEqual(errors, []);
      });
    }
  });
}
