// Run with Node's test runner and Playwright on the module path; see README.md.
// Hide accounts takes a name for what it is wherever it stands (#2462,
// faketrader): the name the user gave an account reads the same on Routing
// groups, Providers, Usage, Routing and the menu-bar panel, tooltips too,
// where some of them hid it and some never showed it; an account's own
// name is hidden in each of them. An account named like a provider of the
// user's (both "teamx") is hidden where the account stands and readable
// where the provider does, and a name the user gave an account stays in
// sight though another account is called that; with provider names hidden
// too, the provider's goes as well. The menu-bar panel's Routing tab reads
// the names by itself. Every language, wide and narrow; the panel at its
// own width. MAGPIE_ASSETS runs it on another build's page.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { click } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const ONE = "one@example.com", TWO = "two@example.com", THREE = "three@example.com";
const WORK = "工作账号", SPARE = "备用账号", TEAM = "teamx";
const now = Date.now();
const at = (id) => new Date(now - (20 - id) * 5e3).toISOString();
const base = { icon: "generic", chat: "", responses: "", anthropic: "", catalog: "", agents: [], fallback: [], headers: {}, keyList: [], proxy: "", models: [{ id: "gpt-5", name: "", on: true }] };
const login = (user, active) => ({ user, plan: "Plus", active, on: true });
const providers = { providers: [
  { ...base, id: "codex", name: "Codex", account: { agent: "codex", agentName: "Codex", user: ONE, plan: "Plus", logins: [login(ONE, true), login(TWO), login(THREE)] },
    // the third is called what FakeCo's account is
    accountNames: { [ONE]: WORK, [TWO]: SPARE, [THREE]: TEAM } },
  { ...base, id: "fakeco", name: "FakeCo", account: { agent: "fakeco", agentName: "FakeCo", user: TEAM, plan: "Plus", logins: [login(TEAM, true), login("other@example.com")] } },
  // the user's own: hideWords as provider_hide.go gives them
  { ...base, id: "custom-1", name: TEAM, host: "relay.example", chat: "https://relay.example/v1", key: { set: true, masked: "sk-1••••2345" }, keyList: [], hideWords: [TEAM, "https://relay.example/v1", "relay.example"] },
], presets: [], excluded: [], gateway: { running: true, window: true } };
const quotas = [
  { provider: "codex", name: "Codex", plan: "Plus", user: ONE, alias: WORK, named: true, windows: [{ name: "5h", used: 5 }] },
  { provider: "codex", name: "Codex", plan: "Plus", user: TWO, alias: SPARE, named: true, windows: [{ name: "5h", used: 30 }] },
  { provider: "fakeco", name: "FakeCo", plan: "Plus", user: TEAM, windows: [{ name: "Credits", used: 10 }] },
];
const pools = [
  { provider: "codex", name: "Codex", icon: "generic", kind: "account", who: [WORK, SPARE, TEAM], own: [true, true, true], routing: "", affinity: "", sink: false },
  { provider: "fakeco", name: "FakeCo", icon: "generic", kind: "account", who: [TEAM, "other@example.com"], own: [false, false], routing: "", affinity: "", sink: false },
];
const codex = (who) => ({ id: "codex:" + who, provider: "codex", name: "Codex", kind: "account", who, model: "gpt-5" });
const fake = { id: "fakeco:" + TEAM, provider: "fakeco", name: "FakeCo", kind: "account", who: TEAM, model: "gpt-5" };
const custom = { id: "custom-1", provider: "custom-1", name: TEAM, kind: "provider", model: "gpt-5" };
const tryOf = (w, id, extra = {}) => ({ id: w.id, model: w.model, start: at(id), done: true, status: 200, ms: 900, ...extra });
const route = (id, order, tries) => ({ id, seq: id, time: at(id), agent: "claude", model: `${order[0].provider}/gpt-5`, provider: order[0].provider, order, tries, done: true, status: 200, ms: 900 });
const spent = { status: 429, fail: "rate" };
const routes = [
  route(1, [custom], [tryOf(custom, 1)]),
  // an account called like the provider it was rerouted to
  route(2, [fake, custom], [tryOf(fake, 2, spent), tryOf(custom, 2)]),
  route(3, [custom, fake], [tryOf(custom, 3, spent), tryOf(fake, 3)]),
  route(4, [codex(ONE), codex(TWO), codex(THREE)], [tryOf(codex(ONE), 4, spent), tryOf(codex(TWO), 4)]),
];

function serve(lang, panel) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd" };
  const none = { calls: 0, errors: 0, input: 0, output: 0, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 0, cost: 0 };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data }).catch(() => {});
    switch (url.pathname) {
      case "/boot.js": return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:${!panel}};` });
      case "/wails/runtime.js": return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
      case "/api/state": return json({ agents: [{ id: "claude", name: "Claude Code", path: "/t/claude", fields: [], models: [] }], profiles: [], settings });
      case "/api/settings": return json(settings);
      case "/api/providers": return json(providers);
      case "/api/usage/quotas": return json(quotas);
      case "/api/groups": return json({ models: [], groups: [], pools, jsRoutings: [] });
      case "/api/plugins": return json({ plugins: [] });
      case "/api/gateway/trace":
        if (Number(url.searchParams.get("after")) >= 4 || url.searchParams.get("wait")) await new Promise((res) => setTimeout(res, 20e3));
        return json({ mine: true, now: new Date().toISOString(), seq: 4, totals: { requests: 4, rerouted: 3, errors: 0 }, routes });
      case "/api/gateway/history": return json({ cut: false, days: [], routes: [] });
      case "/api/usage/requests": return json({ ...none, period: url.searchParams.get("period"), rows: [], offset: 0, total: 0, agents: [] });
      case "/api/usage": return json({ ...none, bucket: "day", series: [], agents: [], models: [], path: "~/usage.jsonl" });
      case "/api/sessions": return json({ sessions: [], dirs: [] });
      case "/api/sessions/stats": return json({ from: "", to: "", days: [], agents: {} });
      case "/api/window/fit": return r.fulfill({ status: 204 });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }).catch(() => {}); }
  };
}

// what of an element is in sight: its text, each tooltip in it, and what
// is blurred there (a blurred name's letters are others, data-raw its own)
const seen = (loc) => loc.evaluate((e) => ({
  text: e.textContent,
  tips: [e, ...e.querySelectorAll("[title]")].map((x) => x.title).filter(Boolean),
  pii: [...e.querySelectorAll(".pii")].map((x) => x.dataset.raw),
}));
// till waits for what is in sight to be right: a page is masked as it's
// drawn, and drawn again when the names or the figures come
async function till(loc, what, ok) {
  let s;
  for (const end = Date.now() + 30000; Date.now() < end; await new Promise((res) => setTimeout(res, 40))) {
    s = await seen(loc).catch(() => null);
    if (s && ok(s)) return s;
  }
  assert.fail(`${what}: ${JSON.stringify(s)}`);
}
// the names teamx an element says, in turn: hidden or read
const turns = (loc) => loc.evaluate((e, name) => {
  const said = [];
  const walk = (n) => {
    if (n.nodeType === 3) said.push(...n.data.split(name).slice(1).map(() => "read"));
    else if (n.classList.contains("pii")) said.push(...(n.dataset.raw === name ? ["hidden"] : []));
    else n.childNodes.forEach(walk);
  };
  walk(e);
  return said.join(" ");
}, TEAM);
async function tillTurns(loc, what, ok) {
  let s;
  for (const end = Date.now() + 30000; Date.now() < end; await new Promise((res) => setTimeout(res, 40))) {
    s = await turns(loc).catch(() => null);
    if (s !== null && ok.test(s)) return;
  }
  assert.fail(`${what}: ${s}`);
}
const all = (s) => [s.text, ...s.tips].join("\n");
// no account's address, in the text or a tooltip
const noMail = (s) => !/@example\.com/.test(all(s));
const reads = (...names) => (s) => names.every((n) => s.text.includes(n)) && noMail(s);
const blurred = (s) => s.pii.includes(TEAM) && !all(s).includes(TEAM) && noMail(s);
const DOTS = "•".repeat(TEAM.length);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS || "en,zh,zh-TW,ja,de,ko").split(",")) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}: a name is hidden or not by whose it is, on every page`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        // accounts hidden, the names the user gave providers not
        await context.addInitScript(() => {
          if (localStorage.getItem("magpie.maskNames") === null) { localStorage.setItem("magpie.maskNames", "0"); localStorage.setItem("magpie.maskEmails", "1"); }
        });
        const errors = [];
        const open = async (url) => {
          const page = await context.newPage();
          page.setDefaultTimeout(30000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, url.includes("mode=panel")));
          await page.goto(url);
          return page;
        };
        const page = await open("http://magpie.test/?view=groups");
        const pool = (id) => page.locator(`.rt-pool[data-provider="${id}"] .nm`);
        const row = (i) => page.locator(".row.provider").nth(i);
        const req = (i) => page.locator(".rt-req").nth(i);
        const groups = async () => {
          await till(pool("codex"), "Routing groups, the names given", (s) => s.tips[0] === [WORK, SPARE, TEAM].join(", "));
          await till(pool("fakeco"), "Routing groups, an account's own name", (s) => s.tips[0]?.startsWith(DOTS + ", •") && !all(s).includes(TEAM) && noMail(s));
        };
        await groups();

        await page.evaluate(() => show("providers"));
        await till(row(0), "Providers, signed in as the name given", reads("Codex", WORK));
        await till(row(1), "Providers, signed in as an account", (s) => s.text.includes("FakeCo") && blurred(s));
        await till(row(2), "Providers, the user's provider", (s) => s.text.startsWith(TEAM) && !s.pii.includes(TEAM) && !all(s).includes("relay.example"));
        await click(page, row(0));
        const acc = (i) => page.locator(".editor .accts .acc").nth(i);
        for (const [i, name] of [WORK, SPARE, TEAM].entries()) await till(acc(i), "Codex's accounts, " + name, (s) => s.text.startsWith(name) && noMail(s));

        await page.evaluate(() => show("usage"));
        const card = (i) => page.locator(".subscription-account").nth(i);
        await till(card(0), "Usage, a name given", (s) => reads(WORK)(s) && s.tips.some((x) => x.startsWith(WORK + " · •")));
        await till(card(1), "Usage, another", (s) => reads(SPARE)(s) && s.tips.some((x) => x.startsWith(SPARE + " · •")));
        await till(card(2), "Usage, an account", blurred);

        await page.evaluate(() => show("routing"));
        await till(req(0), "Routing, a name given", (s) => reads(SPARE)(s) && s.tips[0].includes("Codex · " + SPARE) && s.tips[0].includes("Codex · " + WORK));
        // one answered by the account, one by the provider of its name
        await till(req(1), "Routing, answered by the account", (s) => s.pii.includes(TEAM) && !s.text.includes(TEAM) && s.tips[0].includes("FakeCo · " + DOTS) && s.tips[0].split(TEAM).length === 2);
        await till(req(2), "Routing, answered by the provider", (s) => s.text.includes(TEAM) && !s.pii.length && s.tips[0].includes("→ " + TEAM) && s.tips[0].includes("FakeCo · " + DOTS));
        await till(req(3), "Routing, the provider alone", (s) => s.text.includes(TEAM) && !s.pii.length);
        const stage = (text) => page.locator(".rt-stage .who", { hasText: text });
        await click(page, req(0));
        for (const name of [WORK, SPARE, TEAM]) await stage(name).waitFor();
        // how it was routed, a line a try, and the line under the picture:
        // the names given read, and of the two called teamx the account's
        // alone is hidden, whichever went first
        const step = (cls) => page.locator(".rt-steps li." + cls), cap = page.locator(".rt-cap");
        const plain = (s) => s.text.includes(TEAM) && !s.pii.length;
        await till(step("bad"), "the story, a name given", (s) => reads(WORK)(s) && !s.pii.length);
        await till(step("ok"), "the story, another", (s) => reads(SPARE)(s) && !s.pii.length);
        await till(cap, "the caption, a name given", (s) => reads(SPARE)(s) || reads(WORK)(s));
        await click(page, req(1));
        // refused, the request goes on to the next of the name
        await tillTurns(step("bad"), "the story, the provider first", /^read hidden/);
        await till(step("ok"), "the story, then the account", blurred);
        await click(page, req(2));
        // the provider's readable, the account's not: one of the name each
        await page.waitForFunction((name) => {
          const who = [...document.querySelectorAll(".rt-stage .who")];
          return who.length === 2 && who.filter((e) => e.textContent === name).length === 1 && who.filter((e) => e.querySelector(".pii")?.dataset.raw === name || e.dataset.raw === name).length === 1;
        }, TEAM);
        await tillTurns(step("bad"), "the story, the account first", /^hidden read/);
        await till(step("ok"), "the story, then the provider", plain);

        const panel = await open("http://magpie.test/?mode=panel");
        await panel.locator('[data-ptab="routing"]').click();
        const pr = (i) => panel.locator(".pr-req").nth(i);
        await till(pr(0), "the panel, a name given", (s) => reads("Codex · " + SPARE)(s) && s.tips[0].includes("Codex · " + WORK));
        await till(pr(1), "the panel, answered by the account", (s) => s.pii.includes(TEAM) && !s.text.includes(TEAM) && s.tips[0].includes("FakeCo · " + DOTS) && s.tips[0].split(TEAM).length === 2);
        await till(pr(2), "the panel, answered by the provider", (s) => s.text.includes(TEAM) && !s.pii.length && s.tips[0].includes("FakeCo · " + DOTS));
        const dst = (name) => panel.locator(".pr-stage .ps-dst", { hasText: name });
        await till(dst("Codex"), "the panel's picture, a name given", (s) => reads(SPARE)(s) && s.tips.every((x) => x.includes(SPARE)));
        await till(dst("FakeCo"), "the panel's picture, an account", blurred);

        // the providers' names hidden too: the word is one then, and goes
        // wherever it stands, while the other names given stay
        await page.bringToFront();
        await page.evaluate(() => hideAccounts.names(true));
        await till(req(0), "Routing, names hidden, a name given", (s) => reads(SPARE)(s) && s.tips[0].includes(WORK));
        for (const i of [1, 2, 3]) await till(req(i), "Routing, names hidden, " + i, (s) => s.pii.includes(TEAM) && !all(s).includes(TEAM));
        // a page in the background may not redraw: the one read is in front
        await panel.bringToFront();
        await till(pr(2), "the panel, names hidden", (s) => s.pii.includes(TEAM) && !all(s).includes(TEAM));
        await page.bringToFront();
        await page.evaluate(() => show("providers"));
        await till(row(2), "Providers, names hidden", (s) => s.pii.includes(TEAM) && !s.text.includes(TEAM));
        await till(row(0), "Providers, names hidden, a name given", reads(WORK));

        // back as it was, then all of it in sight again
        await page.evaluate(() => { hideAccounts.names(false); show("groups"); });
        await groups();
        await page.evaluate(() => hideAccounts.set(false, true));
        await till(pool("fakeco"), "shown again, Routing groups", (s) => s.tips[0] === TEAM + ", other@example.com");
        await page.evaluate(() => show("routing"));
        await till(req(1), "shown again, Routing", (s) => s.text.includes(TEAM) && !s.pii.length && s.tips[0].includes("FakeCo · " + TEAM));
        await till(pr(1), "shown again, the panel", (s) => s.text.includes("FakeCo · " + TEAM) && !s.pii.length);
        await page.evaluate(() => show("usage"));
        await till(card(0), "shown again, Usage", (s) => s.text.includes(ONE) && !s.pii.length && s.tips.some((x) => x === `${WORK} · ${ONE}`));
        assert.deepEqual(errors, []);
      });
    }
  }
}
