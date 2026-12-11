// Run with Node's test runner and Playwright on the module path; see README.md.
// kaising00 on X: in a routing group of one model, a key on the GLM Coding
// Plan goes after the same model on another plan in the plan's peak hours
// (gateway's peak.go). The Routing page says which member is behind for
// its plan's peak hours and till when, on its row and in the request's
// asides, in every language, at a wide and a narrow window, with nothing
// cut off and no sideways scroll.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const until = now + 2 * 3600e3;
const order = [
  { id: "kimi-plan", provider: "kimi-plan", name: "Other Plan", kind: "key", model: "glm-5.3", routing: "order", rank: 0 },
  { id: "zai", provider: "zai", name: "Z.ai", kind: "key", model: "glm-5.3", routing: "order", rank: 1, planPeak: iso(until) },
];
const route = {
  id: 7, seq: 7, time: iso(now - 2000), agent: "pi", model: "glm-5.3", provider: "kimi-plan", done: true, status: 200, ms: 900, tokens: 1500,
  group: { id: "glm", name: "GLM" },
  order, tries: [{ id: order[0].id, model: "glm-5.3", start: iso(now - 2000), done: true, ms: 800, status: 200 }],
};

function serve(lang) {
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data }).catch(() => {});
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "pi", name: "Pi", path: "/test/pi", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 7, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return r.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

// the words as each language has them, not looked up through the page's
// own table: a missing or English one fails
const words = {
  en: { row: "peak hours till", why: "is in its plan's peak hours until" },
  zh: { row: "高峰时段至", why: "的套餐在高峰时段" },
  "zh-TW": { row: "尖峰時段至", why: "的方案在尖峰時段" },
  ja: { row: "までピーク時間帯", why: "のプランは" },
  de: { row: "Spitzenzeit bis", why: "die Spitzenzeiten des Tarifs" },
};

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words);
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];
for (const engine of engines) {
  test(`${engine}: Routing says which member waits out its plan's peak hours, and till when`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) for (const width of widths) {
      await t.test(`${lang}, ${width}px`, async (t) => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        t.after(() => ctx.close());
        const page = await ctx.newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=routing");
        const w = words[lang];
        // the time the page tells it in: the browser's own zone and language
        const [h, m] = await page.evaluate((s) => { const d = new Date(s); return [d.getHours(), d.getMinutes()]; }, iso(until));
        const time = new RegExp(`0?(${h}|${h % 12 || 12})[:.]${String(m).padStart(2, "0")}`);
        // the member's row
        const row = page.locator('li[title="zai"]', { hasText: "Z.ai" }).first();
        await row.waitFor();
        await page.waitForFunction((s) => document.body.innerText.includes(s), w.row);
        const said = await row.textContent();
        assert.ok(said.includes(w.row), `the row says peak hours: ${said}`);
        assert.match(said, time, "the row says till when");
        // the request's asides say why, with the same time
        await page.waitForFunction((s) => document.body.innerText.includes(s), w.why);
        if (lang !== "en") assert.doesNotMatch(await page.evaluate(() => document.body.innerText), /peak hours/, `no English left in ${lang}`);
        // in sight whole, no sideways scroll
        const fit = await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth);
        assert.equal(fit, true, "no sideways scroll");
        const cut = await row.evaluate((li) => [...li.querySelectorAll("*")].filter((e) => e.children.length === 0 && e.textContent.trim() && e.getBoundingClientRect().right > li.getBoundingClientRect().right + 1).map((e) => e.textContent));
        assert.deepEqual(cut, [], "nothing runs past the row");
        // every new string is in each language's table, as English
        const keys = ["{who} is in its plan's peak hours until {time}, when each call uses more of its allowance, so the same model on another plan goes first.", "peak hours till {time} · after the others", "{n} used · peak hours till {time}", "{n} left · peak hours till {time}"];
        if (lang !== "en") assert.deepEqual(await page.evaluate(([keys, lang]) => keys.filter((k) => !I18N[lang]?.[k]), [keys, lang]), [], "every string has its translation");
        assert.deepEqual(errors, []);
      });
    }
  });
}
