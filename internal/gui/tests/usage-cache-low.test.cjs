// Run with Node's test runner and Playwright on the module path; see README.md.
// KaCli on Discord: on Usage, a model's or an account's cache hit rate
// under half of its prompt is drawn red, over five calls or more: a cache
// that works reads most of an agent's prompt back. A model at half or
// more, one with fewer calls (a conversation's first turns), an agent
// (no one provider's cache), and a decision model (System One's, meant to
// be cached little) keep the row's colour. Every language, Chromium and
// WebKit, a phone's width too; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
// calls, then the prompt: uncached input and what the cache read back
const share = (calls, input, read) => ({ calls, input, output: 50 * calls, cache_read: read, cache_write: 0, cost: 0, unpriced: calls });
const models = [
  { id: "p/good", provider: "p", model: "good", name: "good", ...share(20, 2000, 18000) }, // 90%
  { id: "p/half", provider: "p", model: "half", name: "half", ...share(20, 5000, 5000) }, // 50%
  { id: "p/bad", provider: "p", model: "bad", name: "bad", ...share(20, 15000, 5000) }, // 25%
  { id: "p/new", provider: "p", model: "new", name: "new", ...share(4, 15000, 5000) }, // 25%, 4 calls
  { id: "so/decider", provider: "so", model: "decider", name: "decider", ...share(30, 9000, 1000) }, // 10%, System One's
];
const accounts = [
  { id: "p@me", provider: "p", account: "me", name: "me", sub: "P", ...share(10, 15000, 5000) }, // 25%
  { id: "p@you", provider: "p", account: "you", name: "you", sub: "P", ...share(10, 1000, 9000) }, // 90%
];
const providers = [
  { id: "p", name: "P", icon: "generic", chat: "https://p.example.com/v1", models: [] },
  { id: "so", name: "System One", icon: "generic", decide: "https://so.example.com/systemone", models: [{ id: "decider", api: "decide" }] },
];

function serve(lang) {
  const settings = { theme: "light", lang, quotaLeft: false, currency: "usd" };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers, presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage") {
      return json({
        period: url.searchParams.get("period"), ...share(94, 46000, 34000), bucket: "hour",
        series: [{ t: new Date().toISOString(), input: 46000, output: 4700, calls: 94, cost: 0 }],
        agents: [{ id: "claude", name: "Claude Code", ...share(94, 46000, 14000) }],
        models, accounts, path: "",
      });
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a cache hit rate under half is red", { timeout: 300000 }, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [360, 1100]) {
      await t.test(lang + " " + width, async () => {
        const errors = [];
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.addInitScript(() => localStorage.setItem("magpie.usageTab", "usage"));
        await page.goto("http://magpie.test/?view=usage");
        await page.locator("#usageAccounts .row").first().waitFor();
        // whose model it is comes with the providers, which may answer after the
        // usage: until then System One's rate is judged like any other's
        await page.locator('#usageModels .row[data-id="so/decider"]:not(:has(.us-hit-low))').waitFor();
        if (process.env.ARTIFACT_DIR && width === 1100) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.locator("#usageModels").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-usage-cache-low-${lang}.png`) });
        }
        // each row's hit rate: its words, and whether it is drawn red
        const hits = (list) => page.evaluate((list) => Object.fromEntries([...document.querySelectorAll(`#${list} .row.stat`)].map((r) => {
          const s = [...r.querySelectorAll(".num small span")].pop();
          return [r.dataset.id, s ? [s.textContent, s.classList.contains("us-hit-low"), getComputedStyle(s).color === getComputedStyle(r.querySelector(".num small")).color] : null];
        })), list);
        const rate = (p) => page.evaluate((p) => t("hit rate {p}", { p }), p);
        const m = await hits("usageModels");
        assert.deepEqual(m["p/good"], [await rate("90.00%"), false, true]);
        assert.deepEqual(m["p/half"], [await rate("50.00%"), false, true]);
        assert.deepEqual(m["p/bad"].slice(0, 2), [await rate("25.00%"), true]);
        assert.equal(m["p/bad"][2], false, "the low rate is drawn in a colour of its own");
        assert.deepEqual(m["p/new"], [await rate("25.00%"), false, true]);
        assert.deepEqual(m["so/decider"], [await rate("10.00%"), false, true]);
        const red = await page.locator('#usageModels .row[data-id="p/bad"] .us-hit-low').evaluate((e) => getComputedStyle(e).color);
        assert.equal(red, await page.evaluate(() => { const x = document.createElement("i"); x.style.color = "var(--red)"; document.body.append(x); const c = getComputedStyle(x).color; x.remove(); return c; }));
        const a = await hits("usageAccounts");
        assert.deepEqual(a["p@me"].slice(0, 2), [await rate("25.00%"), true]);
        assert.deepEqual(a["p@you"].slice(0, 2), [await rate("90.00%"), false]);
        const ag = await hits("usageAgents");
        assert.deepEqual(ag.claude.slice(0, 2), [await rate("23.33%"), false], "an agent's rate isn't one provider's");
        // the line reads as it did: the rate after the cached count
        const line = await page.locator('#usageModels .row[data-id="p/bad"] .num small').textContent();
        assert(line.endsWith(" · " + await rate("25.00%")), line);
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "the page scrolls sideways");
        await page.context().close();
        assert.deepEqual(errors, []);
      });
    }
  });
}
