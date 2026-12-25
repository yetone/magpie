// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (v0.1.5874, Docker): in a routing group of three
// 商汤小浣熊 (Raccoon plugin) accounts, one whose token refresh its vendor
// refused ("authorization verify failed", so the plugin said its sign-in
// expired and Providers asked to sign in again) read "held at its 90%
// usage cap" on Routing, faded, with a full bar: the gateway holds a
// careful provider's capped account whose usage can't be read (Unread),
// and its used 0 drew as all of it left. A failed read is unknown, never
// at the cap and never full. A signed-out account says sign in again, as
// its row under Providers does, with an empty bar; one held as its usage
// can't be read, not signed out, says what it has left isn't known, with
// an empty bar; one signed out though not held says so too. The group
// editor's preview says the same. In every language, at a window's width
// and at 420px, in both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const P = "raccoon", NAME = "商汤小浣熊", MODEL = "deepseek-v4.1-flash";
const acct = (who, extra = {}) => ({ id: `${P}@${who}`, provider: P, name: NAME, who, kind: "account", model: MODEL, plan: "Pro", ...extra });
const card = (user, used) => ({ provider: P, name: NAME, user, plan: "Pro", readAt: iso(now), windows: [{ name: "Monthly", used, resetsAt: iso(now + 9 * 86400e3) }] });
// b: signed out, its read failing as chen's did; d: held as its usage
// hasn't been read, signed in; e: signed out, not held (no cap on it)
const refused = "商汤小浣熊刷新 Token 失败: authorization verify failed";
const cards = [card("a@example.com", 40), card("c@example.com", 55), { provider: P, name: NAME, user: "b@example.com", error: refused }, { provider: P, name: NAME, user: "e@example.com", error: refused }];
const lapsed = (u) => `${u}'s ${NAME} sign-in has expired — sign in again`;
const logins = [
  { user: "a@example.com", on: true },
  { user: "b@example.com", on: true, lapsed: lapsed("b@example.com") },
  { user: "c@example.com", on: true },
  { user: "d@example.com", on: true },
  { user: "e@example.com", on: true, lapsed: lapsed("e@example.com") },
];
const raccoon = {
  id: P, name: NAME, icon: "generic", chat: `plugin://${P}/v1`, responses: "", anthropic: "", catalog: "",
  models: [{ id: MODEL, name: MODEL, on: true }], agents: [], fallback: [], headers: {}, keyList: [], plugin: P,
  account: { agent: P, agentName: NAME, name: NAME, icon: "generic", user: "a@example.com", plan: "Pro", builtin: P, logins },
  proxy: "", maxConcurrency: null, maxAccounts: null,
};
const member = `${P}/${MODEL}`;
const group = { id: "flash-cc", name: "DeepSeek V4.1 Flash cc", routing: "order", members: [member] };
const route = {
  id: 1, seq: 1, time: iso(now - 30e3), agent: "claude", model: "flash-cc", provider: P, done: true, status: 200, ms: 900, tokens: 1200, group,
  order: [acct("a@example.com", { known: true, used: 40 }), acct("c@example.com", { known: true, used: 55 }), acct("e@example.com", { signedOut: true })],
  left: [
    acct("b@example.com", { unlisted: true, capped: 90, used: 0, unread: "its usage couldn't be read" }),
    acct("d@example.com", { unlisted: true, capped: 90, used: 0, unread: "its usage hasn't been read yet" }),
  ],
  tries: [{ id: `${P}@a@example.com`, model: MODEL, start: iso(now - 30e3), done: true, status: 200, ms: 900 }],
};
// the gateway's dry plan of the group (PlanGroup): e first, signed out,
// its last figure known; b and d held as route has them
const plan = {
  routing: "",
  rows: [{ ...acct("e@example.com", { known: true, used: 0 }), member }, { ...acct("a@example.com", { known: true, used: 40 }), member }],
  out: [{ ...route.left[0], member }, { ...route.left[1], member }],
};

function serve(lang) {
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route] });
    }
    if (url.pathname === "/api/usage/quotas") return json(cards);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") {
      return json({ models: [{ id: member, name: MODEL, provider: P, providerName: NAME, icon: "generic" }], pools: [], deciders: [], found: true, links: {}, from: {},
        groups: [{ ...group, ready: true, memberInfo: [{ id: member, ready: true }] }] });
    }
    if (url.pathname === "/api/groups/draft" && r.request().method() === "GET") return r.fulfill({ status: 204 });
    if (url.pathname === "/api/groups/plan") return json(plan);
    if (url.pathname === "/api/providers") {
      return json({ providers: [raccoon], plugins: [{ id: P, pid: P, name: NAME, icon: "generic", spec: "@magpie-community/opencode-raccoon-auth", methods: [], models: 1 }],
        presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a signed-out account, or one whose usage can't be read, is neither at its cap nor full`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
      for (const width of [1100, 420]) {
        await t.test(`${lang} at ${width}px`, async () => {
          const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          try {
            const page = await ctx.newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [];
            page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
            await page.route("**/*", serve(lang));
            await page.goto("http://magpie.test/?view=routing");
            await page.waitForFunction("typeof quotas !== \"undefined\" && Array.isArray(quotas) && quotas.length > 0 && providers?.providers?.length > 0", null, { timeout: boot });
            const say = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v || {}]);
            const signIn = await say("Sign-in required"), unknown = await say("what's left not known yet"), held = await say("held at its {cap}% usage cap", { cap: 90 });
            const tip = await say("Signed out — choose Sign in again on this account under Providers");
            const seat = (who) => page.locator(`.rt-accts > li[title^="${P}@${who}"]`);
            await page.waitForFunction(([p, n]) => [...document.querySelectorAll(`.rt-accts > li[title^="${p}@"]`)].filter((l) => l.offsetParent).length === n, [P, 5], { timeout: boot });
            const look = (who) => seat(who).evaluate((li) => ({ st: li.querySelector("em")?.textContent.trim(), title: li.querySelector("em")?.title || "", nobar: li.classList.contains("nobar"), left: li.classList.contains("left"), fill: parseFloat(li.querySelector(".bar i")?.style.width || "0"), shown: !!li.querySelector(".bar")?.getClientRects().length }));
            // b: held, signed out — says sign in again, its bar empty
            const b = await look("b@example.com");
            assert.equal(b.st, signIn, `${lang}: the signed-out held seat says to sign in (${JSON.stringify(b)})`);
            assert.ok(!b.st.includes(held), `${lang}: not at its cap (${b.st})`);
            assert.ok(b.left, `${lang}: still drawn faded, held`);
            assert.ok(!b.nobar && b.shown && b.fill === 0, `${lang}: its bar is there and empty (${JSON.stringify(b)})`);
            // d: held as its usage hasn't been read — not known, bar empty
            const d = await look("d@example.com");
            assert.equal(d.st, unknown, `${lang}: the unread held seat says what's left isn't known (${JSON.stringify(d)})`);
            assert.ok(!d.nobar && d.shown && d.fill === 0, `${lang}: its bar is empty (${JSON.stringify(d)})`);
            // e: signed out, not held — says so, why on hover, bar empty
            const e = await look("e@example.com");
            assert.equal(e.st, signIn, `${lang}: the signed-out seat says to sign in (${JSON.stringify(e)})`);
            assert.equal(e.title, tip, `${lang}: where to sign in again, on hover`);
            assert.ok(!e.nobar && e.shown && e.fill === 0, `${lang}: its bar is empty (${JSON.stringify(e)})`);
            // a and c: as they were, what they have left
            assert.ok(Math.abs((await look("a@example.com")).fill - 60) < 0.01, `${lang}: a's bar is what it has left`);
            assert.ok(Math.abs((await look("c@example.com")).fill - 45) < 0.01, `${lang}: c's bar is what it has left`);
            // the request's own story says e was passed over, signed out
            // (FarSignalX on X), once, and not of a or c
            await page.locator(".rt-req").first().click();
            const passed = (await say("{who} is signed out: it is asked only when nothing else is left.", { who: "@@" })).split("@@").pop();
            await page.waitForFunction((want) => [...document.querySelectorAll(".rt-steps li")].some((li) => li.textContent.includes(want)), passed);
            const story = (await page.locator(".rt-steps li").allTextContents()).filter((s) => s.includes(passed));
            assert.ok(story.length === 1 && story[0].includes("e@example.com"), `${lang}: ${JSON.stringify(story)}`);
            const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
            assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);

            // the group editor's preview: the signed-out says so, with no
            // bar; the unread held one says its usage isn't known
            await page.goto("http://magpie.test/?view=groups");
            await page.waitForFunction("providers?.providers?.length > 0", null, { timeout: boot });
            await page.locator(`.rt-group[data-id="${group.id}"]`).click();
            const rows = page.locator(`.rt-gedit[data-gslot="${group.id}"] .rt-gplan-list > li`);
            await page.waitForFunction(() => document.querySelectorAll(".rt-gplan-list > li").length === 4, null, { timeout: boot });
            const facts = await rows.locator("em").allTextContents();
            assert.deepEqual(facts.slice(0, 1), [signIn], `${lang}: the preview's signed-out row (${JSON.stringify(facts)})`);
            assert.deepEqual(facts.slice(2), [signIn, await say("usage not known")], `${lang}: the preview's held rows (${JSON.stringify(facts)})`);
            assert.equal(await rows.first().locator(".bar").count(), 0, `${lang}: the signed-out row has no usage bar`);
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }
  });
}

test("every word a signed-out or unread account says is in each language", async () => {
  const src = await fs.readFile(path.join(assets, "plugins/routing/i18n.js"), "utf8");
  const strings = {};
  globalThis.magpie = { strings: (o) => Object.assign(strings, o) };
  new Function(src)();
  const core = new Function((await fs.readFile(path.join(assets, "i18n.js"), "utf8")) + ";return I18N")();
  for (const lang of Object.keys(core)) strings[lang] = { ...core[lang], ...strings[lang] };
  for (const k of ["Sign-in required", "{who} is signed out: it is asked only when nothing else is left.", "Signed out — choose Sign in again on this account under Providers", "what's left not known yet", "Allowance unavailable — hover for why", "usage not known",
    "{who} is left out: it is signed out, so what it has left can't be read. Choose Sign in again on this account under Providers.",
    "{who} is left out: a usage cap is set on it and what it has left can't be read, so it isn't asked until a reading shows it has room."]) {
    for (const lang of ["zh", "zh-TW", "ja", "de", "ko"]) assert.ok(strings[lang]?.[k], `${lang} lacks ${k}`);
  }
});
