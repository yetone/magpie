// Run with Node's test runner and Playwright on the module path; see README.md.
// FrankYa25198244 on X: a card showed a balance and its curve (余额,
// 余额走势) beside a monthly quota group and its curve (月度额度组,
// 额度走势), and the balance was the group's left, the same money told
// twice. A balance one of the card's windows has left (a group's limit
// less its amount, Copilot's premium requests) is no longer drawn apart:
// the windows keep their rows, resets and curves. One that is other money
// keeps its row and curve, as does one beside windows of other money in
// the same currency (tmr11235 on X: Vercel's AI Gateway credits beside its
// Token Pass, apart). The Usage page's Overview and the tray panel
// alike, Chromium and WebKit, in every language, wide and at a phone's
// width; no backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const H = 3600e3;
const iso = (ms) => new Date(ms).toISOString();

function fixtures() {
  const now = Date.now(), month = now + 9 * 24 * H;
  const trend = (from) => ({ points: [48, 24, 0].map((h, i) => ({ at: iso(now - h * H), amount: from - i * 2 })) });
  const group = { name: "Month", used: 12.5, amount: 12.5, limit: 100, unit: "USD", group: true, resetsAt: iso(month) };
  const quotas = [
    // the reporter's: the balance is Month's $87.50 left
    { provider: "relay", name: "Relay", icon: "generic", readAt: iso(now), balance: "$87.50", balanceTrend: trend(91.5), windows: [group] },
    // a plugin's: Copilot's balance is its premium requests' left
    { provider: "copilot", name: "Copilot", icon: "generic", readAt: iso(now), balance: "1,200", balanceTrend: trend(1204),
      windows: [{ name: "Premium requests", used: 20, amount: 300, limit: 1500, resetsAt: iso(month) }] },
    // other money beside the same group: kept
    { provider: "wallet", name: "Wallet", icon: "generic", readAt: iso(now), balance: "$20.00", balanceTrend: trend(24), windows: [group] },
    // OpenRouter's $0.00 beside its free models' 50 of 50 requests a day
    // (#4599): requests left are never money, so the balance is kept
    { provider: "openrouter", name: "OpenRouter", icon: "generic", readAt: iso(now), balance: "$0.00",
      windows: [{ name: "Free models", used: 100, amount: 50, limit: 50, unit: "requests", aside: true, period: 86400, resetsAt: iso(now + 5 * H) }] },
    // Vercel's AI Gateway credits are $4.00, what its Token Pass 5 hours
    // not started allows: the pass's money is apart, so the balance stays.
    // Its month is spent of its grant, a bar as the 5 hours are
    // (justacati on X), $7.66 of five windows' $4.00
    { provider: "vercel", name: "Vercel AI Gateway", icon: "generic", readAt: iso(now), balance: "$4.00",
      windows: [{ name: "Token Pass · 5 hours", used: 0, amount: 0, limit: 4, unit: "USD", aside: true, apart: true },
        { name: "Token Pass · Month", used: 38.3, amount: 7.66, limit: 20, unit: "USD", aside: true, apart: true, resetsAt: iso(month) }] },
  ];
  const points = [];
  for (let h = 30; h >= 0; h -= 3) points.push({ at: iso(now - h * H), left: 80 + h / 3, start: iso(now - 21 * 24 * H), resetsAt: iso(month) });
  const history = [{ provider: "relay", user: "", lines: [{ name: "Month", points }] }];
  return { quotas, history };
}

function server(lang, data) {
  const settings = { lang, theme: "light", tray: "panel", quotaLeft: false, currency: "usd" };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (body) => route.fulfill({ json: body });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], clients: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/usage/quotas") return json(data.quotas);
    if (url.pathname === "/api/usage/quotas/history/holds") return json([]);
    if (url.pathname === "/api/usage/quotas/history") return json(data.history);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], models: [], gateway: { running: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const say = (page, lang, s) => page.evaluate(([l, s]) => (l === "en" ? s : I18N[l][s]), [lang, s]);
const BALANCE = ":scope .quota-balance:not(.quota-spend)";

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a balance a window tells as its left is told once", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
      for (const width of [980, 420]) {
        await t.test(`${lang} ${width}px Overview`, async () => {
          const errors = [];
          const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          t.after(() => ctx.close());
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, fixtures()));
          await page.goto("http://magpie.test/?view=usage");
          const card = (id) => page.locator(`#subscriptionUsage > .subscription-card[data-provider="${id}"]`);
          // the first load of the whole app, on a busy machine
          await card("wallet").waitFor({ timeout: 20000 });
          await card("relay").locator(".quota-curve:not(.balance-curve)").waitFor();
          const balance = await say(page, lang, "Balance");
          assert.ok(balance, `${lang} has "Balance"`);
          for (const id of ["relay", "copilot"]) {
            const c = card(id);
            assert.equal(await c.locator(BALANCE).count(), 0, `${id}: no balance row`);
            assert.equal(await c.locator(".balance-curve").count(), 0, `${id}: no balance curve`);
            assert.equal(await c.locator(".quota").count(), 1, `${id}: its window kept`);
            assert.equal(await c.locator(".quota-reset").count(), 1, `${id}: its reset kept`);
          }
          // the group's own curve stays
          assert.equal(await card("relay").locator(".quota-curve:not(.balance-curve)").count(), 1);
          // other money keeps its row, its amount and its curve
          const kept = card("wallet").locator(BALANCE);
          assert.equal(await kept.count(), 1);
          assert.equal((await kept.locator("span").first().textContent()).trim(), balance);
          assert.equal((await kept.locator("b").textContent()).trim(), "$20.00");
          assert.equal(await card("wallet").locator(".balance-curve").count(), 1);
          const or = card("openrouter");
          assert.equal(await or.locator(BALANCE).count(), 1, "openrouter: its balance kept beside its requests");
          assert.equal((await or.locator(BALANCE + " b").textContent()).trim(), "$0.00");
          assert.equal(await or.locator(".quota").count(), 1, "openrouter: its free models' window shown");
          const vc = card("vercel");
          assert.equal(await vc.locator(BALANCE).count(), 1, "vercel: its AI Gateway credits kept beside its Token Pass");
          assert.equal((await vc.locator(BALANCE + " b").textContent()).trim(), "$4.00");
          assert.equal(await vc.locator(".quota").count(), 2, "vercel: its Token Pass 5 hours and month");
          const vtext = await vc.textContent();
          for (const name of ["Token Pass · 5 hours", "Token Pass · Month"]) {
            const said = await say(page, lang, name);
            assert.ok(said, `${lang} has "${name}"`);
            assert.ok(vtext.includes(said), `vercel: "${said}" in ${vtext}`);
          }
          assert.ok(await vc.locator(".quota-reset").count() >= 1, "vercel: the month says when it starts again");
          // the month is a bar of its share used, as the 5 hours are,
          // with its reset under it
          const monthSaid = await say(page, lang, "Token Pass · Month");
          const vmonth = vc.locator(".quota").filter({ has: page.locator(".quota-name", { hasText: monthSaid }) });
          assert.equal(await vmonth.count(), 1, "vercel: one month row");
          assert.equal(await vmonth.locator(".quota-track").count(), 1, "vercel: the month has a bar");
          assert.equal(await vmonth.locator(".quota-track > i").evaluate((e) => e.style.width), "38%", "vercel: the month's bar at its share used");
          assert.ok(/38\.3%/.test(await vmonth.locator(".quota-n").textContent()), "vercel: the month says its share");
          assert.equal(await vmonth.locator(".quota-reset").count(), 1, "vercel: the month's reset");
          assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), "nothing past the page's width");
          // the rule itself, as the Agents page's account line asks it, and
          // as the TUI's (provider.BalanceRepeated) has it
          const rule = await page.evaluate(() => {
            const month = { name: "Month", amount: 12.5, limit: 100, unit: "USD", group: true };
            const on = (balance, windows = [month], more = {}) => balanceRepeated({ balance, windows, ...more });
            return {
              left: on("$87.50"), decimals: on("$87.5"), count: on("1,200", [{ name: "Premium", amount: 300, limit: 1500 }]),
              wallet: on("300", [{ name: "Credits", balance: 300 }]), other: on("$20.00"), currency: on("¥87.50"),
              past: on("$87.52"), scaled: on("87.5K credits"), parts: on("$87.50", [month], { balanceParts: [{ text: "$87.50" }, { text: "¥3.00" }] }),
              percent: on("$60.00", [{ name: "5 hours", used: 40 }]), failed: on("$87.50", [month], { error: "401" }), none: on("$87.50", []),
              requests: on("$0.00", [{ name: "Free models", amount: 50, limit: 50, unit: "requests" }]),
              apart: on("$4.00", [{ name: "Token Pass · 5 hours", amount: 0, limit: 4, unit: "USD", apart: true }]),
              apartWallet: on("$0.00", [{ name: "Token Pass · Month", balance: 0, unit: "USD", apart: true }]),
              apartMonth: on("$12.34", [{ name: "Token Pass · Month", amount: 7.66, limit: 20, unit: "USD", apart: true }]),
            };
          });
          assert.deepEqual(rule, { left: true, decimals: true, count: true, wallet: true, other: false, currency: false,
            past: false, scaled: false, parts: false, percent: false, failed: false, none: false, requests: false,
            apart: false, apartWallet: false, apartMonth: false });
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.locator("#subscriptionUsage").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-balance-repeated.png`) });
          }
          assert.deepEqual(errors, []);
        });
      }
      await t.test(`${lang} tray panel`, async () => {
        const errors = [];
        const ctx = await browser.newContext({ viewport: { width: 420, height: 700 }, reducedMotion: "reduce" });
        t.after(() => ctx.close());
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, fixtures()));
        await page.goto("http://magpie.test/?mode=panel");
        await page.waitForFunction(() => typeof setPanelTab === "function");
        await page.evaluate(() => setPanelTab("usage"));
        const card = (id) => page.locator(`#panelQuota .pq-card[data-card="${id}"]`);
        await card("wallet").waitFor({ timeout: 20000 });
        const balance = await say(page, lang, "Balance");
        for (const id of ["relay", "copilot"]) {
          assert.equal(await card(id).locator(BALANCE).count(), 0, `${id}: no balance row`);
          assert.ok(!(await card(id).getAttribute("title")).includes(balance + " "), `${id}: no balance in its tooltip`);
          assert.equal(await card(id).locator(".pq-ring").count(), 1, `${id}: its window's ring kept`);
        }
        assert.equal(await card("wallet").locator(BALANCE).count(), 1);
        assert.equal((await card("wallet").locator(BALANCE + " b").textContent()).trim(), "$20.00");
        assert.ok((await card("wallet").getAttribute("title")).includes(balance + " $20.00"));
        // at $0.00 with its free models used up it is behind the foot's
        // button: opened, its balance is kept beside its requests
        await page.locator("#panelQuota .pq-zero").click();
        await card("openrouter").waitFor();
        assert.equal(await card("openrouter").locator(BALANCE).count(), 1, "openrouter: its balance kept beside its requests");
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.locator("#panelQuota").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-panel-balance-repeated.png`) });
        }
        assert.deepEqual(errors, []);
      });
    }
  });
}
