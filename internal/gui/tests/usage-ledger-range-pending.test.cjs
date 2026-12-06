// Run with Node's test runner and Playwright on the module path; see README.md.
// A range picked on Usage > Requests is seen being read (@xiaoyuZorro on X,
// on Windows: 7 days to 30 days took a minute, and the 7 days' figures sat
// as they were until the 30 days' jumped in, "让我以为你没在加载数据").
// The 30 days' read is held here as a long history holds it. At once the
// strip says 30 days, the figures, the rows and the sums shown wait dimmed
// where they are, and past a moment the refresh turns (a fade with reduced
// motion). A later pick goes before it: All picked over it, then 7 days
// again, shows the 7 days' at once, and the 30 days' and All's answers
// coming after draw nothing. Picked again, the 30 days' answer is drawn
// and undimmed. English, Chinese (both), Japanese and German, wide and
// narrow, Chromium and WebKit; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit, devices } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const now = Date.now();
const ROWS = [];
for (let i = 0; i < 150; i++) {
  ROWS.push({ t: new Date(now - (60 + i * 3600) * 1e3).toISOString(), agent: "claude", agentName: "Claude Code",
    provider: "relay", providerName: "Relay", model: "gpt-6-sol", in: 1000 + i, out: 100, ms: 900, status: 200, cost: 0.001, priced: true });
}
const SIZE = { "7d": 40, "30d": 90, all: 150 };
function answer(q) {
  const n = SIZE[q.get("period")] || 40, rows = ROWS.slice(0, n);
  return {
    period: q.get("period"), rows: rows.slice(0, 100), offset: 0, total: n, calls: n, errors: 0,
    input: rows.reduce((a, r) => a + r.in, 0), output: 100 * n, cost: 0.001 * n,
    agents: [{ id: "claude", name: "Claude Code" }],
  };
}

function server(lang, web, held) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data }).catch(() => {}); // a read the page let go of
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/gateway/trace") return json({ mine: false, seq: 0, routes: [], totals: { requests: 0, rerouted: 0, errors: 0 }, now: new Date().toISOString() });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/usage/requests") {
      const q = url.searchParams, p = q.get("period");
      held.asked.push(p);
      // a long range's read, held till the test lets it go
      if (held.periods.has(p)) await new Promise((r) => held.waiting.push({ p, r }));
      return json(answer(q));
    }
    if (url.pathname === "/api/usage/heatmap") return json({ from: "", to: "", days: [] });
    if (url.pathname === "/api/usage") return json({ calls: 40, input: 40000, output: 4000, cost: 0.04, bucket: "day", series: [], agents: [], models: [], path: "~/.config/magpie/usage.jsonl" });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], models: [], gateway: { running: false } });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const phone = { ...devices["iPhone 13"] };
  if (engine === "chromium") delete phone.defaultBrowserType;
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 390]) {
      // the turn where motion is fine, the fade where it is reduced, in turn
      const motion = (lang === "en" || lang === "ja") === (width === 1100) ? "no-preference" : "reduce";
      test(`${engine} ${lang} ${width}px ${motion}: a range picked on Requests is seen being read, and the last pick wins`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const held = { periods: new Set(), waiting: [], asked: [] };
        const release = async (page, p) => {
          for (let i = 0; i < 80 && !held.waiting.some((w) => w.p === p); i++) await page.waitForTimeout(25);
          assert(held.waiting.some((w) => w.p === p), `the ${p} read was asked`);
          held.periods.delete(p);
          for (const w of held.waiting.filter((w) => w.p === p)) w.r();
          held.waiting = held.waiting.filter((w) => w.p !== p);
        };
        const errors = [];
        const narrow = width < 600; // a phone, served as the web app is, where the head's days are a menu
        const ctx = await browser.newContext({ ...(narrow ? phone : {}), viewport: { width, height: 760 }, reducedMotion: motion });
        await ctx.addInitScript(() => { localStorage.setItem("magpie.usagePeriod", "7d"); localStorage.setItem("magpie.usageTab", "requests"); });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, narrow, held));
        await page.goto("http://magpie.test/?view=usage");
        await page.locator("#ledWrap .led tbody tr").first().waitFor();
        if (narrow) await page.waitForFunction(() => document.querySelector("#usageRangeMenu").offsetWidth);
        await page.locator("#ledKpi .blk").first().waitFor();

        const names = await page.evaluate(() => ({ "7d": t("7 days"), "30d": t("30 days"), all: t("All") }));
        const exact = (p) => new RegExp("^\\s*" + names[p].replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "\\s*$");
        const pick = async (p) => {
          if (!narrow) return page.locator("#period > .opt", { hasText: exact(p) }).first().click();
          await page.locator("#usageRangeMenu").click(); // the head's one menu on a phone
          await page.locator(".proto-menu .pm-item", { hasText: exact(p) }).first().click();
          // the menu says the pick at once too
          await page.waitForFunction((s) => document.querySelector("#usageRangeMenu").textContent.trim() === s, names[p], { timeout: 500 });
        };
        const on = () => page.locator("#period > .opt.on").first().textContent();
        const sum = () => page.locator("#ledSum").textContent();
        const rows = () => page.locator("#ledWrap .led-row").count();
        // full, once a first draw's fade in has ended
        const undimmed = (q) => page.waitForFunction((q) => Number(getComputedStyle(document.querySelector(q)).opacity) === 1, q, { timeout: 1500 });
        const dimmed = (q) => page.waitForFunction((q) => Number(getComputedStyle(document.querySelector(q)).opacity) < 0.7, q, { timeout: 1000 }).then(() => true, () => false);
        const box = (q) => page.locator(q).first().evaluate((e) => { const r = e.getBoundingClientRect(); return [Math.round(r.x), Math.round(r.y), Math.round(r.width), Math.round(r.height)]; });
        const weekSum = await sum(), weekRows = await rows();
        assert.equal(await on(), names["7d"]);
        assert.equal(weekRows, 40);
        assert(weekSum, "the 7 days' sum is shown");
        await undimmed("#ledKpi");

        // 30 days picked, its read held as a long history holds it
        held.periods.add("30d");
        held.periods.add("all");
        // where they are once the first draw (the heatmap above them too) has settled
        const where = async () => JSON.stringify([await box("#ledKpi"), await box("#ledSum"), await box("#ledWrap")]);
        let at = await where();
        for (let i = 0; i < 20; i++) {
          await page.waitForTimeout(150);
          const now = await where();
          if (now === at) break;
          at = now;
        }
        await pick("30d");
        assert.equal(await on(), names["30d"], "the strip says the pick at once");
        for (const q of ["#ledKpi", "#ledDash .led-trend", "#ledSum", "#usageCost", "#ledWrap > *"]) assert(await dimmed(q), `${q} waits dimmed`);
        assert.equal(await page.locator("#ledWrap").getAttribute("aria-busy"), "true");
        assert.equal(await rows(), weekRows, "the rows shown stay till the answer comes");
        assert.equal(await sum(), weekSum);
        assert.equal(await where(), at, "nothing moved");
        await page.waitForFunction(() => document.querySelector("#usageReload").classList.contains("reading"), null, { timeout: 1500 });
        const spin = await page.locator("#usageReload svg > *").first().evaluate((e) => { const s = getComputedStyle(e); return [s.animationName, parseFloat(s.animationDuration)]; });
        if (motion === "reduce") assert.equal(spin[0], "reading-fade", "reduced motion: a fade, no turn");
        else assert.equal(spin[0], "spin");
        assert(spin[1] > 0 && spin[1] <= 0.9, `a turn in ${spin[1]}s`);

        // All over it, then 7 days again: the 7 days' are drawn at once
        await pick("all");
        assert.equal(await on(), names.all);
        await pick("7d");
        assert.equal(await on(), names["7d"]);
        await page.waitForFunction(() => !document.querySelector("#ledWrap").classList.contains("led-pending"));
        assert.equal(await sum(), weekSum);
        await page.waitForFunction(() => !document.querySelector("#usageReload").classList.contains("reading"), null, { timeout: 1500 });

        // the earlier picks' answers come after, and draw nothing
        await release(page, "30d").catch(() => {}); // a read the page let go of may never have reached the server
        held.periods.delete("30d");
        await release(page, "all").catch(() => {});
        held.periods.clear();
        for (const w of held.waiting.splice(0)) w.r();
        await page.waitForTimeout(300);
        assert.equal(await on(), names["7d"], "no flash back to an earlier pick");
        assert.equal(await sum(), weekSum);
        assert.equal(await rows(), weekRows);
        await undimmed("#ledKpi");

        // 30 days again: its answer is drawn, undimmed
        held.periods.add("30d");
        await pick("30d");
        assert(await dimmed("#ledKpi"));
        await release(page, "30d");
        await page.waitForFunction((s) => document.querySelector("#ledSum").textContent !== s, weekSum);
        await page.waitForFunction(() => !document.querySelector("#ledWrap").classList.contains("led-pending") && Number(getComputedStyle(document.querySelector("#ledKpi")).opacity) === 1);
        assert.equal(await on(), names["30d"]);
        assert.equal(await rows(), 90);
        await undimmed("#usageCost");
        await page.waitForFunction(() => !document.querySelector("#usageReload").classList.contains("reading"), null, { timeout: 1500 });

        // another tab while a read waits: the head's sum there is not dimmed
        held.periods.add("7d");
        await pick("7d");
        assert(await dimmed("#usageCost"));
        await page.locator(":is(#usageTab .opt, .nav-s):visible").first().click(); // Overview, in the sidebar when wide
        await page.waitForFunction(() => Number(getComputedStyle(document.querySelector("#usageCost")).opacity) === 1, null, { timeout: 1500 });
        held.periods.clear();
        for (const w of held.waiting.splice(0)) w.r();
        assert.deepEqual(errors, []);
      });
    }
  }
}
