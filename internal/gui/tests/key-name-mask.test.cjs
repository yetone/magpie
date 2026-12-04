// Run with Node's test runner and Playwright on the module path; see README.md.
// Hide accounts hides accounts, not the names the user gave their keys
// (0xBCD18E on X): with it on, gateway keys named in lowercase letters
// ("alpha") were blurred on Gateway while "Magpie", "Shxxx-model" and a
// Chinese name were not. Hide accounts matches by value, and a key's name
// that reads the same as an account's login was hidden as that account.
// A key's name is the user's own label, as an account's own name is
// (#3656): it stays in sight wherever it is the key's name (Gateway's
// keys, Usage's keys and requests, a provider's keys), while the account
// of the same text is hidden elsewhere and every key's value still is.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

// lowercase names, each also an account's login
const LOWER = ["alpha", "bravo", "charlie"];
const KEYS = [
  { id: "laptop", name: "alpha", masked: "sk-magpie-key-…111111" },
  { id: "server", name: "bravo", masked: "sk-magpie-key-…222222" },
  { id: "work", name: "charlie", masked: "sk-magpie-key-…333333" },
  { id: "lan", name: "Magpie", masked: "sk-magpie-key-…444444" },
  { id: "model", name: "Shxxx-model", masked: "sk-magpie-key-…555555" },
  { id: "zh", name: "中文名", masked: "sk-magpie-key-…666666" },
];
const PROVIDER_KEYS = ["sk-Q…1a2b", "sk-Q…3c4d"];
const base = { icon: "generic", chat: "", responses: "", anthropic: "", catalog: "", agents: [], fallback: [], headers: {}, proxy: "" };
const providers = () => ({ providers: [
  { ...base, id: "relay", name: "Relay", models: [{ id: "m", name: "Model", on: true }], keyList: [],
    account: { agent: "relay", agentName: "Relay", user: "alpha", plan: "Pro",
      logins: LOWER.map((user, i) => ({ user, plan: "Pro", active: !i, on: true })) } },
  { ...base, id: "keyed", name: "Keyed", models: [{ id: "k", name: "K", on: true }], key: { set: true, masked: PROVIDER_KEYS[0] }, keyList: [
    { id: "a", name: "alpha", masked: PROVIDER_KEYS[0], on: true },
    { id: "b", name: "bravo", masked: PROVIDER_KEYS[1], on: true },
  ] },
], presets: [], excluded: [], gateway: { running: true, window: true, mine: true, url: "http://127.0.0.1:3999", lan: false, lanURLs: [], calls: [], groups: [] } });

// the names of an element's masked runs
const raws = (loc) => loc.evaluateAll((es) => es.flatMap((e) => [...e.querySelectorAll(".pii")].map((p) => p.dataset.raw)));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: Hide accounts keeps the names of keys in sight`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 1000, height: 760 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(6000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const serve = fixture(lang, "light", [], { keys: structuredClone(KEYS) });
      await page.route("**/*", (route) => new URL(route.request().url()).pathname === "/api/providers" ? route.fulfill({ json: providers() }) : serve(route));

      // Gateway: each key's name in sight, the account's login and every
      // key's value hidden
      await page.goto("http://magpie.test/?view=gateway");
      await page.locator("#gatewayKeys .acc[data-key]").nth(KEYS.length - 1).waitFor({ state: "attached" });
      await page.waitForFunction(() => typeof hideAccounts === "object" && document.querySelector("#view-gateway"));
      await page.evaluate(() => {
        const d = document.createElement("div");
        d.id = "sample";
        d.textContent = "alpha answered · bravo waited · charlie";
        document.querySelector("#view-gateway").append(d);
      });
      await page.evaluate(() => hideAccounts.set(true, true));
      await page.waitForFunction(() => document.querySelectorAll("#sample .pii").length === 3);
      assert.deepEqual(await raws(page.locator("#sample")), LOWER, "the accounts are hidden beside the keys");
      for (const k of KEYS) {
        const row = page.locator(`#gatewayKeys .acc[data-key="${k.id}"]`);
        assert.equal(await row.locator(".rename").textContent(), k.name, `${k.name}'s name is in sight`);
        assert.deepEqual(await raws(row.locator(".rename")), [], `${k.name}'s name is not masked`);
        assert.deepEqual(await raws(row.locator(".plan.mono")), [k.masked], `${k.name}'s value is hidden`);
      }

      // Usage: the keys' rows and a request's key
      await page.evaluate(() => show("usage"));
      await page.locator("#usageKeys .row").nth(2).waitFor();
      const names = page.locator("#usageKeys .row .name");
      assert.deepEqual((await names.allTextContents()).sort(), [...LOWER].sort());
      assert.deepEqual(await raws(names), [], "Usage's key rows are not masked");
      await page.evaluate(() => {
        const d = document.createElement("div");
        d.id = "usageSample";
        d.textContent = "alpha";
        document.querySelector("#view-usage").append(d);
      });
      await page.waitForFunction(() => document.querySelector("#usageSample .pii"));
      await page.locator(":is(#usageTab .opt, .nav-s):visible", { hasText: new RegExp("^" + await page.evaluate(() => t("Requests")) + "(?!\\p{L})", "u") }).click();
      await page.waitForFunction(() => document.querySelectorAll("#ledWrap tbody tr").length === 4);
      const who = page.locator("#ledWrap tbody tr .who");
      const shown = await who.allTextContents();
      for (const n of LOWER) assert.ok(shown.some((s) => s.endsWith(" · " + n)), `the request's key ${n} is in sight: ${shown}`);
      assert.deepEqual(await raws(who), [], "the requests' keys are not masked");

      // Providers: a provider's keys by their names, their values hidden
      await page.evaluate(() => show("providers"));
      await page.locator(".row.provider", { hasText: "Keyed" }).first().click();
      await page.locator(".accts.keys").waitFor();
      await page.waitForFunction((want) => {
        const r = [...document.querySelectorAll(".accts.keys .pii")].map((e) => e.dataset.raw);
        return want.every((v) => r.includes(v));
      }, PROVIDER_KEYS);
      for (const [id, name] of [["a", "alpha"], ["b", "bravo"]]) {
        const n = page.locator(`.accts.keys .acc[data-account-id="${id}"] .rename`);
        assert.equal(await n.textContent(), name);
        assert.deepEqual(await raws(n), [], `the provider key ${name} is not masked`);
      }
      assert.deepEqual(errors, []);
    });
  }
}

// Routing by key: each key's heading is its name, in sight
function routing(lang) {
  const fs = require("node:fs/promises"), path = require("node:path"), assets = path.resolve(__dirname, "../assets");
  const now = Date.now(), at = (s) => new Date(now - s * 1000).toISOString();
  const seat = { id: "relay", provider: "relay", name: "Relay", who: "team", kind: "key", model: "m1" };
  const routes = KEYS.slice(0, 3).map((k, i) => ({ id: i + 1, seq: i + 1, time: at(3 - i), agent: "codex", session: "s-" + i, callerKey: k.id, callerKeyName: k.name,
    model: "relay/m1", provider: "relay", order: [seat], tries: [{ id: seat.id, model: "m1", start: at(3 - i), done: true, status: 200, ms: 500 }],
    done: true, status: 200, ms: 500, tokens: 1000 }));
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.has("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 3, totals: { requests: 3, rerouted: 0, errors: 0 }, routes });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/caller-keys") return json({ keys: KEYS.map(({ id, name }) => ({ id, name })) });
    if (url.pathname === "/api/gateway/session-titles") return json({ titles: {} });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: Hide accounts keeps the keys' names on Routing by key`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await browser.newPage({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" });
      page.setDefaultTimeout(6000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.addInitScript(() => localStorage.setItem("magpie.routingGroupBy", "key"));
      await page.route("**/*", routing(lang));
      await page.goto("http://magpie.test/?view=routing");
      await page.locator(".rt-session").nth(2).waitFor();
      await page.evaluate(() => {
        const d = document.createElement("div");
        d.id = "sample";
        d.textContent = "alpha answered · bravo waited · charlie";
        document.querySelector("#view-routing").append(d);
      });
      await page.evaluate(() => hideAccounts.set(true, true));
      await page.waitForFunction(() => document.querySelectorAll("#sample .pii").length === 3);
      const heads = page.locator(".rt-session .nm");
      assert.deepEqual((await heads.allTextContents()).sort(), [...LOWER].sort());
      assert.deepEqual(await raws(heads), [], "the keys' headings are not masked");
      // the stage's agent, by its agent and its key: the key in sight
      const src = page.locator(".rt-src > b").first();
      await page.waitForFunction(() => /^Codex · /.test(document.querySelector(".rt-src > b")?.textContent || ""));
      assert.match(await src.textContent(), /^Codex · (alpha|bravo|charlie)$/);
      assert.deepEqual(await raws(src), [], "the stage's agent's key is not masked");
      assert.deepEqual(errors, []);
    });
  }
}
