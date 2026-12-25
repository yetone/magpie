// Run with Node's test runner and Playwright on the module path; see README.md.
// Every account a provider lists has its line on Usage, its cards and its
// table, and in the tray panel (BKDL888 on X: three WorkBuddy AI accounts
// in the provider's row, two on the Overview, and refreshing brought
// nothing back). With only free models picked, WorkBuddy AI's Credits,
// which count every model but those, leave each card (modelsOff), and an
// account that spent none of the free model's day has no window beside
// them: the whole account went. One that reports no window at all went
// from the tray panel, had no word on the Overview and was "couldn't be
// read" in the strip. Such an account keeps its name and plan and says No
// allowance reported; the strip counts it as one of the accounts, never as
// one that couldn't be read, nor as full. One alone, or beside accounts
// the user hid, brings no card of its own. Every language, both engines;
// the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const win = (name, used, more = {}) => ({ name, used, resetSecs: 3 * 3600, ...more });
const FREE = "deepseek-v4.1-flash", MODELS = [FREE, "gpt-6"];
const credits = { name: "Credits", used: 0, amount: 0, limit: 25, unit: "credits", display: "0 / 25", forModels: ["gpt-6"], modelsOff: true };
const day = (amount) => ({ name: FREE + " tokens (est.)", used: amount / 5e5, amount, limit: 5e7, unit: "tokens", period: 86400, aside: true, forModels: [FREE] });
const wb = (user, ...windows) => ({ provider: "workbuddy-ai", name: "WorkBuddy AI", icon: "workbuddy", user, plan: "Free plan", models: MODELS, windows });
const kimi = (user, ...windows) => ({ provider: "kimi", name: "Kimi Code", icon: "kimi-color", user, plan: "Moderato", windows });
const devin = (user, ...windows) => ({ provider: "devin", name: "Devin", icon: "devin", user, plan: "Pro", windows });
const relay = (user, ...windows) => ({ provider: "relay", name: "Relay", icon: "claude-color", user, plan: "Pro", windows });
const QUOTAS = [
  wb("w1@x.y", credits, day(3e7)), wb("w2@x.y", credits, day(1e7)), wb("w3@x.y", credits),
  kimi("k1@x.y", win("Weekly", 20)), kimi("k2@x.y", win("Weekly", 40)), kimi("k3@x.y"),
  // used up, but for one that says nothing: the panel folds it as used up
  devin("d1@x.y", win("Weekly", 100)), devin("d2@x.y", win("Weekly", 100)), devin("d3@x.y"),
  // r1 is hidden by the user: r2, with nothing to say, comes with it
  relay("r1@x.y", win("Weekly", 30)), relay("r2@x.y", win("Opus week", 10, { modelsOff: true })),
  // one account alone with nothing to say
  { provider: "zcode", name: "ZCode", icon: "zcode", plan: "Start", windows: [] },
];
const NONE = { en: "No allowance reported", zh: "暂无额度数据", "zh-TW": "暫無額度資料", ja: "利用枠の情報なし", de: "Kein Kontingent gemeldet" };

// what the page and the panel left out before stays out: two providers
// whose one account never told an allowance, one with two such accounts, an
// account the user hid, a provider hidden from the panel. These hold on the
// code before too, so nobody finds a new card for them.
const AWAY = [
  { provider: "zcode", name: "ZCode", icon: "zcode", plan: "Start", windows: [] },
  { provider: "qoder", name: "Qoder", icon: "qoder", user: "q1@x.y", windows: [] },
  devin("d1@x.y"), devin("d2@x.y"),
  kimi("k1@x.y", win("Weekly", 20)), kimi("k2@x.y"),
  relay("r1@x.y", win("Weekly", 30)), relay("r2@x.y"),
];
const HID = { usageCardsHidden: ["kimi|k2@x.y|plan"], panelUsageHidden: ["relay"] };

function server(lang, view, quotas = QUOTAS, more = {}) {
  const settings = { lang, theme: "light", tray: "panel", currency: "usd", usageOrder: [], panelUsageHidden: [], usageCardsHidden: ["relay|r1@x.y|plan"], usageWindowsHidden: [], usageQuotaView: view, ...more };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], clients: [], profiles: [], settings, fx: { rate: 7.2, at: new Date().toISOString() } });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/usage") return json({ calls: 0, errors: 0, input: 0, output: 0, reasoning: 0, cache_read: 0, cache_write: 0, unpriced: 0, cost: 0, bucket: "day", series: [], agents: [], models: [], days: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], models: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const accounts = (p, sel, id) => p.locator(sel).evaluateAll((cs, id) => cs.map((c) => (id ? c.dataset[id] : c.textContent)), id);
const squash = (s) => s.replace(/\s+/g, " ").trim();
// the strip: all three accounts, the figure of the two that report one, the
// third said in its tip as having no data and never as failed
async function strip(p, scope, lang) {
  const all = p.locator(scope);
  assert.equal(await all.count(), 1, scope);
  assert.match(squash(await all.locator(".quota-all-head").textContent()), /3/, "all three accounts");
  assert.equal(await all.locator(".quota-all-unknown").count(), 0, "none couldn't be read: " + await all.innerText());
  const tips = await all.locator(".quota-all-w").evaluateAll((ws) => ws.map((w) => w.title));
  assert.equal(tips.length, 1, "one window: " + tips);
  if (lang === "en") assert(tips[0].includes("1 more have no data for it: left out"), tips[0]);
  return squash(await all.locator(".quota-all-n").textContent());
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": every account of a provider has its line on Usage and in the tray panel", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const open = async (t, lang, view, url, size, init) => {
      const errors = [];
      const ctx = await browser.newContext({ viewport: size, reducedMotion: "reduce" });
      t.after(() => ctx.close());
      if (init) await ctx.addInitScript(init);
      const p = await ctx.newPage();
      p.setDefaultTimeout(5000);
      p.setDefaultNavigationTimeout(60000);
      p.on("pageerror", (e) => errors.push(e.message));
      await p.route("**/*", server(lang, view));
      await p.goto(url);
      return { p, errors };
    };
    const shot = async (p, name) => { if (process.env.SHOTS) await p.screenshot({ path: path.join(process.env.SHOTS, name + ".png") }); };
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      const none = NONE[lang];
      for (const width of [980, 420]) await t.test(`${lang} Overview at ${width}`, async (t) => {
        const { p, errors } = await open(t, lang, "cards", "http://magpie.test/?view=usage", { width, height: 900 });
        await p.waitForFunction(() => document.querySelectorAll("#subscriptionUsage .quota-all").length === 3, null, { timeout: 20000 });
        const card = (id) => `#subscriptionUsage > [data-provider="${id}"]`;
        for (const [id, users] of [["workbuddy-ai", ["w1@x.y", "w2@x.y", "w3@x.y"]], ["kimi", ["k1@x.y", "k2@x.y", "k3@x.y"]]]) {
          assert.deepEqual(await accounts(p, card(id) + " .subscription-account", "card"), users.map((u) => id + "|" + u), "every account has its line");
          const boxes = (await p.locator(card(id) + " .subscription-acct").allTextContents()).map((x) => x.includes(none));
          assert.deepEqual(boxes, [false, false, true], id + ": the third says why it has no meter");
        }
        // the sum is of the two that report one, 4e7 of 1e8, and the mean of two
        assert.match(await strip(p, card("workbuddy-ai") + " .quota-all", lang), /40[.,]000[.,]000 \/ 100[.,]000[.,]000/);
        assert.match(await strip(p, card("kimi") + " .quota-all", lang), /30%/);
        // Credits, which count none of the models picked, stay off all three
        assert(!(await p.locator(card("workbuddy-ai")).innerText()).includes("/ 25"), "Credits stay away");
        assert.equal(await p.locator(card("relay")).count(), 0, "beside an account the user hid, none of its own");
        assert.equal(squash(await p.locator(card("zcode") + " .subscription-error").textContent()), none, "one alone says so too");
        assert(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "nothing runs off the side");
        await shot(p, `overview-${lang}-${width}-${engine}`);
        assert.deepEqual(errors, []);
      });
      await t.test(lang + " table", async (t) => {
        const { p, errors } = await open(t, lang, "table", "http://magpie.test/?view=usage", { width: 980, height: 900 }, () => { try { localStorage.setItem("magpie.quotaView", '"table"'); localStorage.setItem("magpie.quotaTableOpen", '["workbuddy-ai","kimi"]'); } catch {} });
        await p.waitForSelector("#subscriptionUsage .qt .qt-kid", { timeout: 20000 });
        for (const [id, users] of [["workbuddy-ai", ["w1@x.y", "w2@x.y", "w3@x.y"]], ["kimi", ["k1@x.y", "k2@x.y", "k3@x.y"]]]) {
          const rows = `#subscriptionUsage .qt-kid[data-provider="${id}"]`;
          assert.deepEqual(await accounts(p, rows, "card"), users.map((u) => id + "|" + u), "every account has its row");
          assert.deepEqual((await p.locator(rows).allTextContents()).map((x) => x.includes(none)), [false, false, true], id + ": the third's says why it is empty");
          assert.match(await p.locator(`#subscriptionUsage .qt-group[data-provider="${id}"] .qt-count`).textContent(), /3/);
          const tip = await p.locator(`#subscriptionUsage .qt-group[data-provider="${id}"] .qt-win`).first().getAttribute("title");
          if (lang === "en") assert.equal(tip, "1 more have no data for it: left out");
          else assert(tip, "the mean says how many it leaves out");
        }
        await shot(p, `table-${lang}-${engine}`);
        assert.deepEqual(errors, []);
      });
      for (const compact of [false, true]) await t.test(`${lang} tray panel${compact ? ", Minimal" : ""}`, async (t) => {
        const { p, errors } = await open(t, lang, "cards", "http://magpie.test/?mode=panel", { width: 440, height: 900 },
          compact ? () => { try { localStorage.setItem("magpie.panelTab", "usage"); localStorage.setItem("magpie.panelCompact", "true"); } catch {} }
            : () => { try { localStorage.setItem("magpie.panelTab", "usage"); } catch {} });
        await p.waitForFunction(() => document.querySelectorAll("#panelQuota .pq-all").length === 2, null, { timeout: 20000 });
        // every account in full
        for (const b of await p.locator("#panelQuota .pq-group > .pq-more").all()) await b.click();
        const group = (id) => `#panelQuota .pq-group[data-provider="${id}"]`;
        for (const [id, users] of [["workbuddy-ai", ["w1@x.y", "w2@x.y", "w3@x.y"]], ["kimi", ["k1@x.y", "k2@x.y", "k3@x.y"]]]) {
          assert.deepEqual(await accounts(p, group(id) + " .pq-card", "card"), users.map((u) => id + "|" + u), "every account has its card");
          assert.deepEqual((await p.locator(group(id) + " .pq-card").allTextContents()).map((x) => x.includes(none)), [false, false, true], id + ": the third says why it has no ring");
          await strip(p, group(id) + " .pq-all", lang);
        }
        assert.equal(await p.locator(group("relay")).count(), 0, "beside an account the user hid, none of its own");
        assert.equal(await p.locator(group("zcode")).count(), 0, "one alone with nothing to say stays off the panel");
        assert.equal(await p.locator(group("devin")).count(), 0, "a vendor used up stays behind the foot's button");
        assert.match(await p.locator("#panelQuota .pq-zero").textContent(), /2/, "its two accounts at 0, not the silent one");
        await shot(p, `panel${compact ? "-minimal" : ""}-${lang}-${engine}`);
        assert.deepEqual(errors, []);
      });
    }
  });
  test(engine + ": stays-away: an account or a provider not shown before doesn't come up", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const open = async (view, url, init) => {
      const ctx = await browser.newContext({ viewport: { width: 980, height: 900 }, reducedMotion: "reduce" });
      const p = await ctx.newPage();
      p.setDefaultTimeout(5000);
      p.setDefaultNavigationTimeout(60000);
      if (init) await ctx.addInitScript(init);
      await p.route("**/*", server("en", view, AWAY, HID));
      await p.goto(url);
      return p;
    };
    const seen = {};
    for (const view of ["cards", "table"]) {
      const p = await open(view, "http://magpie.test/?view=usage", view === "table" ? () => { try { localStorage.setItem("magpie.quotaView", '"table"'); } catch {} } : null);
      await p.waitForFunction((v) => document.querySelector(v === "table" ? "#subscriptionUsage .qt" : "#subscriptionUsage [data-provider=kimi]"), view, { timeout: 20000 });
      seen[view] = await p.locator("#subscriptionUsage").evaluate((e) => ({ providers: [...new Set([...e.querySelectorAll("[data-provider]")].map((x) => x.dataset.provider))].sort(), hidden: !!e.querySelector('[data-card="kimi|k2@x.y"]') }));
    }
    for (const compact of [false, true]) {
      const p = await open("cards", "http://magpie.test/?mode=panel", compact ? () => { try { localStorage.setItem("magpie.panelTab", "usage"); localStorage.setItem("magpie.panelCompact", "true"); } catch {} }
        : () => { try { localStorage.setItem("magpie.panelTab", "usage"); } catch {} });
      await p.waitForSelector('#panelQuota .pq-card', { timeout: 20000 });
      seen[compact ? "minimal" : "panel"] = await accounts(p, "#panelQuota .pq-card", "card");
    }
    // the page had a card and a row for each of these already, with nothing
    // in it; the panel had none for one that never told an allowance
    const page = { providers: ["devin", "kimi", "qoder", "relay", "zcode"], hidden: false };
    assert.deepEqual(seen, { cards: page, table: page, panel: ["kimi|k1@x.y"], minimal: ["kimi|k1@x.y"] });
  });
}
