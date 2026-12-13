// A gateway key can be let write the Library's instructions and skills
// through the management API's /library/ routes, and nothing else there
// (new_niu_ma on X), from its row's menu under Advanced: off, from this
// computer or from any. It is apart from the management API itself, and a
// key that can write the Library says so in its row. A read-only key,
// Magpie Browser's and the sharing key aren't offered it.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const words = {
  en: { more: "Key actions", adv: "Advanced", head: "Library API", off: "Off", local: "From this computer", any: "From any computer", tag: "Writes the Library", tip: "This key can change the Library's instructions and skills through the management API, from any computer", madeLocal: "Server can write the Library's instructions and skills from this computer", madeAny: "Server can write the Library's instructions and skills from any computer", madeOff: "Server can't write the Library" },
  zh: { more: "密钥操作", adv: "高级", head: "资源库 API", off: "关闭", local: "仅限本机", any: "任何电脑均可", tag: "可写资源库", tip: "这个密钥可以通过管理 API 在任何电脑上更改资源库的指令和技能", madeLocal: "Server 现在可在本机写入资源库的指令和技能", madeAny: "Server 现在可在任何电脑上写入资源库的指令和技能", madeOff: "Server 不再能写入资源库" },
  "zh-TW": { more: "金鑰操作", adv: "進階", head: "資源庫 API", off: "關閉", local: "僅限本機", any: "任何電腦均可", tag: "可寫入資源庫", tip: "這個金鑰可以透過管理 API 在任何電腦上變更資源庫的指令和技能", madeLocal: "Server 現在可在本機寫入資源庫的指令和技能", madeAny: "Server 現在可在任何電腦上寫入資源庫的指令和技能", madeOff: "Server 不再能寫入資源庫" },
  ja: { more: "キーの操作", adv: "詳細設定", head: "ライブラリ API", off: "オフ", local: "このコンピュータから", any: "どのコンピュータからでも", tag: "ライブラリに書き込み", tip: "このキーは管理 API を通じて、どのコンピュータからでもライブラリの指示とスキルを変更できます", madeLocal: "Server はこのコンピュータからライブラリの指示とスキルを書き込めます", madeAny: "Server はどのコンピュータからでもライブラリの指示とスキルを書き込めます", madeOff: "Server はライブラリに書き込めません" },
  de: { more: "Schlüsselaktionen", adv: "Erweitert", head: "Bibliotheks-API", off: "Aus", local: "Von diesem Computer", any: "Von jedem Computer", tag: "Schreibt die Bibliothek", tip: "Dieser Schlüssel kann über die Verwaltungs-API von jedem Computer aus die Anweisungen und Skills der Bibliothek ändern", madeLocal: "Server kann von diesem Computer aus die Anweisungen und Skills der Bibliothek schreiben", madeAny: "Server kann von jedem Computer aus die Anweisungen und Skills der Bibliothek schreiben", madeOff: "Server kann die Bibliothek nicht mehr schreiben" },
};

const keys = () => [
  { id: "provision", name: "Provision", masked: "sk-magpie-key-…000000", library: "any" },
  { id: "server", name: "Server", masked: "sk-magpie-key-…222222" },
  { id: "laptop", name: "Laptop", masked: "sk-magpie-key-…111111", readOnly: true },
  { id: "magpie", name: "Magpie", masked: "sk-magpie-key-…444444", lan: true },
  { id: "ext", name: "Magpie Browser", masked: "sk-magpie-key-…555555", readOnly: true, browser: true },
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 420]) {
    for (const [lang, w] of Object.entries(words)) {
      test(`${engine} ${width} ${lang}: a gateway key is let write the Library and has it taken away`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(6000);
        page.setDefaultNavigationTimeout(60000);
        const events = [], errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", fixture(lang, "light", events, { lan: true, keys: keys() }));
        await watchSettingsReads(page);
        await page.goto("http://magpie.test/?view=gateway");
        await settingsDrawn(page);
        await page.locator("#gatewayKeys .acc[data-key]").last().waitFor();
        const row = (id) => page.locator(`#gatewayKeys .acc[data-key="${id}"]`);
        const tag = (id) => row(id).locator(".key-library");
        const item = (name) => page.locator(".row-menu [role=menuitem]").filter({ hasText: name });
        const level = (name) => page.locator(".proto-menu .pm-item").filter({ has: page.locator(".pm-name", { hasText: new RegExp(`^${name}$`) }) });
        const menu = async (id) => {
          await row(id).hover();
          await row(id).getByRole("button", { name: w.more, exact: true }).click();
          await page.locator(".row-menu").waitFor();
        };
        const levels = async (id) => {
          await menu(id);
          await item(w.adv).click();
          await item(w.head).click();
          await page.locator(".proto-menu").waitFor();
          assert.equal((await page.locator(".proto-menu .pm-head").textContent()).trim(), w.head);
        };
        const sets = () => events.filter((e) => e.action === "library-key").map((e) => e.body);
        const said = (want) => page.waitForFunction((want) => document.querySelector("#status")?.textContent.trim() === want, want);

        // a key that can write the Library says so always, not only on hover
        await page.mouse.move(0, 0);
        assert.equal((await tag("provision").textContent()).trim(), w.tag);
        assert.equal(await tag("provision").getAttribute("title"), w.tip);
        assert.ok(await page.waitForFunction(() => document.querySelector('#gatewayKeys .acc[data-key="provision"] .key-library')?.getBoundingClientRect().width > 0).then(() => true, () => false), "the tag is hidden");
        assert.equal(await tag("server").count(), 0);
        assert.equal(await row("provision").locator(".key-admin").count(), 0, "writing the Library reads as managing magpie");

        const view = page.locator("#view-gateway");
        const scrolled = async () => [await view.evaluate((v) => v.scrollTop), await page.evaluate(() => window.scrollY)];
        const before = await scrolled();

        await levels("server");
        assert.equal(await level(w.off).getAttribute("aria-checked"), "true");
        await level(w.local).click();
        await page.waitForFunction(() => !!document.querySelector('#gatewayKeys .acc[data-key="server"] .key-library'));
        assert.deepEqual(sets(), [{ key: "server", library: "local" }]);
        await said(w.madeLocal);
        assert.equal(await row("server").locator(".key-admin").count(), 0, "the Library gave the management API");

        await levels("server");
        assert.equal(await level(w.local).getAttribute("aria-checked"), "true");
        await level(w.any).click();
        await said(w.madeAny);
        assert.deepEqual(sets().at(-1), { key: "server", library: "any" });

        await levels("server");
        assert.equal(await level(w.any).getAttribute("aria-checked"), "true");
        await level(w.off).click();
        await page.waitForFunction(() => !document.querySelector('#gatewayKeys .acc[data-key="server"] .key-library'));
        assert.deepEqual(sets().at(-1), { key: "server", library: "" });
        await said(w.madeOff);

        // keys that can't hold it aren't offered it
        for (const id of ["laptop", "ext"]) {
          await menu(id);
          assert.equal(await item(w.adv).count(), 0, `${id} offers Advanced`);
          await page.keyboard.press("Escape");
        }
        await menu("magpie");
        await item(w.adv).click();
        await page.waitForFunction(() => [...document.querySelectorAll(".row-menu [role=menuitem]")].some((b) => b.textContent.includes("Magpie Memory")));
        assert.equal(await item(w.head).count(), 0, "the sharing key is offered the Library API");
        await page.keyboard.press("Escape");
        for (const id of ["laptop", "ext", "magpie"]) assert.equal(await tag(id).count(), 0);
        assert.equal(sets().length, 3);
        assert.deepEqual(await scrolled(), before, "a click moved the page");

        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(over <= 0, `the page scrolls sideways by ${over}px`);
        const rowBox = await row("provision").boundingBox(), b = await tag("provision").boundingBox();
        assert.ok(b.x >= rowBox.x && b.x + b.width <= rowBox.x + rowBox.width + 1, "the tag runs out of its row");
        assert.equal(await page.locator("select").count(), 0, "no native select");
        assert.deepEqual(errors, []);
      });
    }
  }
}
