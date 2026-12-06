// Run with Node's test runner and Playwright on the module path; see README.md.
// A provider's accounts together add up their balances too (CryptoSarom on
// X: with several MiniMax Code accounts the credits read as one account's).
// "All N accounts" added the accounts' windows and none of their balances,
// what each has left, so two MiniMax Code accounts, one with a credits
// window and one with its balance alone, had no strip, the tray panel
// showed one account's card under its strip, and a routing group's row
// said the one account's credits. Now the strip has the balances added up,
// of one unit (credits, or money as the balances are written), kept when
// the panel cuts the strip to three, and a routing group's row says the
// sum. A balance a window of its card tells counts too, so the sum is every
// account's. Each account still says its own. English, Chinese (both),
// Japanese and German, in both engines; no backend, the API is faked here.
// SHOTS=<dir> keeps a screenshot of each place; MAGPIE_ASSETS selects
// older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const acct = (provider, name, user, plan, balance, windows) => ({ provider, name, kind: "subscription", icon: "minimax-color", plan, user, balance, readAt: iso(now), windows });
const mplan = (user, balance, five, week, used, limit) => acct("minimax-code-global", "MiniMax Code (Global)", user, "M Plan Build", balance, [
  { name: "5 hours", used: five, resetsAt: iso(now + 3 * 3600e3) },
  { name: "Weekly", used: week, resetsAt: iso(now + 4 * 24 * 3600e3) },
  { name: "Credits", amount: used, limit, used: (100 * used) / limit, unit: "credits", aside: true },
]);
const quotas = () => [
  // its credits window tells its balance (1,500 less 300): the window
  // stands for it on its card
  acct("minimax-code", "MiniMax Code", "a@example.com", "Free", "1,200 credits", [{ name: "Credits", amount: 300, limit: 1500, used: 20, unit: "credits" }]),
  // no credits batch live: its balance alone
  acct("minimax-code", "MiniMax Code", "b@example.com", "Free", "450.5 credits", []),
  mplan("c@example.com", "800 credits", 30, 10, 50, 500),
  mplan("d@example.com", "2,000 credits", 50, 20, 100, 1000),
  { provider: "acme", name: "Acme", kind: "subscription", icon: "generic", plan: "Pro", user: "e@example.com", balance: "$12.50", windows: [{ name: "Monthly", used: 40 }] },
  { provider: "acme", name: "Acme", kind: "subscription", icon: "generic", plan: "Pro", user: "f@example.com", balance: "$3.25", windows: [{ name: "Monthly", used: 20 }] },
];
const models = [{ id: "minimax-code/MiniMax-M2", name: "MiniMax M2", providerName: "MiniMax Code", provider: "minimax-code", icon: "minimax-color" }];
const groups = () => ({ models, pools: [], deciders: [], found: true, groups: [
  { id: "mm", name: "MM", members: ["minimax-code/MiniMax-M2"], ready: true, memberInfo: [{ id: "minimax-code/MiniMax-M2", ready: true, provider: "minimax-code", name: "MiniMax Code", icon: "minimax-color", model: "MiniMax-M2" }] },
] });

function serve(lang, tray) {
  const settings = { theme: "light", lang, tray, quotaLeft: false, currency: "usd" };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/usage/quotas") return json(quotas());
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: iso(Date.now()), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// the balances' word in each language, and money as it is written there
const words = {
  en: { all: "All 2 accounts", balance: "Balance", money: "$15.75" },
  zh: { all: "全部 2 个账号", balance: "余额", money: "$15.75" },
  "zh-TW": { all: "全部 2 個帳號", balance: "餘額", money: "$15.75" },
  ja: { all: "全 2 アカウント", balance: "残高", money: "$15.75" },
  de: { all: "Alle 2 Konten", balance: "Guthaben", money: "$15,75" },
};

// nothing in the strip cut short or past its box, nor the page sideways
const fits = (page, sel) => page.evaluate((sel) => {
  const bad = [];
  if (document.documentElement.scrollWidth > innerWidth) bad.push("page scrolls sideways");
  for (const box of document.querySelectorAll(sel)) {
    const b = box.getBoundingClientRect();
    if (box.scrollWidth > box.clientWidth + 0.5) bad.push("strip spills");
    for (const e of box.querySelectorAll("*")) {
      const r = e.getBoundingClientRect();
      if (!r.width) continue;
      if (r.left < b.left - 0.5 || r.right > b.right + 0.5) bad.push(`${e.className || e.tagName} past the strip`);
    }
  }
  return bad;
}, sel);

const shot = async (page, name) => {
  if (!process.env.SHOTS) return;
  await fs.mkdir(process.env.SHOTS, { recursive: true });
  await page.screenshot({ path: path.join(process.env.SHOTS, name + ".png") });
};

async function open(browser, lang, tray, url, width = 440, height = 900) {
  const context = await browser.newContext({ viewport: { width, height }, reducedMotion: "reduce", colorScheme: "light" });
  const page = await context.newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, tray));
  await page.addInitScript(() => { try { if (!sessionStorage.getItem("set")) { localStorage.clear(); localStorage.setItem("magpie.quotaRange", "off"); sessionStorage.setItem("set", "1"); } } catch {} });
  await page.goto(url);
  return { page, errors };
}

// the strip's items as [name, figure]
const items = (strip) => strip.locator(".quota-all-w").evaluateAll((ws) => ws.map((w) => [w.querySelector(".quota-all-name").textContent, w.querySelector(".quota-all-n").textContent]));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    const w = words[lang];
    test(`${engine} ${lang}: a provider's accounts' balances added up on the Usage page, the panel and a routing group`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());

      // the Usage page
      const { page, errors } = await open(browser, lang, "window", "http://magpie.test/?view=usage");
      const card = (p) => `#subscriptionUsage > [data-key="${p}"]`;
      await page.waitForSelector(`${card("minimax-code")} .quota-all`);
      // one account with a credits window, one with its balance alone: their
      // balances added up, 1,200 and 450.5, not one of them
      const mm = page.locator(`${card("minimax-code")} .quota-all`);
      assert.equal(await mm.locator(".quota-all-head").textContent(), w.all);
      const mmItems = await items(mm);
      assert.equal(mmItems.length, 1, JSON.stringify(mmItems));
      assert.equal(mmItems[0][0], w.balance);
      assert.ok(mmItems[0][1].includes("1,650.5"), mmItems[0][1]);
      if (lang === "en") assert.equal(mmItems[0][1], "1,650.5 credits left");
      assert.match(await mm.locator(".quota-all-w").getAttribute("title"), /2/);
      // each account still says its own, and none is named in the strip
      assert.ok((await page.locator(card("minimax-code")).textContent()).includes("450.5"));
      assert.ok(!(await mm.textContent()).includes("@example.com"));
      // an M Plan's windows and its balances
      const gl = page.locator(`${card("minimax-code-global")} .quota-all`);
      const glItems = await items(gl);
      assert.equal(glItems.length, 4, JSON.stringify(glItems));
      assert.equal(glItems[3][0], w.balance);
      assert.ok(glItems[3][1].includes("2,800"), glItems[3][1]);
      assert.ok(glItems[2][1].includes("150 / 1,500"), glItems[2][1]);
      // money, as the balances are written
      const acme = await items(page.locator(`${card("acme")} .quota-all`));
      assert.equal(acme.length, 2, JSON.stringify(acme));
      assert.ok(acme[1][1].includes(w.money), acme[1][1]);
      assert.deepEqual(await fits(page, ".quota-all"), []);
      await shot(page, `usage-${engine}-${lang}`);

      // a routing group's row: both accounts' credits, not the one with a window
      await page.goto("http://magpie.test/?view=groups");
      const line = page.locator('.rt-groups > .rt-group[data-id="mm"] .rt-gquota');
      await line.waitFor();
      const fig = await line.locator(".fig").textContent();
      assert.ok(fig.includes("1,650.5") && !fig.includes("1,200"), fig);
      if (lang === "en") assert.equal(fig, "1,650.5 credits left");
      assert.match(await line.getAttribute("title"), /2 /);
      await shot(page, `routing-${engine}-${lang}`);
      assert.deepEqual(errors, []);

      // the tray panel: its strip cut to three keeps the balances added up
      const panel = await open(browser, lang, "panel", "http://magpie.test/?mode=panel", 360, 760);
      await panel.page.locator('#ptabs [data-ptab="usage"]').click();
      const pq = panel.page.locator('#panelQuota .pq-group[data-provider="minimax-code-global"] .pq-all');
      await pq.waitFor();
      const pqItems = await items(pq);
      assert.equal(pqItems.length, 3, JSON.stringify(pqItems));
      assert.equal(pqItems[2][0], w.balance);
      assert.ok(pqItems[2][1].includes("2,800"), pqItems[2][1]);
      assert.deepEqual(await fits(panel.page, ".pq-all"), []);
      await shot(panel.page, `panel-${engine}-${lang}`);
      assert.deepEqual(panel.errors, []);
    });
  }
}
