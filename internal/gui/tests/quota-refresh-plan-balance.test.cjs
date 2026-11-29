// Run with Node's test runner and Playwright on the module path; see README.md.
// A key's plan and its balance are two cards of one account, the same
// provider and user: Ollama Cloud's included allowance (PlanQuotas) and the
// credits bought on top of it (KeyBalances), drawn as one card (keyCards).
// A card's refresh answers both. It used to put the plan read in place of
// each, so the page drew the plan twice, as two accounts, until it was
// opened again (@OneFrameLater on X: "Ollama cloud 点击刷新，会出现两个账号，
// 重新点进去会恢复"). Each card stays itself: one key's card, and two keys'
// accounts, after a refresh and after an older whole-page reply lands
// under it. No backend: the API is faked here, with the cards in the order
// /api/usage/quotas gives them (plans, then balances).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_QUOTA_ASSETS || path.resolve(__dirname, "../assets");
const H = 3600e3, D = 24 * H;
const iso = (ms) => new Date(ms).toISOString();

// Ollama Cloud's cards for a key named user ("" when it has one key), as
// readOllamaPlan and readOllamaCredits make them
const plan = (now, user, spent) => ({ provider: "ollama-cloud", name: "Ollama Cloud", icon: "ollama", user, readAt: iso(now),
  windows: [{ name: "Month", amount: spent, limit: 100, unit: "USD", used: spent, span: 30 * D, resetsAt: iso(now + 10 * D) }] });
const credits = (now, user, left) => ({ provider: "ollama-cloud", name: "Ollama Cloud", icon: "ollama", user, readAt: iso(now),
  balance: "$" + left.toFixed(2), windows: [] });

function fixtures(now, users) {
  const other = { provider: "codex", name: "Codex", icon: "openai", plan: "Plus", user: "b@x.com", readAt: iso(now),
    windows: [{ name: "5 hours", used: 50, resetsAt: iso(now + 2 * H) }] };
  return [other, ...users.map((u) => plan(now, u, 27.5)), ...users.map((u) => credits(now, u, 25))];
}

function serve(lang, state) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd" };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (body) => route.fulfill({ json: body });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") {
      const snapshot = JSON.parse(JSON.stringify(state.quotas));
      if (state.readGate) { state.readStarted(); await state.readGate; }
      return json(snapshot);
    }
    if (url.pathname === "/api/usage/quotas/refresh") {
      assert.equal(route.request().method(), "POST");
      state.refreshes.push(url.search);
      // both of the account's cards read again, as refreshCards reads
      // PlanQuotas and KeyBalances side by side
      const user = url.searchParams.get("user") || "";
      for (const q of state.quotas) {
        if (q.provider !== "ollama-cloud" || (q.user || "") !== user) continue;
        q.readAt = iso(Date.now());
        if (q.windows.length) Object.assign(q.windows[0], { amount: 40, used: 40 });
        else q.balance = "$24.00";
      }
      return json(state.quotas);
    }
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 0, cost: 0, days: [], agents: [], models: [], keys: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// what the page holds of Ollama Cloud's cards: each a plan's or a balance's
const held = (page) => page.evaluate(() => quotas.filter((q) => q.provider === "ollama-cloud")
  .map((q) => (q.user || "") + ":" + (q.windows?.length ? "plan " + q.windows[0].used : "balance " + q.balance)).sort());

async function open(t, engine, lang, users) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  const state = { quotas: fixtures(Date.now(), users), refreshes: [] };
  await page.route("**/*", serve(lang, state));
  await page.goto("http://magpie.test/?view=usage");
  const card = page.locator('#subscriptionUsage > .subscription-card[data-provider="ollama-cloud"]');
  await card.first().waitFor();
  return { page, state, errors, card };
}

// an older whole-page read held on its way while the card is refreshed,
// then let through (keepRefreshedQuotas)
function holdRead(t, page, state) {
  let release, started;
  const on = new Promise((r) => { started = r; });
  state.readStarted = started;
  state.readGate = new Promise((r) => { release = r; });
  t.after(() => release());
  return { begin: async () => { await page.evaluate(() => { void loadQuotas(); }); await on; },
    end: async () => { state.readGate = null; release(); await page.evaluate(() => quotasLoading); } };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    for (const late of [false, true]) {
      test(`${engine} ${lang}: one key's plan and credits stay one card through its refresh${late ? ", an older read landing under it" : ""}`, async (t) => {
        const { page, state, errors, card } = await open(t, engine, lang, [""]);
        assert.equal(await card.count(), 1);
        assert.match(await card.textContent(), /\$25\.00/, "the credits are on the plan's card");
        const read = late && holdRead(t, page, state);
        if (read) await read.begin();
        await card.hover();
        await card.locator(".quota-refresh").first().click();
        await card.locator(".quota-refresh.busy").waitFor({ state: "detached" });
        await page.waitForFunction(() => quotas.some((q) => q.windows?.[0]?.used === 40));
        if (read) await read.end();
        assert.deepEqual(state.refreshes, ["?provider=ollama-cloud"]);
        assert.equal(await card.count(), 1, "the refresh drew the key twice");
        assert.deepEqual(await held(page), [":balance $24.00", ":plan 40"], "each card replaced by its own reading");
        assert.equal(await card.locator(".subscription-account").count(), 0, "a one-key card names no account");
        assert.match(await card.textContent(), /\$24\.00/, "the credits read again");
        assert.match(await page.locator('.subscription-card[data-provider="codex"] .quota-n').textContent(), /50%/, "the others as they were");
        assert.deepEqual(errors, []);
      });
    }

    for (const late of [false, true]) {
      test(`${engine} ${lang}: two keys stay two accounts when one is refreshed${late ? ", an older read landing under it" : ""}`, async (t) => {
        const { page, state, errors, card } = await open(t, engine, lang, ["work", "home"]);
        const accounts = card.locator(".subscription-account");
        assert.equal(await card.count(), 1);
        assert.deepEqual(await accounts.locator(".user").allTextContents(), ["work", "home"]);
        const read = late && holdRead(t, page, state);
        if (read) await read.begin();
        const work = card.locator('.quota-refresh[data-key="ollama-cloud\\a work"]').first();
        await work.locator("xpath=..").hover();
        await work.click();
        await page.waitForFunction(() => quotas.some((q) => q.windows?.[0]?.used === 40));
        if (read) await read.end();
        await page.waitForFunction(() => !document.querySelector(".quota-refresh.busy"));
        assert.deepEqual(state.refreshes, ["?provider=ollama-cloud&user=work"]);
        assert.equal(await card.count(), 1);
        assert.deepEqual(await accounts.locator(".user").allTextContents(), ["work", "home"], "the refresh drew an account twice");
        assert.deepEqual(await held(page), ["home:balance $25.00", "home:plan 27.5", "work:balance $24.00", "work:plan 40"]);
        assert.deepEqual(errors, []);
      });
    }
  }
}
