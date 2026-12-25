// Run with Node's test runner and Playwright on the module path; see README.md.
// #5895: an account removed from its provider stayed on Routing › Accounts
// and keys all day, counted in the fold's "{n} available"; a provider
// deleted or renamed stayed beside those there are (cxzlw on Discord). The
// list seeds itself from the day's tallies (#3351) and from every request
// the gateway still keeps, and both name whatever was weighed then. The
// history read now says which providers and accounts there are (`serves`):
// what is gone leaves the list, what was renamed is one entry under its
// name of today, on the live page only — a day looked at keeps who it had.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const P = "workbuddy";
const who = (u) => `${u}@work.example`;
const yesterday = new Date(now - 86400e3).toISOString().slice(0, 10);
// WorkBuddy routed over three accounts today; C ran out and failed every
// try, then the user removed it from the provider. A's plan is in its key.
const seat = (u, plan) => ({ id: P + "@" + who(u), provider: P, name: "WorkBuddy", who: who(u), kind: "account", agent: P, model: "m", accountId: "id-" + u, ...(plan ? { plan } : {}) });
const own = (id, name, more) => ({ id, provider: id, name, kind: "provider", model: "deep", accountId: "k-" + id, ...more });
// a relay renamed from old-015 to new-015 at noon, one deleted since that
// had one key, one deleted that had none; and two no list of providers has:
// a search API's key, and Codex's own sign-in
const search = { id: "tavily-1", provider: "tavily", name: "Tavily", who: "api.tavily.com", kind: "key", model: "search" };
const codex = { id: "codex", provider: "openai", name: "OpenAI", who: "me@own.example", kind: "account", agent: "codex", model: "gpt" };
const tallies = {
  [JSON.stringify([P, who("a"), "pro"])]: { ...seat("a", "Pro"), tried: 12, ok: 12 },
  [JSON.stringify([P, who("b")])]: { ...seat("b"), tried: 8, ok: 6, fails: { credit: 2 } },
  [JSON.stringify([P, who("c")])]: { ...seat("c"), tried: 5, ok: 0, fails: { credit: 4, quota: 1 } },
  "old-015": { ...own("old-015", "Relay old", { accountId: "k-015" }), tried: 21, ok: 20, fails: { slow: 1 } },
  "new-015": { ...own("new-015", "Relay new", { accountId: "k-015" }), tried: 10, ok: 9, fails: { slow: 1 } },
  "gone": { ...own("gone", "Gone Relay"), tried: 7, ok: 7 },
  "keyless": { ...own("keyless", "Gone Local", { accountId: undefined }), tried: 3, ok: 3 },
  "tavily-1": { ...search, tried: 4, ok: 4 },
  [JSON.stringify(["openai", who("me").replace("work", "own")])]: { ...codex, tried: 2, ok: 2 },
};
// what there is now: WorkBuddy with A and B, and the renamed relay
const serves = {
  [P]: { name: "WorkBuddy", accounts: ["id-a", "id-b"] },
  "new-015": { name: "Relay new", was: ["old-015"], accounts: ["k-015"] },
};
// two kept requests, planned over all three as rotate did before the
// removal: each weighed C, tried it, handed the request on to A; and one
// each to the relay before it was renamed and to the one deleted since
const ago = (s) => iso(now - s * 1000);
const one = (id, w, s) => ({ id, seq: id, time: ago(s), agent: "app", model: w.model, provider: w.provider, done: true, status: 200, ms: 300, order: [w], tries: [{ id: w.id, model: w.model, start: ago(s), done: true, status: 200, ms: 250 }] });
const routes = [
  one(8, own("old-015", "Relay old", { accountId: "k-015" }), 300),
  one(9, own("gone", "Gone Relay"), 280),
  ...[1, 2].map((i) => ({
    id: 10 + i, seq: 10 + i, time: ago(90 - i), agent: "app", model: "m", provider: P, done: true, status: 200, ms: 800,
    order: [seat("a", "Pro"), seat("b"), seat("c")],
    tries: [
      { id: P + "@" + who("c"), model: "m", start: ago(90 - i), done: true, status: 429, fail: "credit", ms: 200 },
      { id: P + "@" + who("a"), model: "m", start: iso(now - (90 - i) * 1000 + 200), done: true, status: 200, ms: 600 },
    ],
  })),
];

function serve() {
  const state = { agents: [{ id: "app", name: "App", path: "/test/app", fields: [] }], profiles: [], settings: { lang: "en", theme: "light", quotaLeft: false } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"en",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 12, totals: { requests: 14, rerouted: 2, errors: 0 }, routes });
    }
    if (url.pathname === "/api/gateway/history") {
      const days = [{ day: new Date(now).toISOString().slice(0, 10), requests: 14 }, { day: yesterday, requests: 4 }];
      return json(url.searchParams.get("day") ? { cut: false, days, routes } : { cut: false, days, routes: [], tallies, serves });
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [{ id: P, name: "WorkBuddy" }, { id: "new-015", name: "Relay new" }], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Accounts and keys lists the providers and accounts there are now`, async () => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    try {
      const ctx = await browser.newContext({ viewport: { width: 1100, height: 760 }, reducedMotion: "reduce" });
      const page = await ctx.newPage();
      page.setDefaultTimeout(10000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve());
      await page.goto("http://magpie.test/?view=routing");
      const acts = page.locator(".rt-acts");
      const row = (text) => acts.locator(".rt-act", { hasText: text });
      const heads = async () => (await acts.locator(".rt-prov > b").allTextContents()).map((s) => s.trim());
      // B's counts are the day's tallies (the kept requests would say none)
      await row(who("b")).first().waitFor();
      assert.deepEqual(await row(who("b")).locator(".tally span").allTextContents(), ["tried 8", "answered 6", "2 out of credit"]);
      // A is there, its plan in its key or not; C, removed from the
      // provider, is gone, though the tallies and the kept requests have it
      assert.equal(await row(who("a")).count(), 1);
      assert.equal(await row(who("c")).count(), 0);
      assert.equal(await acts.locator(".rt-act.rt-keys").count(), 0, "a fold counting an account that is gone");
      // one entry for the renamed relay, under its name of today, with its
      // whole day; the two deleted ones are gone; what is in no list of
      // providers stays
      assert.deepEqual((await heads()).sort(), ["OpenAI", "Relay new", "Tavily", "WorkBuddy"]);
      assert.equal(await row("deep").count(), 1);
      assert.deepEqual((await row("deep").locator(".tally span").allTextContents()).slice(0, 2), ["tried 31", "answered 29"]);
      // a day gone by keeps who it had
      await page.locator(".rt-days button").nth(2).click(); // Live, today, yesterday
      await row(who("c")).first().waitFor();
      assert.deepEqual((await heads()).sort(), ["Gone Relay", "Relay old", "WorkBuddy"]);
      assert.deepEqual(errors, []);
    } finally {
      await browser.close();
    }
  });
}
