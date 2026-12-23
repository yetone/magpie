// A gateway key's minutes of Skydive a day: seldom set, so under the row
// menu's Advanced, offered while Skydive is on or once they are set, and
// its badge shows only then, opening the same menu. 0 is no limit, but no
// Skydive at all for a key with a limit, which can't count what a session
// spends. A value that isn't a whole number of a day's minutes is refused
// and sends nothing.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

const words = {
  en: { more: "Advanced", label: "Skydive minutes a day", none: "No limit", not: "No Skydive", at: (n) => `Skydive ${n} min a day`, min: (n) => `${n} min`, used: (n) => `${n} min used today`, other: "Other…" },
  zh: { more: "高级", label: "Skydive 每天可用时长", none: "不限制", not: "不能用 Skydive", at: (n) => `Skydive 每天 ${n} 分钟`, min: (n) => `${n} 分钟`, used: (n) => `今天已用 ${n} 分钟`, other: "其他…" },
  "zh-TW": { more: "進階", label: "Skydive 每天可用時長", none: "不限制", not: "不能用 Skydive", at: (n) => `Skydive 每天 ${n} 分鐘`, min: (n) => `${n} 分鐘`, used: (n) => `今天已用 ${n} 分鐘`, other: "其他…" },
  ja: { more: "詳細設定", label: "Skydive の 1 日の利用時間", none: "上限なし", not: "Skydive を使わせない", at: (n) => `Skydive 1 日 ${n} 分`, min: (n) => `${n} 分`, used: (n) => `今日は ${n} 分使用`, other: "その他…" },
  de: { more: "Erweitert", label: "Skydive-Minuten pro Tag", none: "Kein Limit", not: "Kein Skydive", at: (n) => `Skydive ${n} Min. pro Tag`, min: (n) => `${n} min`, used: (n) => `Heute ${n} Min. genutzt`, other: "Andere…" },
  ko: { more: "고급", label: "하루 Skydive 사용 시간", none: "제한 없음", not: "Skydive 사용 안 함", at: (n) => `Skydive 하루 ${n}분`, min: (n) => `${n}분`, used: (n) => `오늘 ${n}분 사용`, other: "기타…" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const open = async (t, lang, width, options) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" })).newPage();
    page.setDefaultTimeout(6000);
    page.setDefaultNavigationTimeout(60000);
    const events = [], errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", fixture(lang, "light", events, { lan: true, ...options }));
    await page.goto("http://magpie.test/?view=gateway");
    await page.locator("#gatewayKeys .acc[data-key]").last().waitFor();
    const row = (id) => page.locator(`#gatewayKeys .acc[data-key="${id}"]`);
    const offered = async (id, more) => {
      await row(id).locator(".gw-key-more").click();
      await page.locator(".row-menu").getByRole("menuitem", { name: more, exact: true }).click();
      await page.locator(".row-menu").getByRole("menuitem", { name: "Magpie Memory" }).waitFor();
      return page.locator(".row-menu").getByRole("menuitem", { name: "Skydive", exact: true });
    };
    return { page, events, errors, row, offered };
  };

  for (const width of [1100, 420]) {
    for (const [lang, w] of Object.entries(words)) {
      test(`${engine} ${width} ${lang}: a key's Skydive minutes are set from its menu`, async (t) => {
        const { page, events, errors, row, offered } = await open(t, lang, width, { skydive: true, keyHolds: {
          server: { skydiveMinutes: 45, skydiveUsed: 754, limit: { tokens: 1000, period: "day" } }, work: { limit: undefined, moreLimits: undefined } } });
        const badge = (id) => row(id).locator(".key-skydive");
        const names = () => page.locator(".proto-menu .pm-item .pm-name").allTextContents();
        const item = (name) => page.locator(".proto-menu .pm-item", { has: page.locator(".pm-name", { hasText: new RegExp(`^${name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}$`) }) });
        const sent = () => events.filter((e) => e.action === "skydive-key").map((e) => e.body);
        const reads = (id, text) => page.waitForFunction(([id, text]) => (document.querySelector(`#gatewayKeys .acc[data-key="${id}"] .key-skydive`)?.textContent ?? "") === text, [id, text]);
        const view = page.locator("#view-gateway");
        const scrolled = async () => [await view.evaluate((v) => v.scrollTop), await page.evaluate(() => window.scrollY)];

        assert.equal(await badge("server").textContent(), w.at(45));
        assert.equal(await badge("server").getAttribute("title"), w.used(12));
        assert.equal(await badge("server").getAttribute("aria-label"), w.label);
        assert.equal(await badge("work").count(), 0, "a key without minutes has nothing of it on its row");

        // set from Advanced; no minutes are no limit here
        await (await offered("work", w.more)).click();
        await page.locator(".proto-menu").waitFor();
        assert.equal((await page.locator(".proto-menu .pm-head").textContent()).trim(), w.label);
        assert.deepEqual(await names(), [w.none, ...[15, 30, 60, 120, 240].map(w.min), w.other]);
        await item(w.min(30)).click();
        await reads("work", w.at(30));
        assert.deepEqual(sent(), [{ key: "work", skydiveMinutes: 30 }]);

        // from the badge: a bad value is refused and sends nothing
        const before = await scrolled();
        await badge("server").click();
        assert.deepEqual(await names(), [w.not, ...[15, 30, 45, 60, 120, 240].map(w.min), w.other], "a key with a limit has none without minutes");
        await item(w.other).click();
        let box = row("server").locator("input.key-sessions-in");
        await box.fill("1441");
        await box.press("Enter");
        await reads("server", w.at(45));
        assert.equal(sent().length, 1, "more than a day's minutes were sent");
        await badge("server").click();
        await item(w.other).click();
        box = row("server").locator("input.key-sessions-in");
        await box.fill("90");
        await box.press("Enter");
        await reads("server", w.at(90));
        assert.deepEqual(sent().at(-1), { key: "server", skydiveMinutes: 90 });
        await badge("server").click();
        await item(w.not).click();
        await reads("server", "");
        assert.deepEqual(sent().at(-1), { key: "server", skydiveMinutes: 0 });
        assert.deepEqual(await scrolled(), before, "a click moved the page");

        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(over <= 0, `the page scrolls sideways by ${over}px`);
        const rowBox = await row("work").boundingBox(), b = await badge("work").boundingBox();
        assert.ok(b.x >= rowBox.x && b.x + b.width <= rowBox.x + rowBox.width + 1, "the badge runs out of its row");
        assert.deepEqual(errors, []);
      });
    }
  }

  test(`${engine}: a key's Skydive minutes aren't offered while Skydive is off, but once they are set`, async (t) => {
    const { page, errors, offered } = await open(t, "en", 1100, { keyHolds: { server: { skydiveMinutes: 45 } } });
    assert.equal(await (await offered("work", "Advanced")).count(), 0, "offered with Skydive off");
    await page.keyboard.press("Escape");
    assert.equal(await (await offered("server", "Advanced")).count(), 1);
    assert.deepEqual(errors, []);
  });
}
