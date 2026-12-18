// Run with Node's test runner and Playwright on the module path; see README.md.
// The Routing groups page opened anew (chen on Discord: on a refresh,
// Hide plans and each group's plan lines came a frame after the groups,
// and the page jumped down). Its first draw with the groups has their
// plan lines and Hide plans, laid out for the page's width, when the
// allowances answer with the groups or a moment after: no row moves
// once it is in sight. Every language, Chromium and WebKit, wide and a
// phone's width. MAGPIE_ROUTING_ASSETS=<dir> runs it on other assets.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test, after } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ROUTING_ASSETS || path.join(__dirname, "../assets"));
const names = { wb: "WorkBuddy AI", cx: "Codex", lp: "A provider with a much longer name" };
const models = ["wb/opus", "cx/opus", "lp/opus", "cx/x", "wb/x"].map((id) => ({ id, name: id.split("/")[1], providerName: names[id.split("/")[0]], icon: "generic" }));
const info = (ids) => ids.map((id) => ({ id, ready: true, provider: id.split("/")[0], name: names[id.split("/")[0]] }));
const groups = [
  { id: "opus", name: "Claude Opus 4.5", members: ["wb/opus", "cx/opus", "lp/opus"], auto: true, ready: true, memberInfo: info(["wb/opus", "cx/opus", "lp/opus"]) },
  { id: "mine", name: "Mine", members: ["cx/x", "wb/x"], ready: true, memberInfo: info(["cx/x", "wb/x"]) },
];
const at = (days) => new Date(Date.now() + days * 864e5).toISOString();
const card = (provider, user, windows) => ({ provider, name: names[provider], kind: "subscription", icon: "generic", plan: "Pro", user, readAt: new Date().toISOString(), windows });
const quotas = [
  // three WorkBuddy accounts read and one not: their Total credits add up
  // to 355 used of 1,500; the plan's own credits, set aside, are tighter
  // (half left) and must not be the figure
  ...[100, 250, 5].map((amount, i) => card("wb", `${i}@example.com`, [
    { name: "Credits", amount: 50, limit: 100, unit: "credits", aside: true, resetsAt: at(9) },
    { name: "Total credits", amount, limit: 500, unit: "credits", resetsAt: at(9) },
  ])),
  { provider: "wb", name: names.wb, kind: "subscription", icon: "generic", user: "3@example.com", error: "401 Unauthorized" },
  // one Codex account: the 5-hour window nearly spent, the week 62% left
  card("cx", "c@example.com", [
    { name: "5 hours", used: 90, resetsAt: at(0.1) },
    { name: "7 days", used: 38, resetsAt: at(4) },
  ]),
  // two accounts with every credit spent: an empty bar
  ...["1", "2"].map((u) => card("lp", `${u}@example.com`, [{ name: "Credits", amount: 500, limit: 500, unit: "credits", resetsAt: at(20) }])),
];
// [provider]: [what the line says, how much of the bar is filled]
const hide = {"en": "Hide plans", "zh": "隐藏套餐", "zh-TW": "隱藏套餐", "ja": "プランを隠す", "de": "Tarife ausblenden"};

function serve(lang, web, wait) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [] });
    if (url.pathname === "/api/usage/quotas") { await new Promise((ok) => setTimeout(ok, wait)); return json(quotas); }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;

// what the groups page shows, read each frame from its first: kept from
// the first frame the groups are in, and again once nothing has changed
// for a while
function watch() {
  const look = () => {
    // from the page's own top: the page slides in as it opens (.view)
    const v = document.querySelector("#view-groups"), at = v ? v.getBoundingClientRect().top : 0;
    const rows = [...document.querySelectorAll("#view-groups .rt-group")];
    const b = document.querySelector("#view-groups .rt-gplans");
    return {
      rows: rows.map((r) => ({ id: r.dataset.id, top: Math.round(r.getBoundingClientRect().top - at), plans: r.querySelectorAll(".rt-gquota").length })),
      hide: b && !b.hidden && b.offsetParent ? b.textContent.trim() : null,
    };
  };
  window.__look = look;
  const tick = () => {
    if (!window.__first) {
      const l = look();
      if (l.rows.length) window.__first = l;
    }
    requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
}

const browsers = {};
after(async () => { for (const b of Object.values(browsers)) await b.close(); });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(hide)) {
    for (const { width, web } of [{ width: 1280, web: false }, { width: 420, web: true }]) {
      // the allowances' read answering as the groups' does, and a moment after
      for (const wait of [0, 150]) {
        test(`${engine} ${lang} ${width}px, allowances in ${wait}ms: the groups' first draw has their plans and Hide plans, and no row moves after`, async () => {
          browsers[engine] ||= await (engine === "webkit" ? webkit : chromium).launch();
          const ctx = await browsers[engine].newContext({ viewport: { width, height: 900 } });
          try {
            const page = await ctx.newPage();
            const errors = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.addInitScript(watch);
            await page.route("**/*", serve(lang, web, wait));
            await page.goto("http://magpie.test/?view=groups");
            await page.waitForFunction(() => window.__first, null, { timeout: boot });
            // settled: the same for half a second
            let last = "", same = 0;
            for (let i = 0; i < 60 && same < 5; i++) {
              await page.waitForTimeout(100);
              const now = JSON.stringify(await page.evaluate(() => window.__look()));
              same = now === last ? same + 1 : 0;
              last = now;
            }
            const first = await page.evaluate(() => window.__first), settled = JSON.parse(last);
            const mine = (l) => l.rows.find((r) => r.id === "mine");
            assert.ok(mine(settled)?.plans > 0, "the group has plan lines once settled: " + last);
            assert.equal(settled.hide, hide[lang], "Hide plans once settled");
            assert.equal(mine(first)?.plans, mine(settled).plans, "the group's plan lines are in its first draw: " + JSON.stringify(first));
            assert.equal(first.hide, hide[lang], "Hide plans is in the groups' first draw: " + JSON.stringify(first));
            for (const r of settled.rows) {
              const was = first.rows.find((x) => x.id === r.id);
              assert.ok(was, `${r.id} is in the first draw`);
              assert.ok(Math.abs(was.top - r.top) <= 3, `${r.id} stays where it was first drawn: ${was.top} then ${r.top}`);
            }
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }
  }
}
