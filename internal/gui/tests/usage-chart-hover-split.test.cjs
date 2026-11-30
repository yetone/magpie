// Run with Node's test runner and Playwright on the module path; see README.md.
// The Requests tab's chart shows what each had of a column under the pointer,
// whatever the chart is split by and whatever it counts (GoForceX on X: after
// the page had been open a while, the hover showed nothing until a reload).
// The page runs its polls for minutes of a faked clock, then the split
// goes to "Model · provider", which a reload puts back to "Model": there the
// tooltip of a cost, a speed, a first token or traffic asked for the sum's
// provider off no id and threw, so it never showed. Each metric's tooltip
// shows both providers' parts, and goes when the pointer leaves. Chromium
// and WebKit, every language; no backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const reader = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
// the metric pill's order (LED_TREND in plugins/usage/page.js)
const METRICS = ["tokens", "cost", "calls", "speed", "ttft", "traffic"];
const H = 3600e3;

const ZHIPU = { id: "zhipu/glm-5.3", name: "glm-5.3 · Zhipu", calls: 2, input: 1, output: 1000, cache_read: 0, cache_write: 0, cost: 0.1, timed: 2, ttft_ms: 600, decode_ms: 10000, decode_out: 1000, up_bytes: 2000, down_bytes: 9000 };
const ZCODE = { id: "zcode/glm-5.3", name: "glm-5.3 · ZCode", calls: 4, input: 1, output: 2000, cache_read: 0, cache_write: 0, cost: 0.2, timed: 4, ttft_ms: 4800, decode_ms: 80000, decode_out: 2000, up_bytes: 4000, down_bytes: 18000 };
const sum = (k) => ZHIPU[k] + ZCODE[k];
const MODEL = { id: "glm-5.3", ...Object.fromEntries(["calls", "input", "output", "cache_read", "cache_write", "cost", "timed", "ttft_ms", "decode_ms", "decode_out", "up_bytes", "down_bytes"].map((k) => [k, sum(k)])) };
const part = (x) => ({ calls: x.calls, tokens: x.output, cost: x.cost, timed: x.timed, ttft_ms: x.ttft_ms, decode_ms: x.decode_ms, decode_out: x.decode_out, up_bytes: x.up_bytes, down_bytes: x.down_bytes });
const { id, ...totals } = MODEL;

// three hours up to the one the faked clock starts in
function ledger(now) {
  const top = Math.floor(now / H) * H;
  const series = [2, 1, 0].map((i) => ({
    label: "", time: new Date(top - i * H).toISOString(), ...totals,
    by: { model: { "glm-5.3": part(MODEL) }, modelAt: { "zhipu/glm-5.3": part(ZHIPU), "zcode/glm-5.3": part(ZCODE) }, provider: { zhipu: part(ZHIPU), zcode: part(ZCODE) } },
  }));
  return {
    period: "today", offset: 0, total: 1, errors: 0, unpriced: 0, ...totals,
    rows: [{ route_id: 900, t: new Date(now - 60e3).toISOString(), agent: "claude", agentName: "Claude Code", provider: "zhipu", providerName: "Zhipu", req: "glm-5.3", model: "glm-5.3", served: "glm-5.3", in: 1000, out: 500, cache_read: 0, cache_write: 0, ms: 2000, ttft_ms: 300, status: 200, rid: "req_0", ep: "/v1/messages", cost: 0.01, priced: true }],
    by: { model: [MODEL], modelAt: [ZCODE, ZHIPU], provider: [{ ...ZCODE, id: "zcode", name: "ZCode" }, { ...ZHIPU, id: "zhipu", name: "Zhipu" }] },
    bucket: "hour", series,
    agents: [{ id: "claude", name: "Claude Code" }],
    providers: [{ id: "zhipu", name: "Zhipu" }, { id: "zcode", name: "ZCode" }],
  };
}

function server(lang, seen) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/usage/requests") { seen.polls++; return json(ledger(seen.start)); }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 0, errors: 0, input: 0, output: 0, reasoning: 0, unpriced: 0, cost: 0, bucket: "day", series: [], agents: [], models: [], path: "" });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], models: [], gateway: { running: false } });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404 }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the chart's tooltip after a long while, split by model at provider", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      await t.test(lang, async () => {
        const errors = [];
        const ctx = await browser.newContext({ viewport: { width: 1180, height: 800 }, reducedMotion: "reduce" });
        t.after(() => ctx.close());
        const start = new Date(); start.setHours(14, 0, 0, 0);
        await ctx.clock.install({ time: start });
        const p = await ctx.newPage();
        p.setDefaultTimeout(8000);
        p.setDefaultNavigationTimeout(60000);
        p.on("pageerror", (e) => errors.push(e.message));
        const seen = { polls: 0, start: start.getTime() };
        await p.route("**/*", server(lang, seen));
        await p.goto("http://magpie.test/");
        await p.locator('[data-view="usage"]').first().click();
        await p.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
        await p.locator("#ledChart svg").waitFor();

        // a while of the page's own polls, then the split by model at provider
        let polls = seen.polls;
        await p.clock.runFor(8 * 60e3);
        assert(seen.polls - polls >= 80, `the page polled ${seen.polls - polls} times in 8 minutes`);
        await reader.click(p, p.locator("#ledSplit .opt").nth(1));
        await p.locator("#ledRank button.rk").nth(1).waitFor();
        polls = seen.polls;
        await p.clock.runFor(4 * 60e3);
        assert(seen.polls - polls >= 40, `the page polled ${seen.polls - polls} times in 4 more minutes`);

        const tip = p.locator("#ledChart .tip");
        for (const [i, metric] of METRICS.entries()) {
          await reader.click(p, p.locator("#ledMetric .opt").nth(i));
          await p.waitForFunction((i) => [...document.querySelectorAll("#ledMetric .opt")].findIndex((b) => b.classList.contains("on")) === i, i);
          await p.locator("#ledChart svg").waitFor();
          const box = await p.locator("#ledChart svg").boundingBox();
          await p.mouse.move(box.x + 2, box.y + 2);
          // the last hour's column
          await p.mouse.move(box.x + box.width * 0.85, box.y + box.height * 0.6);
          await p.mouse.move(box.x + box.width * 0.85 + 3, box.y + box.height * 0.6);
          await tip.waitFor({ state: "visible", timeout: 3000 }).catch(() => {});
          assert(await tip.isVisible(), `${metric}: the tooltip shows; page errors ${JSON.stringify(errors)}`);
          const text = await tip.textContent();
          for (const name of ["glm-5.3 · Zhipu", "glm-5.3 · ZCode"]) assert(text.includes(name), `${metric}: the tooltip names ${name}: ${text}`);
          // and goes when the pointer leaves the chart
          await p.mouse.move(box.x + box.width / 2, box.y - 40);
          await tip.waitFor({ state: "hidden", timeout: 3000 }).catch(() => {});
          assert(!(await tip.isVisible()), `${metric}: the tooltip goes when the pointer leaves`);
        }
        assert.deepEqual(errors, []);
      });
    }
  });
}
