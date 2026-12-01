// Run with Node's test runner and Playwright on the module path; see README.md.
// The Routing page never waits for the sessions' listing (yyhhyyyyyy on X:
// from 0.1.5263 Routing stayed on its first frame, nothing drawn, while
// the gateway listed every agent's sessions to name a Dim request). The
// trace goes out with the routes the listing hasn't named yet and says
// which listing named them (owners); the page sends that back, and a
// listing come since sends every route again, named: the request's row
// then says its session's title. A route sent again is not a new request:
// nothing more is counted or asked. English, Chinese (simplified and
// traditional), Japanese and German, at 1100px and 420px; no backend, the
// API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const M = "fake-model";
const seat = { id: "relay", provider: "relay", name: "Relay", kind: "provider", model: M };
const TITLE = "Fix the flaky login test";

function serve(lang, live) {
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "dim", name: "Dim", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      live.urls.push(url.search);
      if (url.searchParams.get("wait")) {
        if (live.queued.length) return json(live.queued.shift());
        live.pending.push(request);
        return;
      }
      // the first trace: the listing is still being made, so the Dim
      // request names no session yet
      return json({ mine: true, now: new Date().toISOString(), seq: 1, owners: 0, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [live.route("")] });
    }
    if (url.pathname === "/api/gateway/session-titles") {
      const input = request.request().postDataJSON();
      live.asked.push(input);
      return json({ titles: input.sessions.includes("dim:s-1") ? { "dim:s-1": TITLE } : {} });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await request.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: routes the sessions' listing came after are sent again, named`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await browser.newPage({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (error) => errors.push(error.message));
        const at = (s) => new Date(Date.now() - s * 1e3).toISOString();
        const live = {
          pending: [], queued: [], urls: [], asked: [],
          route: (session) => ({ id: 7, seq: 1, time: at(5), agent: "dim", session, conv: "magpie-0123456789abcdef01234567", model: "relay/" + M, provider: "relay", done: true, status: 200, ms: 900,
            tokens: 1200, order: [seat], tries: [{ id: seat.id, model: M, start: at(5), done: true, status: 200, ms: 900 }] }),
        };
        await page.route("**/*", serve(lang, live));
        const send = (d) => {
          const r = live.pending.shift();
          if (r) r.fulfill({ json: d }); else live.queued.push(d);
        };
        const waits = () => live.urls.filter((u) => u.includes("wait=1"));
        const until = (f) => new Promise((r) => { const tick = () => f() ? r() : setTimeout(tick, 50); tick(); });
        const say = (key) => page.evaluate(([lang, key]) => (lang !== "en" && I18N[lang]?.[key]) || key, [lang, key]);
        await page.goto("http://magpie.test/?view=routing");
        const em = page.locator(".rt-accts li:not(.rt-fold) > em");
        const answered = await say("answered this request");

        // drawn at once, its session not named yet; the page waits on with
        // the listing its routes were named by
        await page.waitForFunction((want) => document.querySelector(".rt-accts li:not(.rt-fold) > em")?.textContent === want, answered);
        await until(() => waits().length >= 1);
        assert.match(waits()[0], /[?&]owners=0(&|$)/, `the page sends back the listing it has: ${waits()[0]}`);
        assert(!live.urls[0].includes("owners="), `the first trace has no listing to send back: ${live.urls[0]}`);

        // the listing is in: the same route again, now named, at the same seq
        send({ mine: true, now: new Date().toISOString(), seq: 1, owners: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [live.route("s-1")] });
        await page.waitForFunction((want) => document.querySelector(".rt-accts li:not(.rt-fold) > em")?.textContent === want, `${answered} · ${TITLE}`);
        await until(() => waits().length >= 2);
        assert.match(waits()[1], /[?&]owners=1(&|$)/, `the page sends back the listing that named it: ${waits()[1]}`);
        assert(waits()[1].includes("after=1"), `still after the same seq: ${waits()[1]}`);
        assert(live.asked.some((x) => x.sessions?.includes("dim:s-1")), "the session's title is asked for");

        // one request, as before: not counted again or played as a new one
        const count = await page.evaluate(() => document.querySelectorAll(".rt-req, [data-req]").length);
        assert(count <= 1, `${count} request rows for one request`);
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-owners-again.png`) });
        }
        assert.deepEqual(errors, []);
      });
    }
  }
}
