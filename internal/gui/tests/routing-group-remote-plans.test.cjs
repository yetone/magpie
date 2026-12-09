// Run with Node's test runner and Playwright on the module path; see README.md.
// A routing group's plan bars for members another computer's magpie
// serves (baranwang on X: a group showed each subscription's quota, but
// none of a Remote magpie's, whose subscriptions should count as this
// computer's own). /api/groups names each such member's cards
// (memberInfo.cards: the remote's id and the provider path of the model
// there), and the Usage page's readings have those cards from the remote
// (`from`, "office/codex"). Each gets a bar as a local provider does, in
// the same column, named as the Usage page names it ("ChatGPT · Office");
// a relay's plan told at a parent id is found there; a member with no
// card read there has no bar and stays on the members line. The remote's
// account addresses, and this computer's, appear nowhere on the card, its
// hovers included, but the Tokens row's hover, which names each account it
// leaves out (routing-group-tokens); with Hide accounts on, not there
// either (#9550).
// Every language, Chromium and WebKit, wide and a phone's width.
// MAGPIE_ROUTING_ASSETS=<dir> runs it against older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ROUTING_ASSETS || path.join(__dirname, "../assets"));
const pname = { cx: "Codex", office: "Office" };
const members = [
  ["cx/gpt", "GPT Local", "cx", "gpt", ""],
  ["office/codex/gpt-6", "GPT-6", "office", "codex/gpt-6", "office/codex"],
  ["office/claude/opus-5", "Opus 5", "office", "claude/opus-5", "office/claude"],
  ["office/relay/strata/m", "Strata M", "office", "relay/strata/m", "office/relay/strata"],
  ["office/kiro/k", "Kiro K", "office", "kiro/k", "office/kiro"],
  ["office/solo", "Solo", "office", "solo", ""],
];
const models = members.map(([id, name, p]) => ({ id, name, providerName: pname[p], icon: "generic" }));
const memberInfo = members.map(([id, , provider, model, cards]) => ({ id, ready: true, provider, name: pname[provider], model, ...(cards ? { cards } : {}) }));
const groups = [{ id: "mix", name: "Mixed", members: members.map(([id]) => id), routing: "order", ready: true, memberInfo }];
const at = (days) => new Date(Date.now() + days * 864e5).toISOString();
const remote = (provider, name, more) => ({ provider, name, from: "Office", kind: "subscription", icon: "generic", readAt: new Date().toISOString(), ...more });
const quotas = [
  // this computer's own Codex: the week 62% left
  { provider: "cx", name: "Codex", kind: "subscription", icon: "generic", plan: "Pro", user: "me@example.com", readAt: new Date().toISOString(),
    windows: [{ name: "7 days", used: 38, resetsAt: at(4) }] },
  // the remote's ChatGPT: the 5 hours roomy, the week a quarter left
  remote("office/codex", "ChatGPT · Office", { plan: "Plus", user: "a@remote.example",
    windows: [{ name: "5 hours", used: 20, resetsAt: at(0.1) }, { name: "7 days", used: 75, resetsAt: at(3) }] }),
  // the remote's two Claude accounts on one plan: 80% of the week left together
  ...[10, 30].map((used, i) => remote("office/claude", "Claude · Office", { plan: "Max", user: `${"bc"[i]}@remote.example`,
    windows: [{ name: "7 days", used, resetsAt: at(5) }] })),
  // a relay's key there, its plan told at the relay's own id
  remote("office/relay", "Relay · Office", { kind: "plan", windows: [{ name: "Credits", amount: 300, limit: 1000, unit: "credits", resetsAt: at(20) }] }),
  // an account there that couldn't be read: no bar
  remote("office/kiro", "Kiro · Office", { user: "k@remote.example", error: "401 Unauthorized", windows: [] }),
  // the card standing for the remote itself
  remote("office", "Office", { error: "nothing read on that magpie yet; refresh to have it read", windows: [] }),
];
// [line]: [its name, how much of the bar is filled]
const expect = { cx: ["Codex", 62], "office/codex": ["ChatGPT · Office", 25], "office/claude": ["Claude · Office", 80], "office/relay": ["Relay · Office", 70] };
const words = {
  en: { cx: "7d 62% left", "office/codex": "5h 80% · 7d 25% left", "office/claude": "7d 80% left", "office/relay": "700 / 1,000 credits left", accounts: "2 accounts" },
  zh: { cx: "剩余 7d 62%", "office/codex": "剩余 5h 80% · 7d 25%", "office/claude": "剩余 7d 80%", "office/relay": "剩余 700 / 1,000 积分", accounts: "2 个账号" },
  "zh-TW": { cx: "剩餘 7d 62%", "office/codex": "剩餘 5h 80% · 7d 25%", "office/claude": "剩餘 7d 80%", "office/relay": "剩餘 700 / 1,000 積分", accounts: "2 個帳號" },
  ja: { cx: "残り 7d 62%", "office/codex": "残り 5h 80% · 7d 25%", "office/claude": "残り 7d 80%", "office/relay": "残り 700 / 1,000 クレジット", accounts: "2 個のアカウント" },
  de: { cx: "7d 62% übrig", "office/codex": "5h 80% · 7d 25% übrig", "office/claude": "7d 80% übrig", "office/relay": "700 / 1,000 Credits übrig", accounts: "2 Konten" },
};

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
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [] });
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
  for (const lang of Object.keys(words)) {
    for (const { width, web } of [{ width: 1280, web: false }, { width: 420, web: true }]) {
      const w = words[lang];
      test(`${engine} ${lang} ${width}px: a member a remote magpie serves has the remote's plan bar, its accounts unnamed`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, web));
        await page.goto("http://magpie.test/?view=groups");
        await page.locator('#view-groups .rt-group[data-id="mix"]').waitFor({ timeout: boot });
        await page.waitForFunction(() => document.querySelectorAll("#view-groups .rt-group .rt-gquota").length >= 1, null, { timeout: boot });
        // drawn again once quotaall.js is in, for the Claude accounts together
        await page.waitForFunction(() => document.querySelectorAll("#view-groups .rt-group .rt-gquota").length >= 4, null, { timeout: boot });

        const got = await page.$$eval("#view-groups .rt-group .rt-gquota", (ls) => ls.map((l) => {
          const box = (e) => { const r = e.getBoundingClientRect(); return { x: r.left, r: r.right, w: r.width }; };
          const bar = l.querySelector(".rt-pbar"), i = bar?.querySelector("i");
          return { p: l.dataset.provider, name: l.querySelector(".pv")?.textContent, fig: l.querySelector(".fig")?.textContent, title: l.title, bar: bar && box(bar), i: i && box(i), over: l.scrollWidth - l.clientWidth };
        }));
        // one line a provider: this computer's Codex, then the remote's
        // three read there, the relay's at its parent id; Kiro unread and
        // the remote's own card have none
        assert.deepEqual(got.map((g) => g.p), ["cx", "office/codex", "office/claude", "office/relay"]);
        for (const g of got) {
          assert.equal(g.name, expect[g.p][0], `${g.p}: named as on the Usage page`);
          assert.equal(g.fig, w[g.p], `${g.p}: what is left`);
          const filled = (100 * g.i.w) / g.bar.w;
          assert.ok(Math.abs(filled - expect[g.p][1]) <= 2, `${g.p}: ${expect[g.p][1]}% filled (${filled.toFixed(1)}%)`);
          assert.ok(g.over <= 0, `${g.p}: nothing spills from the line (${g.over}px)`);
        }
        // the remote's bars stand in the local one's column, one length
        const xs = got.map((g) => g.bar.x), ws = got.map((g) => g.bar.w);
        assert.ok(Math.max(...xs) - Math.min(...xs) <= 0.5, `the bars start in one column (${xs.join(", ")})`);
        assert.ok(Math.max(...ws) - Math.min(...ws) <= 0.5, `the bars are one length (${ws.join(", ")})`);
        // the two Claude accounts there are counted, not named
        assert.ok(got.find((g) => g.p === "office/claude").title.includes(w.accounts), got.find((g) => g.p === "office/claude").title);

        // the members no bar stands for, and only those, are said again
        const rest = await page.locator('#view-groups .rt-group[data-id="mix"] .rt-grest').textContent();
        for (const m of ["Solo", "Kiro K"]) assert.ok(rest.includes(m), `${m} on the rest line: ${rest}`);
        for (const m of ["GPT Local", "GPT-6", "Opus 5", "Strata M"]) assert.ok(!rest.includes(m), `${m} has its bar: ${rest}`);

        // no account address of the remote's, or this computer's, on the
        // card or its hovers. The Tokens row's hover is the one place
        // that names accounts: each it leaves out, with why
        // (routing-group-tokens, chen on Discord), the remote's too
        const card = '#view-groups .rt-group[data-id="mix"]', address = /@(remote\.)?example\.com|@remote\.example/;
        const saidOn = (tokens) => page.$eval(card, (c, tokens) => {
          const keep = (e) => tokens || !e.closest(".rt-gtok");
          const hid = tokens ? [] : [...c.querySelectorAll(".rt-gtok")].map((e) => [e, e.style.display]);
          for (const [e] of hid) e.style.display = "none"; // out of innerText
          const text = c.innerText;
          for (const [e, d] of hid) e.style.display = d;
          return [text, ...[...c.querySelectorAll("[title]")].filter(keep).map((e) => e.title),
            ...[...c.querySelectorAll("[aria-label]")].filter(keep).map((e) => e.getAttribute("aria-label"))].join("\n");
        }, tokens);
        const said = await saidOn(false);
        assert.ok(!address.test(said), `an account named: ${said.match(/\S*@\S*/)?.[0]}`);
        const tokTip = await page.locator(`${card} .rt-gtok`).getAttribute("title");
        for (const u of ["me@example.com", "a@remote.example"]) assert.ok(tokTip.includes(u + ": "), `the Tokens row names ${u}, left out:\n${tokTip}`);
        // with Hide accounts on, no address anywhere on the card, the
        // Tokens row's hover included
        await page.evaluate(() => window.hideAccounts.set(true));
        await page.waitForFunction(([sel, re]) => {
          const c = document.querySelector(sel);
          return c && ![c.innerText, ...[...c.querySelectorAll("[title], [aria-label]")].map((e) => e.title + "\n" + (e.getAttribute("aria-label") || ""))].some((s) => new RegExp(re).test(s));
        }, [card, address.source], { timeout: boot }).catch(() => {});
        const hidden = await saidOn(true);
        assert.ok(!address.test(hidden), `an account named with Hide accounts on: ${hidden.match(/\S*@\S*/)?.[0]}`);

        const pageOver = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
        assert.ok(pageOver <= 0, `no sideways scroll (${pageOver}px)`);
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.locator('#view-groups .rt-group[data-id="mix"]').screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-remote-plans.png`) });
        }
        assert.deepEqual(errors, []);
      });
    }
  }
}
