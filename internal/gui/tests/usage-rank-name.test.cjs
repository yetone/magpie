// Run with Node's test runner and Playwright on the module path; see README.md.
// The Usage page's ranking beside the chart, by Speed (tmr11235 on X:
// "这里右侧模型信息展示不全，根本看不到这是什么模型"): each row said its speed
// and how many replies that was of, "185 token/秒 · 352 次计时", beside the
// model's name, and in the 272px column that left the name "claud…". Now
// only the speed is beside the name; its count, and the other speed of a
// row with both, lead the line of figures under it, and a name too long to
// have the speed beside it keeps the line, the speed going under it. Every
// row's model is read whole (the name's part before " · provider"), its
// full name is its title, and the speed isn't cut. Every language, the column
// beside the chart and the ranking under it in a narrow window, both
// engines; no backend, the API is faked. MAGPIE_ASSETS runs it on other
// assets (the code before the fix, to see it fail).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const reader = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const H = 3600e3;
const hour = (i) => new Date(Math.floor(now / H) * H - i * H).toISOString();

const row = (i, provider, providerName, model) => ({
  route_id: 900 + i, t: new Date(now - (i + 1) * 60e3).toISOString(), agent: "claude", agentName: "Claude Code", icon: "claudecode-color",
  provider, providerName, req: model, model, served: model, in: 1000, out: 500, cache_read: 0, cache_write: 0,
  ms: 2000, ttft_ms: 300, status: 200, rid: "req_" + i, ep: "/v1/messages", cost: 0.01, priced: true,
});
// the reporter's three: a speed measured on n replies (decode_n), each of
// their tokens over their time; the last also read from session files, with
// more of those (floor_n) than measured, so its floor is its figure
const share = (id, name, icon, n, tps, more) => ({
  id, name, icon, calls: 2 * n, errors: 3, input: 900000, output: 300000, cache_read: 2000000, cache_write: 0, cost: 1.91,
  timed: n, ttft_ms: n * 8400, decode_n: n, decode_out: tps * 10 * n, decode_ms: 10000 * n, ...more,
});
const OPUS = share("claude/claude-opus-4-6", "claude-opus-4-6 · Claude", "claude-color", 168, 244);
const GEMINI = share("antigravity/gemini-3-pro-preview", "gemini-3-pro-preview · Antigravity", "antigravity-color", 868, 221);
const SONNET = share("claude/claude-sonnet-4-5-20250929", "claude-sonnet-4-5-20250929 · Claude", "claude-color", 352, 185, { floor_n: 400, floor_out: 400 * 2000, floor_ms: 400 * 10000 });
const MODELS = [OPUS, GEMINI, SONNET];
const part = (x) => ({ calls: x.calls, tokens: x.output, cost: x.cost, timed: x.timed, ttft_ms: x.ttft_ms, decode_n: x.decode_n, decode_ms: x.decode_ms, decode_out: x.decode_out });

function ledger(q) {
  const rows = [row(0, "claude", "Claude", "claude-opus-4-6"), row(1, "antigravity", "Antigravity", "gemini-3-pro-preview"), row(2, "claude", "Claude", "claude-sonnet-4-5-20250929")];
  const sum = (k) => MODELS.reduce((a, x) => a + (x[k] || 0), 0);
  const timing = { timed: sum("timed"), ttft_ms: sum("ttft_ms"), decode_n: sum("decode_n"), decode_ms: sum("decode_ms"), decode_out: sum("decode_out") };
  return {
    period: q.get("period"), rows, offset: 0, total: rows.length, calls: sum("calls"), errors: sum("errors"),
    input: sum("input"), output: sum("output"), cache_read: sum("cache_read"), cache_write: 0, cost: sum("cost"), unpriced: 0, ...timing,
    by: {
      model: MODELS.map((x) => ({ ...x, id: x.id.split("/")[1], name: undefined, icon: undefined })),
      modelAt: MODELS,
      provider: [{ ...OPUS, id: "claude", name: "Claude" }, { ...GEMINI, id: "antigravity", name: "Antigravity" }],
    },
    bucket: "hour",
    series: [{
      label: "", time: hour(0), calls: sum("calls"), input: sum("input"), output: sum("output"), ...timing,
      by: { modelAt: Object.fromEntries(MODELS.map((x) => [x.id, part(x)])), model: Object.fromEntries(MODELS.map((x) => [x.id.split("/")[1], part(x)])) },
    }],
    agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color" }],
    providers: [{ id: "claude", name: "Claude", icon: "claude-color" }, { id: "antigravity", name: "Antigravity", icon: "antigravity-color" }],
  };
}

function server(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/usage/requests") return json(ledger(url.searchParams));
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

// the split and the metric as each language names them, and what the
// first row (Opus, measured only) says beside its name and leads its
// figures with
const L = {
  en: { split: "Model · provider", speed: "Speed", head: "244 tok/s", count: "168 timed replies" },
  zh: { split: "模型 · 供应商", speed: "速度", head: "244 token/秒", count: "168 次计时" },
  "zh-TW": { split: "模型 · 供應商", speed: "速度", head: "244 token/秒", count: "168 次計時" },
  ja: { split: "モデル · プロバイダ", speed: "速度", head: "244 トークン/秒", count: "計測 168 件" },
  de: { split: "Modell · Anbieter", speed: "Tempo", head: "244 Token/s", count: "168 gemessene Antworten" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the ranking by speed reads each model whole", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(L)) {
      // beside the chart (its 272px column), and under it in a narrow window
      for (const width of [1100, 900, 600]) {
        const w = L[lang];
        await t.test(lang + " " + width, async () => {
          const errors = [];
          const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
          const p = await ctx.newPage();
          p.setDefaultTimeout(5000);
          p.setDefaultNavigationTimeout(60000);
          p.on("pageerror", (e) => errors.push(e.message));
          await p.route("**/*", server(lang));
          await p.goto("http://magpie.test/");
          await p.locator('[data-view="usage"]').first().click();
          await p.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
          await p.locator("#ledWrap .led tbody tr").first().waitFor();
          await p.waitForTimeout(300);
          const splitOpt = p.locator("#ledSplit .opt").filter({ hasText: w.split });
          assert.equal(await splitOpt.count(), 1, "the split's name in " + lang);
          await reader.click(p, splitOpt);
          const metricOpt = p.locator("#ledMetric .opt").filter({ hasText: w.speed });
          assert.equal(await metricOpt.count(), 1, "the metric's name in " + lang);
          await reader.click(p, metricOpt);
          await p.waitForFunction(() => document.querySelectorAll("#ledRank button.rk").length === 3);
          await p.waitForTimeout(150);

          const rows = await p.locator("#ledRank button.rk").evaluateAll((bs) => bs.map((b) => {
            const nm = b.querySelector(".rk-nm"), val = b.querySelector(".rk-val");
            const node = document.createTreeWalker(nm, NodeFilter.SHOW_TEXT).nextNode();
            // the model's part of the name, "claude-opus-4-6" of
            // "claude-opus-4-6 · Claude": where its last letter is drawn,
            // against where the name's box is cut off
            const model = nm.textContent.split(" · ")[0], r = document.createRange();
            r.setStart(node, 0);
            r.setEnd(node, model.length);
            return {
              name: nm.textContent, title: nm.title, model, modelEnd: r.getBoundingClientRect().right, nameEnd: node.parentElement.getBoundingClientRect().right,
              val: val.textContent.trim(), valCut: val.scrollWidth > val.clientWidth + 1, b: b.querySelector(".rk-b").textContent,
              // the figure stays in its row, beside the name or under it
              valOut: val.getBoundingClientRect().right > b.getBoundingClientRect().right + 0.5,
              under: val.getBoundingClientRect().top >= nm.getBoundingClientRect().bottom - 0.5,
            };
          }));
          assert.deepEqual(rows.map((r) => r.name), ["claude-opus-4-6 · Claude", "gemini-3-pro-preview · Antigravity", "claude-sonnet-4-5-20250929 · Claude"]);
          for (const r of rows) {
            assert(r.modelEnd <= r.nameEnd + 0.5, `${lang} ${width}: "${r.model}" is cut off at ${Math.round(r.nameEnd)}px, ${Math.round(r.modelEnd - r.nameEnd)}px short (beside "${r.val}")`);
            assert.equal(r.title, r.name, "the whole name on hover");
            assert(!r.valCut && !r.valOut, "the speed is read whole, in its row: " + r.val);
          }
          // the speed alone beside the name, its count leading the figures
          assert.equal(rows[0].val, w.head);
          assert(!rows[0].under, "a model that fits has its speed beside it");
          // where the rows are as wide as the window, every one has it beside it
          if (width < 861) assert.deepEqual(rows.map((r) => r.under), [false, false, false]);
          assert(rows[0].b.startsWith(w.count + " · "), "the count leads the line of figures: " + rows[0].b);
          // a row with both: its floor's figure beside it, the measured one under it
          assert(rows[2].val.startsWith("≥"), "the floor of more replies is the figure: " + rows[2].val);
          assert(rows[2].b.includes("185") && rows[2].b.includes("400"), "both counts and the measured speed under it: " + rows[2].b);
          // and the figures' title still says what each is of
          assert(await p.locator("#ledRank button.rk").first().locator(".rk-of").getAttribute("title"));
          if (process.env.ARTIFACT_DIR) {
            await p.locator("#ledRank").evaluate((e) => e.scrollIntoView({ block: "center" }));
            await p.waitForTimeout(100);
            await p.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `rank-${engine}-${lang}-${width}.png`) });
          }
          assert.deepEqual(errors, []);
          await ctx.close();
        });
      }
    }
  });
}
