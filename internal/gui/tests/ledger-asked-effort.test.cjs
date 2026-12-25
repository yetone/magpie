// Run with Node's test runner and Playwright on the module path; see README.md.
// A request whose effort magpie sent differs from the one its client
// asked for (#10920, Arobotmaster, jinpwng on X): Infinitary asked
// codex/gpt-6.3-astra for "ultra", and the row said only "max", so it read
// as the vendor downgrading the call. The row's Effort cell now says
// "ultra → max" with what was asked and sent in its tooltip, and the
// request's own page says them in the service tier's words; a row sent what
// it asked, or one that asked nothing, shows the level alone. Codex's
// Persistent, sent as the Responses API's "disabled", read as reasoning
// switched off (MiPoNianYou on X): the server names it (usage.AskedLevel),
// so its row says "persistent" alone, and the arrow is for a member that
// took less. A Chat client's own "disabled" shows as it is. At 980 and 420
// wide, in every language, Chromium and WebKit; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openRequest, closeRequest } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS ? path.resolve(process.env.MAGPIE_ASSETS) : path.resolve(__dirname, "../assets");
const now = Date.now();
const at = (i) => new Date(now - i * 60000).toISOString();
const BASE = { agent: "infinitary", agentName: "Infinitary", icon: "", provider: "codex", providerName: "Codex", req: "codex/gpt-6.3-astra", model: "gpt-6.3-astra", served: "gpt-6.3-astra", in: 1200, out: 300, cache_read: 0, cache_write: 0, ms: 2100, status: 200, cost: 0.01, priced: true };
// the reporter's usage.jsonl: asked_effort beside the effort sent
const ROWS = [
  { ...BASE, t: at(1), route_id: 1, rid: "a", asked_effort: "ultra", effort: "max" },
  { ...BASE, t: at(2), route_id: 2, rid: "b", asked_effort: "persistent", effort: "persistent" },
  { ...BASE, t: at(3), route_id: 3, rid: "c", asked_effort: "high", effort: "high" },
  { ...BASE, t: at(4), route_id: 4, rid: "d", effort: "medium" },
  { ...BASE, t: at(5), route_id: 5, rid: "e", asked_effort: "persistent", effort: "max" },
  { ...BASE, t: at(6), route_id: 6, rid: "f", asked_effort: "disabled", effort: "disabled" },
];
// what each row's cell, tooltip and detail say; {a} and {s} as each
// language words the service tier's asked and sent
const WORDS = {
  en: ["asked {a}", "sent {s}"], zh: ["请求 {a}", "发出 {s}"], "zh-TW": ["請求 {a}", "送出 {s}"],
  ja: ["要求 {a}", "送信 {s}"], de: ["angefragt: {a}", "gesendet: {s}"], ko: ["지정: {a}", "전송: {s}"],
};
const said = (lang, a, s) => WORDS[lang][0].replace("{a}", a) + " · " + WORDS[lang][1].replace("{s}", s);
const WANT = (lang) => [
  { cell: "ultra → max", tip: said(lang, "ultra", "max") },
  { cell: "persistent", tip: "", detail: "persistent" },
  { cell: "high", tip: "", detail: "high" },
  { cell: "medium", tip: "", detail: "medium" },
  { cell: "persistent → max", tip: said(lang, "persistent", "max") },
  { cell: "disabled", tip: "", detail: "disabled" },
];

function server(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" }, fx: { rate: 7.2, at: new Date().toISOString() } });
    if (url.pathname === "/api/providers") return json({ providers: [{ id: "codex", name: "Codex", icon: "openai" }], presets: [], excluded: [], models: [], gateway: { running: false } });
    if (url.pathname === "/api/usage/requests") return json({
      period: "today", rows: ROWS, offset: 0, total: ROWS.length, calls: ROWS.length, errors: 0, input: 4800, output: 1200, cache_write: 0, cache_read: 0, cost: 0.04, reasoning: 0, unpriced: 0,
      bucket: "hour", series: [], by: { provider: [], agent: [], model: [] },
      agents: [{ id: "infinitary", name: "Infinitary", icon: "" }], providers: [{ id: "codex", name: "Codex", icon: "openai" }],
    });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 1, errors: 0, input: 1, output: 1, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 0, cost: 1, bucket: "day", series: [], agents: [], models: [], path: "" });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file).catch(() => ""), status: 200, contentType });
  };
}

for (const engine of ["chromium", "webkit"]) {
  test(engine + ": a request's row says the effort asked beside the one sent", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(WORDS)) {
      for (const width of [980, 420]) {
        await t.test(`${lang} at ${width}`, async () => {
          const errors = [];
          const context = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
          try {
            const p = await context.newPage();
            p.setDefaultTimeout(8000);
            p.setDefaultNavigationTimeout(60000);
            p.on("pageerror", (e) => errors.push(e.message));
            await p.route("**/*", server(lang));
            await p.goto("http://magpie.test/?view=usage&tab=requests");
            const rows = p.locator("table.led tbody tr.led-row");
            await rows.nth(ROWS.length - 1).waitFor();
            // the Effort column: the header's index, its cell in each row
            const col = await p.locator("table.led thead th").evaluateAll((ths, name) => ths.findIndex((th) => th.textContent.trim() === name), await p.evaluate(() => t("Effort")));
            assert(col >= 0, "the table has an Effort column");
            const want = WANT(lang);
            for (const [i, w] of want.entries()) {
              const cell = rows.nth(i).locator("td").nth(col);
              assert.equal((await cell.textContent()).trim(), w.cell, `row ${i}'s Effort cell`);
              assert.equal(await cell.getAttribute("title") || "", w.tip, `row ${i}'s Effort tooltip`);
              // the request's own page, where a narrow window has folded
              // the column away too
              const d = await openRequest(p, rows.nth(i));
              const dd = await d.evaluate((el, name) => {
                const dt = [...el.querySelectorAll("dt")].find((x) => x.textContent.trim() === name);
                return dt ? dt.nextElementSibling.textContent.trim() : null;
              }, await p.evaluate(() => t("Effort")));
              assert.equal(dd, w.detail ?? w.tip, `row ${i}'s detail`);
              await closeRequest(p);
            }
            assert(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), "the page doesn't scroll sideways");
            assert.deepEqual(errors, []);
          } finally {
            await context.close();
          }
        });
      }
    }
  });
}
