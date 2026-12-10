// Run with Node's test runner and Playwright on the module path; see README.md.
// #9175 (bibibiu-84): on a wide window the Routing page's "Accounts and
// keys" was forced into a narrow side column — 336px of a page kept to
// 1200px — while the requests beside it kept ~850px they did not need, so
// maximizing the window made the accounts smaller and a page of many
// accounts a narrow scrolling card. The accounts take a third of a wide
// page now, and the requests keep the room their one-line rows and the
// model that answered need (#1926). Where the page is too narrow for both
// columns, the accounts go under the requests across the page's width, as
// before.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = new Date();
const at = (i) => new Date(now.getTime() - (i + 1) * 60e3).toISOString();
const renew = new Date(now.getTime() + 3 * 864e5).toISOString();
const W = {
  aihub: { id: "aihubmix", provider: "aihubmix", name: "AiHubMix", kind: "provider", model: "glm-5.3-flash", icon: "aihubmix-color", routing: "smart" },
  c1: { id: "codex:a", provider: "codex", name: "Codex", who: "ann@example.com", plan: "plus", kind: "account", model: "gpt-5.6-terra", known: true, used: 9, renews: [renew], icon: "codex-color", routing: "smart" },
  c2: { id: "codex:b", provider: "codex", name: "Codex", who: "bob@example.com", plan: "pro", kind: "account", model: "gpt-5.6-terra", known: true, used: 4, renews: [renew], icon: "codex-color", routing: "smart" },
  cop: { id: "copilot:a", provider: "copilot", name: "Copilot", who: "ann", kind: "account", model: "gpt-6-sol", known: true, used: 1, renews: [renew], icon: "githubcopilot", routing: "smart" },
  ds: { id: "deepseek", provider: "deepseek", name: "DeepSeek", kind: "provider", model: "deepseek-flash", icon: "deepseek-color", routing: "smart" },
  or: { id: "openrouter", provider: "openrouter", name: "OpenRouter", kind: "provider", model: "openai/gpt-6-sol", icon: "openrouter", routing: "smart" },
  wb: { id: "wb:a", provider: "workbuddy", name: "WorkBuddy", who: "ann", kind: "account", model: "glm", known: false, icon: "generic", routing: "smart" },
};
const mk = (i, w, model, extra = {}) => ({
  id: 200 - i, seq: 200 - i, time: at(i), agent: i % 2 ? "codex" : "curl", model, provider: w.provider,
  order: Object.values(W).filter((x) => x.provider === w.provider), done: true, status: 200, ms: 5000 + i * 900, tokens: 90000 + i * 700,
  tries: [{ id: w.id, model: w.model || model.split("/").pop(), start: at(i), done: true, status: 200, ms: 5000 }], ...extra,
});
const routes = [
  mk(0, W.ds, "deepseek/deepseek-flash"), mk(1, W.ds, "deepseek/deepseek-flash"),
  ...[2, 3, 4, 5].map((i) => ({ ...mk(i, W.c1, "codex/gpt-5.6-terra"), tries: [{ id: W.c1.id, model: "gpt-5.6-terra", start: at(i), done: true, status: 200, ms: 8000, effort: "medium" }] })),
  { ...mk(6, W.c1, "codex/gpt-6-luna"), tries: [{ id: W.c1.id, model: "gpt-6-luna", start: at(6), done: true, status: 200, ms: 8000 }] },
  { ...mk(7, W.c1, "codex/gpt-5.6-luna"), tries: [{ id: W.c1.id, model: "gpt-5.6-luna", start: at(7), done: true, status: 200, ms: 8000 }] },
  mk(8, W.cop, "copilot/gpt-6-sol"), mk(9, W.aihub, "aihubmix/glm-5.3-flash"), mk(10, W.or, "openrouter/openai/gpt-6-sol"), mk(11, W.wb, "workbuddy/glm"),
];
function serve(lang) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/t", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: now.toISOString(), seq: 200, totals: { requests: routes.length, rerouted: 0, errors: 0 }, routes });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

// the boxes of the page: the requests' and the accounts' columns, and
// whether the requests' rows keep their model whole and their numbers on
// one line
const read = () => {
  const more = document.querySelector("#rtMore"), cols = more.querySelector(".rt-cols");
  const req = cols.children[0].getBoundingClientRect(), acts = cols.children[1].getBoundingClientRect();
  const inked = (e) => { const r = document.createRange(); r.selectNodeContents(e); return r.getBoundingClientRect().width; };
  const rows = [...more.querySelectorAll(".rt-req")];
  return {
    more: more.clientWidth, side: more.classList.contains("min1150"),
    req: req.width, acts: acts.width,
    cut: rows.filter((row) => {
      const mdl = row.querySelector(".to .said .mdl");
      return !mdl || mdl.scrollWidth > mdl.clientWidth + 1 || inked(mdl) > mdl.getBoundingClientRect().width + 0.01;
    }).length,
    wrapped: rows.filter((row) => {
      const kids = [...row.querySelector(".meta").children];
      return kids.length > 1 && kids[kids.length - 1].getBoundingClientRect().top - kids[0].getBoundingClientRect().top > 2;
    }).length,
    clipped: rows.reduce((n, row) => n + [...row.querySelectorAll(".rt-metric")].filter((e) => e.scrollWidth > e.clientWidth + 1).length, 0),
    over: document.documentElement.scrollWidth - innerWidth,
  };
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh"])) {
    test(`${engine} ${lang}: a wide Routing page gives the accounts the room the requests do not need`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await browser.newPage({ viewport: { width: 1920, height: 1400 }, reducedMotion: "reduce" });
      page.setDefaultTimeout(10000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang));
      await page.goto("http://magpie.test/?view=routing");
      await page.locator(".rt-act").first().waitFor();
      await page.waitForTimeout(400);

      // a maximized window: the page kept to 1200px, the accounts beside
      // the requests (bibibiu-84: 336px of accounts, ~850px of requests)
      for (const width of [1920, 1440]) {
        await page.setViewportSize({ width, height: 1400 });
        await page.waitForTimeout(400);
        const m = await page.evaluate(read);
        assert(m.side, `${width}px: the accounts beside the requests`);
        assert(m.more >= 1170, `${width}px: a wide page (${m.more})`);
        assert(m.acts >= 380, `${width}px: the accounts are not a narrow side column (${m.acts}px of ${m.more}px)`);
        assert(m.req >= 760, `${width}px: the requests keep their one-line width (${m.req}px)`);
        assert(m.req > m.acts * 1.6, `${width}px: the requests keep more room than the accounts (${m.req} / ${m.acts})`);
        assert.equal(m.cut, 0, `${width}px: the model that answered is whole`);
        assert.equal(m.wrapped, 0, `${width}px: the requests' numbers stay on one line`);
        assert.equal(m.clipped, 0, `${width}px: no metric is clipped`);
        assert(m.over <= 0, `${width}px: no sideways scroll (${m.over})`);
      }

      // a narrower window: the accounts under the requests, across the
      // page's width, as before
      await page.setViewportSize({ width: 1320, height: 1400 });
      await page.waitForTimeout(400);
      const narrow = await page.evaluate(read);
      assert(!narrow.side, "narrow: the accounts under the requests");
      assert(narrow.acts > 1000, `narrow: the accounts across the page (${narrow.acts}px)`);
      assert.equal(narrow.cut, 0, "narrow: the model that answered is whole");
      assert(narrow.over <= 0, `narrow: no sideways scroll (${narrow.over})`);
      assert.deepEqual(errors, []);
    });
  }
}
