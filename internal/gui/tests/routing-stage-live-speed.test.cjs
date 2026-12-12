// Run with Node's test runner and Playwright on the module path; see README.md.
// a309871271 on X, after the Routing stage learned to say how fast a
// finished request was written (routing-stage-speed): "最好可以看到实时的
// token速度" (best would be the real-time token speed). While a reply is
// still coming, the account answering it now says how fast it writes so
// far, "≈ 100 tok/s": the gateway's estimated tokens (estTok) over the ms
// from its first content to its last (liveMs). It shows only once its
// content has come over two seconds and at a pace a stream can write at,
// it changes in place as the trace says more, and once the request is done
// it is the speed the request's row in the list says, with no ≈. The
// account the request went on from says nothing of speed throughout.
// Every language, both engines, a wide and a phone's width; no backend,
// the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const M = "glm-5.2";
const ago = (s) => new Date(Date.now() - s * 1e3).toISOString();
const order = [
  { id: "zcode#a1", provider: "zcode", name: "ZCode", who: "first@example.com", kind: "account", model: M },
  { id: "zcode#a2", provider: "zcode", name: "ZCode", who: "second@example.com", kind: "account", model: M },
];
// the first account turned it away, the second answers: in flight with
// the live numbers given; its try done with the request not yet; or done,
// 600 tokens in the 6s after a 2s first token, 100 tok/s
const route = (live, state = "flying") => {
  const done = state === "done", tried = state !== "flying";
  return {
    id: 1, seq: 1, time: ago(30), agent: "claude", session: "s1", model: "zcode/" + M, provider: "zcode", order,
    tries: [
      { id: "zcode#a1", model: M, start: ago(30), done: true, status: 500, fail: "error", error: "upstream broke", ms: 300 },
      { id: "zcode#a2", model: M, start: ago(29), done: tried, ...(tried ? { status: 200, ms: 8000, ttft: 2000 } : {}) },
    ],
    done, ...(done ? { status: 200, ms: 8000, ttft: 2000, tokens: 9600, out: 600 } : {}),
    ...live,
  };
};

function serve(lang, live) {
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) {
        if (live.queued.length) return json(live.queued.shift());
        live.pending.push(request);
        return;
      }
      // a second of content: too little to tell a pace from
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 1, rerouted: 1, errors: 0 }, routes: [route({ bytes: 2048, contentAt: Date.now(), estTok: 150, liveMs: 1000 })] });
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
  test(`${engine}: the account answering says how fast it writes so far, and settles on the request's speed`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"])) {
      for (const width of [1100, 420]) {
        await t.test(`${lang} ${width}px`, async () => {
          const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          t.after(() => context.close());
          const page = await context.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          const live = { pending: [], queued: [], seq: 1 };
          await page.route("**/*", serve(lang, live));
          const send = (...routes) => {
            const d = { mine: true, now: new Date().toISOString(), seq: ++live.seq, totals: { requests: 1 }, routes };
            const r = live.pending.shift();
            if (r) r.fulfill({ json: d }); else live.queued.push(d);
          };
          const say = (key, vars = {}) => page.evaluate(([key, vars]) => t(key, vars), [key, vars]);
          const seat = (who) => page.locator(".rt-accts li:not(.rt-fold)", { has: page.locator(".who", { hasText: new RegExp("^" + who + "$") }) });
          const pick = async (who) => ((await seat(who).locator(":scope > .pick").textContent()) || "").trim();
          const second = "second@example.com";
          const answering = await (async () => { await page.goto("http://magpie.test/?view=routing"); return say("answering…"); })();
          await page.locator(".rt-req").first().waitFor();
          await page.waitForFunction(() => /KiB/.test(document.querySelector(".rt-accts li.now > .pick")?.textContent || ""));

          // a second of content: the numbers, and no speed yet
          let line = await pick(second);
          assert.ok(line.startsWith(answering + " · 2.0 KiB"), line);
          // (every language's speed says "/s" or "/秒"; nothing else on it has a slash)
          assert.ok(!line.includes("/"), line);

          // three seconds of it, 300 tokens: 100 tok/s, first after "answering…"
          const fast = (n) => say("≈ {n} tok/s", { n });
          send(route({ bytes: 4096, contentAt: Date.now(), estTok: 300, liveMs: 3000 }));
          await page.waitForFunction((want) => document.querySelector(".rt-accts li.now > .pick")?.textContent.includes(want), await fast(100));
          line = await pick(second);
          assert.ok(line.startsWith(answering + " · " + (await fast(100)) + " · 4.0 KiB"), line);
          await seat(second).locator(":scope > .pick").evaluate((e) => { window.pickEl = e; });

          // more comes: the same line says the new pace, in place, unanimated
          send(route({ bytes: 8192, contentAt: Date.now(), estTok: 600, liveMs: 5000 }));
          await page.waitForFunction((want) => document.querySelector(".rt-accts li.now > .pick")?.textContent.includes(want), await fast(120));
          assert.ok(await seat(second).locator(":scope > .pick").evaluate((e) => e === window.pickEl), "the line was made again");
          assert.deepEqual(await page.evaluate(() => window.pickEl.getAnimations().map((a) => a.animationName || a.constructor.name)), []);
          // the account it went on from says no speed
          assert.equal(await pick("first@example.com"), "");
          assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false, "nothing runs off the page");

          // a pace no stream writes at (a burst): none, rather than a wild number
          send(route({ bytes: 9000, contentAt: Date.now(), estTok: 50000, liveMs: 2000 }));
          await page.waitForFunction((not) => !document.querySelector(".rt-accts li.now > .pick")?.textContent.includes(not), await fast(120));
          assert.ok(!(await pick(second)).includes("/"), await pick(second));

          // its try done, the request not yet: the pace so far stays
          send(route({ bytes: 8192, contentAt: Date.now(), estTok: 600, liveMs: 5000 }, "tried"));
          const answered = await say("answered this request");
          await page.waitForFunction((want) => [...document.querySelectorAll(".rt-accts li .pick")].some((p) => p.textContent.trim() === want), answered + " · " + (await fast(120)));

          // done: the request's own speed, as its row in the list says it
          send(route({ bytes: 8192 }, "done"));
          await page.waitForFunction(() => document.querySelector(".rt-req .rt-metric.speed .v"));
          const listed = (await page.locator(".rt-req").first().locator(".rt-metric.speed .v").textContent()).trim();
          assert.equal(listed, await say("{n} tok/s", { n: 100 }));
          await page.waitForFunction((want) => [...document.querySelectorAll(".rt-accts li .pick")].some((p) => p.textContent.trim() === want), answered + " · " + listed);
          assert.equal(await pick(second), answered + " · " + listed);
          assert.equal(await pick("first@example.com"), "");
          assert.deepEqual(errors, []);
        });
      }
    }
  });
}
