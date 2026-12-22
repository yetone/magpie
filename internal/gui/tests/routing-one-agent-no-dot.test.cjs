// Run with Node's test runner and Playwright on the module path; see README.md.
// An agent alone on the Routing stage isn't marked with its colour: the
// dot by its name tells it from the other agents' wires and requests, and
// with none beside it, it tells nothing (cxzlw on Discord: a lone green dot
// by DeepSeek Harness's name). A second agent's request marks both, each
// in its own colour.
// Every language, Chromium and WebKit, 1100 and 420px; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ROUTING_ASSETS || path.join(__dirname, "../assets"));
const AGENTS = [["dsh", "DeepSeek Harness"], ["claude", "Claude Code"]];
const ago = (s) => new Date(Date.now() - s * 1e3).toISOString();
const route = (id, agent) => {
  const seat = { id: `p${id}#k`, provider: `p${id}`, name: `Provider ${id}`, who: `key-${id}`, kind: "key", model: "deepseek-v4-flash" };
  return { id, seq: id, time: ago(5 - id), agent, model: "group/deepseek-flash", provider: seat.provider, done: false, order: [seat],
    tries: [{ id: seat.id, model: seat.model, start: ago(4), done: false }] };
};

function serve(lang, live) {
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: AGENTS.map(([id, name]) => ({ id, name, path: "", fields: [] })), profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) {
        if (live.queued.length) return json(live.queued.shift());
        live.pending.push(request);
        return;
      }
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route(1, "dsh")] });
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

function send(live, routes) {
  const d = { mine: true, now: new Date().toISOString(), seq: ++live.seq, totals: { requests: live.seq }, routes };
  const r = live.pending.shift();
  if (r) r.fulfill({ json: d }); else live.queued.push(d);
}

// each agent's node: its name, whether its dot is drawn and the dot's
// colour against the agent's own
const marks = (page) => page.evaluate(() => [...document.querySelectorAll(".rt-srcs .rt-src")].map((n) => {
  const s = getComputedStyle(n.querySelector("b"), "::before");
  return { name: n.querySelector("b").textContent, drawn: s.content !== "none" && s.display !== "none", w: s.width };
}));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: an agent alone on the stage has no dot, two each have theirs`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await browser.newPage({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (error) => errors.push(error.message));
        const live = { pending: [], queued: [], seq: 1 };
        await page.route("**/*", serve(lang, live));
        await page.goto("http://magpie.test/?view=routing");
        await page.waitForFunction(() => document.querySelectorAll(".rt-srcs .rt-src").length === 1);
        assert.deepEqual((await marks(page)).map((m) => m.drawn), [false], "the lone agent is marked");

        // a second agent's request: both are marked, each in its own colour
        send(live, [route(1, "dsh"), route(2, "claude")]);
        await page.waitForFunction(() => document.querySelectorAll(".rt-srcs .rt-src").length === 2);
        const two = await marks(page);
        assert.deepEqual(two.map((m) => [m.drawn, m.w]), [[true, "7px"], [true, "7px"]], JSON.stringify(two));
        const hues = await page.evaluate(() => [...document.querySelectorAll(".rt-srcs .rt-src")].map((n) => getComputedStyle(n.querySelector("b"), "::before").backgroundColor));
        assert.equal(new Set(hues).size, 2, "colours: " + hues);

        assert.deepEqual(errors, []);
      });
    }
  }
}
