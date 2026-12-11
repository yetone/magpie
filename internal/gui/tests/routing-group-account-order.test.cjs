// Run with Node's test runner and Playwright on the module path; see README.md.
// An ordered routing group names the same model on two accounts with a relay
// between them (#9671). Its live stage must keep those three members in the
// saved order, not put the two same-model accounts together, and say each
// pinned member by its account's name, not its stable id.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const A = "a1b2c3d4e5f60718", B = "b2c3d4e5f6071829";
const model = "gpt-6.2-astra";
const savedMembers = [`codex/${model}#${A}`, `relay/${model}`, `codex/${model}#${B}`];
// The trace keeps each resolved member's account pin, and each weighed seat
// carries the same stable accountId, so the live page can tell A from B.
const group = { id: "ordered", name: "Ordered", routing: "order", affinity: "", members: savedMembers };
const seat = (id, provider, name, who, kind, rank) => ({ id, provider, name, who, kind, model, routing: "usage", known: true, used: 10, rank, shared: true });
const a = { ...seat("codex", "codex", "ChatGPT", "a@example.test", "account", 0), accountId: A };
const relay = { ...seat("relay#key-1", "relay", "Relay", "Relay key", "key", 0), accountId: "c3d4e5f60718293a" };
// B near its limit is behind A for the group's order, not for what it has
// left: A and B are two members, not one weighed by usage
const b = { ...seat("codex@b@example.test", "codex", "ChatGPT", "b@example.test", "account", 1), accountId: B, used: 95, routing: "" };
const now = new Date();
const route = { id: 1, seq: 1, time: now.toISOString(), agent: "codex", model: "group/ordered", provider: "codex", group,
  order: [a, relay, b], tries: [{ id: a.id, model, start: now.toISOString(), done: true, status: 200, ms: 200 }], done: true, status: 200, ms: 220, tokens: 20 };

function fixture(lang) {
  const providers = { providers: [
    { id: "codex", name: "ChatGPT", icon: "generic", models: [{ id: model, on: true }], agents: [], fallback: [], headers: {}, key: { set: false }, routing: "usage",
      account: { agent: "codex", agentName: "Codex", user: a.who, plan: "Pro", logins: [
        { agent: "codex", user: a.who, plan: "Pro", active: true, on: true },
        { agent: "codex", user: b.who, plan: "Pro", active: false, on: true },
      ] } },
    { id: "relay", name: "Relay", icon: "generic", models: [{ id: model, on: true }], agents: [], fallback: [], headers: {}, key: { set: true, masked: "fixture" }, routing: "usage",
      keyList: [{ id: "key-1", name: "Relay key", masked: "k1", active: true, on: true }, { id: "key-2", name: "Spare key", masked: "k2", active: false, on: true }] },
  ], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } };
  const state = { agents: [{ id: "codex", name: "Codex", icon: "generic", path: "/fixture", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url()), json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [],
      accounts: { codex: [{ id: `codex/${A}`, name: a.who }, { id: `codex/${B}`, name: b.who }] } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: an ordered group keeps its pinned accounts around the relay`, { timeout: 60000 }, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" })).newPage();
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", fixture("en"));
    await page.goto("http://magpie.test/?view=routing");
    await page.locator(".rt-accts > li[title]:not(.rt-sub)").nth(2).waitFor();
    const rows = await page.locator(".rt-accts > li[title]:not(.rt-sub)").evaluateAll((ls) => ls.map((li) => li.querySelector(".who").textContent));
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-ordered-group-account-order.png`), animations: "disabled", timeout: 15000 });
    }
    assert.deepEqual(rows, [a.who, relay.who, b.who], "the rendered live graph follows the group's member order");
    await page.waitForFunction((who) => document.querySelector(".rt-steps li")?.textContent.includes(who), b.who);
    const asked = await page.locator(".rt-steps li").first().textContent();
    assert.ok(asked.includes(`codex/${model} (${a.who}), relay/${model}, codex/${model} (${b.who})`), asked);
    assert.ok(!asked.includes(A) && !asked.includes(B), `the steps show an account's stable id: ${asked}`);
    const steps = (await page.locator(".rt-steps").textContent()) || "";
    assert.ok(steps.includes(`ChatGPT (${b.who}) isn't passed over for being near its limit: it comes after ChatGPT (${a.who}) in Ordered's order.`), steps);
    assert.deepEqual(errors, []);
  });
}
