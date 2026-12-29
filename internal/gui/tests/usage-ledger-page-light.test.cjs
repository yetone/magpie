// Run with Node's test runner and Playwright on the module path; see README.md.
// Another page of the Requests doesn't read the chart again (#11900,
// zhdovelie: the chart and the rankings were 90% of every page's reply). A
// turn of the page asks with chart=0 and keeps the chart, the ranking and the
// Model choices on screen; the first read, a filter picked, the refresh and
// the timer still ask for all of it. A magpie that knows no chart=0 and sends
// them anyway has its own shown. The API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { click } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS ? path.resolve(process.env.MAGPIE_ASSETS) : path.resolve(__dirname, "../assets");
const now = Date.now(), TOTAL = 350;
const row = (i) => ({ t: new Date(now - (60 + i * 60) * 1e3).toISOString(), agent: "codex", agentName: "Codex", icon: "codex-color", provider: "relay", providerName: "Relay", host: "team", req: "sol", model: "gpt-6-sol", served: "gpt-6-sol", in: 1000 + i, out: 100, ms: 900, status: 200, cost: 0.001, priced: true });
const part = (calls) => ({ calls, tokens: calls * 1100, input: calls * 1000, output: calls * 100, cost: calls / 1000 });
const share = (id, name, icon, calls) => ({ id, name, icon, errors: 0, cache_read: 0, cache_write: 0, ...part(calls) });
// calls: what the busiest day had, to tell one reply's chart from another's
const chart = (calls) => ({
  series: Array.from({ length: 7 }, (_, i) => {
    const n = i === 3 ? calls : 40, d = new Date(now - (6 - i) * 864e5);
    return { time: d.toISOString(), label: d.toISOString().slice(5, 10), errors: 0, cache_read: 0, cache_write: 0, ...part(n), by: { provider: { relay: part(n) }, agent: { codex: part(n) }, model: { "gpt-6-sol": part(n) } } };
  }),
  by: { provider: [share("relay", "Relay", "generic", 240 + calls)], agent: [share("codex", "Codex", "codex-color", 240 + calls)], model: [share("gpt-6-sol", "gpt-6-sol", "", 240 + calls)] },
});

// state: { calls, knows } — knows: this magpie leaves the chart out for chart=0
function server(state, asked) {
  return async (route) => {
    const url = new URL(route.request().url()), q = url.searchParams;
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"en",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], models: [], gateway: { running: false } });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang: "en", theme: "light" }, fx: { rate: 7.2, at: new Date().toISOString() } });
    if (url.pathname === "/api/usage/requests") {
      const offset = +q.get("offset") || 0, light = q.get("chart") === "0";
      asked.push({ offset, light, failed: q.get("failed") === "1" });
      const n = Math.max(0, Math.min(100, TOTAL - offset));
      return json({
        period: q.get("period"), rows: Array.from({ length: n }, (_, i) => row(offset + i)), offset, total: TOTAL, bucket: "day",
        ...(light && state.knows ? { series: null, by: null } : chart(state.calls)),
        calls: TOTAL, errors: 0, input: TOTAL * 1000, output: TOTAL * 100, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 0, cost: 0.35,
        through: part(TOTAL), direct: part(0), reported: part(0), callerKeys: [], purposes: [], accounts: [], speeds: [], provider_speeds: [], speed_min: 5, big_write: {},
        agents: [{ id: "codex", name: "Codex", icon: "codex-color" }], providers: [{ id: "relay", name: "Relay" }],
      });
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 1, errors: 0, input: 1, output: 1, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 0, cost: 1, bucket: "day", series: [], agents: [], models: [], path: "~/.config/magpie/usage.jsonl" });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const until = async (what, ok) => {
  for (let i = 0; i < 400; i++) { if (await ok()) return; await new Promise((r) => setTimeout(r, 25)); }
  assert.fail(what);
};
// the chart and the rankings as the page holds and draws them
const shown = (page) => page.evaluate(() => ({
  busiest: Math.max(...(ledger.series || []).map((p) => p.calls)),
  models: (ledger.by?.model || []).map((s) => s.id),
  ranks: [...document.querySelectorAll("#ledRank .rk")].map((r) => r.textContent),
}));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: another page of the Requests keeps the chart it has`, async (t) => {
    const browser = await { chromium, webkit }[engine].launch();
    t.after(() => browser.close());
    const open = async (state, asked) => {
      const page = await browser.newPage({ viewport: { width: 1100, height: 760 } });
      page.setDefaultTimeout(15000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(state, asked));
      await page.goto("http://magpie.test/?view=usage&tab=requests");
      await page.locator("#ledRank .rk").first().waitFor();
      return { page, errors };
    };
    const turn = async (page, asked, button, offset) => {
      const n = asked.length, b = page.locator("#ledPager > button").nth(button);
      // a hundred rows are above it: most of the way at one turn of the wheel
      const v = await page.locator("#view-usage").boundingBox(), y = (await b.boundingBox()).y;
      await page.mouse.move(v.x + v.width / 2, v.y + v.height / 2);
      if (y > v.y + v.height) await page.mouse.wheel(0, y - v.y - v.height / 2);
      await click(page, b);
      await until(`the page at ${offset} was never shown`, () => page.evaluate((o) => ledger.offset === o, offset));
      return asked.slice(n);
    };

    await t.test("a turn leaves the chart out, everything else reads it", async () => {
      const state = { calls: 90, knows: true }, asked = [], { page, errors } = await open(state, asked);
      assert.ok(asked.length > 0 && asked.every((a) => !a.light), "the first read has its chart: " + JSON.stringify(asked));
      const was = await shown(page);
      assert.equal(was.busiest, 90);
      assert.ok(was.ranks.length > 0);

      for (const [button, offset] of [[2, 100], [2, 200], [0, 100]]) {
        const reads = await turn(page, asked, button, offset);
        assert.ok(reads.some((a) => a.offset === offset && a.light), "a turn asked for the chart again: " + JSON.stringify(reads));
        assert.deepEqual(await shown(page), was, "the chart or a ranking changed with the page");
      }

      // the timer's read of the same page has the newer chart
      state.calls = 77;
      let n = asked.length;
      await page.evaluate(() => loadLedger(true));
      assert.deepEqual(asked.slice(n), [{ offset: 100, light: false, failed: false }]);
      assert.equal((await shown(page)).busiest, 77);

      // a filter with the page still further down: its own chart
      state.calls = 55;
      n = asked.length;
      await page.evaluate(() => { ledFailed = true; ledOffset = 0; return loadLedger(); });
      assert.deepEqual(asked.slice(n), [{ offset: 0, light: false, failed: true }]);
      assert.equal((await shown(page)).busiest, 55);
      assert.deepEqual(errors, []);
      await page.close();
    });

    await t.test("the same page read again after a turn isn't drawn again", async () => {
      const state = { calls: 90, knows: true }, asked = [], { page, errors } = await open(state, asked);
      await turn(page, asked, 2, 100);
      await page.evaluate(() => { document.querySelector(".led tbody tr").dataset.kept = "1"; });
      await page.evaluate(() => loadLedger(true));
      assert.equal(await page.locator(".led tbody tr[data-kept]").count(), 1, "the rows were drawn again for nothing");
      assert.deepEqual(errors, []);
      await page.close();
    });

    await t.test("a magpie that sends the chart anyway has it shown", async () => {
      const state = { calls: 90, knows: false }, asked = [], { page, errors } = await open(state, asked);
      state.calls = 77;
      await turn(page, asked, 2, 100);
      assert.equal((await shown(page)).busiest, 77);
      assert.deepEqual(errors, []);
      await page.close();
    });
  });
}
