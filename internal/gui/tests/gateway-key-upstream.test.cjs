// A gateway key may take one of the user's providers' API keys as its
// value once they say it is meant (cxzlw on Discord: dsh sends one key to
// magpie, for a key of its own with its own redirects, and to DeepSeek
// straight, for web search, fetch and voice). The gateway refuses it
// first; the app asks, and Cancel leaves the form as it was.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture, keyAction } = require("./fixtures/caller-keys.cjs");

const words = {
  en: { create: "Create", own: "Gateway key value", rotate: "Rotate key", ask: "Use a provider's API key?", warn: "can also use that provider's account directly", use: "Use it", cancel: "Cancel", refused: "give the gateway key a value of its own" },
  zh: { create: "创建", own: "网关密钥的值", rotate: "轮换密钥", ask: "使用供应商的 API 密钥？", warn: "直接用那个供应商的账户", use: "仍然使用", cancel: "取消", refused: "请给网关密钥另设一个值" },
  ja: { create: "作成", own: "ゲートウェイキーの値", rotate: "キーを再発行", ask: "プロバイダの API キーを使いますか？", warn: "そのプロバイダのアカウントを直接使えます", use: "使う", cancel: "キャンセル", refused: "ゲートウェイキーには別の値を設定してください" },
};
const UP = "sk-deepseek-official-0001";

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    for (const width of [1000, 400]) {
      test(`${engine} ${lang} ${width}px: a provider's key becomes a gateway key only once confirmed`, async (t) => {
        const w = words[lang];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(6000);
        page.setDefaultNavigationTimeout(60000);
        const events = [], errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", fixture(lang, "light", events, { lan: true, upstreamKeys: [UP] }));
        await page.goto("http://magpie.test/?view=gateway");
        await page.locator("#gatewayKeys .acc[data-key]").last().waitFor();
        const adds = () => events.filter((e) => e.action === "add-key").map((e) => e.body);
        const dialog = page.getByRole("alertdialog");

        // create: refused, asked, cancelled — nothing made, the form keeps its values
        await page.locator("#addGatewayKey").click();
        await page.locator("#gatewayKeys .adding .kf input").first().fill("dsh");
        const own = page.getByRole("textbox", { name: w.own, exact: true });
        await own.fill(UP);
        await page.getByRole("button", { name: w.create, exact: true }).click();
        await dialog.waitFor();
        assert.equal(await dialog.getByRole("heading").textContent(), w.ask);
        assert.match(await dialog.textContent(), new RegExp(w.warn));
        // the refusal is asked about, not said in the status line too
        assert(!(await page.locator("body").textContent()).includes(w.refused), "the refusal was said in the status line");
        await dialog.getByRole("button", { name: w.cancel, exact: true }).click();
        await dialog.waitFor({ state: "detached" });
        assert.deepEqual(adds(), [{ name: "dsh", secret: UP }]);
        assert.equal(await own.inputValue(), UP);
        assert.equal(await page.locator("#gatewayKeys .acc[data-key]", { hasText: "dsh" }).count(), 0);

        // create again: confirmed, sent with upstream, made
        await page.getByRole("button", { name: w.create, exact: true }).click();
        await dialog.getByRole("button", { name: w.use, exact: true }).click();
        const row = page.locator("#gatewayKeys .acc[data-key]", { hasText: "dsh" });
        await row.waitFor();
        assert.deepEqual(adds().at(-1), { name: "dsh", secret: UP, upstream: true });
        assert.match(await row.textContent(), /…0001/);

        // another value is never asked about
        await page.locator("#addGatewayKey").click();
        await page.locator("#gatewayKeys .adding .kf input").first().fill("Family");
        await page.getByRole("textbox", { name: w.own, exact: true }).fill("family-own-key-77");
        await page.getByRole("button", { name: w.create, exact: true }).click();
        await page.locator("#gatewayKeys .acc[data-key]", { hasText: "Family" }).waitFor();
        assert.deepEqual(adds().at(-1), { name: "Family", secret: "family-own-key-77" });
        assert.equal(await dialog.count(), 0);

        // rotate: the same ask, from the rotate sheet
        const laptop = page.locator('#gatewayKeys .acc[data-key="laptop"]');
        await keyAction(page, laptop, w.rotate);
        const modal = page.locator("#modal");
        await modal.locator('input[type="password"]').fill(UP);
        await modal.getByRole("button", { name: w.rotate, exact: true }).click();
        await dialog.getByRole("button", { name: w.use, exact: true }).click();
        await page.waitForFunction(() => document.querySelector('#gatewayKeys .acc[data-key="laptop"]')?.textContent.includes("…0001"));
        const rot = events.filter((e) => e.action === "rotate-key").map((e) => e.body);
        assert.deepEqual(rot, [{ key: "laptop", secret: UP }, { key: "laptop", secret: UP, upstream: true }]);
        assert.deepEqual(errors, []);
      });
    }
  }
}
