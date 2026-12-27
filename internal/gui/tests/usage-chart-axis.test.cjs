// Run with Node's test runner and Playwright on the module path; see README.md.
// The usage chart's side labels (the window's Requests tab and the tray
// panel's Usage tab) keep the card's padding: the plot starts where the widest
// label ends, so "8000 万", "125 亿", "¥9000" stand as far in from the card's
// edge as its tabs and its ranking do, and none is cut off or runs past the
// card — for tokens, cost in dollars and in yuan, and requests, small and
// large, wide and narrow. The axis ends at the first step that holds the
// highest column, so no more than a quarter of the plot is empty over it: a
// peak of 2.1B had an axis to 4B (Threo9_ on X). As lines, each of which starts
// at zero, it holds the highest line, "Other" too, not their sum: a cost of
// $390 a line had an axis to $800 (Threo9_ again). English and Chinese; no
// backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const midnight = new Date();
midnight.setHours(0, 0, 0, 0);

// a day by the hour of one provider, scaled: tokens, cost and calls an hour
function page(scale) {
  const per = { tokens: 7e7 * scale, cost: 1.2 * scale, calls: Math.max(1, Math.round(900 * scale)) };
  const split = (tokens) => ({ input: tokens * 0.01, output: tokens * 0.005, cache_write: tokens * 0.05, cache_read: tokens * 0.935 });
  const series = Array.from({ length: 24 }, (_, h) => {
    const on = h >= 2 ? 1 : 0;
    const part = { calls: per.calls * on, tokens: per.tokens * on, cost: per.cost * on };
    const by = { provider: { zcode: part }, agent: { claude: part }, model: { "glm-5": part } };
    return { label: String(h), time: new Date(midnight.getTime() + h * 3600e3).toISOString(), calls: part.calls, errors: 0, ...split(part.tokens), cost: part.cost, by };
  });
  const sum = (k) => series.reduce((a, p) => a + p[k], 0);
  const tot = { calls: sum("calls"), errors: 0, input: sum("input"), output: sum("output"), cache_write: sum("cache_write"), cache_read: sum("cache_read"), reasoning: 0, cost: sum("cost"), unpriced: 0 };
  const share = (id, name, icon) => ({ id, name, icon, ...tot });
  return {
    period: "today", rows: [], offset: 0, total: 1, ...tot, bucket: "hour", series,
    by: { provider: [share("zcode", "ZCode", "generic")], agent: [share("claude", "Claude Code", "claudecode-color")], model: [share("glm-5", "glm-5", "")] },
    agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color" }], providers: [{ id: "zcode", name: "ZCode", icon: "generic" }],
  };
}

function serve(lang, currency, scale, web) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", currency }, fx: { rate: 7.2, at: new Date().toISOString() } });
    if (url.pathname === "/api/usage/requests") return json(page(scale));
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 1, errors: 0, input: 1, output: 1, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 0, cost: 1, bucket: "day", series: [], agents: [], models: [] });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// where the side labels are against their card: each label's box, the card's
// padded inside, where the plot starts (the grid's left end), and whether
// anything in the card runs past it
async function measure(p, card) {
  return p.locator(card).first().evaluate((c) => {
    const r = c.getBoundingClientRect(), cs = getComputedStyle(c);
    const inner = { left: r.left + parseFloat(cs.paddingLeft) + parseFloat(cs.borderLeftWidth), right: r.right - parseFloat(cs.paddingRight) - parseFloat(cs.borderRightWidth) };
    const svg = c.querySelector(".led-chart svg");
    const labs = [...svg.querySelectorAll("text.axis[text-anchor=end]")].map((x) => ({ text: x.textContent, ...x.getBoundingClientRect().toJSON() }));
    const grid = Math.min(...[...svg.querySelectorAll(".grid")].map((g) => g.getBoundingClientRect().left));
    const out = [...c.querySelectorAll("svg text, svg rect.col")].filter((e) => { const b = e.getBoundingClientRect(); return b.width && (b.left < r.left - 0.5 || b.right > r.right + 0.5); }).map((e) => e.textContent || e.tagName);
    const ref = c.querySelector(".led-bar .segs, .led-bar").getBoundingClientRect().left;
    const lines = [...svg.querySelectorAll(".grid")].map((g) => g.getBoundingClientRect().top);
    const peak = Math.min(...[...svg.querySelectorAll("rect.col")].map((x) => x.getBoundingClientRect().top));
    return { inner, labs, grid, out, ref, lines, peak, sideways: document.documentElement.scrollWidth > innerWidth + 1 };
  });
}

function check(m, what) {
  const texts = m.labs.map((l) => l.text);
  assert(texts.length >= 2 && texts.length <= 7, `${what}: one to six steps over the zero: ${texts}`);
  assert.equal(m.lines.length, texts.length, what + ": a line to each label");
  const top = Math.min(...m.lines), bottom = Math.max(...m.lines), empty = (m.peak - top) / (bottom - top);
  assert(empty > -0.01 && empty < 0.26, `${what}: ${Math.round(empty * 100)}% of the plot is empty over the highest column: ${texts}`);
  // a cost under a cent reads $0.00 on every line
  if (!/^[$¥]/.test(texts[0])) assert.equal(new Set(texts).size, texts.length, `${what}: a label twice: ${texts}`);
  for (const l of m.labs) {
    assert(l.width > 0, `${what}: "${l.text}" is drawn`);
    assert(l.left >= m.inner.left - 0.5, `${what}: "${l.text}" starts at ${l.left.toFixed(1)}, left of the card's padding at ${m.inner.left.toFixed(1)}`);
    assert(l.right <= m.grid + 0.5, `${what}: "${l.text}" runs into the plot (${l.right.toFixed(1)} > ${m.grid.toFixed(1)})`);
  }
  // as far in as the tabs above it
  const widest = Math.min(...m.labs.map((l) => l.left));
  assert(widest >= m.ref - 1.5, `${what}: the widest label at ${widest.toFixed(1)}, the tabs at ${m.ref.toFixed(1)}`);
  assert.deepEqual(m.out, [], what + ": past the card");
  assert(!m.sideways, what + ": the page scrolls sideways");
}

const CASES = [
  // scale, currency: tokens 8000 万 / 80M, cost $1.5 → ¥10, requests 1000
  [1, "usd"], [1, "cny"],
  // large: 125 亿 tokens, $250 / ¥2000 an hour, 2 万 requests
  [150, "usd"], [150, "cny"],
  // just past a round number: 2.1B tokens, $36, 27000 requests
  [30, "usd"],
  // small: 5000 tokens, cents
  [0.00007, "usd"],
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the usage chart's side labels keep the card's padding", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const shots = process.env.ARTIFACT_DIR;
    if (shots) await fs.mkdir(shots, { recursive: true });

    for (const lang of ["en", "zh"]) {
      await t.test(lang + ", the window's Requests tab", async () => {
        for (const [scale, currency] of CASES) {
          for (const width of [1180, 560]) {
            const ctx = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
            const p = await ctx.newPage();
            const errors = [];
            p.setDefaultTimeout(5000);
            p.setDefaultNavigationTimeout(60000);
            p.on("pageerror", (e) => errors.push(e.message));
            await p.route("**/*", serve(lang, currency, scale, false));
            await p.goto("http://magpie.test/");
            await p.locator('[data-view="usage"]').first().click();
            await p.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
            await p.locator("#ledChart svg").waitFor();
            for (let i = 0; i < 3; i++) {
              await p.locator("#ledMetric .opt").nth(i).click();
              await p.locator("#ledChart svg").waitFor();
              check(await measure(p, ".led-trend"), `${lang} ${width} ${scale} ${currency} metric ${i}`);
            }
            if (shots && (scale === 1 || scale === 30)) await p.locator(".led-trend").screenshot({ path: path.join(shots, `axis-${engine}-${lang}-${currency}-${scale}-${width}.png`) });
            assert.deepEqual(errors, []);
            await ctx.close();
          }
        }
      });

      await t.test(lang + ", the tray panel", async () => {
        for (const [scale, currency] of CASES) {
          for (const width of [440, 340]) {
            const ctx = await browser.newContext({ viewport: { width, height: 560 }, reducedMotion: "reduce" });
            const p = await ctx.newPage();
            const errors = [];
            p.setDefaultTimeout(5000);
            p.setDefaultNavigationTimeout(60000);
            p.on("pageerror", (e) => errors.push(e.message));
            await p.route("**/*", serve(lang, currency, scale, true));
            await p.goto("http://magpie.test/?mode=panel");
            await p.locator('[data-ptab="stats"]').click();
            await p.locator("#panelUsage .pu-card .led-chart svg").waitFor();
            for (let i = 0; i < 3; i++) {
              await p.locator("#panelUsage .pu-card .led-bar .opt").nth(i).click();
              await p.locator("#panelUsage .pu-card .led-chart svg").waitFor();
              check(await measure(p, "#panelUsage .pu-card"), `panel ${lang} ${width} ${scale} ${currency} metric ${i}`);
            }
            if (shots && (scale === 1 || scale === 30)) await p.locator("#panelUsage .pu-card").screenshot({ path: path.join(shots, `axis-${engine}-${lang}-${currency}-${scale}-panel-${width}.png`) });
            assert.deepEqual(errors, []);
            await ctx.close();
          }
        }
      });
    }

    await t.test("each step reads as what it is", async () => {
      for (const [scale, metric, want] of [
        [30, 0, "2.50B 2.00B 1.50B 1.00B 500M 0"],
        [30, 1, "$40 $30 $20 $10 $0.00"],
        [0.00007, 2, "1 0"],
        [0.0035, 2, "3 2 1 0"],
        [0.18, 0, "15M 10M 5.0M 0"],
      ]) {
        const ctx = await browser.newContext({ viewport: { width: 1180, height: 760 }, reducedMotion: "reduce" });
        const p = await ctx.newPage();
        p.setDefaultTimeout(5000);
        p.setDefaultNavigationTimeout(60000);
        await p.route("**/*", serve("en", "usd", scale, false));
        await p.goto("http://magpie.test/");
        await p.locator('[data-view="usage"]').first().click();
        await p.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
        await p.locator("#ledChart svg").waitFor();
        await p.locator("#ledMetric .opt").nth(metric).click();
        await p.locator("#ledChart svg").waitFor();
        assert.equal((await p.locator("#ledChart svg text.axis[text-anchor=end]").allTextContents()).join(" "), want, `scale ${scale}, metric ${metric}`);
        await ctx.close();
      }
    });
  });
}

// ten models with a steady hour each, so the ranking's top and "Other" are
// all drawn; big: "Other" is the highest of them
function manyPage(big) {
  const rate = Array.from({ length: 10 }, (_, i) => (big && i > 5 ? 0.6 : 1 - i * 0.08));
  const unit = { calls: 900, tokens: 1e9, cost: 390, up_bytes: 6e7, down_bytes: 1e7 };
  const part = (r) => Object.fromEntries(Object.entries(unit).map(([k, v]) => [k, k === "calls" ? Math.round(v * r) : v * r]));
  const whole = (ps) => { const s = {}; for (const p of ps) for (const k in p) s[k] = (s[k] || 0) + p[k]; return s; };
  const split = (n) => ({ input: n * 0.01, output: n * 0.005, cache_write: n * 0.05, cache_read: n * 0.935 });
  const ids = rate.map((_, i) => "model-" + i), hour = whole(rate.map(part));
  const series = Array.from({ length: 24 }, (_, h) => ({ label: String(h), time: new Date(midnight.getTime() + h * 3600e3).toISOString(), errors: 0, ...hour, ...split(hour.tokens),
    by: { model: Object.fromEntries(ids.map((id, i) => [id, part(rate[i])])), provider: {}, agent: {} } }));
  const day = (p) => { const o = {}; for (const k in p) o[k] = p[k] * 24; return { ...o, errors: 0, reasoning: 0, unpriced: 0, ...split(o.tokens) }; };
  return { period: "today", rows: [], offset: 0, total: 1, bucket: "hour", series, ...day(hour), agents: [], providers: [],
    by: { model: ids.map((id, i) => ({ id, name: id, icon: "", ...day(part(rate[i])) })), provider: [], agent: [] } };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const big of [false, true]) {
    test(`${engine}: as lines, the axis holds the highest line${big ? ', "Other"' : ""}, not their sum`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const p = await (await browser.newContext({ viewport: { width: 1180, height: 760 }, reducedMotion: "reduce" })).newPage();
      p.setDefaultTimeout(5000);
      p.setDefaultNavigationTimeout(60000);
      const errors = [];
      p.on("pageerror", (e) => errors.push(e.message));
      await p.addInitScript(() => localStorage.setItem("magpie.ledChart", "line"));
      const api = serve("en", "usd", 1, false);
      await p.route("**/*", (route) => new URL(route.request().url()).pathname === "/api/usage/requests" ? route.fulfill({ json: manyPage(big) }) : api(route));
      await p.goto("http://magpie.test/");
      await p.locator('[data-view="usage"]').first().click();
      await p.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
      await p.locator("#ledChart svg").waitFor();
      const model = p.locator("#ledSplit .opt", { hasText: "Model" });
      if (await model.count()) await model.first().click();
      const seen = async () => p.locator("#ledChart svg").evaluate((svg) => {
        const lines = [...svg.querySelectorAll(".grid")].map((g) => g.getBoundingClientRect().top);
        const marks = [...svg.querySelectorAll(".col.ln path.line, rect.col")].map((x) => x.getBoundingClientRect().top);
        return { top: Math.min(...lines), bottom: Math.max(...lines), peak: Math.min(...marks), drawn: svg.querySelectorAll(".col.ln").length, other: !!svg.querySelector('.col.ln[data-k="\\0other"], .col.ln[data-k$="other"]'),
          labels: [...svg.querySelectorAll("text.axis[text-anchor=end]")].map((x) => x.textContent) };
      });
      const names = await p.locator("#ledMetric .opt").allTextContents();
      for (const name of ["Tokens", "Cost", "Requests", "Traffic"]) {
        const at = names.findIndex((n) => n.trim() === name);
        assert(at >= 0, `${name} is a metric: ${names}`);
        await p.locator("#ledMetric .opt").nth(at).click();
        await p.locator("#ledChart svg .col.ln").first().waitFor();
        const m = await seen(), empty = (m.peak - m.top) / (m.bottom - m.top);
        assert(m.drawn > 2 && m.other, `${name}: each model's line and Other's (${m.drawn})`);
        assert(empty > -0.03 && empty < 0.26, `${name}: ${Math.round(empty * 100)}% of the plot is empty over the highest line: ${m.labels}`);
      }
      if (process.env.ARTIFACT_DIR) await p.locator(".led-trend").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `axis-lines-${engine}-${big ? "other" : "top"}.png`) });
      // columns stack: their axis holds the sum again
      await p.locator("#ledStyle .opt").first().click();
      await p.locator("#ledChart svg rect.col").first().waitFor();
      const c = await seen(), over = (c.peak - c.top) / (c.bottom - c.top);
      assert(over > -0.01 && over < 0.26, `columns: ${Math.round(over * 100)}% empty: ${c.labels}`);
      assert.deepEqual(errors, []);
    });
  }
}
