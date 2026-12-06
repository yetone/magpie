// Run with Node's test runner and Playwright on the module path; see README.md.
// One name for an account or a key wherever it is shown (quentin_hsu on
// X: with a note set on an account or a key, some places still showed the
// address or the key). A record (a request, a route, a key's card) keeps
// the vendor's user or the key's fingerprint, and the page names it as it
// is drawn, by the name the user gave it now: a key renamed after the
// request was made reads by its new name. Usage's requests (the row and
// its page), Usage's key card, and Routing's stage, with Hide accounts on:
// the user's own names stay in sight, the accounts are hidden. Chromium
// and WebKit, every language, wide and narrow; no backend, the API is
// faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const WORK = "work@x.test", SPARE = "spare@x.test";
const inHours = (h) => new Date(Date.now() + h * 3600e3 + 60e3).toISOString();
const base = { icon: "generic", chat: "https://example.invalid/v1", responses: "", anthropic: "", catalog: "", models: [{ id: "m", on: true }], agents: [], fallback: [], headers: {}, proxy: "", routing: "usage" };
const providers = () => ({ providers: [
  { ...base, id: "codex", name: "Codex", keyList: [],
    account: { agent: "codex", agentName: "Codex", user: WORK, plan: "Pro",
      logins: [{ user: WORK, plan: "Pro", active: true, on: true }, { user: SPARE, plan: "Plus", on: true }] },
    accountNames: { [WORK]: "Work seat" } },
  // the key k1 was "Old name" when the request and the card were read
  { ...base, id: "keyed", name: "Keyed", key: { set: true, masked: "sk-…1111" }, keyList: [
    { id: "k1", name: "Team key", masked: "sk-…1111", active: true, on: true },
    { id: "k2", name: "", masked: "sk-…2222", on: true },
  ] },
], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });

const now = Date.now();
const ROWS = [
  { t: new Date(now - 60e3).toISOString(), agent: "claude", agentName: "Claude Code", icon: "generic", provider: "codex", providerName: "Codex", providerAccount: WORK,
    host: "chatgpt.com as " + WORK, req: "m", model: "m", in: 100, out: 10, ms: 900, status: 200, cost: 0.01, priced: true },
  { t: new Date(now - 120e3).toISOString(), agent: "claude", agentName: "Claude Code", icon: "generic", provider: "keyed", providerName: "Keyed", providerKeyId: "k1", providerKeyName: "Old name",
    host: "api.keyed.test", req: "m", model: "m", in: 100, out: 10, ms: 900, status: 200, cost: 0.01, priced: true },
];
const QUOTAS = [
  { provider: "keyed", name: "Keyed", icon: "generic", plan: "Coding Plan", user: "Old name", key: "k1", windows: [{ name: "5 hours", used: 20, resetsAt: inHours(3) }] },
  { provider: "keyed", name: "Keyed", icon: "generic", plan: "Coding Plan", user: "sk-…2222", key: "k2", windows: [{ name: "5 hours", used: 40, resetsAt: inHours(3) }] },
];
// the stage's seats, as the gateway's trace tells them: k1 by the name it
// had then
const ORDER = [
  { id: "codex", provider: "codex", name: "Codex", who: WORK, kind: "account", agent: "codex", model: "m", routing: "usage", known: true, used: 0.1, rank: 0 },
  { id: "codex@" + SPARE, provider: "codex", name: "Codex", who: SPARE, kind: "account", agent: "codex", model: "m", routing: "usage", known: true, used: 0.2, rank: 1 },
  { id: "keyed#k1", provider: "keyed", name: "Keyed", who: "Old name", kind: "key", model: "m", routing: "usage", tokens: 100, rank: 0 },
  { id: "keyed#k2", provider: "keyed", name: "Keyed", who: "sk-…2222", kind: "key", model: "m", routing: "usage", tokens: 200, rank: 1 },
];

function serve(lang, waits) {
  const settings = { theme: "light", lang, quotaLeft: false, currency: "usd" };
  const route = { id: 1, seq: 1, time: new Date(now - 2000).toISOString(), agent: "claude", model: "group/mixed", provider: "codex",
    group: { id: "mixed", name: "Mixed", routing: "usage", affinity: "", members: ["codex/m", "keyed/m"] }, order: ORDER,
    tries: [{ id: "codex", model: "m", start: new Date(now - 1990).toISOString(), done: true, status: 200, ms: 300 }], done: true, status: 200, ms: 320, tokens: 100 };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", icon: "generic", path: "/fixture", fields: [] }], profiles: [], settings, fx: { rate: 7.2, at: new Date().toISOString() } });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json(QUOTAS);
    if (url.pathname === "/api/usage/requests") return json({ period: url.searchParams.get("period"), rows: ROWS, offset: 0, total: ROWS.length, calls: 2, errors: 0,
      input: 200, output: 20, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0.02, unpriced: 0, agents: [{ id: "claude", name: "Claude Code", icon: "generic" }] });
    if (url.pathname === "/api/usage") return json({ calls: 2, errors: 0, input: 200, output: 20, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 0, cost: 0.02, bucket: "day", series: [], agents: [], models: [], path: "~/.config/magpie/usage.jsonl" });
    if (url.pathname === "/api/gateway/trace") {
      const out = (routes) => json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes });
      if (!url.searchParams.get("wait")) return out([route]);
      return new Promise((res) => waits.push(() => res(out([]))));
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

// the masked runs' values inside an element
const raws = (loc) => loc.evaluateAll((es) => es.flatMap((e) => [...e.querySelectorAll(".pii")].map((p) => p.dataset.raw)));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    test(`${engine} ${lang}: an account and a key read by the names the user gave them`, { timeout: 90000 }, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const waits = [];
      t.after(async () => { for (const w of waits) w(); await browser.close(); });
      for (const width of [1100, 420]) {
        const context = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(6000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, waits));

        // Usage: the key's card by the key's name now, the other by its mask.
        // The providers first, as the app has them long before a card is read
        await page.goto("http://magpie.test/?view=providers");
        await page.waitForFunction(() => provList()?.length === 2);
        await page.evaluate(() => show("usage"));
        await page.locator(".subscription-account .user").nth(1).waitFor({ state: "attached" });
        const cards = await page.locator(".subscription-account .user").evaluateAll((us) => us.map((u) => [u.textContent, u.classList.contains("own-name")]));
        assert.deepEqual(cards.sort(), [["Team key", true], ["sk-…2222", false]], "the key's card by its name now");

        // Usage › Requests: the row and its page name the account by its
        // note and the key by its name now
        await page.locator(":is(#usageTab .opt, .nav-s):visible", { hasText: new RegExp("^" + await page.evaluate(() => t("Requests")) + "(?!\\p{L})", "u") }).click();
        const rows = page.locator(".led tbody tr.led-row");
        await rows.nth(1).waitFor();
        assert.deepEqual(await rows.locator(".where-name").allTextContents(), ["Codex · chatgpt.com as Work seat", "Keyed · api.keyed.test"]);
        for (const [n, want] of [[0, "Work seat"], [1, "Team key"]]) {
          await rows.nth(n).click();
          await page.locator("#ledReqPane .led-dl").waitFor();
          assert.equal(await page.locator("#ledReqPane .led-dl dd.own-name").textContent(), want, `the request's account or key is ${want}`);
          await page.locator("#ledReqPane .led-req-back").click();
          await page.locator("#ledReqPane").waitFor({ state: "hidden" });
        }
        assert.ok(!(await page.locator("#view-usage").textContent()).includes("Old name"), "the key's old name is nowhere");

        // Routing: the stage's seats by their names, a key's as it is now
        await page.evaluate(() => show("routing"));
        const folds = page.locator(".rt-accts > li.rt-fold:not(.open)");
        await page.locator(".rt-accts > li").first().waitFor();
        while (await folds.count()) await folds.first().click();
        await page.locator(".rt-accts > li[title]:not(.rt-fold)").nth(3).waitFor({ state: "attached" });
        // a seat by its id, its tooltip's first line (masked, it is kept in
        // data-pii-title)
        const seat = (id) => page.locator(".rt-accts > li:not(.rt-fold)").filter({ has: page.locator(".who") })
          .and(page.locator(`[title^="${id}"], [data-pii-title^="${id}"]`)).locator(".who").first();
        const seen = {};
        for (const w of ORDER) seen[w.id] = [await seat(w.id).textContent(), await seat(w.id).evaluate((e) => e.classList.contains("own-name"))];
        assert.deepEqual(seen, { codex: ["Work seat", true], ["codex@" + SPARE]: [SPARE, false], "keyed#k1": ["Team key", true], "keyed#k2": ["sk-…2222", false] });

        // Hide accounts: the user's own names in sight, the account hidden
        await page.evaluate(() => hideAccounts.set(true, true));
        await page.waitForFunction((id) => document.querySelector(`.rt-accts > li[data-pii-title^="${id}"] .who .pii`), "codex@" + SPARE);
        assert.deepEqual(await raws(seat("codex@" + SPARE)), [SPARE]);
        for (const id of ["codex", "keyed#k1"]) assert.deepEqual(await raws(seat(id)), [], `${id}'s own name is not masked`);
        await page.evaluate(() => show("usage"));
        await page.locator(".subscription-account .user").first().waitFor({ state: "attached" });
        const own = page.locator(".subscription-account .user.own-name");
        assert.equal(await own.textContent(), "Team key");
        assert.deepEqual(await raws(own), [], "the key's own name on its card is not masked");
        assert.deepEqual(errors, []);
        await context.close();
      }
    });
  }
}
