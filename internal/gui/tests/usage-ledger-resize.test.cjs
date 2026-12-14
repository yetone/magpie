// Run with Node's test runner and Playwright on the module path; see README.md.
// The Requests page keeps up with a window being resized (Jiabubu on
// Discord: it redrew slowly while the window was dragged). Each frame of
// the drag fit the hundred rows' table from its first step again, every
// step restyling all of them and laying them out, and set a custom
// property on the table's box that nothing read, which restyled every row
// once more; the chart was put into its plot twice, which in WebKit took
// its hundreds of shapes out and back. Now a width at the step the table
// was already at changes nothing on it, the box gets no inherited value,
// and the chart goes in once. What is fit is still the least that fits,
// at each width a window narrowing and widening again passes. Every
// language, both engines; no backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = Date.now();
const MODELS = ["claude-opus-5", "claude-sonnet-5", "gpt-6-sol", "gpt-6-luna", "glm-5p3", "kimi-k3", "deepseek-v4", "gemini-3-pro", "qwen-4-coder", "grok-5"];
const PROVS = [["anthropic", "Claude"], ["codex", "Codex"], ["relay", "Relay"], ["zhipu", "Zhipu"]];
// a busy month: a day's column of each model, a hundred rows on the page
const part = (i) => ({ calls: 20 + i, input: 4000 * (i + 1), output: 900 * (i + 1), cache_read: 90000 * (i + 1), cache_write: 800, cost: 0.4 + i / 10, timed: 18 + i, ttft_ms: (18 + i) * 1200, decode_ms: (18 + i) * 9000, decode_out: (18 + i) * 800 });
const day0 = new Date(now);
day0.setHours(0, 0, 0, 0);
const SERIES = Array.from({ length: 30 }, (_, d) => {
  const by = { model: Object.fromEntries(MODELS.map((m, i) => [m, part((i + d) % 7)])) };
  const sum = Object.values(by.model).reduce((a, x) => { for (const k in x) a[k] = (a[k] || 0) + x[k]; return a; }, {});
  const at = new Date(day0);
  at.setDate(at.getDate() - 29 + d);
  return { label: String(at.getDate()), time: at.toISOString(), ...sum, by };
});
const BY = { model: MODELS.map((m, i) => ({ id: m, name: m, ...part(i) })) };
const ROWS = Array.from({ length: 100 }, (_, i) => {
  const [provider, providerName] = PROVS[i % PROVS.length];
  return {
    t: new Date(now - i * 47e3).toISOString(), agent: "claude", agentName: "Claude Code", icon: "claudecode-color", provider, providerName,
    model: MODELS[i % MODELS.length], req: MODELS[i % MODELS.length], in: 1200 + i, out: 300 + i * 7, cache_read: 90000 + i * 13, cache_write: 900,
    ms: 4000 + i * 77, ttft_ms: 900 + i * 11, sent_ms: 40, status: i % 17 ? 200 : 429, err: i % 17 ? "" : "rate limited", cost: 0.02 + i / 1000, priced: true,
    effort: i % 2 ? "high" : "", rid: "req_" + i, ep: "/v1/messages",
  };
});

function server(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" }, fx: { rate: 7.2, at: new Date().toISOString() } });
    if (url.pathname === "/api/usage/requests") {
      return json({ period: url.searchParams.get("period"), bucket: "day", series: SERIES, by: BY, rows: ROWS, offset: 0, total: 4200, calls: 4200, errors: 60, input: 5e6, output: 2e6, cache_read: 9e7, cache_write: 1e5, cost: 123.4, unpriced: 0, agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color" }], providers: PROVS.map(([id, name]) => ({ id, name, icon: "generic" })) });
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 0, errors: 0, input: 0, output: 0, reasoning: 0, unpriced: 0, cost: 0, bucket: "day", series: [], agents: [], models: [], path: "" });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], models: [], gateway: { running: false } });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const STEPS = ["tight", "tighter", "tight2"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the Requests page keeps up with a window being resized", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(lang, async () => {
        const errors = [];
        const ctx = await browser.newContext({ viewport: { width: 1600, height: 800 }, reducedMotion: "reduce" });
        t.after(() => ctx.close());
        const p = await ctx.newPage();
        p.setDefaultTimeout(5000);
        p.setDefaultNavigationTimeout(60000);
        p.on("pageerror", (e) => errors.push(e.message));
        await p.route("**/*", server(lang));
        await p.goto("http://magpie.test/");
        await p.locator('[data-view="usage"]').first().click();
        await p.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
        await p.locator("#ledWrap .led tbody tr.led-row").nth(ROWS.length - 1).waitFor({ timeout: 15000 });
        await p.locator("#ledChart svg rect.col").first().waitFor();
        // a resize is told on the frame after it, and fit on the frame after
        // that: four frames on, it is done
        const settled = () => p.evaluate(() => new Promise((r) => {
          let n = 4;
          const next = () => (--n ? requestAnimationFrame(next) : r());
          requestAnimationFrame(next);
        }));
        await settled();
        // what a resize changes: the table's steps, the box's own style,
        // and the chart's shapes going in and out of the plot
        await p.evaluate(() => {
          const seen = (window.__seen = { cls: 0, style: [], svgOut: 0, svgIn: 0 });
          const mo = (window.__mo = new MutationObserver((rs) => window.__take(rs)));
          window.__take = (rs) => {
            for (const r of rs) {
              if (r.type === "attributes" && r.attributeName === "class" && r.target.matches?.("table.led")) seen.cls++;
              if (r.type === "attributes" && r.attributeName === "style" && r.target.id === "ledWrap") seen.style.push(r.target.getAttribute("style") || "");
              if (r.type === "childList" && r.target.classList?.contains("plot")) {
                seen.svgOut += [...r.removedNodes].filter((n) => n.tagName === "svg").length;
                seen.svgIn += [...r.addedNodes].filter((n) => n.tagName === "svg").length;
              }
            }
          };
          mo.observe(document.querySelector("#view-usage"), { subtree: true, attributes: true, attributeFilter: ["class", "style"], childList: true });
        });
        const look = () => p.evaluate((steps) => {
          window.__take(window.__mo.takeRecords());
          const wrap = document.querySelector("#ledWrap"), table = wrap.querySelector("table.led");
          const level = steps.filter((c) => table.classList.contains(c)).length;
          const over = () => wrap.scrollWidth > wrap.clientWidth + 1;
          const fits = !over();
          // the step before this one, put back for a moment: it must not fit
          let less = null;
          if (level) {
            const c = steps[level - 1];
            table.classList.remove(c);
            less = !over();
            table.classList.add(c);
            window.__mo.takeRecords(); // this look's own, not the page's
          }
          const seen = window.__seen;
          const out = { level, fits, less, cls: seen.cls, svgOut: seen.svgOut, svgIn: seen.svgIn, style: seen.style.slice(), fitW: wrap.dataset.fitW, w: String(wrap.clientWidth) };
          seen.cls = 0;
          seen.style.length = 0;
          return out;
        }, STEPS);
        await look();

        const widths = [];
        for (let w = 1600; w >= 700; w -= 30) widths.push(w);
        for (let w = 730; w <= 1600; w += 30) widths.push(w);
        const said = [];
        let was = (await look()).level;
        const fitAt = [];
        for (const w of widths) {
          await p.setViewportSize({ width: w, height: 800 });
          await settled();
          const s = await look();
          said.push(`${w}:${s.level}/${s.cls}`);
          // the least that fits: each step only when the one before is too wide
          assert(s.fits || s.level === STEPS.length, `fits at ${w}: ${said.join(" ")}`);
          if (s.level) assert.equal(s.less, false, `the step before fits at ${w}, so this one isn't needed: ${said.join(" ")}`);
          // a width at the step the table was at changes nothing on it
          if (s.level === was) assert.equal(s.cls, 0, `the table's steps were set again at ${w}, at the step it had: ${said.join(" ")}`);
          // and the table's box is given nothing every row would inherit
          for (const st of s.style) assert(!/--/.test(st), `a custom property set on the table's box at ${w}: ${st}`);
          fitAt.push([w, s.fitW, s.w]);
          was = s.level;
        }
        // each width says the width it was fit at, which tests wait on
        for (const [w, fitW, cw] of fitAt) assert.equal(fitW, cw, `data-fit-w at ${w}`);
        assert(new Set(said.map((x) => x.split(":")[1].split("/")[0])).size > 1, "the sweep crossed steps: " + said.join(" "));
        // the chart was drawn again at the new widths, each time put in once
        const chart = await p.evaluate(() => (window.__take(window.__mo.takeRecords()), { ...window.__seen, svgs: document.querySelectorAll("#ledChart .plot svg").length }));
        assert(chart.svgIn > 0, "the chart was drawn again as the window changed");
        assert.equal(chart.svgOut, 0, "the chart was taken out of its plot and put back");
        assert.equal(chart.svgs, 1);
        assert.deepEqual(errors, []);
      });
    }
  });
}
