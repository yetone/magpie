// Run with Node's test runner and Playwright on the module path; see README.md.
// #9388 (Kevin8 on Discord): a group on Free quota by expiry, its
// WorkBuddy member's provider set to Least used first. The gateway orders
// that provider's accounts by its own routing inside the group
// (ownRouting), so B, 9% used, went before A, 10% used, though A's quota
// is lost first. A's row said only what it had left and read as passed
// over for nothing. It now says its provider's own routing put it behind,
// and names that routing; kept on B for its conversation, it says that
// instead. A row of the group's own routing behind a row of another
// member, and a provider asked for alone, say nothing of it. In every
// language, at a window's width and at 420px, in both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ROUTING_ASSETS || path.resolve(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();

const acct = (who, used, routing) => ({ id: "workbuddy-ai/" + who, provider: "workbuddy-ai", name: "WorkBuddy AI", who, kind: "account", agent: "workbuddy-ai",
  model: "glm-5.2", known: true, used, routing, plan: "free" });

// kind "group": B then A, WorkBuddy on Least used first in a group on
// Free quota by expiry; "kept": the same, the conversation kept on B;
// "same": WorkBuddy routed as the group is, weighed with it; "alone":
// workbuddy-ai/glm-5.2 asked for, no group
function routeOf(kind) {
  const r = kind === "same" ? "expiring" : "usage";
  const order = [acct("b@example.com", 9, r), acct("a@example.com", 10, r)];
  const tries = [{ id: order[0].id, model: "glm-5.2", start: iso(now - 2000), done: true, ms: 800, status: 200 }];
  const base = { id: 7, seq: 7, time: iso(now - 2000), agent: "claude", provider: "workbuddy-ai", done: true, status: 200, ms: 900, tokens: 1500, order, tries };
  if (kind === "alone") return { ...base, model: "workbuddy-ai/glm-5.2" };
  return {
    ...base, model: "group/wb",
    group: { id: "wb", name: "wb", routing: "expiring", affinity: "", members: ["workbuddy-ai/glm-5.2"] },
    ...(kind === "kept" ? { affinity: { why: "cache", last: order[0].id, at: iso(now - 60e3), cacheRead: 40000, cacheWrite: 200 } } : {}),
  };
}

function serve(lang, route) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft: true } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 7, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route] });
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// what A's row says: behind by its provider's routing, kept on another,
// then what it has left alone
const words = {
  en: ["90% left · behind by its provider's own routing (Least used first)", "90% left · conversation kept on another", "90% left"],
  zh: ["剩余 90% · 按供应商自己的路由（用量少的优先）排在后面", "剩余 90% · 会话留在另一个账号", "剩余 90%"],
  "zh-TW": ["剩餘 90% · 按供應商自己的路由（用量少的優先）排在後面", "剩餘 90% · 對話留在另一個帳號", "剩餘 90%"],
  ja: ["残り 90% · プロバイダ自身のルーティング（使用量が最少のものを優先）で後回し", "残り 90% · 会話は別のアカウントに固定", "残り 90%"],
  de: ["90% übrig · von der eigenen Weiterleitung seines Anbieters zurückgestellt (Am wenigsten genutzte zuerst)", "90% übrig · Unterhaltung bleibt bei einem anderen", "90% übrig"],
};
const cases = [["group", 0], ["kept", 1], ["same", 2], ["alone", 2]];

const rowText = (page, who) => page.locator(".rt-accts > li", { hasText: who }).first().locator(".st, em").first();

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a member its provider's own routing put behind says so`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(words)) {
      for (const width of [1100, 420]) {
        for (const [kind, i] of cases) {
          await t.test(`${lang} at ${width}px, ${kind}`, async () => {
            const ctx = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
            try {
              const page = await ctx.newPage();
              page.setDefaultTimeout(5000);
              page.setDefaultNavigationTimeout(60000);
              const errors = [];
              page.on("pageerror", (e) => errors.push(e.message));
              await page.route("**/*", serve(lang, routeOf(kind)));
              await page.goto("http://magpie.test/?view=routing");
              const a = rowText(page, "a@example.com");
              await a.waitFor();
              await page.waitForFunction((w) => [...document.querySelectorAll(".rt-accts > li")].some((l) => l.textContent.includes(w)), words[lang][i], { timeout: 4000 }).catch(() => {});
              assert.equal((await a.textContent()).trim(), words[lang][i]);
              // the first's own row says it answered, not a reason to be behind
              const b = (await rowText(page, "b@example.com").textContent()).trim();
              assert.ok(!words[lang].slice(0, 2).some((w) => b.includes(w.split(" · ")[1])), b);
              const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
              assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
              assert.deepEqual(errors, []);
            } finally {
              await ctx.close();
            }
          });
        }
      }
    }
  });
}
