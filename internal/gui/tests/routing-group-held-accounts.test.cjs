// Run with Node's test runner and Playwright on the module path; see README.md.
// abcd___1 on Discord: a routing group held to some of a provider's
// accounts (Group.Accounts) had a plan bar of all of them. The bar, and
// its hover's count, are of the accounts the group may send through, as
// the gateway holds it (groupAllows): those it names, every one but
// those it keeps out, and, when each member of the provider is pinned to
// an account, those alone; a group naming none has all of them. Every
// language, Chromium and WebKit, wide and a phone's width.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ROUTING_ASSETS || path.join(__dirname, "../assets"));
const M = "zc/glm";
const models = [{ id: M, name: "GLM-5.3-Flash", providerName: "ZCode", icon: "generic" }];
const info = (ids) => ids.map((id) => ({ id, ready: true, provider: "zc", name: "ZCode" }));
const grp = (id, members, accounts) => ({ id, name: id, members, ready: true, memberInfo: info(members), ...(accounts ? { accounts } : {}) });
const groups = [
  grp("all", [M]),
  grp("a-only", [M], ["zc/id-a"]),
  grp("not-c", [M], ["zc/!id-c"]),
  grp("pinned-b", [M + "#id-b"]),
];
// a1 has 10 credits of 100 left, b1 50, c1 100
const used = { a: 90, b: 50, c: 0 };
const card = (u) => ({ provider: "zc", name: "ZCode", kind: "subscription", icon: "generic", plan: "Start Plan", user: u + "1@example.com", readAt: new Date().toISOString(),
  windows: [{ name: "Credits", amount: used[u], limit: 100, unit: "credits", resetsAt: new Date(Date.now() + 9 * 864e5).toISOString() }] });
const quotas = ["a", "b", "c"].map(card);
const accounts = { zc: ["a", "b", "c"].map((u) => ({ id: "zc/id-" + u, name: u + "1", user: u + "1@example.com", provider: "zc", providerName: "ZCode", account: true, plan: "Start Plan" })) };
// [group]: what is left of how much, and how many accounts the hover counts
const want = { all: ["160", "300", 3], "a-only": ["10", "100", 1], "not-c": ["60", "200", 2], "pinned-b": ["50", "100", 1] };
const langs = ["en", "zh", "zh-TW", "ja", "de"];

function serve(lang, web) {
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
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [], accounts });
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of langs) {
    for (const { width, web } of [{ width: 1280, web: false }, { width: 420, web: true }]) {
      test(`${engine} ${lang} ${width}px: a group's plan bar is of the accounts it may use`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const context = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
        t.after(() => browser.close());
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, web));
        await page.goto("http://magpie.test/?view=groups");
        await page.waitForFunction((n) => document.querySelectorAll("#view-groups .rt-group .rt-gquota").length >= n, groups.length, { timeout: boot });
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `held-accounts-${engine}-${lang}-${width}.png`) });
        const got = Object.fromEntries(await page.$$eval("#view-groups .rt-group", (cs) => cs.map((c) => {
          const l = c.querySelector(".rt-gquota");
          return [c.dataset.id, { fig: l?.querySelector(".fig")?.textContent || "", title: l?.title || "" }];
        })));
        for (const [id, [left, whole, n]] of Object.entries(want)) {
          const nums = (got[id]?.fig.match(/\d+/g) || []).join(" ");
          assert.equal(nums, `${left} ${whole}`, `${id}: ${left} of ${whole} credits left (${got[id]?.fig})`);
          const counted = /(\d+)/.exec(got[id].title.split("\n").find((s) => /\d/.test(s) && !/credit|积分|積分|クレジット|Credit/i.test(s)) || "")?.[1];
          assert.equal(counted ? Number(counted) : 1, n, `${id}: the hover counts ${n} account(s): ${JSON.stringify(got[id].title)}`);
        }
        assert.deepEqual(errors, []);
      });
    }
  }
}
