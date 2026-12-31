// Run with Node's test runner and Playwright on the module path; see README.md.
// CryptoSarom on X: "when an account has sent more than its number of
// requests, switch to the next one". One passed over for its provider's
// Requests in a window says so in the request's own story, with when it has
// its place back, and a conversation that moved for it says why, in every
// language, at a window's width and at 420px, in both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const iso = (ms) => new Date(ms).toISOString();
const P = "workbuddy", NAME = "WorkBuddy", MODEL = "deepseek-v4.1-flash";
const acct = (who, extra = {}) => ({ id: `${P}@${who}`, provider: P, name: NAME, who, kind: "account", model: MODEL, ...extra });
const group = { id: "free", name: "free", routing: "order", members: [`${P}/${MODEL}`] };
// a: its 100 requests in 5 hours sent, back a second past the 40th minute
// from now; b: its 9 in 90 minutes sent, back by now; c answered. The
// conversation was a's
const MIN = 60e3, minute = Math.floor(Date.now() / MIN) * MIN, came = minute - MIN + 26e3;
const free = minute + 40 * MIN + 1e3, soon = came + 24e3;
const routes = () => [{
  id: 1, seq: 1, time: iso(came), agent: "codex", model: "free", provider: P, done: true, status: 200, ms: 900, tokens: 1200, group,
  affinity: { why: "window", last: `${P}@a@example.com`, at: iso(came - 2 * MIN), turn: 3 },
  order: [acct("c@example.com"), acct("a@example.com", { windowFull: 100, windowMinutes: 300, windowFree: iso(free) }),
    acct("b@example.com", { windowFull: 9, windowMinutes: 90, windowFree: iso(soon) })],
  tries: [{ id: `${P}@c@example.com`, model: MODEL, start: iso(came), done: true, status: 200, ms: 900 }],
}];

function serve(lang) {
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: routes() });
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [group], models: [], pools: [], deciders: [], found: true, links: {}, from: {} });
    if (url.pathname === "/api/groups/draft" && r.request().method() === "GET") return r.fulfill({ status: 204 });
    if (url.pathname === "/api/providers") return json({ providers: [], plugins: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;
const words = ["{who} has been sent its {n} requests in {d}: the others go before it until {time}.",
  "{who} answered this conversation last, but it has been sent all the requests its window allows, so the conversation moves."];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: an account passed over for its window of requests says so, with when it is back`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
      for (const width of [980, 420]) {
        await t.test(`${lang} at ${width}px`, async () => {
          const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          try {
            const page = await ctx.newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [];
            page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
            await page.route("**/*", serve(lang));
            await page.goto("http://magpie.test/?view=routing");
            await page.waitForFunction((p) => [...document.querySelectorAll(`.rt-accts > li[title^="${p}@"]`)].filter((l) => l.offsetParent).length === 3, P, { timeout: boot });
            const say = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v || {}]);
            // its minutes, up to the next whole one: how the hour is said
            // is the language's
            const minutes = (f) => ":" + String(new Date(f).getMinutes()).padStart(2, "0");
            await page.locator(".rt-req").first().click();
            // a sentence's parts between its values: each says it whole
            const parts = async (k) => (await say(k, { who: "@@", n: "@@", d: "@@", time: "@@" })).split("@@").map((x) => x.trim()).filter((x) => x.length > 1);
            const [full, moved] = [await parts(words[0]), await parts(words[1])];
            const has = (s, ps) => ps.every((p) => s.includes(p));
            await page.waitForFunction((want) => [...document.querySelectorAll(".rt-steps li")].some((li) => want.every((w) => li.textContent.includes(w))), full);
            const story = await page.locator(".rt-steps li").allTextContents();
            const of = (who, ps) => story.filter((s) => s.includes(who) && has(s, ps));
            const [a, b] = [of("a@example.com", full), of("b@example.com", full)];
            assert.equal(a.length, 1, `${lang}: ${JSON.stringify(story)}`);
            assert.equal(b.length, 1, `${lang}: ${JSON.stringify(story)}`);
            const h5 = await say("{n} h", { n: 5 }), h1 = await say("{h} h {m} min", { h: 1, m: 30 });
            for (const w of ["100", h5, minutes(minute + 41 * MIN)]) assert.ok(a[0].includes(w), `${lang}: ${a[0]} lacks ${w}`);
            for (const w of ["9", h1, minutes(minute)]) assert.ok(b[0].includes(w), `${lang}: ${b[0]} lacks ${w}`);
            assert.equal(story.filter((s) => s.includes("c@example.com") && has(s, full)).length, 0, `${lang}: ${JSON.stringify(story)}`);
            // and why the conversation isn't where it was
            assert.equal(of("a@example.com", moved).length, 1, `${lang}: ${JSON.stringify(story)}`);
            const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
            assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
            if (process.env.SHOTS && lang === "zh") await page.screenshot({ path: path.join(process.env.SHOTS, `window-full-${width}.png`) });
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }
  });
}

test("every word of a window used up is in each language", async () => {
  const strings = {};
  globalThis.magpie = { strings: (o) => Object.assign(strings, o) };
  new Function(await fs.readFile(path.join(assets, "plugins/routing/i18n.js"), "utf8"))();
  for (const k of words) for (const lang of ["zh", "zh-TW", "ja", "de", "ko"]) assert.ok(strings[lang]?.[k], `${lang} lacks ${k}`);
});
