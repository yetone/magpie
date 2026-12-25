// Run with Node's test runner and Playwright on the module path; see README.md.
// Yi_timeL on X found the allowance cards cluttered: each window's reset
// line carried its Pace number and the whole-window estimate with its API
// price. Settings › Usage › Advanced › Allowance card details picks which of
// those the cards show (settings.CardHide), and the card's row of resets
// (Yi_timeL again, card-resets-hide.test.cjs) and its Use credits line
// (card-credits-hide.test.cjs); the reset time always stays.
// Unset, every card is as it was. Each part left off goes from the Usage
// page's cards, and a save of the pick redraws them; the row sits under
// Advanced, which is closed unless a part is off, and its pick is the app's
// menu, saved when it closes. In every language, at 1100 and 390px, in
// Chromium and WebKit. No backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openPart, reach } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const at = (h) => new Date(Date.now() + h * 3600e3).toISOString();
const holds = (tokens, cost, used) => ({ tokens, cost, priced: true, used, since: at(-2.5), routed: { calls: 41, tokens: Math.round(tokens * used / 100), cacheRead: 0, cost: cost * used / 100 } });
// half of each window gone by: 70% used is a Pace of +20
const quotas = () => [
  { provider: "codex", name: "Codex", icon: "codex-color", plan: "pro", user: "yi@example.com", windows: [
    { name: "5 hours", used: 70, startsAt: at(-2.5), resetsAt: at(2.5), holds: holds(12345678, 85.4321, 70) },
    { name: "7 days", used: 20, startsAt: at(-84), resetsAt: at(84), holdsWhy: "low" },
  ] },
];

function settingsPayload(over) {
  return {
    theme: "light", tray: "panel", quotaLeft: false, currency: "usd",
    dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
    codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "", workbuddyCheckin: false, noStats: false,
    trayUsage: "", trayUsages: [], trayUsageEvery: 3, vision: "", imageGen: "",
    version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3999",
    proxyNow: "none", proxySource: "none", login: false,
    visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
    ...over,
  };
}

function serve(lang, posts, over) {
  let cur = settingsPayload({ lang, ...over });
  return async (r) => {
    const req = r.request(), url = new URL(req.url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", quotaLeft: false, cardHide: cur.cardHide }, fx: cur.fx });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") {
        const body = req.postDataJSON();
        posts.push(body);
        cur = { ...cur, ...body };
      }
      return json(cur);
    }
    if (url.pathname === "/api/gateway/trace") return url.searchParams.get("wait") ? new Promise(() => {}) : json({ mine: true, now: new Date().toISOString(), seq: 0, totals: {}, routes: [] });
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/usage/quotas") return json(quotas());
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

const want = {
  en: { row: "Allowance card details", all: "All", only: "Reset time only", head: "Shown on the cards", parts: ["Pace number", "Whole-window estimate", "Whole-window API price", "Resets", "Use credits"], pace: "Pace", whole: "Whole ≈", none: "Whole: not enough data" },
  zh: { row: "额度卡片内容", all: "全部", only: "仅重置时间", head: "卡片上显示", parts: ["配速", "整窗估算", "整窗 API 价", "重置卡", "使用积分"], pace: "配速", whole: "整窗 ≈", none: "整窗：数据不足" },
  "zh-TW": { row: "額度卡片內容", all: "全部", only: "僅重置時間", head: "卡片上顯示", parts: ["配速", "整窗估算", "整窗 API 價", "重置卡", "使用積分"], pace: "配速", whole: "整窗 ≈", none: "整窗：資料不足" },
  ja: { row: "利用枠カードの内容", all: "すべて", only: "リセット時刻のみ", head: "カードに表示", parts: ["ペース", "枠全体の見積もり", "枠全体の API 料金", "リセット", "クレジットを使用"], pace: "ペース", whole: "枠全体 ≈", none: "枠全体：データ不足" },
  de: { row: "Inhalt der Kontingentkarten", all: "Alle", only: "Nur die Rücksetzzeit", head: "Auf den Karten angezeigt", parts: ["Tempo", "Gesamtschätzung", "API-Preis der Gesamtschätzung", "Resets", "Credits nutzen"], pace: "Tempo", whole: "Gesamt ≈", none: "Gesamt: zu wenig Daten" },
};

async function open(browser, lang, width, over = {}, posts = [], view = "usage") {
  const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
  await context.addInitScript(() => Object.defineProperty(Navigator.prototype, "platform", { get: () => "MacIntel" }));
  const page = await context.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, posts, over));
  await page.goto("http://magpie.test/?view=" + view);
  return { context, page, errors };
}

// what the card's two reset lines say, and whether each line fits its card
const lines = (page) => page.evaluate(() => [...document.querySelectorAll("#subscriptionUsage .subscription-card .quota")].map((q) => {
  const r = q.querySelector(".quota-reset");
  if (!r) return null;
  const card = q.getBoundingClientRect(), b = r.getBoundingClientRect();
  return {
    text: r.textContent, pace: !!r.querySelector(".quota-pace"), whole: !!r.querySelector(".quota-holds"), why: !!r.querySelector(".quota-holds-why"),
    fits: b.right <= card.right + 1 && b.left >= card.left - 1,
  };
}).filter(Boolean));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the allowance cards leave off what Settings' card details take away, and keep the reset time", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(want)) {
      const w = want[lang];
      for (const width of [1100, 390]) {
        for (const hide of [undefined, ["pace"], ["whole"], ["cost"], ["pace", "whole", "cost"]]) {
          const where = `${lang} ${width}px hiding ${JSON.stringify(hide)}`;
          const { context, page, errors } = await open(browser, lang, width, hide ? { cardHide: hide } : {});
          await page.locator(".subscription-card").first().waitFor();
          await page.locator(".quota-reset").nth(1).waitFor();
          // the drawing settles once the settings are in
          await page.waitForTimeout(300);
          const [five, week] = await lines(page);
          const off = (p) => (hide || []).includes(p);
          assert.ok(five && week, `${where}: both windows keep their reset line`);
          assert.equal(five.pace, !off("pace"), `${where}: the 5 hours' Pace`);
          assert.equal(five.text.includes(w.pace), !off("pace"), `${where}: ${five.text}`);
          assert.equal(five.whole, !off("whole"), `${where}: the 5 hours' whole-window estimate`);
          assert.equal(five.text.includes(w.whole), !off("whole"), `${where}: ${five.text}`);
          assert.equal(/\$85/.test(five.text), !off("whole") && !off("cost"), `${where}: its API price: ${five.text}`);
          assert.equal(week.why, !off("whole"), `${where}: the 7 days' "not enough data"`);
          assert.equal(week.text.includes(w.none), !off("whole"), `${where}: ${week.text}`);
          for (const l of [five, week]) {
            assert.doesNotMatch(l.text, /·\s*$/u, `${where}: a line ends on its separator: ${l.text}`);
            assert.ok(l.fits, `${where}: "${l.text}" is past its card`);
          }
          assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth + 1), false, `${where}: the page scrolls sideways`);
          assert.deepEqual(errors, [], where);
          await context.close();
        }
      }
    }
  });

  test(engine + ": Settings › Usage › Advanced › Allowance card details", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(want)) {
      const w = want[lang];
      for (const width of [1100, 390]) {
        const where = `${lang} ${width}px`;
        const posts = [];
        const { context, page, errors } = await open(browser, lang, width, {}, posts, "settings");
        await openPart(page, "usage");
        const row = page.locator("#cardDetailsRow");
        await row.waitFor({ state: "attached" });
        await page.locator("#cardDetailsPick button").waitFor({ state: "attached" });
        assert.equal(await page.locator("#usageMore").evaluate((d) => d.open), false, `${where}: Advanced is closed while every part shows`);
        assert.equal(await row.evaluate((r) => !!r.closest("#usageMore")), true, `${where}: the row is under Advanced`);
        await page.locator("#usageMore > summary").click();
        await row.waitFor();
        assert.equal((await row.locator(".name").textContent()).trim(), w.row, where);
        assert.equal(await row.locator(".sub").count(), 0, `${where}: no line under its name`);
        const pick = page.locator("#cardDetailsPick button");
        assert.equal((await pick.textContent()).trim(), w.all, where);
        assert.equal(await row.evaluate((r) => r.scrollWidth <= r.clientWidth + 1 && r.getBoundingClientRect().right <= innerWidth), true, `${where}: the row is cut`);
        assert.equal(await page.locator("#cardDetailsRow select").count(), 0, `${where}: the app's menu, not a native select`);

        // the menu: its heading, a ticked item per part; Pace off, closed:
        // saved. Advanced is the page's foot, wheeled to as a reader does
        await reach(page, pick);
        await pick.click();
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        assert.equal((await menu.locator(".pm-head").textContent()).trim(), w.head, where);
        const items = menu.locator(".pm-item");
        assert.deepEqual((await items.locator(".pm-name").allTextContents()).map((s) => s.trim()), w.parts, where);
        assert.deepEqual(await items.evaluateAll((bs) => bs.map((b) => b.getAttribute("aria-checked"))), ["true", "true", "true", "true", "true"], `${where}: every part is shown unless taken off`);
        assert.equal(await menu.evaluate((m) => { const b = m.getBoundingClientRect(); return b.left >= 0 && b.right <= innerWidth; }), true, `${where}: the menu is past the window`);
        await items.nth(0).click();
        assert.equal(posts.length, 0, `${where}: nothing is saved while the menu is open`);
        await page.keyboard.press("Escape");
        for (let i = 0; i < 50 && !posts.length; i++) await page.waitForTimeout(50);
        assert.deepEqual(posts.at(-1)?.cardHide, ["pace"], `${where}: Pace off posts cardHide`);
        await page.waitForFunction((s) => document.querySelector("#cardDetailsPick button")?.textContent.trim() === s, w.parts.slice(1).join(" · "));
        // four parts named: the pick ends in … rather than running past the row
        assert.equal(await row.evaluate((r) => r.scrollWidth <= r.clientWidth + 1 && r.closest(".list").scrollWidth <= r.closest(".list").clientWidth + 1), true, `${where}: four parts run past the row`);
        assert.equal(await pick.getAttribute("title"), w.parts.slice(1).join(" · "), `${where}: the whole list in its title`);

        // every part off: the reset time alone
        await page.locator("#cardDetailsPick button").click();
        await menu.waitFor();
        await items.nth(1).click();
        await items.nth(2).click();
        await items.nth(3).click();
        await items.nth(4).click();
        await page.keyboard.press("Escape");
        for (let i = 0; i < 50 && posts.length < 2; i++) await page.waitForTimeout(50);
        assert.deepEqual(posts.at(-1).cardHide, ["pace", "whole", "cost", "resets", "credits"], where);
        await page.waitForFunction((s) => document.querySelector("#cardDetailsPick button")?.textContent.trim() === s, w.only);

        // another setting saved keeps it
        const sent = posts.length;
        await page.locator("#currencySegs .opt").nth(1).evaluate((b) => b.click());
        for (let i = 0; i < 50 && posts.length === sent; i++) await page.waitForTimeout(50);
        assert.equal(posts.at(-1).currency, "cny");
        assert.deepEqual(posts.at(-1).cardHide, ["pace", "whole", "cost", "resets", "credits"], `${where}: a save of another setting keeps it`);
        assert.deepEqual(errors, [], where);
        await context.close();

        // opened again with a part off: Advanced is open, the pick says what shows
        const again = await open(browser, lang, width, { cardHide: ["whole"] }, [], "settings");
        await openPart(again.page, "usage");
        await again.page.waitForFunction(() => document.querySelector("#usageMore")?.open);
        await again.page.locator("#cardDetailsPick button").waitFor();
        assert.equal((await again.page.locator("#cardDetailsPick button").textContent()).trim(), w.parts.filter((_, i) => i !== 1).join(" · "), where);
        assert.deepEqual(again.errors, [], where);
        await again.context.close();
      }
    }
  });

  test(engine + ": a save of the pick redraws the cards", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const { context, page, errors } = await open(browser, "en", 1100);
    await page.locator(".quota-pace").first().waitFor();
    // a save as the Settings page makes one, with its settings read
    await page.evaluate(async () => { prefs = prefs || await api("settings"); await savePrefs({ ...prefsKeep(prefs), cardHide: ["pace", "whole"] }); });
    await page.waitForFunction(() => !document.querySelector(".quota-pace") && !document.querySelector(".quota-holds") && document.querySelectorAll(".quota-reset").length >= 2);
    await page.evaluate(async () => { prefs = prefs || await api("settings"); await savePrefs({ ...prefsKeep(prefs), cardHide: [] }); });
    await page.locator(".quota-pace").first().waitFor();
    await page.locator(".quota-holds").first().waitFor();
    assert.deepEqual(errors, [], "en");
    await context.close();
  });
}
