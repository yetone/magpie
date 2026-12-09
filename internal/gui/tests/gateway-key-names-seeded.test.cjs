// Run with Node's test runner and Playwright on the module path; see README.md.
// A key's Model names editor starts with a row for each model picked for
// the key one by one, its name left to type, and its picker offers the
// models the key may use alone (hanzai on Discord: the key's models were
// picked again here, out of every model). A model a name already stands
// for, a provider's every model and a pattern get no row; a row left with
// no name is left out on Save. In every language, Chromium and WebKit,
// wide and narrow.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

const words = {
  en: { names: "Model names", save: "Save", add: "Add a name" },
  zh: { names: "模型名", save: "保存", add: "添加名称" },
  "zh-TW": { names: "模型名稱", save: "儲存", add: "新增名稱" },
  ja: { names: "モデル名", save: "保存", add: "名前を追加" },
  de: { names: "Modellnamen", save: "Speichern", add: "Name hinzufügen" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 440]) {
    for (const [lang, w] of Object.entries(words)) {
      test(`${engine} ${width} ${lang}: a key's names start from its models, picked from those it may use`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(6000);
        page.setDefaultNavigationTimeout(60000);
        const events = [], errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", fixture(lang, "light", events, {
          lan: true,
          // Work: two models picked one by one (one of them named already),
          // OpenAI's every model and a pattern
          keyHolds: { work: { models: ["relay/m-mini", "relay/m", "openai/*", "re:^m-"], aliases: { fast: "relay/m" } } },
          nameable: { work: ["relay/m", "relay/m-mini", "openai/gpt-5"], server: ["openai/gpt-5"] },
        }));
        await page.goto("http://magpie.test/?view=gateway");
        await page.locator("#gatewayKeys .acc[data-key]").last().waitFor();
        const sent = (a) => events.filter((e) => e.action === a).map((e) => e.body);
        const until = async (fn) => {
          for (let i = 0; i < 150 && !fn(); i++) await new Promise((r) => setTimeout(r, 20));
        };
        const open = async (key) => {
          const row = page.locator(`#gatewayKeys .acc[data-key="${key}"]`);
          await row.hover();
          await row.locator(".gw-key-more").click();
          await page.locator(".row-menu").getByRole("menuitem", { name: w.names, exact: true }).click();
        };
        const modal = page.locator("#modal");
        const pairs = modal.locator(".pair");
        const save = modal.getByRole("button", { name: w.save, exact: true });
        const names = () => pairs.locator("input").evaluateAll((l) => l.map((i) => i.value));
        const picks = () => pairs.locator(".alias-pick").evaluateAll((l) => l.map((b) => b.title));

        await open("work");
        await pairs.nth(1).waitFor();
        // the name first, then the model picked and not named yet
        assert.deepEqual(await names(), ["fast", ""]);
        assert.deepEqual(await picks(), ["relay/m", "relay/m-mini"]);
        await page.waitForFunction(() => [...document.querySelectorAll("#modal .alias-pick")].map((b) => b.textContent.trim()).join("|") === "Model|Model mini");
        // a row of the key's models with no name keeps Save on
        assert.equal(await save.isDisabled(), false);
        assert.equal(await page.evaluate(() => document.activeElement === document.querySelector("#modal .pair input")), true);
        await pairs.nth(1).locator("input").fill("mini");

        // a row of one's own: the picker offers the key's models alone
        await modal.getByRole("button", { name: w.add, exact: true }).click();
        assert.equal(await pairs.count(), 3);
        await pairs.nth(2).locator("input").fill("gpt-4");
        await pairs.nth(2).locator(".alias-pick").click();
        const pop = page.locator("#pop.model-picker:not([hidden])");
        await pop.waitFor();
        const offered = () => pop.locator("#list li[data-i] .option-words > .v").allTextContents();
        await page.waitForFunction(() => document.querySelectorAll("#pop #list li[data-i]").length > 0);
        assert.deepEqual((await offered()).map((s) => s.trim()).sort(), ["GPT-5", "Model", "Model mini"]);
        await pop.locator("#q").fill("gpt");
        await pop.locator("#list li[data-i]").filter({ has: page.locator(".option-words > .v").getByText("GPT-5", { exact: true }) }).click();
        await pop.waitFor({ state: "hidden" });
        await save.click();
        await until(() => sent("aliases-key").length);
        assert.deepEqual(sent("aliases-key"), [{ key: "work", aliases: { fast: "relay/m", mini: "relay/m-mini", "gpt-4": "openai/gpt-5" } }]);
        await modal.waitFor({ state: "hidden" });

        // opened again: every pick is named, so no row is added
        await open("work");
        await pairs.nth(2).waitFor();
        assert.equal(await pairs.count(), 3);
        assert.deepEqual(await names(), ["fast", "mini", "gpt-4"]);
        await page.keyboard.press("Escape");
        await modal.waitFor({ state: "hidden" });

        // a key on every model: one empty row, as before, and a row of the
        // key's models left with no name is never sent
        await open("laptop");
        await pairs.first().waitFor();
        assert.equal(await pairs.count(), 1);
        assert.deepEqual(await names(), [""]);
        assert.deepEqual(await picks(), [""]);
        await page.keyboard.press("Escape");
        await modal.waitFor({ state: "hidden" });
        await page.waitForFunction(() => document.documentElement.scrollWidth <= window.innerWidth);
        assert.deepEqual(errors, []);
      });
    }
  }
}
