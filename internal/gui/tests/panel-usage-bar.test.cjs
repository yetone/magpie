// Run with Node's test runner and Playwright on the module path; see README.md.
// The tray panel's Usage tab: its bar has the period, the provider (and
// computer) pickers and Open Usage, and no refresh of its own, as the
// header's refresh reads the tab's requests again (Guanran928 on X: two
// refreshes, and Open Usage alone on a line under the period with the
// refresh far off at the right). The pickers and Open Usage go as one:
// beside the period when they fit, else on their own line, Open Usage at
// its end. Every language, the panel's width and a narrow one, Chromium and
// WebKit; no backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [440, 560, 320];

const share = (id, name, tokens) => ({ id, name, icon: "generic", calls: 3, errors: 0, input: tokens * 0.1, output: tokens * 0.1, cache_write: 0, cache_read: tokens * 0.8, cost: 0.4 });
const REQUESTS = (computers) => ({
  period: "today", rows: [], offset: 0, total: 1, calls: 3, errors: 0, input: 100, output: 100, cache_write: 0, cache_read: 800, reasoning: 0, cost: 0.4, unpriced: 0,
  bucket: "hour", series: [],
  by: { provider: [share("relay", "Relay", 1000)], agent: [], model: [share("gpt-6-sol", "gpt-6-sol", 1000)] },
  agents: [], providers: [{ id: "relay", name: "Relay", icon: "generic" }, { id: "anthropic", name: "Claude", icon: "claudecode-color" }],
  ...(computers ? { computers: [{ id: "laptop", name: "laptop" }, { id: "desk", name: "desk" }] } : {}),
});

function serve(lang, computers, asked) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/usage/requests") { asked.push(url.search); return json(REQUESTS(computers)); }
    if (url.pathname === "/api/gateway/trace") return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the panel's Usage bar has one refresh, the header's, and Open Usage at the end of the pickers' line", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      for (const width of WIDTHS) {
        for (const computers of [false, true]) {
          await t.test(`${lang} ${width}${computers ? " computers" : ""}`, async () => {
            const errors = [], asked = [];
            const ctx = await browser.newContext({ viewport: { width, height: 600 }, reducedMotion: "reduce" });
            const p = await ctx.newPage();
            p.setDefaultTimeout(5000);
            p.setDefaultNavigationTimeout(60000);
            p.on("pageerror", (e) => errors.push(e.message));
            await p.route("**/*", serve(lang, computers, asked));
            await p.goto("http://magpie.test/?mode=panel");
            await p.locator('#ptabs [data-ptab="stats"]').click();
            await p.locator("#panelUsage .pu-tot").waitFor();
            if (process.env.ARTIFACT_DIR) {
              await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
              await p.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}${computers ? "-computers" : ""}-panel-usage-bar.png`) });
            }

            // one refresh: the header's, which reads this tab's requests
            assert.equal(await p.locator("#panelUsage button.icon").count(), 0, "the tab has no refresh of its own");
            assert(await p.locator("#sync").isVisible(), "the header's refresh is there");
            const n = asked.length;
            await p.locator("#sync").click();
            for (let i = 0; i < 100 && asked.length === n; i++) await p.waitForTimeout(40);
            assert.equal(asked.length, n + 1, "the header's refresh reads the requests again");

            const at = await p.evaluate(() => {
              const box = (e) => { const r = e.getBoundingClientRect(); return { left: r.left, right: r.right, top: r.top, bottom: r.bottom, mid: (r.top + r.bottom) / 2 }; };
              const bar = document.querySelector("#panelUsage .pu-bar");
              const open = [...bar.querySelectorAll("button.text")].find((b) => b.dataset.feature === "usage");
              const picks = [...bar.querySelectorAll(".sess-pick")].filter((b) => b.offsetParent);
              const segs = bar.querySelector(".segs");
              const all = [...bar.querySelectorAll("button")].filter((b) => b.offsetParent).map(box);
              return { bar: box(bar), open: box(open), picks: picks.map(box), segs: box(segs), all, view: [document.documentElement.scrollWidth, innerWidth] };
            });
            const near = (a, b) => Math.abs(a - b) <= 1.5;
            // Open Usage ends where the bar does
            assert(near(at.open.right, at.bar.right), `Open Usage ends at the bar's end: ${at.open.right} against ${at.bar.right}`);
            // on the pickers' line, never alone on one
            const last = at.picks.at(-1);
            assert(near(at.open.mid, last.mid), `Open Usage is on the pickers' line: ${at.open.mid} against ${last.mid}`);
            for (const k of at.picks) assert(near(k.mid, at.picks[0].mid), "the pickers share a line");
            // the pickers start the line they are on: beside the period, or at the bar's start
            const first = at.picks[0];
            if (first.top < at.segs.bottom) assert(first.left > at.segs.right, "beside the period, after it");
            else assert(near(first.left, at.bar.left), `on a line of their own, from the bar's start: ${first.left} against ${at.bar.left}`);
            // nothing runs out of the bar or the panel
            for (const b of at.all) assert(b.left >= at.bar.left - 1 && b.right <= at.bar.right + 1, "a control runs out of the bar: " + JSON.stringify(b));
            assert(at.view[0] <= at.view[1] + 1, "no sideways scroll: " + at.view);
            assert.deepEqual(errors, []);
            await ctx.close();
          });
        }
      }
    }
  });
}
