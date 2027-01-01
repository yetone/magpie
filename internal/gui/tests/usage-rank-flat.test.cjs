// Run with Node's test runner and Playwright on the module path; see README.md.
// The Requests ranking beside the chart, and the tray panel's under its
// chart, list every provider or model as a row of its own (connor_yang on
// Discord: "why Other? lay them all out, the click is one too many"). The
// chart has 7 colours, so the ones past them are still one grey Other in it;
// in the ranking each has its own name and figures, the chart's grey as its
// swatch, and a click that lists only its requests as a top row's does.
// There is no Other row, nothing to open. Beside the chart a long ranking
// scrolls in itself, as it did; under it (a narrow window, the panel) it
// flows in the page, which scrolls as for any long list. Both engines, every
// language, at 1100px, 600px and in the 440px panel; no backend, the API
// is faked. MAGPIE_ASSETS runs it on other assets (the code before the
// change, to see it fail).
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

// 19 providers, the most first: 7 in the chart's colours, 12 in its grey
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
    series: [{ label: "", time: hour, calls: sum("calls"), input: sum("input"), output: sum("output"), cache_read: 0, cache_write: 0, cost: sum("cost"),
      by: { provider: Object.fromEntries(PROVIDERS.map((x) => [x.id, part(x)])), model: Object.fromEntries(MODELS.map((x) => [x.id, part(x)])) } }],
    agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color" }],
    providers: PROVIDERS.map((x) => ({ id: x.id, name: x.name, icon: x.icon })),
  };
}

function server(lang, asked, web = false) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/usage/requests") { asked.push(url.searchParams); return json(ledger(url.searchParams)); }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 0, errors: 0, input: 0, output: 0, reasoning: 0, unpriced: 0, cost: 0, bucket: "day", series: [], agents: [], models: [], path: "" });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], models: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/window/")) return route.fulfill({ status: 204 });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// a row of the ranking brought wholly into sight as a reader would: the
// ranking into the page's view, then the wheel over it, which scrolls the
// ranking, or the page where the ranking doesn't scroll
// the ranking in sight, the page wheeled from its margin (beside the chart
// the ranking scrolls in itself, and a wheel over it moves it first); one
// taller than the view, its top
async function rankInView(p) {
  const rank = p.locator("#ledRank"), view = p.locator("#view-usage");
  const v = await view.boundingBox();
  await p.mouse.move(v.x + 4, v.y + v.height / 2);
  for (let i = 0; i < 120; i++) {
    const b = await rank.boundingBox();
    if (b.y >= v.y && (b.y + b.height <= v.y + v.height || (b.height > v.height && b.y < v.y + 80))) return p.waitForTimeout(200);
    await p.mouse.wheel(0, b.y < v.y ? -40 : 40);
    await p.waitForTimeout(40);
  }
  throw new Error("the ranking did not come into sight: " + JSON.stringify([await rank.boundingBox(), v]));
}
async function reach(p, row) {
  const rank = p.locator("#ledRank"), view = p.locator("#view-usage");
  await rankInView(p);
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

const LANGS = (process.env.LANGS || "en,zh,zh-TW,ja,de").split(",");
const SPLIT = { model: 0, provider: 2 };
const names = (rows) => rows.evaluateAll((bs) => bs.map((b) => b.querySelector(".rk-nm").textContent));
// the swatches: the chart's seven colours, then its grey
const swatches = (rows) => rows.evaluateAll((bs) => bs.map((b) => b.querySelector(".rk-sw").style.background));
const ALL = PROVIDERS.map((x) => x.name);
async function flat(rows) {
  assert.deepEqual(await names(rows), ALL, "every one by its own name, the most first");
  const sw = await swatches(rows);
  sw.slice(0, 7).forEach((c, i) => assert.match(c, /--c[1-7]\b/, `row ${i + 1}'s swatch`));
  sw.slice(7).forEach((c, i) => assert.match(c, /--faint/, `row ${i + 8}'s swatch`));
  assert.equal(await rows.evaluateAll((bs) => bs.filter((b) => b.hasAttribute("aria-expanded") || b.querySelector(".chev")).length), 0, "nothing opens");
}
// under the chart (a narrow window, the panel) the ranking flows in the
// page, which scrolls as it does for any long list: no scroller of its own
// in the page's, for a wheel over it to stop in
async function flows(rank) {
  const [h, sh, over] = await rank.evaluate((r) => [r.clientHeight, r.scrollHeight, getComputedStyle(r).overflowY]);
  assert(sh <= h + 1 && over !== "auto" && over !== "scroll", `it flows: ${h} of ${sh}, overflow ${over}`);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the ranking lists every one, those past the chart's colours too", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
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
          const rank = p.locator("#ledRank"), rows = rank.locator("button.rk");
          const count = (n) => p.waitForFunction((n) => document.querySelectorAll("#ledRank button.rk").length === n, n)
            .catch(async (e) => { throw new Error(`${n} rows, not ${JSON.stringify(await names(rows))}: ${e.message}`); });
          await count(19);
          await flat(rows);
          if (width < 861) await flows(rank);
          // the chart's grey Other is still one segment, the rest of each column
          await p.waitForFunction(() => document.querySelector("#ledChart [data-k]")).catch(async () => { throw new Error("no chart: " + await p.locator("#ledChart").evaluate((c) => c.outerHTML.slice(0, 600))); });
          const keys = await p.locator("#ledChart [data-k]").evaluateAll((rs) => rs.map((r) => r.dataset.k));
          assert(keys.includes("\0other"), "the chart's grey Other: " + JSON.stringify(keys));

          // one past the colours: hovered, what it had of the chart's grey
          // stands out, not all of the grey, which is eleven others' too
          // (shangyuan0818 on Discord)
          const kid = rows.filter({ hasText: "Relay K" });
          await reach(p, kid);
          const at = await kid.boundingBox();
          await p.mouse.move(at.x + at.width / 2, at.y + at.height / 2);
          const lit = () => p.locator("#ledChart [data-k]").evaluateAll((rs) => rs.filter((r) => r.style.opacity === "").map((r) => [r.dataset.k, +r.getAttribute("y"), +r.getAttribute("height")]));
          const grey = await p.locator("#ledChart [data-k]").evaluateAll((rs) => rs.filter((r) => r.dataset.k === "\0other").map((r) => [+r.getAttribute("y"), +r.getAttribute("height")])[0]);
          const own = await lit();
          assert.deepEqual(own.map(([k]) => k), ["p10"], "what stands out as Relay K is hovered");
          // as tall as its share of the grey (10 parts of 90), at its foot
          assert(Math.abs(own[0][2] / grey[1] - 10 / 90) < 0.01, `Relay K's part: ${own[0][2]} of ${grey[1]}`);
          assert(Math.abs(own[0][1] + own[0][2] - grey[0] - grey[1]) < 0.01, "it stands on the grey's foot");
          // the next one takes its place, and the pointer gone leaves nothing
          await reach(p, rows.filter({ hasText: "Relay L" }));
          await rows.filter({ hasText: "Relay L" }).hover();
          assert.deepEqual((await lit()).map(([k]) => k), ["p11"], "what stands out as Relay L is hovered");
          await p.mouse.move(1, 1);
          assert.deepEqual(await p.locator("#ledChart [data-k]").evaluateAll((rs) => rs.map((r) => r.dataset.k).filter((k) => /^p1[01]$/.test(k))), [], "the pointer gone");
          // the same over the lines, one after another
          await reader.click(p, p.locator('#ledStyle .opt[data-style="line"]'));
          await p.locator("#ledChart g.ln").first().waitFor({ state: "attached" });
          for (const [name, id] of [["Relay K", "p10"], ["Relay L", "p11"], ["Relay K", "p10"]]) {
            await reach(p, rows.filter({ hasText: name }));
            await rows.filter({ hasText: name }).hover();
            assert.deepEqual(await p.locator("#ledChart g.ln").evaluateAll((gs) => gs.filter((g) => g.style.opacity === "").map((g) => g.dataset.k)), [id], `the line that stands out as ${name} is hovered`);
          }
          await p.mouse.move(1, 1);
          assert.equal(await p.locator("#ledChart g.ln").count(), 8, "the seven and Other, the pointer gone");
          await reader.click(p, p.locator("#ledStyle .opt").first());
          await p.locator("#ledChart rect.col").first().waitFor();
          assert.match(await kid.locator(".rk-b").textContent(), /100/, "its own figures: " + await kid.locator(".rk-b").textContent());

          // its click lists only its requests, and every one stays listed
          const scrolled = () => p.locator("#view-usage").evaluate((v) => v.scrollTop);
          await reach(p, kid);
          const before = await scrolled();
          await press(p, kid);
          await p.waitForFunction(() => document.querySelector("#ledRank .rk.on .rk-nm")?.textContent === "Relay K");
          assert(asked.some((q) => q.get("provider") === "p10"), "asked for Relay K's requests");
          await count(19);
          assert.equal(await scrolled(), before, "the click left the page where it was");

          // a change of metric keeps them all
          await reader.click(p, p.locator("#ledMetric .opt").nth(2));
          await p.waitForFunction(() => document.querySelector("#ledMetric .opt.on") === document.querySelectorAll("#ledMetric .opt")[2]);
          await count(19);
          await flat(rows);

          // another split lists its own
          await reader.click(p, p.locator("#ledSplit .opt").nth(SPLIT.model));
          await count(2);
          assert.deepEqual(await names(rows), MODELS.map((x) => x.id));
          await reader.click(p, p.locator("#ledSplit .opt").nth(SPLIT.provider));
          await count(19);

          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await reach(p, rows.filter({ hasText: "Relay K" }));
            await p.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `rank-flat-${engine}-${lang}-${width}.png`) });
          }
          assert.deepEqual(errors, []);
          await ctx.close();
        });
      }
      await t.test(lang + " panel", async () => {
        const errors = [], asked = [];
        const ctx = await browser.newContext({ viewport: { width: 440, height: 560 }, reducedMotion: "reduce" });
        const p = await ctx.newPage();
        p.setDefaultTimeout(5000);
        p.setDefaultNavigationTimeout(60000);
        p.on("pageerror", (e) => errors.push(e.message));
        await p.route("**/*", server(lang, asked, true));
        await p.goto("http://magpie.test/?mode=panel");
        await p.locator('button[data-ptab="stats"]').click();
        const rank = p.locator("#panelUsage .led-rank"), rows = rank.locator("button.rk");
        await p.waitForFunction(() => document.querySelectorAll("#panelUsage .led-rank button.rk").length === 19)
          .catch(async (e) => { throw new Error(`not 19 rows: ${JSON.stringify(await names(rows))}: ${e.message}`); });
        await flat(rows);
        await flows(rank);
        assert(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), "the panel doesn't scroll sideways");
        // one past the colours is a way in, as a top one is
        const kid = rows.filter({ hasText: "Relay K" });
        await reader.reach(p, kid);
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          // the panel wheeled down to the rows past the chart's colours
          const rb = await rank.boundingBox();
          await p.mouse.move(rb.x + rb.width / 2, 300);
          await p.mouse.wheel(0, 420);
          await p.waitForTimeout(400);
          await p.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `rank-flat-${engine}-${lang}-panel.png`) });
        }
        await kid.click();
        await p.waitForFunction(() => document.querySelector("#panelUsage .sess-pick")?.textContent.includes("Relay K"));
        assert(asked.some((q) => q.get("provider") === "p10"), "asked for Relay K's requests");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
