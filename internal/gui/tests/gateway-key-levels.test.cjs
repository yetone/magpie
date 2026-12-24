// The efforts a gateway key may use (Yi_timeL on X): seldom set, so
// under the row menu's Advanced, a dialog of one row with the lowest and the
// highest, each from the app's menu (no native select) and Any while open.
// Neither menu offers a level past the other end, and a badge on the key's
// row says the range once there is one, and opens it. A read-only key uses
// no model and has none of it.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const words = {
  en: { more: "Advanced", name: "Effort", lowest: "Lowest", highest: "Highest", any: "Any", levels: ["low", "medium", "high", "xhigh", "max"], save: "Save", cancel: "Cancel", upTo: "Effort: up to medium", from: "Effort: high or higher", one: "Effort: medium", both: "Effort: low to high" },
  zh: { more: "高级", name: "推理强度", lowest: "下限", highest: "上限", any: "不限", levels: ["低", "中", "高", "很高", "最高"], save: "保存", cancel: "取消", upTo: "推理：中及以下", from: "推理：高及以上", one: "推理：中", both: "推理：低–高" },
  "zh-TW": { more: "進階", name: "推理強度", lowest: "下限", highest: "上限", any: "不限", levels: ["低", "中", "高", "很高", "最高"], save: "儲存", cancel: "取消", upTo: "推理：中及以下", from: "推理：高及以上", one: "推理：中", both: "推理：低–高" },
  ja: { more: "詳細設定", name: "推論レベル", lowest: "下限", highest: "上限", any: "指定なし", levels: ["低", "中", "高", "最高", "最大"], save: "保存", cancel: "キャンセル", upTo: "推論レベル：中以下", from: "推論レベル：高以上", one: "推論レベル：中", both: "推論レベル：低〜高" },
  de: { more: "Erweitert", name: "Effort", lowest: "Mindestens", highest: "Höchstens", any: "Beliebig", levels: ["niedrig", "mittel", "hoch", "sehr hoch", "maximal"], save: "Speichern", cancel: "Abbrechen", upTo: "Effort: bis mittel", from: "Effort: ab hoch", one: "Effort: mittel", both: "Effort: niedrig bis hoch" },
  ko: { more: "고급", name: "Effort", lowest: "하한", highest: "상한", any: "제한 없음", levels: ["낮음", "중간", "높음", "매우 높음", "최대"], save: "저장", cancel: "취소", upTo: "Effort: 중간 이하", from: "Effort: 높음 이상", one: "Effort: 중간", both: "Effort: 낮음~높음" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [980, 420]) {
    for (const [lang, w] of Object.entries(words)) {
      test(`${engine} ${width} ${lang}: a key's lowest and highest effort are set under Advanced`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(6000);
        page.setDefaultNavigationTimeout(60000);
        const events = [], errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", fixture(lang, width === 420 ? "dark" : "light", events, { lan: true, keyHolds: { server: { effortMin: "low", effortMax: "high" }, laptop: { readOnly: true } } }));
        await watchSettingsReads(page);
        await page.goto("http://magpie.test/?view=gateway");
        await settingsDrawn(page);
        await page.locator("#gatewayKeys .acc[data-key]").last().waitFor();
        const row = (id) => page.locator(`#gatewayKeys .acc[data-key="${id}"]`);
        const badge = (id) => row(id).locator(".key-levels");
        const reads = (id, text) => page.waitForFunction(([id, text]) => (document.querySelector(`#gatewayKeys .acc[data-key="${id}"] .key-levels`)?.textContent ?? "") === text, [id, text]);
        const sent = () => events.filter((e) => e.action === "efforts-key").map((e) => e.body);
        const dialog = page.locator("#modal .levels-ask");
        const end = (word) => dialog.getByRole("button", { name: word, exact: true });
        const offers = async (word) => {
          await end(word).click();
          assert.equal((await page.locator(".proto-menu .pm-head").textContent()).trim(), word);
          return page.locator(".proto-menu .pm-item .pm-name").allTextContents();
        };
        const pick = async (word, level) => {
          await offers(word);
          await page.locator(".proto-menu .pm-item", { has: page.locator(".pm-name", { hasText: new RegExp(`^${level}$`) }) }).click();
          await page.waitForFunction(([word, level]) => document.querySelector(`#modal .levels-ask [aria-label="${word}"]`).textContent === level, [word, level]);
        };
        const save = async () => { await dialog.getByRole("button", { name: w.save, exact: true }).click(); await dialog.waitFor({ state: "detached" }); };

        assert.equal(await badge("server").textContent(), w.both);
        assert.equal(await badge("work").count(), 0, "a key held to no range says so on its row");

        await row("work").locator(".gw-key-more").click();
        await page.locator(".row-menu").getByRole("menuitem", { name: w.more, exact: true }).click();
        await page.locator(".row-menu").getByRole("menuitem", { name: w.name, exact: true }).click();
        await dialog.waitFor();
        assert.equal(await dialog.locator(".ehead").textContent(), w.name);
        assert.deepEqual(await dialog.locator(".key-range button").allTextContents(), [w.any, w.any]);
        // one row, wherever it fits
        const tops = await dialog.locator(".key-range button").evaluateAll((bs) => bs.map((b) => Math.round(b.getBoundingClientRect().top)));
        assert.equal(tops[0], tops[1], "the two ends stand on two lines");

        assert.deepEqual(await offers(w.highest), [w.any, ...w.levels]);
        await page.keyboard.press("Escape");
        await dialog.waitFor();
        await pick(w.highest, w.levels[1]);
        assert.deepEqual(await offers(w.lowest), [w.any, ...w.levels.slice(0, 2)], "a lowest above the highest is offered");
        await page.keyboard.press("Escape");
        await save();
        await reads("work", w.upTo);
        assert.deepEqual(sent(), [{ key: "work", effortMin: "", effortMax: "medium" }]);

        // from the badge; a range left unsaved changes nothing
        await badge("work").click();
        await dialog.waitFor();
        await pick(w.lowest, w.levels[1]);
        await dialog.getByRole("button", { name: w.cancel, exact: true }).click();
        await dialog.waitFor({ state: "detached" });
        assert.equal(await badge("work").textContent(), w.upTo);
        await badge("work").click();
        await pick(w.lowest, w.levels[1]);
        await save();
        await reads("work", w.one);
        await badge("work").click();
        assert.deepEqual(await offers(w.highest), [w.any, ...w.levels.slice(1)], "a highest under the lowest is offered");
        await page.keyboard.press("Escape");
        await pick(w.highest, w.any);
        await pick(w.lowest, w.levels[2]);
        await save();
        await reads("work", w.from);
        await badge("work").click();
        await pick(w.lowest, w.any);
        await save();
        await reads("work", "");
        assert.deepEqual(sent().slice(1), [{ key: "work", effortMin: "medium", effortMax: "medium" }, { key: "work", effortMin: "high", effortMax: "" }, { key: "work", effortMin: "", effortMax: "" }]);

        await row("laptop").locator(".gw-key-more").click();
        assert.equal(await page.locator(".row-menu").getByRole("menuitem", { name: w.more, exact: true }).count(), 0);
        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(over <= 0, `the page scrolls sideways by ${over}px`);
        assert.equal(await page.locator("select").count(), 0, "no native select");
        assert.deepEqual(errors, []);
      });
    }
  }
}
