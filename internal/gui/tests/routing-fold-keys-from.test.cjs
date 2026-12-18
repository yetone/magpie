// Run with Node's test runner and Playwright on the module path; see README.md.
// Expand's Fold accounts from counts a provider's keys too when it is
// fewer than three (cxzlw on Discord: with 2 accounts picked, a group's
// two Baidu Qianfan keys, each a Baidu account of its own, stayed two rows
// while every other provider's pair folded). The reporter's group:
// DeepSeek, Baidu Qianfan's two keys, Qwen Token Plan and Bailian Token
// Plan, one key each, for deepseek-v4.1-flash; beside them a provider of
// two accounts and one of three keys. Picking 2 folds Qianfan's pair, on
// the stage and in Accounts and keys, as it folds the accounts' pair, kept
// across a reload; the fold opens to both keys. Before a pick, and with
// Never or 6 picked, the page is as it was: two keys two rows, three keys
// folded. In Chromium and WebKit, in every language, at 1100 and 420
// wide; no backend, the API is faked here. MAGPIE_ASSETS selects older
// assets to see it fail; BROWSER, LANGS and WIDTHS narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = new Date();
const ago = (s) => new Date(now.getTime() - s * 1e3).toISOString();
const M = "deepseek-v4.1-flash";
const key = (p, name, who, model = M) => ({ id: `${p}#${who}`, provider: p, name, who, kind: "key", model });
const acct = (p, name, user) => ({ id: `${p}@${user}`, provider: p, name, who: user, kind: "account", model: M, plan: "Pro" });
const order = () => [
  key("deepseek", "DeepSeek", "ds-1"),
  key("qianfan", "Baidu Qianfan", "qf-1"),
  key("qianfan", "Baidu Qianfan", "qf-2"),
  key("qwen-tp", "Qwen Token Plan", "qw-1", M + "-1214"),
  key("bailian-tp", "Bailian Token Plan", "bl-1"),
  acct("duo", "Duo", "d1@x.test"),
  acct("duo", "Duo", "d2@x.test"),
  ...[1, 2, 3].map((i) => key("trio", "Trio", `tr-${i}`)),
];
const group = { id: "deepseek-v4.1-flash-pool", name: "deepseek-v4.1-flash-pool", routing: "",
  members: ["deepseek/" + M, "qianfan/" + M, "qwen-tp/" + M + "-1214", "bailian-tp/" + M, "duo/" + M, "trio/" + M] };
const first = { id: 1, seq: 1, time: ago(59), agent: "codex", model: group.id, provider: "deepseek", done: true, status: 200, ms: 900, tokens: 1200,
  group, order: order(), tries: [{ id: "deepseek#ds-1", model: M, start: ago(59), done: true, status: 200, ms: 900 }] };

function serve(lang) {
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      // live updates never come: the stage is the one route read
      if (url.searchParams.get("wait")) return;
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [first] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await request.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"])) {
    for (const width of (process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420])) {
      test(`${engine} ${lang} ${width}: Fold accounts from 2 folds a provider's two keys, as two accounts`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await browser.newPage({ viewport: { width, height: 1800 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        recordNavigationErrors(page, engine, errors);
        await page.route("**/*", serve(lang));
        const ready = async () => {
          await page.goto("http://magpie.test/?view=routing");
          await page.waitForFunction(() => document.querySelector(".rt-accts li.on"));
        };
        await ready();
        const say = (k, vars = {}) => page.evaluate(([lang, k, vars]) => {
          const s = (lang !== "en" && I18N[lang]?.[k]) || k;
          return s.replace(/\{(\w+)\}/g, (_, x) => vars[x] ?? `{${x}}`);
        }, [lang, k, vars]);
        // the stage, top to bottom: a fold (+ open, - folded) or a row
        const names = () => page.locator(".rt-accts > li").evaluateAll((lis) => lis.filter((li) => !li.classList.contains("rt-sub")).map((li) => li.classList.contains("rt-fold")
          ? "fold:" + li.querySelector(".who").textContent + (li.classList.contains("open") ? "+" : "-") : li.querySelector(".who")?.textContent));
        // what it lists once it has as many, else what it lists
        const stage = (want) => page.waitForFunction((want) => {
          const lis = [...document.querySelectorAll(".rt-accts > li")].filter((li) => !li.classList.contains("rt-sub"));
          return lis.length === want.length;
        }, want).catch(() => {}).then(async () => assert.deepEqual(await names(), want));
        // Accounts and keys' sums: how many, + open or - folded
        const sums = () => page.locator(".rt-acts .rt-act.rt-keys").evaluateAll((rs) => rs.filter((r) => r.offsetParent)
          .map((r) => r.querySelector(".nm b").textContent + (r.getAttribute("aria-expanded") === "true" ? "+" : "-")));
        const keys = async (n) => say("{n} keys", { n });
        const accounts = async (n) => say("{n} accounts", { n });
        const menu = page.locator(".proto-menu.rt-depth-menu");
        const pick = async (count) => {
          await page.locator("#rtDepth").click();
          await menu.waitFor();
          await menu.locator(".pm-item.rt-foldat").click();
          await page.waitForFunction(() => document.querySelector(".proto-menu.rt-foldat-menu"));
          const sub = page.locator(".proto-menu.rt-foldat-menu");
          const name = count === "never" ? await say("Never") : await accounts(count);
          await sub.locator(".pm-item", { has: page.locator(".pm-name", { hasText: new RegExp(`^${name}$`) }) }).click();
          await sub.waitFor({ state: "detached" });
        };

        // as before any pick: Qianfan's two keys and Duo's two accounts each
        // a row, Trio's three keys folded
        const before = ["ds-1", "qf-1", "qf-2", "qw-1", "bl-1", "d1@x.test", "d2@x.test", "fold:Trio-"];
        await stage(before);
        assert.deepEqual(await sums(), [`${await keys(3)}-`]);

        // two: Qianfan's pair folds as Duo's does, on the stage and in
        // Accounts and keys; the providers of one key stay rows
        const two = ["ds-1", "fold:Baidu Qianfan-", "qw-1", "bl-1", "fold:Duo-", "fold:Trio-"];
        await pick(2);
        await stage(two);
        const twoSums = [`${await keys(2)}-`, `${await accounts(2)}-`, `${await keys(3)}-`];
        assert.deepEqual(await sums(), twoSums);
        await ready();
        await stage(two);
        assert.deepEqual(await sums(), twoSums);
        // the fold opens to both keys
        await page.locator(".rt-accts li.rt-fold", { has: page.locator(".who", { hasText: /^Baidu Qianfan$/ }) }).click();
        await stage(["ds-1", "fold:Baidu Qianfan+", "qf-1", "qf-2", "qw-1", "bl-1", "fold:Duo-", "fold:Trio-"]);

        // Never and 6 leave keys as they were before any pick: two keys
        // two rows, three folded
        await pick("never");
        await stage(before);
        assert.deepEqual(await sums(), [`${await keys(3)}-`]);
        await pick(6);
        await stage(before);
        assert.deepEqual(await sums(), [`${await keys(3)}-`]);
        assert.deepEqual(errors, []);
      });
    }
  }
}
