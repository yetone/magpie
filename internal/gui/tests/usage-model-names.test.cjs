// Run with Node's test runner and Playwright on the module path; see README.md.
// A model its provider's list names (Qoder's jmodel is Step-5) was read by
// its id on the Usage page's Requests while the Providers page named it
// (lcy257 on X). The API now sends the name beside the id (model_name,
// req_name, a split's name), and the Requests' Requested, Sent and Served
// cells, a request's details and the Model filter say the name, the id on
// hover; a model with no name keeps its id. Both engines, every language,
// at 1100px and 420px; the API is faked, and MAGPIE_ASSETS selects older
// assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const reader = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const now = Date.now();
const H = 3600e3;
const hour = (i) => new Date(Math.floor(now / H) * H - i * H).toISOString();

// newest first: a named model, asked for by provider/model, and one with no name
const ROWS = [
  { req: "qoder/jmodel", req_name: "Step-5", model: "jmodel", model_name: "Step-5" },
  { req: "plain-1", model: "plain-1" },
].map((x, i) => ({
  route_id: 900 + i, t: new Date(now - (i + 1) * 60e3).toISOString(), agent: "claude", agentName: "Claude Code", icon: "claudecode-color",
  provider: "qoder", providerName: "Qoder", served: x.model, in: 1000, out: 500, cache_read: 0, cache_write: 0,
  ms: 2000, status: 200, rid: "req_" + i, ep: "/v1/messages", cost: 0.01, priced: true, source: "", ...x,
}));
const totals = (rows) => ({
  calls: rows.length, errors: 0, input: rows.reduce((n, r) => n + r.in, 0), output: rows.reduce((n, r) => n + r.out, 0),
  cache_read: 0, cache_write: 0, cost: rows.length * 0.01, unpriced: 0,
});
const share = (id, name) => ({ id, name, ...totals(ROWS.filter((r) => r.model === id)) });

function ledger(q) {
  const model = q.get("model");
  const rows = ROWS.filter((r) => !model || r.model === model);
  const tot = totals(rows);
  return {
    period: q.get("period"), rows, offset: 0, total: rows.length, ...tot,
    through: tot, direct: totals([]),
    by: { model: [share("jmodel", "Step-5"), share("plain-1", "plain-1")] },
    bucket: "hour",
    series: [{ label: "", time: hour(0), ...tot }],
    agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color" }],
    providers: [{ id: "qoder", name: "Qoder" }],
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
    if (url.pathname === "/api/usage/requests/content") return json({ found: false, why: "read" });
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

const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const WIDTHS = [1100, 420];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Usage names a model as the Providers page does", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of WIDTHS) {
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
        const rows = p.locator("#ledWrap .led tbody tr.led-row");
        await rows.nth(1).waitFor();

        // the Requested, Sent and Served cells: the name, the id on hover
        const cells = await rows.evaluateAll((rs) => rs.map((r) => {
          const [req, sent, served] = [...r.querySelectorAll("td.model")];
          const s = served.querySelector(".model-value");
          return [[req.textContent, req.title], [sent.textContent, sent.title], [s.textContent, s.title]];
        }));
        assert.deepEqual(cells, [
          [["Step-5", "qoder/jmodel"], ["Step-5", "jmodel"], ["Step-5", "jmodel"]],
          [["plain-1", "plain-1"], ["plain-1", "plain-1"], ["plain-1", ""]],
        ]);

        // a request's details
        const dts = await p.evaluate(() => [t("Requested"), t("Sent")]);
        const detail = async (i) => {
          await reader.inView(p, rows.nth(i));
          const box = await reader.openRequest(p, rows.nth(i));
          const got = await box.evaluate((b, dts) => [
            document.querySelector(".led-req-title")?.textContent,
            ...dts.map((dt) => { const dd = [...b.querySelectorAll("dt")].find((d) => d.textContent === dt)?.nextElementSibling; return dd && [dd.textContent, dd.title]; }),
          ], dts);
          await reader.closeRequest(p);
          return got;
        };
        assert.deepEqual(await detail(0), ["Step-5", ["Step-5", "qoder/jmodel"], ["Step-5", "jmodel"]]);
        assert.deepEqual(await detail(1), ["plain-1", ["plain-1", ""], ["plain-1", ""]]);

        // the Model filter offers the name and asks by the id
        const all = await p.evaluate(() => t("All models"));
        const pick = p.locator("#ledModel");
        await reader.click(p, pick);
        const menu = p.locator(".sess-menu");
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".pm-item .pm-name").allTextContents(), [all, "Step-5", "plain-1"]);
        const before = asked.length;
        await reader.click(p, menu.locator(".pm-item").nth(1));
        await p.waitForFunction(() => document.querySelectorAll("#ledWrap .led tbody tr.led-row").length === 1);
        assert(asked.length > before);
        assert.equal(asked.at(-1).get("model"), "jmodel");
        assert.equal((await pick.textContent()).trim(), "Step-5");
        assert.equal(await p.evaluate(() => document.scrollingElement.scrollWidth <= innerWidth), true, "no sideways scroll");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
