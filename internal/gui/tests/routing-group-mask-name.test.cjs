// Run with Node's test runner and Playwright on the module path; see README.md.
// Hide accounts never hides a name of vendors' words (chen in #help,
// v0.1.5692): Routing's group card listed each plan by its provider, and
// the one the user had named "Opencode" (an OpenCode Go key) was blurred,
// so a screenshot couldn't say whose plan it was; so was it on the Routing
// page, as the heading over its key minimax-m4 (chen again, the same
// day). /api/providers' hideWords leave such a name out, while a name of
// the user's own ("bob relay") is in them and hidden (canlee886 on X; see
// provider-name-mask). Opencode is readable on the group card, Providers,
// Usage and the tray panel, while the account's address, the key, the
// relay's own name and its address stay hidden. The same on the Routing
// page: each provider's heading in its right column and the request rows,
// and the tray panel's Routing tab, its stage's nodes. Every language,
// both engines, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const NAME = "Opencode", MAIL = "chen.dev@example.com", KEY = "sk-o…9f3e";
const RELAY = "bob relay", URL_ = "https://relay.example.com/v1", HOST = "relay.example.com";
const GROUP = "deepseek-v4.1-flash-cc";
const base = { icon: "generic", chat: "", responses: "", anthropic: "", catalog: "", agents: [], fallback: [], headers: {}, keyList: [], proxy: "" };
// hideWords as provider_hide.go gives them: none for a name of vendors'
// words, the user's own name and id with the addresses
const providers = () => ({ providers: [
  { ...base, id: "opencode", name: NAME, preset: "opencode-go", icon: "opencode", host: "opencode.ai", chat: "https://opencode.ai/zen/go/v1",
    models: [{ id: "deepseek-v4.1-flash", name: "DeepSeek V4.1 Flash", on: true }], key: { set: true, masked: KEY } },
  { ...base, id: "bob-relay", name: RELAY, host: HOST, chat: URL_, models: [{ id: "deepseek-v4.1-flash", name: "DeepSeek V4.1 Flash", on: true }],
    key: { set: true, masked: "sk-T…7a2f" }, hideWords: [RELAY, "bob-relay", URL_, HOST] },
], presets: [{ id: "opencode-go", name: "OpenCode Go", icon: "opencode", kind: "relay", chat: "https://opencode.ai/zen/go/v1" }], excluded: [], gateway: { running: true, window: true } });
const soon = (d) => new Date(Date.now() + d * 864e5).toISOString();
const quotas = () => [
  { provider: "opencode", name: NAME, kind: "subscription", icon: "opencode", plan: "Go", user: MAIL, readAt: new Date().toISOString(),
    windows: [{ name: "5h", used: 0, resetsAt: soon(0.2) }, { name: "7d", used: 45, resetsAt: soon(3) }, { name: "Month", used: 36, resetsAt: soon(20) }] },
];
const models = [
  { id: "opencode/deepseek-v4.1-flash", name: "deepseek-v4.1-flash", provider: "opencode", providerName: NAME, icon: "opencode" },
  { id: "bob-relay/deepseek-v4.1-flash", name: "deepseek-v4.1-flash", provider: "bob-relay", providerName: RELAY, icon: "generic" },
];
const members = models.map((m) => m.id);
const groups = () => ({ models, pools: [], deciders: [], found: true, templates: [], groups: [
  { id: GROUP, name: GROUP, members, routing: "order", ready: true, accounts: [],
    memberInfo: models.map((m) => ({ id: m.id, ready: true, provider: m.provider, name: m.providerName, icon: m.icon })) },
] });

// two requests under way: one to Opencode's key minimax-m4, one to the
// relay as the account at MAIL
const routes = () => {
  const now = Date.now(), at = (sec) => new Date(now - sec * 1000).toISOString();
  const req = (id, w) => ({ id, seq: id, time: at(5 - id), agent: "claude", model: "group/" + GROUP, provider: w.provider, order: [w],
    tries: [{ id: w.id, model: w.model, start: at(4), done: false }], done: false, status: 0 });
  return [
    req(1, { id: "opencode", provider: "opencode", name: NAME, who: "minimax-m4", kind: "key", model: "deepseek-v4.1-flash" }),
    req(2, { id: "bob-relay", provider: "bob-relay", name: RELAY, who: MAIL, kind: "account", model: "deepseek-v4.1-flash" }),
  ];
};

function serve(lang, panel) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd" };
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:${!panel}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname === "/api/usage/quotas") return json(quotas());
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 2, totals: { requests: 2, rerouted: 0, errors: 0 }, routes: routes() });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// what of an element is in sight: its text and every tooltip in it
const seen = (loc) => loc.evaluate((e) => [e.innerText, ...[e, ...e.querySelectorAll("[title]")].map((x) => x.title || "")].join(" | "));
const raws = (loc) => loc.evaluate((e) => [...new Set([...e.querySelectorAll(".pii")].map((p) => p.dataset.raw))].sort());
// the page's boot under the whole suite's load (#3478)
const boot = 15000;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"])) {
    for (const width of [1280, 420]) {
      test(`${engine} ${lang} ${width}: Hide accounts keeps a vendor's name in sight, the user's own hidden`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        await context.addInitScript(() => { try { localStorage.setItem("magpie.maskEmails", "1"); } catch {} });
        const errors = [];
        const open = async (url) => {
          const page = await context.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, url.includes("mode=panel")));
          await page.goto(url);
          return page;
        };

        // Routing's group card: the plan's line says whose it is. A line
        // naming the account and the relay's address beside it shows the
        // pass ran, and hid those.
        const rt = await open("http://magpie.test/?view=groups");
        const line = rt.locator(`.rt-group[data-id="${GROUP}"] .rt-gplan[data-provider="opencode"]`);
        await line.waitFor({ timeout: boot });
        await rt.evaluate(([n, m, u]) => {
          const d = document.createElement("div");
          d.id = "sample";
          d.textContent = `${n} · ${m} at ${u}`;
          document.querySelector("#view-groups").append(d);
        }, [NAME, MAIL, URL_]);
        await rt.waitForFunction(() => document.querySelector("#sample .pii"));
        assert.deepEqual(await raws(rt.locator("#sample")), [MAIL, URL_].sort());
        assert.ok((await rt.locator("#sample").innerText()).startsWith(NAME + " · "), "the name in a sentence stays");
        assert.equal(await line.locator(".pii").count(), 0, "nothing on the plan's line is hidden");
        assert.equal((await line.locator(".pv").innerText()).trim(), NAME);
        assert.ok((await line.getAttribute("title")).startsWith(NAME), "its tooltip names it too");
        assert.ok(!(await seen(rt.locator("#view-groups"))).includes(MAIL));

        // the Routing page: each provider's heading in the right column,
        // and the request rows, name it; the account at the relay is hidden
        const flow = await open("http://magpie.test/?view=routing");
        // its right column, chen's screenshot: each provider's heading
        // (.rt-prov) over its keys and accounts
        const head = (n) => flow.locator(".rt-acts .rt-prov").filter({ has: flow.locator("b", { hasText: n }) });
        await flow.waitForFunction(() => document.querySelector(".rt-acts .rt-act .pii"), null, { timeout: boot });
        await flow.waitForFunction(() => document.querySelector(".rt-acts .rt-prov .pii"));
        assert.deepEqual(await flow.locator(".rt-acts .rt-prov .pii").evaluateAll((ps) => [...new Set(ps.map((p) => p.dataset.raw))]), [RELAY], "only the relay's own name hides in a heading");
        assert.equal(await head(NAME).count(), 1);
        assert.equal(await head(NAME).locator(".pii").count(), 0, "Opencode's heading is in sight");
        const key = flow.locator(".rt-acts .rt-act").filter({ has: flow.locator(".nm b", { hasText: "minimax-m4" }) });
        assert.equal(await key.locator(".pii").count(), 0, "the key's own name is in sight");
        assert.deepEqual(await flow.locator(".rt-acts .pii").evaluateAll((ps) => [...new Set(ps.map((p) => p.dataset.raw))].sort()), [MAIL, RELAY].sort(), "the account and the relay's own name hide in the column");
        const stage = await seen(flow.locator("#view-routing"));
        for (const w of [MAIL, RELAY]) assert.ok(!stage.includes(w), `${w} is hidden on Routing: ${stage}`);
        assert.equal(await flow.locator("#view-routing .pii").evaluateAll((ps, ws) => ps.filter((p) => ws.includes(p.dataset.raw)).length, [NAME, "opencode"]), 0, "Opencode is never hidden on Routing");

        // Providers: Opencode in sight; the key and the relay's own name
        // and address hidden
        const pv = await open("http://magpie.test/?view=providers");
        await pv.waitForFunction(() => document.querySelector("#providers .pii"));
        const list = await seen(pv.locator("#providers"));
        assert.ok(list.includes(NAME), `${NAME} stays in sight on Providers: ${list}`);
        for (const w of [KEY, RELAY, HOST]) assert.ok(!list.includes(w), `${w} is hidden on Providers: ${list}`);

        // Usage: the card's title in sight, its account hidden
        const usage = await open("http://magpie.test/?view=usage");
        await usage.waitForFunction(() => document.querySelector("#view-usage .pii"));
        const u = await seen(usage.locator("#view-usage"));
        assert.ok(u.includes(NAME), `the card names its provider: ${u}`);
        assert.ok(!u.includes(MAIL), `its account is hidden: ${u}`);

        // the tray panel, which reads the provider list for its words
        const panel = await open("http://magpie.test/?mode=panel");
        await panel.evaluate(() => setPanelTab("usage"));
        await panel.waitForFunction(() => document.querySelector("#panelQuota .pii"));
        // its group's head is set in capitals by CSS: the text, not innerText
        await panel.waitForFunction((n) => document.querySelector("#panelQuota .pq-gn")?.textContent === n, NAME);
        assert.ok(!(await seen(panel.locator("#panelQuota"))).includes(MAIL));
        assert.equal(await panel.locator("#panelQuota .pii").evaluateAll((ps, n) => ps.some((p) => p.dataset.raw === n), NAME), false);
        // and its Routing tab: the stage's nodes, a provider's name over
        // its key or account
        await panel.evaluate(() => setPanelTab("routing"));
        await panel.waitForFunction(() => document.querySelector("#panelRouting .ps-dst .pii"), null, { timeout: boot });
        const node = (id) => panel.locator(".ps-dst").filter({ has: panel.locator(".ps-name", { hasText: id }) });
        assert.deepEqual(await panel.locator(".ps-dst .pii").evaluateAll((ps) => [...new Set(ps.map((p) => p.dataset.raw))].sort()), [MAIL, RELAY].sort(), "the account and the relay's own name hide on the stage");
        assert.equal((await node("minimax-m4").locator(".ps-name").evaluate((e) => e.firstChild.textContent)).trim(), NAME);
        assert.equal(await node("minimax-m4").getAttribute("title"), `${NAME} · minimax-m4`);
        const pr = await seen(panel.locator("#panelRouting"));
        assert.ok(pr.includes(NAME), `the panel's Routing names Opencode: ${pr}`);
        for (const w of [MAIL, RELAY]) assert.ok(!pr.includes(w), `the panel's Routing hides ${w}: ${pr}`);
        assert.equal(await panel.locator("#panelRouting .pii").evaluateAll((ps, ws) => ps.filter((p) => ws.includes(p.dataset.raw)).length, [NAME, "opencode"]), 0);
        assert.deepEqual(errors, []);
      });
    }
  }
}
