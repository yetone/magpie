// Run with Node's test runner and Playwright on the module path; see README.md.
// The Usage page's ranking beside the chart folds the ones past the chart's
// colours into one "Other (N)" row (connor_yang on Discord: which providers
// are Other, what is 7, can it show every real name?). The row is the
// chart's grey bucket still, and it now opens: a click, Enter or Space
// shows each folded one's own row under it, by its real name and figures,
// in the faint swatch, and a click on one of those lists only its requests
// as a top row's does. A click again folds them. It stays open through the
// ranking's redraws (a pick, a change of metric) for the same split, not
// across splits. Its title names the first ten it holds, then "…". Both
// engines, English and Chinese, beside the chart and in a narrow window;
// no backend, the API is faked. MAGPIE_ASSETS runs it on other assets (the
// code before the change, to see it fail).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const reader = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const H = 3600e3;
const hour = new Date(Math.floor(now / H) * H).toISOString();

// 19 providers, the most first: 7 told apart, 12 folded into Other
const share = (i) => ({
  id: "p" + i, name: "Relay " + String.fromCharCode(65 + i), icon: "generic", calls: 200 - i * 10, errors: 0,
  input: (20 - i) * 1e5, output: (20 - i) * 1e4, cache_read: 0, cache_write: 0, cost: (20 - i) / 10,
});
const PROVIDERS = Array.from({ length: 19 }, (_, i) => share(i));
const MODELS = [
  { id: "glm-5", calls: 1000, input: 9e6, output: 9e5, cache_read: 0, cache_write: 0, cost: 9 },
  { id: "kimi-k3", calls: 900, input: 8e6, output: 8e5, cache_read: 0, cache_write: 0, cost: 8 },
];
const part = (x) => ({ calls: x.calls, tokens: x.input + x.output, input: x.input, output: x.output, cost: x.cost });
const ROWS = [{ route_id: 900, t: new Date(now - 60e3).toISOString(), agent: "claude", agentName: "Claude Code", icon: "claudecode-color",
  provider: "p0", providerName: "Relay A", req: "glm-5", model: "glm-5", served: "glm-5", in: 1000, out: 500, cache_read: 0, cache_write: 0,
  ms: 2000, status: 200, rid: "req_0", ep: "/v1/messages", cost: 0.01, priced: true }];

function ledger(q) {
  const sum = (k) => PROVIDERS.reduce((a, x) => a + (x[k] || 0), 0);
  return {
    period: q.get("period"), rows: ROWS, offset: 0, total: ROWS.length, calls: sum("calls"), errors: 0,
    input: sum("input"), output: sum("output"), cache_read: 0, cache_write: 0, cost: sum("cost"), unpriced: 0,
    // a dimension's cells are counted with its own filter cleared, so a
    // pick keeps every provider in the ranking
    by: { provider: PROVIDERS, model: MODELS },
    bucket: "hour",
    series: [{ label: "", time: hour, calls: sum("calls"), input: sum("input"), output: sum("output"), cost: sum("cost"),
      by: { provider: Object.fromEntries(PROVIDERS.map((x) => [x.id, part(x)])), model: Object.fromEntries(MODELS.map((x) => [x.id, part(x)])) } }],
    agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color" }],
    providers: PROVIDERS.map((x) => ({ id: x.id, name: x.name, icon: x.icon })),
  };
}

function server(lang, asked) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/usage/requests") { asked.push(url.searchParams); return json(ledger(url.searchParams)); }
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

// the Other row's name in each language
const L = { en: "Other (12)", zh: "其他（12 项）" };
const SPLIT = { model: 0, provider: 2 };

// a row of the ranking brought wholly into sight as a reader would: the
// ranking into the page's view, then the wheel over it, which scrolls the
// ranking, or the page where the ranking doesn't scroll
async function reach(p, row) {
  const rank = p.locator("#ledRank"), view = p.locator("#view-usage");
  await reader.inView(p, rank);
  for (let i = 0; i < 80; i++) {
    const [r, b, v] = [await rank.boundingBox(), await row.boundingBox(), await view.boundingBox()];
    const top = Math.max(r.y, v.y), bottom = Math.min(r.y + r.height, v.y + v.height);
    if (b.y >= top - 0.5 && b.y + b.height <= bottom + 0.5) return p.waitForTimeout(100);
    await p.mouse.move(r.x + r.width / 2, (top + bottom) / 2);
    await p.mouse.wheel(0, b.y < top ? -40 : 40);
    await p.waitForTimeout(40);
  }
  throw new Error("the row did not come into sight: " + JSON.stringify([await rank.boundingBox(), await row.boundingBox(), await view.boundingBox()]));
}
// pressed where it is
async function press(p, row) {
  await reach(p, row);
  const at = await row.boundingBox();
  await p.mouse.click(at.x + at.width / 2, at.y + at.height / 2);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the ranking's Other row opens to every one it folds", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(L)) {
      for (const width of [1100, 600]) {
        await t.test(lang + " " + width, async () => {
          const errors = [], asked = [];
          const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
          const p = await ctx.newPage();
          p.setDefaultTimeout(5000);
          p.setDefaultNavigationTimeout(60000);
          p.on("pageerror", (e) => errors.push(e.message));
          await p.route("**/*", server(lang, asked));
          await p.goto("http://magpie.test/");
          await p.locator('[data-view="usage"]').first().click();
          await p.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
          await p.locator("#ledWrap .led tbody tr").first().waitFor();
          await reader.click(p, p.locator("#ledSplit .opt").nth(SPLIT.provider));
          const rows = p.locator("#ledRank button.rk"), other = p.locator("#ledRank .rk-other");
          const count = (n) => p.waitForFunction((n) => document.querySelectorAll("#ledRank button.rk").length === n, n)
            .catch(async (e) => { throw new Error(`${n} rows, not ${JSON.stringify(await names())}: ${e.message}`); });
          const names = () => rows.evaluateAll((bs) => bs.map((b) => b.querySelector(".rk-nm").textContent));
          const open = () => other.getAttribute("aria-expanded");
          await count(8);

          // folded: the chart's seven, then Other, which names what it holds
          assert.equal((await names())[7], L[lang]);
          assert.equal(await open(), "false");
          assert.equal(await other.locator(".rk-nm .chev svg").count(), 1, "a chevron says it opens");
          const folded = PROVIDERS.slice(7).map((x) => x.name);
          assert.deepEqual((await other.getAttribute("title")).split("\n"), [...folded.slice(0, 10), "…"]);

          // a click opens it: each folded one by its own name, faint
          await reach(p, other);
          const scrolled = () => p.locator("#view-usage").evaluate((v) => [v.scrollTop, document.querySelector("#ledRank").scrollTop]);
          const before = await scrolled();
          await press(p, other);
          await count(20);
          assert.equal(await open(), "true");
          assert.deepEqual((await names()).slice(8), folded);
          const kid = rows.filter({ hasText: "Relay K" });
          assert.match(await kid.locator(".rk-sw").evaluate((s) => s.style.background), /--faint/);
          assert.match(await kid.locator(".rk-b").textContent(), /100/, "its own figures: " + await kid.locator(".rk-b").textContent());
          assert.deepEqual(await scrolled(), before, "the click left the page and the ranking where they were");

          // one of them lists only its requests, and the redraw keeps Other open
          await press(p, kid);
          await p.waitForFunction(() => document.querySelector("#ledRank .rk.on .rk-nm")?.textContent === "Relay K");
          assert(asked.some((q) => q.get("provider") === "p10"), "asked for Relay K's requests");
          await count(20);
          assert.equal(await open(), "true");

          // so does a change of metric
          await reader.click(p, p.locator("#ledMetric .opt").nth(2));
          await p.waitForFunction(() => document.querySelector("#ledMetric .opt.on") === document.querySelectorAll("#ledMetric .opt")[2]);
          await count(20);
          assert.equal(await open(), "true");

          // a click again folds them
          await press(p, other);
          await count(8);
          assert.equal(await open(), "false");

          // Enter and Space, the focus kept on it
          await other.focus();
          await p.keyboard.press("Enter");
          await count(20);
          assert.equal(await open(), "true");
          await p.keyboard.press("Space");
          await count(8);
          assert(await other.evaluate((b) => b === document.activeElement), "the focus stays on Other");

          // open on one split, closed on the next and on the way back
          await press(p, other);
          await count(20);
          await reader.click(p, p.locator("#ledSplit .opt").nth(SPLIT.model));
          await count(2);
          await reader.click(p, p.locator("#ledSplit .opt").nth(SPLIT.provider));
          await count(8);
          assert.equal(await open(), "false");

          if (process.env.ARTIFACT_DIR) {
            await press(p, other);
            await count(20);
            await p.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `rank-other-${engine}-${lang}-${width}.png`) });
          }
          assert.deepEqual(errors, []);
          await ctx.close();
        });
      }
    }
  });
}
