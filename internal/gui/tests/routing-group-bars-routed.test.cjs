// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (v0.1.6001, the Routing page's own data as the
// attachment, fixtures/chen-group-bars.json): since v0.1.5996 a group's
// Tokens row counts only the members it sends to, but its plan bars still
// listed every member's provider. DeepSeek V4.1 Flash cc had bars for
// Opencode, Command Code, WorkBuddy and WorkBuddy AI, each switched off in
// the group, whose hover says "what is left of this provider's accounts
// the group can use", over a Tokens row of 0/9. The bars are now drawn
// over the same members the row counts (barMember: routedMembers, not
// off, provider on): a member switched off in the group has no bar and is
// on the members line beside them, said "(off)"; a manual group's bar is
// its pick's. The edges: one provider's two models with one off, a manual
// group (and one whose pick is gone), an empty group, every member off,
// and a provider switched off in a group magpie found and in one of the
// user's. Chromium and WebKit, every language, wide and narrow.
// MAGPIE_ASSETS=<dir> runs it against older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const ev = require("./fixtures/chen-group-bars.json");
const shift = now - Date.parse(ev.capturedAt); // its clock to the test's
function shifted(x) {
  if (Array.isArray(x)) return x.map(shifted);
  if (!x || typeof x !== "object") return x;
  return Object.fromEntries(Object.entries(x).map(([k, v]) => [k, ["startsAt", "resetsAt", "since", "readAt", "runsOutAt"].includes(k) && typeof v === "string" ? iso(Date.parse(v) + shift) : shifted(v)]));
}
// the evidence tells a balance only as there being one
const quotas = ev.accounts.map((a) => ({ provider: a.provider, name: a.provider, user: a.account, plan: a.plan || "", readAt: iso(Date.parse(a.readAt) + shift),
  ...(a.hasError ? { error: "read failed" } : {}), ...(a.hasBalance ? { balance: a.provider === "opendesign" ? "$1.00" : "1" } : {}), windows: shifted(a.windows) }));
const ids = new Set(ev.groups.flatMap((g) => g.members));
const OCm = "opencode-go/minimax-m4", CCm = "commandcode-plan/minimax/minimax-m4", OCd = "opencode-go/deepseek-v4.1-flash", WBm = "workbuddy/minimax-m4";
const models = [...ids].map((id) => ({ id, name: id.slice(id.indexOf("/") + 1), providerName: id.slice(0, id.indexOf("/")), icon: "generic" }));
const info = (id, more = {}) => ({ id, ready: true, provider: id.slice(0, id.indexOf("/")), ...more });
const groups = [
  ...ev.groups.map((g) => ({ ...g, ready: true, memberInfo: g.memberInfo.map((i) => ({ ...i, ready: true })) })),
  // one provider's two models, one off, beside a provider off in the group
  { id: "part", name: "part", members: [OCd, OCm, CCm], off: [OCd, CCm], ready: true, memberInfo: [OCd, OCm, CCm].map((id) => info(id)) },
  // a manual group sends to its pick alone; one whose pick is gone, to its first
  { id: "manual", name: "manual", members: [OCm, CCm, WBm], routing: "manual", pick: CCm, ready: true, memberInfo: [OCm, CCm, WBm].map((id) => info(id)) },
  { id: "stale", name: "stale", members: [OCm, CCm], routing: "manual", pick: "gone/model", ready: true, memberInfo: [OCm, CCm].map((id) => info(id)) },
  { id: "empty", name: "empty", members: [], ready: false, memberInfo: [] },
  { id: "alloff", name: "alloff", members: [OCm, CCm], off: [OCm, CCm], ready: true, memberInfo: [OCm, CCm].map((id) => info(id)) },
  // a provider switched off: in a group magpie found, and in one of the user's
  { id: "found", name: "found", auto: true, members: [OCm, CCm], ready: true, memberInfo: [info(OCm), info(CCm, { providerOff: true })] },
  { id: "mine", name: "mine", members: [OCm, CCm], ready: true, memberInfo: [info(OCm), info(CCm, { providerOff: true })] },
];
// each group's bars, by provider, in its members' order; the members
// beside them, by id, each one off said so
const want = {
  "minimax-m4-cc": { bars: ["opencode-go", "commandcode-plan", "opendesign"], rest: ["workbuddy/minimax-m4", "workbuddy-ai/minimax-m4"] },
  "deepseek-v4.1-flash-cc": { bars: ["opendesign", "raccoon", "meoo", "codearts"],
    rest: ["opencode-go/deepseek-v4.1-flash", "commandcode-plan/deepseek/deepseek-v4.1-flash", "workbuddy/deepseek-v4.1-flash", "workbuddy-ai/deepseek-v4.1-flash-sg"] },
  "auto-minimax-m4": { bars: ["workbuddy", "workbuddy-ai", "opendesign", "commandcode-plan", "opencode-go"], rest: null },
  part: { bars: ["opencode-go"], rest: [OCd, CCm] },
  manual: { bars: ["commandcode-plan"] },
  stale: { bars: ["opencode-go"] },
  empty: { bars: [] },
  alloff: { bars: [] },
  found: { bars: ["opencode-go"] },
  mine: { bars: ["opencode-go"] },
};
const tokens = { days: [], groups: {}, rates: Object.fromEntries(ev.groups.filter((g) => g.rates).map((g) => [g.id, g.rates])), costs: Object.fromEntries(ev.groups.map((g) => [g.id, g.costs])) };

function serve(lang) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft: true } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [] });
    if (url.pathname === "/api/usage/groups") return json(tokens);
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
  test(`${engine}: a group's plan bars are of the members it sends to, as its Tokens row counts them`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1100, 420]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          recordNavigationErrors(page, engine, errors);
          await page.route("**/*", serve(lang));
          // the found groups shown, not folded below the user's (group-pin-found.test.cjs)
          await page.addInitScript(() => localStorage.setItem("magpie.routingFoundOpen", "1"));
          await page.goto("http://magpie.test/?view=groups");
          const card = (id) => page.locator(`#view-groups .rt-group[data-id="${id}"]`);
          // mergeQuotas comes in after the first draw: wait for the bars of a provider of several accounts
          await page.waitForFunction(() => document.querySelector('#view-groups .rt-group[data-id="auto-minimax-m4"] .rt-gquota[data-provider="workbuddy"]'), null, { timeout: boot })
            .catch(async () => assert.fail(`${lang}: no bars drawn`));
          const off = await page.evaluate(() => t("off"));
          for (const [id, w] of Object.entries(want)) {
            const got = await card(id).evaluate((c) => ({
              bars: [...c.querySelectorAll(".rt-gquota")].map((b) => b.dataset.provider),
              // the members line beside the bars (planRest), each member's words
              rest: (() => { const l = c.querySelector(".mem.rt-grest"); return l ? [...l.querySelectorAll(".mbr")].map((m) => m.textContent) : null; })(),
              tip: [...c.querySelectorAll(".rt-gquota")].map((b) => b.title),
            }));
            assert.deepEqual(got.bars, w.bars, `${lang} ${id}: bars of the members it sends to`);
            if (w.rest === undefined) continue;
            if (w.rest === null) { assert.equal(got.rest, null, `${lang} ${id}: every member has its bar`); continue; }
            assert.equal(got.rest?.length, w.rest.length, `${lang} ${id}: the members beside the bars: ${JSON.stringify(got.rest)}`);
            for (const [k, m] of got.rest.entries()) {
              assert.ok(m.includes(w.rest[k].slice(w.rest[k].indexOf("/") + 1)), `${lang} ${id}: "${m}" is ${w.rest[k]}`);
              assert.ok(m.endsWith(`(${off})`), `${lang} ${id}: "${m}" says it is off`);
            }
          }
          // the Tokens row and the bars tell of the same providers: flash's
          // row counts 9 accounts, the bars' four providers' (4 + 1 + 1 + 3)
          const flash = await card("deepseek-v4.1-flash-cc").locator(".rt-gtok .say").textContent();
          assert.ok(flash.includes(await page.evaluate(() => t("{n}/{total} accounts", { n: 0, total: 9 }))), `${lang}: "${flash}" counts 9`);
          // every member off, and an empty group: their whole members line, no bar
          assert.equal(await card("alloff").locator(".mem.rt-grest").count(), 0);
          const all = await card("alloff").locator(".main > .mem").first().textContent();
          assert.equal(all.split(`(${off})`).length - 1, 2, `${lang}: alloff's line says both off: "${all}"`);
          const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
          assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
          if (process.env.ARTIFACT_DIR) await card("deepseek-v4.1-flash-cc").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-bars-routed-${engine}-${lang}-${width}.png`) });
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}
