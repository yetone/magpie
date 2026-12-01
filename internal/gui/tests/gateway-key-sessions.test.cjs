// A gateway key's conversations at once (gakiclin1 on X): seldom set, so
// the row's menu sets it, and its badge shows only once it is, then opens
// the same menu (the app's, no native select): no limit, a number, or
// Other… typed in place. It sends "sessions-key"; a value that isn't a
// whole number up to 1000 is refused and sends nothing. A read-only key
// uses no model and has none.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

const words = {
  en: { label: "Sessions at once", none: "No limit", at: (n) => `${n} sessions at once`, other: "Other…" },
  zh: { label: "同时会话数", none: "不限制", at: (n) => `同时 ${n} 个会话`, other: "其他…" },
  "zh-TW": { label: "同時會話數", none: "不限制", at: (n) => `同時 ${n} 個會話`, other: "其他…" },
  ja: { label: "同時セッション数", none: "上限なし", at: (n) => `同時 ${n} セッション`, other: "その他…" },
  de: { label: "Sitzungen gleichzeitig", none: "Kein Limit", at: (n) => `${n} Sitzungen gleichzeitig`, other: "Andere…" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 420]) {
    for (const [lang, w] of Object.entries(words)) {
      test(`${engine} ${width} ${lang}: a key's sessions at once are set from its menu`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(6000);
        page.setDefaultNavigationTimeout(60000);
        const events = [], errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", fixture(lang, "light", events, { lan: true, keyHolds: { server: { maxSessions: 3 }, laptop: { readOnly: true } } }));
        await page.goto("http://magpie.test/?view=gateway");
        await page.locator("#gatewayKeys .acc[data-key]").last().waitFor();
        const row = (id) => page.locator(`#gatewayKeys .acc[data-key="${id}"]`);
        const badge = (id) => row(id).locator(".key-sessions");
        const item = (name) => page.locator(".proto-menu .pm-item", { has: page.locator(".pm-name", { hasText: new RegExp(`^${name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}$`) }) });
        const sent = () => events.filter((e) => e.action === "sessions-key").map((e) => e.body);
        const reads = async (id, text) => page.waitForFunction(([id, text]) => (document.querySelector(`#gatewayKeys .acc[data-key="${id}"] .key-sessions`)?.textContent ?? "") === text, [id, text]);
        const fromMenu = async (id) => {
          await row(id).locator(".gw-key-more").click();
          await page.locator(".row-menu").getByRole("menuitem", { name: w.label, exact: true }).click();
          await page.locator(".proto-menu").waitFor();
        };
        const view = page.locator("#view-gateway");
        const scrolled = async () => [await view.evaluate((v) => v.scrollTop), await page.evaluate(() => window.scrollY)];
        const before = await scrolled();

        // set: said on its row; unset: nothing on the row at all
        await page.mouse.move(0, 0);
        assert.equal(await badge("server").textContent(), w.at(3));
        assert.equal(await badge("server").evaluate((b) => getComputedStyle(b).opacity), "1");
        assert.equal(await badge("server").getAttribute("aria-label"), w.label);
        await row("work").hover();
        assert.equal(await badge("work").count(), 0, "an unset limit adds nothing to the row");
        await row("laptop").locator(".gw-key-more").click();
        assert.equal(await page.locator(".row-menu").getByRole("menuitem", { name: w.label, exact: true }).count(), 0, "a read-only key uses no model");
        await page.keyboard.press("Escape");

        // a number from the row's menu
        await fromMenu("work");
        assert.equal((await page.locator(".proto-menu .pm-head").textContent()).trim(), w.label);
        await item("2").click();
        await reads("work", w.at(2));
        assert.deepEqual(sent(), [{ key: "work", maxSessions: 2 }]);

        // Other…, from the badge: a bad value is refused and sends nothing,
        // a good one is kept
        await badge("server").click();
        await item(w.other).click();
        let box = row("server").locator("input.key-sessions-in");
        await box.fill("2000");
        await box.press("Enter");
        await reads("server", w.at(3));
        assert.equal(sent().length, 1, "a value over 1000 was sent");
        await badge("server").click();
        await item(w.other).click();
        box = row("server").locator("input.key-sessions-in");
        await box.fill("7");
        await box.press("Enter");
        await reads("server", w.at(7));
        assert.deepEqual(sent().at(-1), { key: "server", maxSessions: 7 });
        // 7 is offered in the menu now, and No limit takes the badge away
        await badge("server").click();
        assert.equal(await item("7").count(), 1);
        await item(w.none).click();
        await reads("server", "");
        assert.deepEqual(sent().at(-1), { key: "server", maxSessions: 0 });

        assert.deepEqual(await scrolled(), before, "a click moved the page");
        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(over <= 0, `the page scrolls sideways by ${over}px`);
        const rowBox = await row("work").boundingBox(), b = await badge("work").boundingBox();
        assert.ok(b.x >= rowBox.x && b.x + b.width <= rowBox.x + rowBox.width + 1, "the badge runs out of its row");
        assert.equal(await page.locator("select").count(), 0, "no native select");
        const lefts = await page.locator("#gatewayKeys .key-sessions").evaluateAll((els) => els.map((e) => getComputedStyle(e).borderLeftStyle));
        assert(lefts.every((s) => s === "none"), "a coloured left border");
        const missing = await page.evaluate(() => [
          "Sessions at once", "{n} sessions at once", "Sessions at once: a whole number from 0 to 1000",
          "At most {n} conversations of this key at once; a new one past them is turned away until one has been idle 30 minutes",
          "{who}: at most {n} sessions at once", "{who}: no limit on sessions at once",
        ].flatMap((k) => ["zh", "zh-TW", "ja", "de"].filter((l) => !I18N[l][k]).map((l) => `${l}: ${k}`)));
        assert.deepEqual(missing, [], "every string has its translations");
        assert.deepEqual(errors, []);
      });
    }
  }
}
