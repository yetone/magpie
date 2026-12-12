// Run with Node's test runner and Playwright on the module path; see README.md.
// a309871271 on X: "路由界面能否显示token的速度？" The Routing page's
// request list said each request's speed, but the stage above it, where
// the account that answered is lit, said only "answered this request".
// That line now says how fast the reply was written, the same words and
// number as the request's row in the list ("100 tok/s", or the list's
// "≥N tok/s" floor). Only the account whose try answered says it: one the
// gateway went on from says why it was passed, and a request whose speed
// can't be told says none. Every language, both engines, a wide and a
// phone's width; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const now = new Date();
const ago = (s) => new Date(now.getTime() - s * 1e3).toISOString();
const M = "glm-5.2";
const theme = process.env.THEME || "light";
const order = [
  { id: "zcode#a1", provider: "zcode", name: "ZCode", who: "first@example.com", kind: "account", model: M },
  { id: "zcode#a2", provider: "zcode", name: "ZCode", who: "second@example.com", kind: "account", model: M },
];
// the first account turned it away, the second answered: 600 tokens in
// the 6s after a 2s first token, 100 tok/s
const timed = {
  id: 1, seq: 1, time: ago(30), agent: "claude", session: "s1", model: "zcode/" + M, provider: "zcode", order,
  tries: [
    { id: "zcode#a1", model: M, start: ago(30), done: true, status: 500, fail: "error", error: "upstream broke", ms: 300 },
    { id: "zcode#a2", model: M, start: ago(29), done: true, status: 200, ms: 8000, ttft: 2000 },
  ],
  done: true, status: 200, ms: 8000, ttft: 2000, tokens: 9600, out: 600,
};
// too little after its first token, too little in all: no speed to tell
const untimed = {
  id: 2, seq: 2, time: ago(5), agent: "claude", session: "s1", model: "zcode/" + M, provider: "zcode", order,
  tries: [{ id: "zcode#a2", model: M, start: ago(5), done: true, status: 200, ms: 5000, ttft: 4900 }],
  done: true, status: 200, ms: 5000, ttft: 4900, tokens: 9300, out: 300,
};

function serve(lang, live) {
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) {
        if (live.queued.length) return json(live.queued.shift());
        live.pending.push(request);
        return;
      }
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 1, rerouted: 1, errors: 0 }, routes: [timed] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await request.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the account that answered says how fast it wrote, as the request's row does`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"])) {
      for (const width of [1100, 420]) {
        await t.test(`${lang} ${width}px`, async () => {
          const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce", colorScheme: theme });
          t.after(() => context.close());
          const page = await context.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          const live = { pending: [], queued: [], seq: 1 };
          await page.route("**/*", serve(lang, live));
          const send = (...routes) => {
            const d = { mine: true, now: new Date().toISOString(), seq: ++live.seq, totals: { requests: live.seq }, routes };
            const r = live.pending.shift();
            if (r) r.fulfill({ json: d }); else live.queued.push(d);
          };
          const say = (key, vars = {}) => page.evaluate(([key, vars]) => t(key, vars), [key, vars]);
          const seat = (who) => page.locator(".rt-accts li:not(.rt-fold)", { has: page.locator(".who", { hasText: new RegExp("^" + who + "$") }) });
          const pick = async (who) => ((await seat(who).locator(":scope > .pick").textContent()) || "").trim();
          await page.goto("http://magpie.test/?view=routing");
          await page.locator(".rt-req").first().waitFor();
          await page.waitForFunction(() => document.querySelector(".rt-accts li.on .pick")?.textContent.trim());

          // the account that answered: its line says the speed the
          // request's row in the list says
          const listed = (await page.locator(".rt-req").first().locator(".rt-metric.speed .v").textContent()).trim();
          assert.equal(listed, await say("{n} tok/s", { n: 100 }));
          assert.equal(await pick("second@example.com"), (await say("answered this request")) + " · " + listed);
          // the one it went on from says why, with no speed
          assert.match((await seat("first@example.com").locator(":scope > em").textContent()).trim(), /^500 · /);
          assert.equal(await pick("first@example.com"), "");
          if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `stage-speed-${engine}-${lang}-${width}-${theme}.png`) });
          // the line fits its card: cut short there, never off the page
          assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false, "nothing runs off the page");

          // a request whose speed can't be told: none, not a dash
          send(untimed);
          await page.waitForFunction(() => document.querySelectorAll(".rt-req").length === 2);
          await page.waitForFunction((want) => [...document.querySelectorAll(".rt-accts li.on .pick")].some((p) => p.textContent.trim() === want), await say("answered this request"));
          assert.equal(await pick("second@example.com"), await say("answered this request"));
          assert.deepEqual(errors, []);
        });
      }
    }
  });
}
