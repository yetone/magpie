// Run with Node's test runner and Playwright on the module path; see README.md.
// FarSignalX on X (0.1.7615): with Sessions at once 1, an account that
// served its one conversation stood first in a request's order with nothing
// to say why the next one answered. Its row on Routing says its sessions
// are full and when a place is free, and so does the request's own story,
// in every language, at a window's width and at 420px, in both engines.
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
// the request came 26 s into the last whole minute. a: full, its idle one's
// place free a second past the 20th minute from now; b: full, each with a
// request out; c: full, free 24 s after the request came, so again by now;
// d answered
const MIN = 60e3, minute = Math.floor(Date.now() / MIN) * MIN, came = minute - MIN + 26e3;
const free = minute + 20 * MIN + 1e3, soon = came + 24e3;
const routes = () => [{
  id: 1, seq: 1, time: iso(came), agent: "codex", model: "free", provider: P, done: true, status: 200, ms: 900, tokens: 1200, group,
  order: [acct("a@example.com", { sessionsFull: 1, sessionsFree: iso(free) }), acct("b@example.com", { sessionsFull: 1 }),
    acct("c@example.com", { sessionsFull: 1, sessionsFree: iso(soon) }), acct("d@example.com")],
  tries: [{ id: `${P}@d@example.com`, model: MODEL, start: iso(came), done: true, status: 200, ms: 900 }],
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
const words = ["sessions full", "sessions full · free at {time}", "{who} has no room for another session ({n} at once): a place is free at {time}.", "{who} has no room for another session ({n} at once): each has a request running."];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: an account passed over for its sessions at once says so, with when a place is free`, async (t) => {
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
            const seat = (who) => page.locator(`.rt-accts > li[title^="${P}@${who}"]`);
            await page.waitForFunction((p) => [...document.querySelectorAll(`.rt-accts > li[title^="${p}@"]`)].filter((l) => l.offsetParent).length === 4, P, { timeout: boot });
            const say = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v || {}]);
            const st = (who) => seat(who).evaluate((li) => li.querySelector("em")?.textContent.trim());
            // its minutes, up to the next whole one, never cut to one
            // before the request came: how the hour is said is the language's
            const minutes = (f) => ":" + String(new Date(f).getMinutes()).padStart(2, "0");
            const time = minutes(minute + 21 * MIN), next = minutes(minute);
            const a = await st("a@example.com"), full = await say("sessions full");
            const [before] = (await say("sessions full · free at {time}", { time: "@@" })).split("@@");
            assert.ok(a.startsWith(before) && a.includes(time), `${lang}: ${a} (want ${before}${time})`);
            assert.equal(await st("b@example.com"), full);
            for (const who of ["c@example.com", "d@example.com"]) assert.ok(!(await st(who)).includes(before.trim()) && await st(who) !== full, `${lang}: ${who} says ${await st(who)}`);
            // the request's own story: each once, with the time or without
            await page.locator(".rt-req").first().click();
            const part = async (k) => (await say(k, { who: "@@", n: 1, time: "##" })).split(/@@|##/).filter((x) => x.trim().length > 3);
            const [timed, out] = [await part(words[2]), await part(words[3])];
            await page.waitForFunction((want) => [...document.querySelectorAll(".rt-steps li")].some((li) => li.textContent.includes(want)), timed[0]);
            const story = await page.locator(".rt-steps li").allTextContents();
            const of = (who, parts) => story.filter((s) => s.includes(who) && parts.every((p) => s.includes(p)));
            assert.equal(of("a@example.com", timed).length, 1, `${lang}: ${JSON.stringify(story)}`);
            assert.ok(of("a@example.com", timed)[0].includes(time), `${lang}: ${JSON.stringify(story)}`);
            assert.equal(of("b@example.com", out).length, 1, `${lang}: ${JSON.stringify(story)}`);
            assert.equal(of("c@example.com", timed).length, 1, `${lang}: ${JSON.stringify(story)}`);
            assert.ok(of("c@example.com", timed)[0].includes(next), `${lang}: want ${next}, ${JSON.stringify(story)}`);
            const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
            assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
            if (process.env.SHOTS && lang === "zh") await page.screenshot({ path: path.join(process.env.SHOTS, `sessions-full-${width}.png`) });
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }
  });
}

test("every word an account full of sessions says is in each language", async () => {
  const strings = {};
  globalThis.magpie = { strings: (o) => Object.assign(strings, o) };
  new Function(await fs.readFile(path.join(assets, "plugins/routing/i18n.js"), "utf8"))();
  for (const k of words) for (const lang of ["zh", "zh-TW", "ja", "de", "ko"]) assert.ok(strings[lang]?.[k], `${lang} lacks ${k}`);
});
