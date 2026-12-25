// A gateway key can be let see every request of this computer, whoever
// made it, so a Remote magpie on another computer shows them on its Usage
// page (#6211): off unless turned on, from its row's menu under Advanced,
// the pick saying in one line what is seen. Such a key says so in its row.
// A read-only key, Magpie Browser's and the sharing key aren't offered it.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const words = {
  en: { more: "Key actions", adv: "Advanced", head: "This computer's usage", off: "Off", on: "On", note: "Every request here: agent, model, tokens and cost, never its text", tag: "Sees this computer's usage", madeOn: "Server can see this computer's usage", madeOff: "Server can't see this computer's usage" },
  zh: { more: "密钥操作", adv: "高级", head: "本机用量", off: "关闭", on: "开启", note: "这台电脑上的每个请求：Agent、模型、token 和费用，不含对话内容", tag: "可查看本机用量", madeOn: "Server 现在可查看本机用量", madeOff: "Server 不能再查看本机用量" },
  "zh-TW": { more: "金鑰操作", adv: "進階", head: "本機用量", off: "關閉", on: "開啟", note: "這台電腦上的每個請求：Agent、模型、token 和費用，不含對話內容", tag: "可檢視本機用量", madeOn: "Server 現在可檢視本機用量", madeOff: "Server 不能再檢視本機用量" },
  ja: { more: "キーの操作", adv: "詳細設定", head: "このコンピュータの使用量", off: "オフ", on: "オン", note: "このコンピュータのすべてのリクエスト：エージェント、モデル、トークン、費用。会話内容は含みません", tag: "このコンピュータの使用量を表示可", madeOn: "Server はこのコンピュータの使用量を見られます", madeOff: "Server はこのコンピュータの使用量を見られません" },
  de: { more: "Schlüsselaktionen", adv: "Erweitert", head: "Nutzung dieses Computers", off: "Aus", on: "An", note: "Jede Anfrage hier: Agent, Modell, Tokens und Kosten, nie der Inhalt", tag: "Sieht die Nutzung dieses Computers", madeOn: "Server kann die Nutzung dieses Computers sehen", madeOff: "Server kann die Nutzung dieses Computers nicht sehen" },
  ko: { more: "키 작업", adv: "고급", head: "이 컴퓨터의 사용량", off: "끔", on: "켬", note: "이 컴퓨터의 모든 요청: 에이전트, 모델, 토큰, 비용. 대화 내용은 포함하지 않아요", tag: "이 컴퓨터 사용량 조회 가능", madeOn: "Server 키로 이 컴퓨터의 사용량을 볼 수 있어요", madeOff: "Server 키로 이 컴퓨터의 사용량을 볼 수 없어요" },
};

const keys = () => [
  { id: "air", name: "Air", masked: "sk-magpie-key-…000000", usage: true },
  { id: "server", name: "Server", masked: "sk-magpie-key-…222222" },
  { id: "laptop", name: "Laptop", masked: "sk-magpie-key-…111111", readOnly: true },
  { id: "magpie", name: "Magpie", masked: "sk-magpie-key-…444444", lan: true },
  { id: "ext", name: "Magpie Browser", masked: "sk-magpie-key-…555555", readOnly: true, browser: true },
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 420]) {
    for (const [lang, w] of Object.entries(words)) {
      test(`${engine} ${width} ${lang}: a gateway key is let see this computer's usage and has it taken away`, async (t) => {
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
        const tag = (id) => row(id).locator(".key-usage");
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
        const sets = () => events.filter((e) => e.action === "usage-key").map((e) => e.body);
        const said = (want) => page.waitForFunction((want) => document.querySelector("#status")?.textContent.trim() === want, want);

        // said always, not only on hover
        await page.mouse.move(0, 0);
        assert.equal((await tag("air").textContent()).trim(), w.tag);
        assert.equal(await tag("air").getAttribute("title"), w.note);
        assert.ok(await page.waitForFunction(() => document.querySelector('#gatewayKeys .acc[data-key="air"] .key-usage')?.getBoundingClientRect().width > 0).then(() => true, () => false), "the tag is hidden");
        assert.equal(await tag("server").count(), 0);

        const view = page.locator("#view-gateway");
        const scrolled = async () => [await view.evaluate((v) => v.scrollTop), await page.evaluate(() => window.scrollY)];
        const before = await scrolled();

        await levels("server");
        assert.equal(await level(w.off).getAttribute("aria-checked"), "true", "on with nobody having turned it on");
        assert.equal((await level(w.on).locator(".pm-note").textContent()).trim(), w.note);
        const box = await page.locator(".proto-menu").boundingBox();
        assert.ok(box.x >= 0 && box.x + box.width <= width, "the menu runs out of the window");
        assert.ok(await level(w.on).locator(".pm-note").evaluate((e) => e.scrollWidth <= e.clientWidth + 1), "its line is cut");
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-key-usage.png`) });
        }
        await level(w.on).click();
        await page.waitForFunction(() => !!document.querySelector('#gatewayKeys .acc[data-key="server"] .key-usage'));
        assert.deepEqual(sets(), [{ key: "server", usage: true }]);
        await said(w.madeOn);

        await levels("server");
        assert.equal(await level(w.on).getAttribute("aria-checked"), "true");
        await level(w.off).click();
        await page.waitForFunction(() => !document.querySelector('#gatewayKeys .acc[data-key="server"] .key-usage'));
        assert.deepEqual(sets().at(-1), { key: "server", usage: false });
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
        assert.equal(await item(w.head).count(), 0, "the sharing key is offered it");
        await page.keyboard.press("Escape");
        for (const id of ["laptop", "ext", "magpie"]) assert.equal(await tag(id).count(), 0);
        assert.equal(sets().length, 2);
        assert.deepEqual(await scrolled(), before, "a click moved the page");

        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(over <= 0, `the page scrolls sideways by ${over}px`);
        const rowBox = await row("air").boundingBox(), b = await tag("air").boundingBox();
        assert.ok(b.x >= rowBox.x && b.x + b.width <= rowBox.x + rowBox.width + 1, "the tag runs out of its row");
        assert.equal(await page.locator("select").count(), 0, "no native select");
        assert.deepEqual(errors, []);
      });
    }
  }
}
