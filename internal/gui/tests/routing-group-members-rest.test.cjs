// Run with Node's test runner and Playwright on the module path; see README.md.
// A routing group's members line beside its plan bars (chen on Discord,
// docker v0.1.5263): with the plans shown, each provider with a plan read
// has a bar row of its own under the card's members line, so the line said
// those members again ("Command Code Plan DeepSeek V4.1 Flash、OpenCode Go
// DeepSeek V4.1 Flash 1017、WorkBuddy Deep…"). Shown, the line lists only
// the members no bar stands for (a provider with no plan read, a member
// that is a group), and is left out when every member has its bar; hidden,
// the whole line as before, and a group with no bar keeps its line either
// way. Every language, Chromium and WebKit, wide and a phone's width.
// MAGPIE_ROUTING_ASSETS=<dir> runs it against older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ROUTING_ASSETS || path.join(__dirname, "../assets"));
const names = { wb: "WorkBuddy", og: "OpenCode Go", cc: "Command Code Plan", sf: "SiliconFlow" };
const ids = ["cc/flash", "og/flash", "wb/flash", "sf/pro", "og/pro", "wb/pro", "sf/max"];
const models = ids.map((id) => ({ id, name: "DeepSeek " + id.split("/")[1], providerName: names[id.split("/")[0]], icon: "generic" }));
const info = (ms) => ms.map((id) => ({ id, ready: true, provider: id.split("/")[0], name: names[id.split("/")[0]] }));
const group = (id, name, members, more = {}) => ({ id, name, members, ready: true, memberInfo: info(members), ...more });
const groups = [
  // three providers with a bar, one with none
  group("mix", "Flash", ["cc/flash", "og/flash", "wb/flash", "sf/pro"]),
  // every member has its bar
  group("all", "Pro", ["og/pro", "wb/pro"], { routing: "order" }),
  // no member has a bar
  group("bare", "Max", ["sf/max"]),
];
const at = (days) => new Date(Date.now() + days * 864e5).toISOString();
const quotas = ["wb", "og", "cc"].map((provider) => ({
  provider, name: names[provider], kind: "subscription", icon: "generic", plan: "Pro", user: provider + "@example.com", readAt: new Date().toISOString(),
  windows: [{ name: "Credits", amount: 100, limit: 500, unit: "credits", resetsAt: at(9) }],
}));
const hide = { en: "Hide plans", zh: "隐藏套餐", "zh-TW": "隱藏套餐", ja: "プランを隠す", de: "Tarife ausblenden" };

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

// each card's members lines as seen: the providers each one names, and
// the providers of its bars, in order
const seen = (page) => page.$$eval("#view-groups .rt-group", (cs) => Object.fromEntries(cs.map((c) => [c.dataset.id, {
  lines: [...c.querySelectorAll(".main > .mem:not(.rt-gquota)")].filter((m) => m.offsetParent && m.querySelector(".mbr"))
    .map((m) => [...m.querySelectorAll(".mbr")].map((b) => b.querySelector(".pv")?.textContent + " " + b.querySelector(".mn")?.textContent)),
  bars: [...c.querySelectorAll(".rt-gquota")].filter((m) => m.offsetParent).map((m) => m.dataset.provider),
}])));
const member = (id) => names[id.split("/")[0]] + " DeepSeek " + id.split("/")[1];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(hide)) {
    for (const { width, web } of [{ width: 1280, web: false }, { width: 420, web: true }]) {
      test(`${engine} ${lang} ${width}px: with the plans shown, a group's members line lists only the members no bar stands for`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-routing-group-members-rest.png`) });
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, web));
        await page.goto("http://magpie.test/?view=groups");
        const view = page.locator("#view-groups");
        await page.waitForFunction(() => document.querySelectorAll("#view-groups .rt-group .rt-gquota").length >= 5, null, { timeout: boot });
        const btn = view.locator(".rt-gplans");
        assert.equal((await btn.textContent()).trim(), hide[lang], "the plans are shown");

        // shown: the bars, and beside them only what they don't say
        assert.deepEqual(await seen(page), {
          mix: { lines: [[member("sf/pro")]], bars: ["cc", "og", "wb"] },
          all: { lines: [], bars: ["og", "wb"] },
          bare: { lines: [["sf/max"].map(member)], bars: [] },
        });
        // the line stays where the members' line was: under the name, over
        // the bars. The Tokens row under the bars (tokenLine, a .mem too)
        // is not a members line
        const order = await view.locator('.rt-group[data-id="mix"] .main').evaluate((m) => [...m.children].filter((c) => c.offsetParent).map((c) => c.classList.contains("rt-gtok") ? "tok" : c.classList.contains("rt-gquota") ? "bar" : c.classList.contains("mem") ? "mem" : c.className));
        assert.deepEqual(order.filter((c) => c !== "tok").slice(-4), ["mem", "bar", "bar", "bar"]);
        const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
        assert.ok(over <= 0, `no sideways scroll (${over}px)`);

        // hidden: every member in the line, as before
        await btn.click();
        const full = {
          mix: { lines: [["cc/flash", "og/flash", "wb/flash", "sf/pro"].map(member)], bars: [] },
          all: { lines: [["og/pro", "wb/pro"].map(member)], bars: [] },
          bare: { lines: [["sf/max"].map(member)], bars: [] },
        };
        assert.deepEqual(await seen(page), full);

        // kept across a reload, then shown again
        await page.reload();
        await page.waitForFunction(() => document.querySelectorAll("#view-groups .rt-group .rt-gquota").length >= 5, null, { timeout: boot });
        assert.deepEqual(await seen(page), full);
        await btn.click();
        assert.deepEqual((await seen(page)).mix.lines, [[member("sf/pro")]]);
        assert.deepEqual((await seen(page)).all.lines, []);
        assert.deepEqual(errors, []);
      });
    }
  }
}
