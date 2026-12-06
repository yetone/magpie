// Run with Node's test runner and Playwright on the module path; see README.md.
// agy's and the Antigravity app's own calls, under "Only switch agy's
// sign-in", go straight to Google and are read from their session files,
// which name no account: the Requests table said only "Local session"
// (Q_in_Atl on X: "I can't tell what was used"). A row magpie's record of
// its switches names (signed_in) shows the account with the provider's
// logo, the provider and the account in its tooltip and its detail, and
// its Local session badge and data source say where the account comes
// from. A row the record doesn't cover still says only Local session. In
// every language, Chromium and WebKit, wide and narrow; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const reader = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const now = Date.now();
const at = (i) => new Date(now - i * 60000).toISOString();
const NAME = "Antigravity (local agy CLI)";
const BASE = { agent: "agy", agentName: "Antigravity CLI", icon: "antigravity-color", source: "log", provider: "session-unknown", providerName: "Local session", model: "gemini-4-argon", in: 1200, out: 300, cache_read: 0, cache_write: 0, ms: 2100, status: 0, cost: 0.01, priced: true };
const ROWS = [
  { ...BASE, t: at(1), session: "2b0e6c1a-1d3e-4f6a-9a51-0f1c2d3e4f5a", session_account: "b@x.com", signed_in: { id: "agy-cli", name: NAME, icon: "antigravity-color" } },
  { ...BASE, t: at(2), session: "8ac63d53-9162-4a29-af29-bda3428931ae" },
];
const SAYS = {
  en: "Read from the agent's session file. The account is the one magpie had signed agy in to when the call was made; the call went straight to Google, not through magpie.",
  zh: "读自 Agent 的会话文件；账号是这次调用时 magpie 让 agy 登录的账号，调用直接发往 Google，没有经过 magpie。",
  "zh-TW": "讀自 Agent 的會話檔案；帳號是這次呼叫時 magpie 讓 agy 登入的帳號，呼叫直接發往 Google，沒有經過 magpie。",
  ja: "エージェントのセッションファイルから読み取り。アカウントは、この呼び出しの時点で magpie が agy にサインインさせていたものです。呼び出しは magpie を経由せず、直接 Google に送られました。",
  de: "Aus der Sitzungsdatei des Agenten gelesen. Das Konto ist das, bei dem magpie agy zum Zeitpunkt des Aufrufs angemeldet hatte; der Aufruf ging direkt an Google, nicht über magpie.",
};
const LOCAL = { en: "Local session", zh: "本地会话", "zh-TW": "本地會話", ja: "ローカルセッション", de: "Lokale Sitzung" };

function server(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/usage/requests") return json({
      period: "today", rows: ROWS, offset: 0, total: ROWS.length, calls: ROWS.length, errors: 0, input: 2400, output: 600, cache_write: 0, cache_read: 0, cost: 0.02, reasoning: 0, unpriced: 0,
      bucket: "hour", series: [], by: { provider: [], agent: [], model: [] },
      agents: [{ id: "agy", name: "Antigravity CLI", icon: "antigravity-color" }], providers: [{ id: "session-unknown", name: "Local session", icon: "generic" }],
    });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 0, cost: 0, series: [], agents: [], models: [] });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file).catch(() => ""), status: 200, contentType });
  };
}

for (const engine of ["chromium", "webkit"]) {
  test(engine + ": agy's own call names the account magpie had signed it in to", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(SAYS)) {
      for (const width of [1200, 440]) {
        await t.test(`${lang} at ${width}`, async () => {
          const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          try {
            const p = await context.newPage();
            const errors = [];
            p.on("pageerror", (e) => errors.push(e.message));
            await p.route("**/*", server(lang));
            await p.goto("http://magpie.test/?view=usage&tab=requests");
            await p.locator("table.led tbody tr.led-row").nth(ROWS.length - 1).waitFor();
            const cells = p.locator("table.led tbody tr.led-row td.where");
            const named = cells.nth(0);
            assert.equal(await named.locator(".where-name").textContent(), "b@x.com");
            assert.equal(await named.getAttribute("title"), NAME + " · b@x.com", "the provider and the account on hover");
            assert.equal(await named.locator(".where-line .ic").getAttribute("data-icon"), "antigravity-color", "the provider's logo before the account");
            const badge = named.locator(".src.local");
            assert.equal(await badge.count(), 1);
            assert.equal((await badge.getAttribute("title")).split("\n").pop(), SAYS[lang]);
            assert.equal(await named.locator(".official").count(), 0, "magpie's record is not an official-login claim");
            // the record doesn't cover it: as before
            const bare = cells.nth(1);
            assert.equal((await bare.textContent()).trim(), LOCAL[lang]);
            assert.equal(await bare.locator(".ic").count(), 0);
            assert(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), "the page doesn't scroll sideways");

            await reader.inView(p, p.locator("table.led tbody tr.led-row").first());
            const detail = await reader.openRequest(p, p.locator("table.led tbody tr.led-row").first());
            const pairs = await detail.locator(".led-dl").evaluate((d) => [...d.querySelectorAll("dt")].map((dt) => [dt.textContent, dt.nextElementSibling.textContent]));
            const values = pairs.map(([, v]) => v);
            assert(values.includes(NAME), "the provider: " + JSON.stringify(pairs));
            assert.equal(values.filter((v) => v === "b@x.com").length, 1, "the account, once: " + JSON.stringify(pairs));
            assert(values.includes(SAYS[lang]), "where the account comes from: " + JSON.stringify(pairs));
            await reader.closeRequest(p);
            assert.deepEqual(errors, []);
          } finally {
            await context.close();
          }
        });
      }
    }
  });
}
