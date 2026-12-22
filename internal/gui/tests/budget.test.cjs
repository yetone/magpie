// Run with Node's test runner and Playwright on the module path; see README.md.
// A provider's budgets (#1410): how much a provider of API keys may spend a
// day, a week and a month, every key and model of it together. A row in
// the Providers list with a budget shows what it spent of the one nearest
// spent, red once one is spent; a row with none shows nothing. The
// editor's Advanced has a Budget row: a pill a budget, with what it spent
// and what is left, or when one spent is back; Add opens the app's menu
// (no native select) of the periods with none, and an amount typed in
// place is posted to provider/budget, one that isn't an amount refused
// with nothing posted; a pill's Remove posts none. Its hint says the
// figures are a local estimate. A budget of tokens (vkbr8958's mail) is
// added from the same menu ("Tokens per day…"), a count typed as 100m,
// posted with tokens: true, its pill "0 of 100M tokens today · 100M left"
// beside the day's money one, its menu turning cache reads on; a count
// that isn't one is refused with nothing posted. Nothing scrolls sideways
// at a phone's width. In every language.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { expectStatus } = require("./reader.cjs");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const back = new Date(Date.now() + 3 * 864e5).toISOString();
const provider = (id, name, budgets) => ({
  id, name, icon: "generic", chat: `https://${id}.example.com/v1`, responses: "", anthropic: "", catalog: "",
  models: [{ id: "chat", name: "Chat", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, keyList: [{ id: "k1", name: "Main", masked: "sk-…one", on: true }],
  balanceToken: { takes: false, set: false }, proxy: "", ...(budgets ? { budgets } : {}),
});

function serve(lang, posts) {
  const ds = provider("ds", "DeepSeek", [
    { usd: 5, period: "day", spent: 1.25, reset: back },
    { usd: 20, period: "month", spent: 22, held: true, reset: back },
  ]);
  const providers = { providers: [ds, provider("plain", "Plain")], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/lanes") return json({});
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/provider/") && route.request().method() === "POST") {
      const action = url.pathname.slice("/api/provider/".length), body = route.request().postDataJSON();
      posts.push({ action, body });
      if (action === "budget") {
        // a period's money budget and its budget of tokens are each their own
        const tokens = !!body.tokens, bs = (ds.budgets || []).filter((b) => !(b.period === body.period && !!b.tokens === tokens));
        if (body.spend) bs.push({ ...body.spend, period: body.period, spent: 0, used: 0, reset: back });
        ds.budgets = ["day", "week", "month"].flatMap((p) => [false, true].flatMap((k) => bs.filter((b) => b.period === p && !!b.tokens === k)));
      }
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { label: "Budget", day: "$1.25 of $5.00 today · $3.75 left", month: "$22.00 of $20.00 this month · back ", week: "$0.00 of $12.00 this week · $12.00 left", add: "Add", per: "Per week…", remove: "Remove", set: "DeepSeek stops at $12.00 a week", off: "DeepSeek has no daily budget", bad: "A budget is an amount in USD or in yuan (¥) above 0, up to 1,000,000", note: "local estimate",
    tokens: ["Tokens per day…", "Tokens per week…", "Tokens per month…"], tset: "DeepSeek stops at 100M tokens a day", tpill: "0 of 100M tokens today · 100M left", tbad: "A budget of tokens is a count above 0, as 500K, 100M or 2B", reads: "Count cache reads" },
  zh: { label: "预算", day: "今日 $1.25 / $5.00 · 剩余 $3.75", month: "本月 $22.00 / $20.00 · ", week: "本周 $0.00 / $12.00 · 剩余 $12.00", add: "添加", per: "每周…", remove: "移除", set: "DeepSeek 每周花到 $12.00 即停用", off: "DeepSeek 已无每日预算", bad: "预算是大于 0、不超过 1,000,000 的美元或人民币（¥）金额", note: "估算",
    tokens: ["每天 token…", "每周 token…", "每月 token…"], tset: "DeepSeek 每天用到 100M token 即停用", tpill: "今日 0 / 100M token · 剩余 100M", tbad: "token 预算是大于 0 的数量，如 500K、100M 或 2B", reads: "计入缓存读取" },
  "zh-TW": { label: "預算", day: "今日 $1.25 / $5.00 · 剩餘 $3.75", month: "本月 $22.00 / $20.00 · ", week: "本週 $0.00 / $12.00 · 剩餘 $12.00", add: "新增", per: "每週…", remove: "移除", set: "DeepSeek 每週花到 $12.00 即停用", off: "DeepSeek 已無每日預算", bad: "預算是大於 0、不超過 1,000,000 的美元或人民幣（¥）金額", note: "估算",
    tokens: ["每天 token…", "每週 token…", "每月 token…"], tset: "DeepSeek 每天用到 100M token 即停用", tpill: "今日 0 / 100M token · 剩餘 100M", tbad: "token 預算是大於 0 的數量，如 500K、100M 或 2B", reads: "計入快取讀取" },
  ja: { label: "予算", day: "今日 $1.25 / $5.00 · 残り $3.75", month: "今月 $22.00 / $20.00 · ", week: "今週 $0.00 / $12.00 · 残り $12.00", add: "追加", per: "1週間あたり…", remove: "削除", set: "DeepSeek は1週間 $12.00 で止まります", off: "DeepSeek の1日の予算を外しました", bad: "予算は 0 より大きく 1,000,000 以下の USD または人民元（¥）の金額です", note: "見積もり",
    tokens: ["1日あたりのトークン…", "1週間あたりのトークン…", "1か月あたりのトークン…"], tset: "DeepSeek は1日 100M トークンで止まります", tpill: "今日 0 / 100M トークン · 残り 100M", tbad: "トークンの予算は 0 より大きい数です（500K、100M、2B など）", reads: "キャッシュ読み取りを数える" },
  de: { label: "Budget", day: "Heute $1.25 von $5.00 · $3.75 übrig", month: "Diesen Monat $22.00 von $20.00 · zurück ", week: "Diese Woche $0.00 von $12.00 · $12.00 übrig", add: "Hinzufügen", per: "Pro Woche…", remove: "Entfernen", set: "DeepSeek stoppt bei $12.00 pro Woche", off: "DeepSeek hat kein Tagesbudget mehr", bad: "Ein Budget ist ein Betrag in USD oder Yuan (¥) über 0, bis 1.000.000", note: "Schätzung",
    tokens: ["Token pro Tag…", "Token pro Woche…", "Token pro Monat…"], tset: "DeepSeek stoppt bei 100M Token pro Tag", tpill: "Heute 0 von 100M Token · 100M übrig", tbad: "Ein Token-Budget ist eine Anzahl über 0, etwa 500K, 100M oder 2B", reads: "Cache-Lesevorgänge zählen" },
};
// the status line says want: waited for, as the POST's answer and the
// redraw after it come when they come, and a load-slow one read too soon
// still showed the line before
async function statusIs(page, want) {
  await expectStatus(page, want, { timeout: 10000 });
}
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words);
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of langs) {
    for (const width of widths) {
      const w = words[lang];
      test(`${engine} ${lang} ${width}px: a provider's budgets show on its row and are set in its editor's Advanced`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        let page;
        t.after(async () => {
          if (process.env.ARTIFACT_DIR && page) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-budget.png`), fullPage: true });
          }
          await browser.close();
        });
        page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const posts = [];
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=providers");
        const row = (name) => page.locator(".row.provider", { hasText: name }).first();
        // the row's badge: the budget nearest spent, red as one is
        const badge = row("DeepSeek").locator(".badge.budget");
        await badge.waitFor();
        assert.equal(await badge.textContent(), "$22.00/$20.00");
        assert.equal(await badge.evaluate((e) => e.classList.contains("held")), true);
        assert((await badge.getAttribute("title")).includes(w.day), await badge.getAttribute("title"));
        assert.equal(await row("Plain").locator(".badge.budget").count(), 0, "a row with no budget shows one");

        await row("DeepSeek").click();
        const adv = page.locator(".editor details.advanced");
        await adv.waitFor({ state: "attached" });
        if (!(await adv.evaluate((d) => d.open))) await adv.locator(":scope > summary").click();
        const box = page.locator(".editor .budgets");
        await box.locator(".budget-pill").first().waitFor();
        await page.waitForTimeout(300);
        const pills = box.locator(".budget-pill");
        assert.equal(await pills.count(), 2);
        assert.equal(await pills.nth(0).textContent(), w.day);
        assert((await pills.nth(1).textContent()).startsWith(w.month), await pills.nth(1).textContent());
        assert.equal(await pills.nth(1).evaluate((e) => e.classList.contains("held")), true);
        assert.equal(await pills.nth(0).evaluate((e) => e.classList.contains("held")), false);
        // its field: labelled, with the estimate said once
        const fld = box.locator("xpath=..");
        assert.equal(await fld.evaluate((e) => e.previousElementSibling.textContent), w.label);
        assert.equal(await fld.locator(":scope > .hint").count(), 1);
        assert((await fld.locator(":scope > .hint").textContent()).includes(w.note), await fld.locator(":scope > .hint").textContent());
        assert.equal(await page.locator("select").count(), 0, "no native select");
        assert.equal(await page.evaluate(() => document.scrollingElement.scrollWidth <= innerWidth + 1), true, "the page scrolls sideways");
        const over = await box.evaluate((b) => [...b.children].filter((e) => e.getBoundingClientRect().right > innerWidth + 1).length);
        assert.equal(over, 0, "a pill past the window's edge");

        // Add: the app's menu of the periods with none, the week alone of
        // money, and every period's budget of tokens
        const add = box.locator(".budget-add");
        assert.equal(await add.textContent(), w.add);
        const menu = page.locator(".proto-menu");
        await add.hover();
        await page.waitForTimeout(150);
        await add.click();
        await menu.waitFor();
        await page.waitForTimeout(200);
        assert.deepEqual(await menu.locator(".pm-item .pm-name").allTextContents(), [w.per, ...w.tokens]);
        await menu.locator(".pm-item").first().click();
        const input = page.locator(".editor input.budget-in");
        await input.waitFor();
        let n = posts.length;
        await input.fill("lots");
        await page.keyboard.press("Enter");
        await statusIs(page, w.bad);
        assert.equal(posts.length, n, "a bad amount was posted");
        // again, an amount: the Enter refused can open the menu again on
        // the button drawn in the field's place; pick from it, else open it
        await page.locator(".editor .budgets .budget-add").waitFor();
        await page.waitForTimeout(300);
        if (!(await menu.isVisible())) await page.locator(".editor .budgets .budget-add").click();
        await menu.waitFor();
        await menu.locator(".pm-item").first().click();
        await input.waitFor();
        await input.fill("12");
        await page.keyboard.press("Enter");
        for (let i = 0; i < 60 && posts.length === n; i++) await page.waitForTimeout(50);
        assert.deepEqual(posts.at(-1), { action: "budget", body: { id: "ds", period: "week", spend: { usd: 12 } } });
        await statusIs(page, w.set);
        assert.equal(await page.locator(".editor .budgets .budget-pill").count(), 3);
        assert.equal(await page.locator(".editor .budgets .budget-pill").nth(1).textContent(), w.week);

        // Add again: only budgets of tokens are left to set; one for the day
        const add2 = page.locator(".editor .budgets .budget-add");
        await add2.click();
        await menu.waitFor();
        await page.waitForTimeout(200);
        assert.deepEqual(await menu.locator(".pm-item .pm-name").allTextContents(), w.tokens, "money periods offered with every one set");
        await menu.locator(".pm-item").first().click();
        await input.waitFor();
        n = posts.length;
        await input.fill("lots");
        await page.keyboard.press("Enter");
        await statusIs(page, w.tbad);
        assert.equal(posts.length, n, "a bad count was posted");
        // the menu the refused Enter opens again can be closing as it is
        // read: open it until its first item takes the click
        await page.locator(".editor .budgets .budget-add").waitFor();
        for (let i = 0; ; i++) {
          await page.waitForTimeout(300);
          if (!(await menu.isVisible())) await page.locator(".editor .budgets .budget-add").click();
          try {
            await menu.locator(".pm-item").first().click({ timeout: 2000 });
            break;
          } catch (e) {
            if (i === 3) throw e;
          }
        }
        await input.waitFor();
        await input.fill("100m");
        await page.keyboard.press("Enter");
        for (let i = 0; i < 60 && posts.length === n; i++) await page.waitForTimeout(50);
        assert.deepEqual(posts.at(-1), { action: "budget", body: { id: "ds", period: "day", tokens: true, spend: { tokens: 100e6, cacheReads: false } } });
        await statusIs(page, w.tset);
        const tpill = page.locator(".editor .budgets .budget-pill").nth(1);
        assert.equal(await page.locator(".editor .budgets .budget-pill").count(), 4);
        assert.equal(await tpill.textContent(), w.tpill);
        assert.equal(await page.locator(".editor .budgets .budget-pill").nth(0).textContent(), w.day, "the day's money budget changed");
        // its menu counts cache reads; the row is drawn again once the
        // answer comes, so the old pill is marked and waited gone
        n = posts.length;
        await tpill.scrollIntoViewIfNeeded();
        await tpill.evaluate((e) => (e.dataset.drawn = "before"));
        await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
        await tpill.click();
        await menu.waitFor();
        await menu.locator(".pm-item", { has: page.locator(".pm-name", { hasText: w.reads }) }).click();
        for (let i = 0; i < 60 && posts.length === n; i++) await page.waitForTimeout(50);
        assert.deepEqual(posts.at(-1), { action: "budget", body: { id: "ds", period: "day", tokens: true, spend: { tokens: 100e6, cacheReads: true } } });
        await statusIs(page, w.tset);
        await page.waitForFunction(() => !document.querySelector('.editor .budgets [data-drawn="before"]') && document.querySelectorAll(".editor .budgets .budget-pill").length === 4);
        await page.waitForTimeout(300);

        // a pill's Remove posts none. The pill is scrolled into view, and
        // its scroll let fire, before the click: a scroll that comes after
        // the menu opened closes it, as the reader's own scroll does
        n = posts.length;
        const first = page.locator(".editor .budgets .budget-pill").first();
        await first.scrollIntoViewIfNeeded();
        await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
        await first.click();
        await menu.waitFor();
        await menu.locator(".pm-item", { has: page.locator(".pm-name", { hasText: new RegExp(`^${w.remove}$`) }) }).click();
        for (let i = 0; i < 60 && posts.length === n; i++) await page.waitForTimeout(50);
        assert.deepEqual(posts.at(-1), { action: "budget", body: { id: "ds", period: "day", spend: null } });
        await statusIs(page, w.off);
        // the day's budget of tokens stays
        assert.equal(await page.locator(".editor .budgets .budget-pill").count(), 3);
        assert.equal(await page.locator(".editor .budgets .budget-pill").first().textContent(), w.tpill);
        assert.deepEqual(errors, []);
      });
    }
  }
}
