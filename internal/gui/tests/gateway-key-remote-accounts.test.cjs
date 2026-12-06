// Run with Node's test runner and Playwright on the module path; see README.md.
// A gateway key can be held to a Remote magpie's own accounts
// (equinox0253 on Discord: A shares its ChatGPT accounts with B, and B
// shares them on by account). The key's models menu lists them after the
// remote's models and this magpie's key for it, each under the remote's
// name; one picked is sent as "<remote>/<provider>/<id>", and kept out as
// "<remote>/<provider>/!<id>". In every language, Chromium and WebKit,
// wide and narrow.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

const words = {
  en: { label: "Models this key may use", every: "Every Office model", item: "Keep accounts out", out: "Accounts this key keeps out" },
  zh: { label: "此密钥可用的模型", every: "Office 的全部模型", item: "排除账号", out: "这个密钥排除的账号" },
  "zh-TW": { label: "此金鑰可用的模型", every: "Office 的全部模型", item: "排除帳號", out: "這個金鑰排除的帳號" },
  ja: { label: "このキーで使えるモデル", every: "Office のすべてのモデル", item: "アカウントを除外", out: "このキーが除外するアカウント" },
  de: { label: "Modelle, die dieser Schlüssel nutzen darf", every: "Alle Modelle von Office", item: "Konten ausschließen", out: "Konten, die dieser Schlüssel ausschließt" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 440]) {
    for (const [lang, w] of Object.entries(words)) {
      test(`${engine} ${width} ${lang}: a gateway key is held to a Remote magpie's own accounts`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(6000);
        page.setDefaultNavigationTimeout(60000);
        const events = [], errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", fixture(lang, "light", events, { lan: true, remote: true }));
        await page.goto("http://magpie.test/?view=gateway");
        await page.locator("#gatewayKeys .acc[data-key]").last().waitFor();
        const row = (id) => page.locator(`#gatewayKeys .acc[data-key="${id}"]`);
        const badge = (id) => row(id).getByRole("button", { name: w.label, exact: true });
        const sent = () => events.filter((e) => e.action === "accounts-key").map((e) => e.body);
        const until = async (fn) => {
          for (let i = 0; i < 150 && !fn(); i++) await new Promise((r) => setTimeout(r, 20));
        };
        await row("work").hover();
        await badge("work").click();
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        assert.equal(await page.locator("select").count(), 0, "no native select");
        // after Office's models and its key, Office's own accounts, each
        // under the remote's name, the plan in the note
        const names = (await menu.locator(".pm-item").allTextContents()).map((s) => s.trim());
        const at = (s) => names.findIndex((n) => n.includes(s));
        assert(at(w.every) >= 0 && at("GPT-5.5") > at(w.every), names.join(" | "));
        assert(at("k-9f8e7d") > at("GPT-5.5"), names.join(" | "));
        assert(at("a1@example.com") > at("k-9f8e7d"), names.join(" | "));
        assert(at("a2@example.com") === at("a1@example.com") + 1, names.join(" | "));
        assert.equal((await menu.locator(".pm-item", { hasText: "a1@example.com" }).locator(".pm-note").textContent()).trim().split(" · ").slice(0, 2).join(" · "), "Office · Codex");
        assert.equal((await menu.locator(".pm-item", { hasText: "a2@example.com" }).locator(".pm-note").textContent()).trim(), "Office · Codex");
        await menu.locator(".pm-item", { hasText: "a2@example.com" }).click();
        await page.keyboard.press("Escape");
        await menu.waitFor({ state: "detached" });
        await until(() => sent().length);
        assert.deepEqual(sent(), [{ key: "work", accounts: ["office/codex/acct-a2"] }]);
        await page.waitForFunction(() => document.querySelector('#gatewayKeys .acc[data-key="work"] .key-models')?.textContent.trim() === "office/codex/acct-a2");

        // held to a2, it alone is ticked
        await badge("work").click();
        await menu.waitFor();
        assert.deepEqual((await menu.locator(".pm-item.on").allTextContents()).map((s) => s.trim()), ["a2@example.comOffice · Codex"]);
        // a1, unpicked, is of a provider the key names: no "Used" note
        assert.match((await menu.locator(".pm-item", { hasText: "a1@example.com" }).locator(".pm-note").textContent()).trim(), /^Office · Codex · /);
        await page.keyboard.press("Escape");
        await menu.waitFor({ state: "detached" });

        // kept out: "<remote>/<provider>/!<id>"
        events.length = 0;
        await row("server").hover();
        await row("server").locator(".gw-key-more").click();
        await page.locator(".row-menu").getByRole("menuitem", { name: w.item, exact: true }).click();
        await menu.waitFor();
        await menu.locator(".pm-item", { hasText: "a1@example.com" }).click();
        await page.keyboard.press("Escape");
        await menu.waitFor({ state: "detached" });
        await until(() => sent().length);
        assert.deepEqual(sent(), [{ key: "server", accounts: ["office/codex/!acct-a1"] }]);
        await page.waitForFunction(() => document.querySelector('#gatewayKeys .acc[data-key="server"] .key-out'));
        // kept out is not held to, and the badge opens the menu with it ticked
        assert.equal(await row("server").locator(".key-models.set").count(), 0, "keeping one out held the key's models");
        await row("server").getByRole("button", { name: w.out, exact: true }).click();
        await menu.waitFor();
        assert.equal(await menu.locator(".pm-item.on", { hasText: "a1@example.com" }).count(), 1);
        await page.keyboard.press("Escape");
        await menu.waitFor({ state: "detached" });
        const box = await page.locator("#gatewayKeys").boundingBox();
        assert(box.x >= 0 && box.x + box.width <= width + 1, "the keys inside the window");
        assert.deepEqual(errors, []);
      });
    }
  }
}
