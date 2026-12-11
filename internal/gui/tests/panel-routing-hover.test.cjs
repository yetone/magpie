// Run with Node's test runner and Playwright on the module path; see README.md.
// The tray panel's Routing tab under the pointer while requests are under way
// (windy on Discord: 在小窗看路由的时候，如果光标悬浮在会话队列那里，会有
// 闪烁; on macOS, the highlighted row under the pointer). With a request
// under way the gateway answers the trace about four times a second, and each
// answer drew the tab again from new nodes: the row under the pointer was a
// new one each time, so its hover background went and came back, and its
// tooltip closed. Here the trace answers every 120ms with the request's
// numbers moved, and then with it answered. The row under a still pointer,
// the request list, the stage and the head are the same nodes all along, and
// the row stays hovered in every frame; once its request is answered that
// same row says where it went. MAGPIE_ASSETS selects older assets to see it
// fail; BROWSER and LANGS narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const at = (s) => new Date(now - s * 1e3).toISOString();
const relay = { id: "relay:team", provider: "relay", name: "Relay", kind: "key", who: "team", model: "gpt-6-sol" };
const done = (id, s) => ({ id, seq: id, time: at(s), agent: "claude", model: "relay/gpt-6-sol", provider: "relay", order: [relay],
  tries: [{ id: relay.id, model: "gpt-6-sol", start: at(s), done: true, status: 200, ms: 900 }], done: true, status: 200, ms: 900, tokens: 1200 });
// the request under way, its numbers moving
const live = (n) => ({ id: 10, seq: 10 + n, time: at(2), agent: "codex", model: "relay/gpt-6-sol", provider: "relay", order: [relay],
  tries: [{ id: relay.id, model: "gpt-6-sol", start: at(2), done: false, status: 0 }], done: false, status: 0, bytes: 100 * n, estTok: 10 * n });
const answered = () => ({ ...done(10, 2), agent: "codex", tokens: 5000 });

function serve(lang, said) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }, { id: "claude", name: "Claude Code", path: "/test/settings.json", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (!url.searchParams.get("wait")) return json({ mine: true, now: new Date().toISOString(), seq: 10, totals: { requests: 4, rerouted: 0, errors: 0 }, routes: [done(7, 60), done(8, 40), done(9, 20), live(0)] });
      // the gateway's answers while one is under way: its numbers, often
      await new Promise((r) => setTimeout(r, 120));
      const n = ++said.n;
      const r = said.finish ? answered() : live(n);
      return json({ mine: true, now: new Date().toISOString(), seq: 10 + n, totals: { requests: 4, rerouted: 0, errors: 0 }, routes: [r] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/usage" && url.searchParams.get("period") === "today") return json({ calls: 4, input: 1000, output: 200, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0, series: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/window/")) return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// watch counts, a frame at a time for ms, the frames the row held
// isn't hovered or isn't in the page, those with no row hovered at all, and
// the list, the stage's places, the head and Open Routing that aren't the
// ones held
const HELD = [".pr-list", ".pr-stage", ".pr-head", ".pr-head button.text", ".ps-ag", ".ps-ag .ps-name", ".ps-dst", ".ps-dst .ps-name"];
const watch = (page, ms) => page.evaluate(([ms, HELD]) => new Promise((res) => {
  const { row: held, parts } = window.held;
  const out = { frames: 0, notHovered: 0, gone: 0, swapped: 0, unshaded: 0 };
  const t0 = performance.now();
  const tick = () => {
    out.frames++;
    if (!held.isConnected) out.gone++;
    if (!held.matches(":hover")) out.notHovered++;
    // what the reader sees: no row under the pointer shaded
    if (!document.querySelector(".pr-req:hover")) out.unshaded++;
    for (const s of HELD) if (document.querySelector(s) !== parts[s]) out.swapped++;
    if (performance.now() - t0 < ms) requestAnimationFrame(tick); else res(out);
  };
  requestAnimationFrame(tick);
}), [ms, HELD]);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh"])) {
    test(`${engine} ${lang}: the tray panel's Routing rows hold still under the pointer`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 440, height: 640 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const said = { n: 0, finish: false };
      await page.route("**/*", serve(lang, said));
      await page.goto("http://magpie.test/?mode=panel", { timeout: 60000 });
      await page.locator('[data-ptab="routing"]').click();
      await page.locator(".pr-req").nth(3).waitFor();

      // the pointer still over the request under way, the newest row
      const row = page.locator(".pr-req").first();
      assert.match(await row.getAttribute("class"), /\bwait\b/);
      const box = await row.boundingBox();
      await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
      await page.waitForFunction(() => document.querySelector(".pr-req:hover"));
      await page.evaluate((HELD) => {
        // kept by reference: a row drawn again in place takes the new
        // draw's attributes, so a mark in one wouldn't stay
        window.held = { row: document.querySelector(".pr-req:hover"), parts: Object.fromEntries(HELD.map((s) => [s, document.querySelector(s)])) };
      }, HELD);
      const hoverBg = await row.evaluate((e) => getComputedStyle(e).backgroundColor);
      assert.notEqual(hoverBg, "rgba(0, 0, 0, 0)", "a hovered row is shaded");

      const n0 = said.n;
      const seen = await watch(page, 1500);
      assert(said.n - n0 >= 5, `the trace answered ${said.n - n0} times`);
      assert.deepEqual({ notHovered: seen.notHovered, gone: seen.gone, swapped: seen.swapped, unshaded: seen.unshaded }, { notHovered: 0, gone: 0, swapped: 0, unshaded: 0 }, JSON.stringify(seen));

      // answered: the same row, still hovered, says where it went
      said.finish = true;
      await page.waitForFunction(() => !document.querySelector(".pr-req.wait"));
      const after = await page.evaluate(() => {
        const h = document.querySelector(".pr-req:hover");
        return { same: !!h && h === window.held.row, where: h?.querySelector(".pr-where")?.textContent || "", bg: h && getComputedStyle(h).backgroundColor };
      });
      assert(after.same, JSON.stringify(after));
      assert.equal(after.where, "Relay · team");
      assert.equal(after.bg, hoverBg);
      // a click still opens the window on that request
      const asked = page.waitForRequest((r) => r.url().includes("/api/window/main"));
      await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
      assert.match((await asked).url(), /req=10\b/);
      assert.deepEqual(errors, []);
    });
  }
}
