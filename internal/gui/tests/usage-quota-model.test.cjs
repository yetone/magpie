// Run with Node's test runner and Playwright on the module path; see README.md.
// A request's details say the model its vendor's usage said it was counted
// against (WorkBuddy's usage.quota.model, kept on its route as "counted")
// right after the model that answered, when it is another (suspen on
// Discord: deepseek-v4.1-flash served, deepseek-v4.1-flash-economy
// counted). The same model in other letters, a route with none, a route
// that is gone, or another computer's row says nothing; vendor text is
// shown as text. Every language, Chromium and WebKit, wide and a phone's
// width. The API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = new Date();
const at = (s) => new Date(now.getTime() - s * 1e3).toISOString();

const SERVED = "deepseek-v4.1-flash", ECONOMY = "deepseek-v4.1-flash-economy";
const routeOf = (id, counted) => ({
  id, seq: id, time: at(60), agent: "opencode", model: "workbuddy/" + SERVED, provider: "workbuddy",
  tries: [{ id: "workbuddy", model: SERVED, start: at(59), done: true, status: 200, ms: 3000, served: SERVED, counted }],
  done: true, status: 200, ms: 3000, served: SERVED, counted,
});
const ROUTES = {
  401: routeOf(401, ECONOMY),
  402: routeOf(402, "DeepSeek-V4.1-Flash"),
  403: routeOf(403, undefined),
  405: routeOf(405, "<b>x</b>"),
  406: routeOf(406, ECONOMY),
};

const row = (o) => ({ t: at(60), agent: "opencode", agentName: "OpenCode", icon: "generic", provider: "workbuddy", providerName: "WorkBuddy", req: "workbuddy/" + SERVED, model: SERVED, served: SERVED, effort: "max", in: 300, out: 40, ms: 3000, status: 200, ep: "/v1/chat/completions", cost: 0, priced: false, ...o });
const ROWS = [
  row({ route_id: "401", rid: "r-economy" }),
  row({ t: at(120), route_id: "402", rid: "r-same" }),
  row({ t: at(180), route_id: "403", rid: "r-none" }),
  row({ t: at(240), route_id: "404", rid: "r-gone" }),
  row({ t: at(300), route_id: "405", rid: "r-markup" }),
  // another computer's: its route id is that computer's
  row({ t: at(360), route_id: "406", rid: "r-remote", computer: "c1", computerName: "Studio" }),
];

const W = {
  en: { served: "Served", quota: "Quota model" },
  zh: { served: "实际模型", quota: "额度模型" },
  "zh-TW": { served: "實際模型", quota: "額度模型" },
  ja: { served: "応答したモデル", quota: "クォータのモデル" },
  de: { served: "Bereitgestellt", quota: "Kontingent-Modell" },
};

function serve(lang, web, asked) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/route") {
      const id = url.searchParams.get("id");
      asked.push(id);
      return ROUTES[id] ? json(ROUTES[id]) : r.fulfill({ status: 404, body: "route history is no longer available" });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/usage/requests") return json({ period: url.searchParams.get("period"), rows: ROWS, offset: 0, total: ROWS.length, calls: ROWS.length, errors: 0, input: 1800, output: 240, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0, unpriced: 0, agents: [{ id: "opencode", name: "OpenCode", icon: "generic" }] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 6, errors: 0, input: 1800, output: 240, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 0, cost: 0, bucket: "day", series: [], agents: [], models: [], path: "~/.config/magpie/usage.jsonl" });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(W)) {
    const w = W[lang];
    for (const { width, web } of [{ width: 1180, web: false }, { width: 390, web: true }]) {
      test(`${engine} ${lang} ${width}px: a request's details say the model its usage was counted against`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-usage-quota-model.png`) });
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], asked = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, web, asked));
        await page.goto("http://magpie.test/?view=usage");
        await page.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
        const rows = page.locator(".led tbody tr.led-row");
        await rows.first().waitFor({ timeout: boot });
        assert.equal(await rows.count(), ROWS.length);
        const pairs = () => page.locator("#ledReqPane .led-dl").evaluate((d) => [...d.querySelectorAll("dt")].map((dt) => [dt.textContent, dt.nextElementSibling.textContent]));
        const back = async () => {
          await page.locator("#ledReqPane .led-req-back").click();
          await rows.first().waitFor();
        };
        const settled = async (n) => {
          await page.locator("#ledReqPane .led-dl").waitFor();
          for (let i = 0; i < 50 && asked.length < n; i++) await page.waitForTimeout(40);
          await page.waitForTimeout(200);
        };

        // another model counted: told right after the one that answered
        await rows.nth(0).click();
        const counted = page.locator("#ledReqPane dd.led-counted");
        await counted.waitFor();
        assert.equal(await counted.textContent(), ECONOMY);
        const all = await pairs(), i = all.findIndex(([k]) => k === w.served);
        assert(i >= 0, `${w.served} in ${JSON.stringify(all)}`);
        assert.deepEqual(all[i + 1], [w.quota, ECONOMY]);
        assert.equal(all.filter(([k]) => k === w.quota).length, 1);
        const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
        assert(over <= 0, `no sideways scroll (${over}px)`);
        const box = await counted.boundingBox();
        assert(box && box.width > 0 && box.x + box.width <= width + 0.5, "in sight");
        await back();

        // the same model in other letters, none named, a route gone: nothing
        for (const [n, asks] of [[1, 2], [2, 3], [3, 4]]) {
          await rows.nth(n).click();
          await settled(asks);
          assert.equal(await page.locator("#ledReqPane dd.led-counted").count(), 0, ROWS[n].rid);
          assert(!(await pairs()).some(([k]) => k === w.quota), ROWS[n].rid);
          await back();
        }

        // vendor text is text
        await rows.nth(4).click();
        await counted.waitFor();
        assert.equal(await counted.textContent(), "<b>x</b>");
        assert.equal(await counted.locator("b").count(), 0);
        await back();

        // another computer's row asks this one for no route
        await rows.nth(5).click();
        await settled(6);
        assert.equal(await page.locator("#ledReqPane dd.led-counted").count(), 0);

        assert.deepEqual(asked, ["401", "402", "403", "404", "405"], "each route once, none for another computer's row");
        assert.deepEqual(errors, []);
      });
    }
  }
}
