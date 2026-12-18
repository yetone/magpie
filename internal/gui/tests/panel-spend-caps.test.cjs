// Run with Node's test runner and Playwright on the module path; see README.md.
// Goodwu on Discord: a key's spend cap and a provider's budget were shown on
// the Providers page only. The tray panel's Allowances tab now shows each
// one set, after the subscriptions, as a balance is shown: under "Budget"
// and "Spend cap", the provider (and the key) by its logo, what was spent
// of how much in the cap's own currency, a meter, its period and when it
// renews; one at its cap says so in the nearly-out colour. With caps and
// no subscription the tab is still there. Settings › Allowances in the menu
// bar lists them to tick, saved as their "spend:" ids. Every language, in
// Chromium and WebKit, at a narrow panel; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openPart } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

const subs = [{ provider: "codex", name: "Codex", icon: "codex-color", user: "x@y.z", plan: "Plus", windows: [{ name: "5-hour", used: 8 }] }];
const inHours = (h) => new Date(Date.now() + h * 3600e3).toISOString();
const caps = () => [
  { id: "spend:ds|budget|day", provider: "ds", name: "DeepSeek", icon: "deepseek-color", usd: 5, period: "day", spent: 2, reset: inHours(5) },
  { id: "spend:ds|budget|week", provider: "ds", name: "DeepSeek", icon: "deepseek-color", usd: 5, period: "week", spent: 6, reset: inHours(50), held: true },
  { id: "spend:ds|key|k1", provider: "ds", name: "DeepSeek", icon: "deepseek-color", key: "main", usd: 10, cny: 70, rate: 7, period: "month", spent: 2, reset: inHours(300) },
];

function server(lang, { quotas, posts = [] }) {
  let cur = {
    theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd",
    trayUsage: "", trayUsages: [], trayUsageEvery: 3, version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
  };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: cur });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") {
        const body = req.postDataJSON();
        posts.push(body);
        cur = { ...cur, ...body };
      }
      return json(cur);
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/usage/spendcaps") return json(caps());
    if (url.pathname === "/api/usage") return json({ days: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function panel(browser, lang, quotas, width, errors) {
  const context = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
  await context.addInitScript(() => { try { localStorage.setItem("magpie.panelTab", "usage"); } catch {} });
  const page = await context.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", server(lang, { quotas }));
  await page.goto("http://magpie.test/?mode=panel");
  await page.locator('#panelQuota .pq-card.bal[data-card="spend:ds|key|k1"]').waitFor();
  return page;
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    test(`${engine} ${lang}: the panel's Allowances tab shows the spend caps and budgets set`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const errors = [];
      for (const width of [300, 380]) {
        const page = await panel(browser, lang, subs, width, errors);
        const got = await page.evaluate(() => {
          const box = $("#panelQuota");
          const card = (id) => {
            const c = box.querySelector(`.pq-card.bal[data-card="${id}"]`);
            const r = c.getBoundingClientRect(), b = box.getBoundingClientRect();
            return {
              who: c.querySelector(".pq-bn").textContent, logo: !!c.querySelector(".pq-bn .ic, .pq-bn svg, .pq-bn img"),
              spent: c.querySelector(".pq-lead b").textContent, of: c.querySelector(".pq-lead span").textContent,
              period: c.querySelector(".pq-bp span").textContent, renews: c.querySelector(".pq-bp b").textContent,
              soon: c.querySelector(".pq-bp").classList.contains("soon"), fill: c.querySelector(".quota-track i").style.width,
              title: c.title, inside: r.left >= b.left - 0.5 && r.right <= b.right + 0.5, fits: c.scrollWidth <= c.clientWidth + 1,
            };
          };
          const reset = (id) => resetInText(new Date(spendCaps.find((c) => c.id === id).reset));
          return {
            heads: [...box.querySelectorAll(".pq-spend .pq-gn")].map((e) => e.textContent),
            order: [...box.querySelectorAll(":scope > .pq-group")].map((g) => g.classList.contains("pq-spend") ? "spend" : g.dataset.provider),
            day: card("spend:ds|budget|day"), week: card("spend:ds|budget|week"), key: card("spend:ds|key|k1"),
            resets: { day: reset("spend:ds|budget|day"), key: reset("spend:ds|key|k1") },
            words: { Budget: t("Budget"), "Spend cap": t("Spend cap"), Today: t("Today"), "This week": t("This week"), "This month": t("This month"),
              line: t("{spent} of {cap} today · {left} left", { spent: "$2.00", cap: "$5.00", left: "$3.00" }) },
          };
        });
        const w = got.words;
        if (lang !== "en") for (const k of ["Spend cap", "Today", "This month"]) assert.notEqual(w[k], k, `${lang} has its own word for ${k}`);
        assert.deepEqual(got.heads, [w.Budget, w["Spend cap"]]);
        assert.deepEqual(got.order, ["codex", "spend", "spend"], "after the subscriptions");
        assert.deepEqual([got.day.who, got.day.spent, got.day.of, got.day.period, got.day.renews, got.day.soon, got.day.fill],
          ["DeepSeek", "$2.00", "/ $5.00", w.Today, got.resets.day, false, "40%"]);
        assert.ok(got.day.logo, "the provider's logo");
        assert.ok(got.day.title.includes(w.line), got.day.title);
        assert.deepEqual([got.week.spent, got.week.of, got.week.period, got.week.soon, got.week.fill], ["$6.00", "/ $5.00", w["This week"], true, "100%"]);
        // a cap typed in yuan says its spend in yuan
        assert.deepEqual([got.key.who, got.key.spent, got.key.of, got.key.period, got.key.renews, got.key.fill],
          ["DeepSeek · main", "¥14.00", "/ ¥70.00", w["This month"], got.resets.key, "20%"]);
        for (const k of ["day", "week", "key"]) assert.ok(got[k].inside && got[k].fits, `${k} fits the panel at ${width}px`);
        await page.context().close();
      }
      // caps and no subscription: the tab is still there, with them
      const page = await panel(browser, lang, [], 380, errors);
      assert.equal(await page.locator('#ptabs [data-ptab="usage"]').isHidden(), false);
      assert.equal(await page.locator("#panelQuota .pq-card.bal").count(), 3);
      assert.deepEqual(errors, []);
    });
  }

  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: Settings lists the spend caps and budgets for the menu bar`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 900, height: 700 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], posts = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, { quotas: subs, posts }));
      await page.goto("http://magpie.test/?view=usage");
      await page.locator("#prefs").click();
      await openPart(page, "usage");
      const pill = page.locator("#trayUsagePick button");
      await pill.waitFor();
      await pill.scrollIntoViewIfNeeded();
      await pill.click();
      const items = page.locator(".proto-menu .pm-item");
      await items.first().waitFor();
      const rows = await items.evaluateAll((bs) => bs.map((b) => [b.querySelector(".pm-name").textContent.trim(), b.querySelector(".pm-note").textContent.trim()]));
      const w = await page.evaluate(() => ({ budget: t("Budget"), cap: t("Spend cap") }));
      // after the subscription, before magpie's two totals
      assert.equal(rows.length, 1 + 1 + 3 + 2, JSON.stringify(rows));
      assert.equal(rows[1][0], "Codex");
      assert.deepEqual(rows.slice(2, 5).map((r) => [r[0], r[1].split(" · ")[0]]), [["DeepSeek", w.budget], ["DeepSeek", w.budget], ["DeepSeek · main", w.cap]]);
      assert.ok(rows[4][1].includes("¥14.00") && rows[4][1].includes("¥70.00"), rows[4][1]);
      await items.nth(2).click();
      await page.keyboard.press("Escape");
      await page.waitForFunction(() => document.querySelector("#trayUsagePick button").textContent.trim() === "DeepSeek");
      assert.deepEqual(posts.at(-1).trayUsages, ["spend:ds|budget|day"]);
      assert.deepEqual(errors, []);
    });
  }
}
