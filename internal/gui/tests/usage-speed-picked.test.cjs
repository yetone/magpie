// Run with Node's test runner and Playwright on the module path; see README.md.
// shisheng00 on X: Pi's calls to Fireworks Nexus's auto were one auto row of
// the Usage page's Model speed table whichever model answered. Each model
// auto picked is a row of its own, named as the Models list names it,
// "auto → GLM 5.3", in the Models view and at the provider; Check… on such
// a row checks auto, the model a check can ask for, and its result shows on
// every row auto picked. English and Chinese; no backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = Date.now();
const GLM = "accounts/fireworks/models/glm-5p3", DS = "accounts/fireworks/models/deepseek-v4p1";
const row = (i, served) => ({
  route_id: 800 + i, t: new Date(now - (i + 1) * 60e3).toISOString(), agent: "pi", agentName: "Pi", icon: "generic",
  provider: "fireworks-nexus", providerName: "Fireworks Nexus", req: "fireworks-nexus/auto", model: "auto", served,
  in: 1000, out: 300, cache_read: 0, cache_write: 0, ms: 3000, ttft_ms: 500, status: 200, rid: "req_" + i, ep: "/v1/chat/completions", cost: 0.01, priced: true,
});
const ROWS = [row(0, GLM), row(1, DS), row(2, GLM)];
const SPEEDS = [
  { model: GLM, asked: "auto", name: "auto → GLM 5.3", requests: 2, tps: 120, tps_n: 2, ttft_ms: 500 },
  { model: DS, asked: "auto", name: "auto → " + DS, requests: 1, tps: 40, tps_n: 1, ttft_ms: 900 },
];
const PROV = SPEEDS.map((x) => ({ ...x, provider: "fireworks-nexus", provider_name: "Fireworks Nexus", tries: x.requests }));
const CHECK = {
  provider: "fireworks-nexus", model: "auto", parts: [
    { kind: "math", ask: "987 × 654", ok: true, match: true, want: "645498", got: "645498", served: GLM, ms: 700, ttft_ms: 400, input: 30, output: 5, tries: 1 },
    { kind: "tool", ask: "get_time", ok: true, match: true, want: "get_time", got: 'get_time({"city":"Tokyo"})', ms: 800, ttft_ms: 600, input: 90, output: 12, tries: 1 },
  ],
};
let checked = [];
const MODEL = { id: "auto", calls: 3, input: 3000, output: 900, cache_read: 0, cache_write: 0, cost: 0.03, timed: 3, ttft_ms: 1500, decode_ms: 7500, decode_out: 900 };

function ledger(period) {
  return {
    period, rows: ROWS, offset: 0, total: ROWS.length, calls: ROWS.length, errors: 0,
    input: 3000, output: 900, cache_read: 0, cache_write: 0, cost: 0.03, unpriced: 0,
    timed: 3, ttft_ms: 1500, decode_ms: 7500, decode_out: 900,
    by: { model: [MODEL] }, bucket: "hour", series: [],
    agents: [{ id: "pi", name: "Pi", icon: "generic" }],
    speeds: SPEEDS, provider_speeds: PROV, speed_min: 100,
  };
}

function server(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/usage/requests") return json(ledger(url.searchParams.get("period")));
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/relay-check") {
      checked.push(route.request().postDataJSON());
      return json(CHECK);
    }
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

const L = { en: { check: "Check…" }, zh: { check: "检查…" } };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a router's picks in the model speed table", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(L)) {
      await t.test(lang, async () => {
        checked = [];
        const errors = [];
        const ctx = await browser.newContext({ viewport: { width: 1000, height: 1600 }, reducedMotion: "reduce" });
        const p = await ctx.newPage();
        p.setDefaultTimeout(5000);
        p.setDefaultNavigationTimeout(60000);
        p.on("pageerror", (e) => errors.push(e.message));
        await p.route("**/*", server(lang));
        await p.goto("http://magpie.test/");
        await p.evaluate(() => localStorage.removeItem("magpie.ledSpeedBy"));
        await p.locator('[data-view="usage"]').first().click();
        await p.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
        const card = p.locator("#ledSpeed");
        await card.locator(".led-spd tbody tr").first().waitFor();
        const names = () => card.locator("tbody td.nm").evaluateAll((tds) => tds.map((td) => td.firstChild.textContent));

        // each model auto picked, by the name the Models list gives it
        assert.deepEqual(await names(), ["auto → GLM 5.3", "auto → " + DS]);
        assert.equal((await card.locator("tbody tr").first().locator("td").nth(3).textContent()).trim(), "2");

        // at the provider too; Check… checks auto, named as auto
        await card.locator(".led-spd-by .opt").nth(1).click();
        await card.locator(".led-spd.by-prov").waitFor();
        assert.deepEqual(await names(), ["auto → GLM 5.3", "auto → " + DS]);
        const go = card.locator("tbody tr").nth(1).locator(".led-spd-check");
        assert.equal((await go.textContent()).trim(), L[lang].check);
        assert((await go.getAttribute("title")).includes("auto"), await go.getAttribute("title"));
        assert(!(await go.getAttribute("title")).includes(DS), "the check is of auto, not the pick: " + await go.getAttribute("title"));
        await go.click();
        const dlg = p.locator("#modal .relay-check");
        await dlg.waitFor();
        await dlg.locator(".bar button.primary").click();
        await dlg.locator(".relay-part").nth(1).waitFor();
        assert.deepEqual(checked, [{ provider: "fireworks-nexus", model: "auto" }]);
        await p.keyboard.press("Escape");
        await dlg.waitFor({ state: "hidden" });
        // auto's check shows on each row auto picked
        for (const i of [0, 1]) {
          const cells = (await card.locator("tbody tr").nth(i).locator("td").allTextContents()).map((x) => x.trim());
          assert(cells.includes("1/1"), "row " + i + ": " + cells);
        }
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
