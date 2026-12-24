// A gateway key is given the management API (/v1/magpie/admin/, #6307,
// ljayic on X) from its row's menu, under Advanced: off, from this
// computer or from any. A key that can manage magpie says so in its row.
// Beside it, Advanced lets a key's agents on other computers read and
// save Magpie Memory (Niapyaya on X), and such a key says so in its row.
// Advanced also sets which models the key's /v1/models lists: chat
// models alone, or image and video models too, for an app that can't ask
// for them (hanzai on Discord).
// A read-only key and Magpie Browser's can't hold any of them, so their
// menus don't offer them. The sharing key can't either, but Advanced is
// where Magpie Memory is looked for (Kautism on Discord), so its Advanced
// shows Magpie Memory off, saying why, and of the rest only what it can
// hold: Effort.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const words = {
  en: { lanWhy: "The sharing key is given to agents, so it can't use memory from other computers: add a key for that", memTip: "This key's agents on other computers can read and save Magpie Memory, and are given the Library's skills, while magpie is shared", more: "Key actions", adv: "Advanced", head: "Management API", off: "Off", local: "From this computer", any: "From any computer", tag: "Manages magpie", madeLocal: "Server can manage magpie from this computer", madeOff: "Server can't manage magpie", mem: "Magpie Memory", memTag: "Memory from any computer", memOn: "Server can read and save Magpie Memory from any computer", memOff: "Server uses Magpie Memory from this computer only", list: "Models listed", chat: "Chat models", media: "Image and video models too", listOn: "Server lists image and video models too", listOff: "Server lists chat models" },
  zh: { lanWhy: "共享密钥会交给 Agent 使用，不能在其他电脑上用记忆：请为此另加一个密钥", memTip: "共享 magpie 时，其他电脑上用这个密钥的 Agent 可以读写 Magpie Memory，也能拿到资源库里的技能", more: "密钥操作", adv: "高级", head: "管理 API", off: "关闭", local: "仅限本机", any: "任何电脑均可", tag: "可管理 magpie", madeLocal: "Server 现在可在本机管理 magpie", madeOff: "Server 不再能管理 magpie", mem: "Magpie Memory", memTag: "任何电脑可用记忆", memOn: "Server 现在可在任何电脑上读写 Magpie Memory", memOff: "Server 只在本机使用 Magpie Memory", list: "列出的模型", chat: "对话模型", media: "也列出图像和视频模型", listOn: "Server 现在也列出图像和视频模型", listOff: "Server 只列出对话模型" },
  "zh-TW": { lanWhy: "共享金鑰會交給 Agent 使用，不能在其他電腦上用記憶：請為此另加一個金鑰", memTip: "共享 magpie 時，其他電腦上用這個金鑰的 Agent 可以讀寫 Magpie Memory，也能取得資源庫裡的技能", more: "金鑰操作", adv: "進階", head: "管理 API", off: "關閉", local: "僅限本機", any: "任何電腦均可", tag: "可管理 magpie", madeLocal: "Server 現在可在本機管理 magpie", madeOff: "Server 不再能管理 magpie", mem: "Magpie Memory", memTag: "任何電腦可用記憶", memOn: "Server 現在可在任何電腦上讀寫 Magpie Memory", memOff: "Server 只在本機使用 Magpie Memory", list: "列出的模型", chat: "對話模型", media: "也列出圖像和影片模型", listOn: "Server 現在也列出圖像和影片模型", listOff: "Server 只列出對話模型" },
  ja: { lanWhy: "共有キーはエージェントに渡されるため、ほかのコンピュータからメモリーを使えません。そのためのキーを追加してください", memTip: "magpie を共有している間、ほかのコンピュータでこのキーを使うエージェントが Magpie Memory を読み書きでき、ライブラリのスキルも受け取れます", more: "キーの操作", adv: "詳細設定", head: "管理 API", off: "オフ", local: "このコンピュータから", any: "どのコンピュータからでも", tag: "magpie を管理", madeLocal: "Server はこのコンピュータから magpie を管理できます", madeOff: "Server は magpie を管理できなくなりました", mem: "Magpie Memory", memTag: "どこからでもメモリー", memOn: "Server はどのコンピュータからでも Magpie Memory を読み書きできます", memOff: "Server はこのコンピュータでのみ Magpie Memory を使います", list: "一覧に載せるモデル", chat: "チャットモデル", media: "画像・動画モデルも", listOn: "Server は画像・動画モデルも一覧に載せます", listOff: "Server はチャットモデルだけを一覧に載せます" },
  de: { lanWhy: "Der Freigabeschlüssel wird an Agenten gegeben und kann Memory daher nicht von anderen Computern nutzen: Füge dafür einen Schlüssel hinzu", memTip: "Agents auf anderen Computern können mit diesem Schlüssel Magpie Memory lesen und speichern und erhalten die Skills der Bibliothek, solange magpie geteilt ist", more: "Schlüsselaktionen", adv: "Erweitert", head: "Verwaltungs-API", off: "Aus", local: "Von diesem Computer", any: "Von jedem Computer", tag: "Verwaltet magpie", madeLocal: "Server kann magpie von diesem Computer aus verwalten", madeOff: "Server kann magpie nicht mehr verwalten", mem: "Magpie Memory", memTag: "Memory von jedem Computer", memOn: "Server kann Magpie Memory von jedem Computer aus lesen und speichern", memOff: "Server nutzt Magpie Memory nur von diesem Computer aus", list: "Gelistete Modelle", chat: "Chat-Modelle", media: "Auch Bild- und Videomodelle", listOn: "Server listet jetzt auch Bild- und Videomodelle", listOff: "Server listet nur Chat-Modelle" },
};

const keys = () => [
  { id: "ops", name: "Ops", masked: "sk-magpie-key-…000000", admin: "any", memory: true },
  { id: "server", name: "Server", masked: "sk-magpie-key-…222222" },
  { id: "laptop", name: "Laptop", masked: "sk-magpie-key-…111111", readOnly: true },
  { id: "magpie", name: "Magpie", masked: "sk-magpie-key-…444444", lan: true },
  { id: "ext", name: "Magpie Browser", masked: "sk-magpie-key-…555555", readOnly: true, browser: true },
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 420]) {
    for (const [lang, w] of Object.entries(words)) {
      test(`${engine} ${width} ${lang}: a gateway key is given the management API and has it taken away`, async (t) => {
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
        // the page draws its keys again once its settings are in (renderGatewayOwn):
        // a row read before then can be the one replaced (#9099)
        await settingsDrawn(page);
        await page.locator("#gatewayKeys .acc[data-key]").last().waitFor();
        const row = (id) => page.locator(`#gatewayKeys .acc[data-key="${id}"]`);
        const tag = (id) => row(id).locator(".key-admin");
        const item = (name) => page.locator(".row-menu [role=menuitem]").filter({ hasText: name });
        const level = (name) => page.locator(".proto-menu .pm-item").filter({ has: page.locator(".pm-name", { hasText: new RegExp(`^${name}$`) }) });
        const menu = async (id) => {
          await row(id).hover();
          await row(id).getByRole("button", { name: w.more, exact: true }).click();
          await page.locator(".row-menu").waitFor();
        };
        const levels = async (id, head = w.head) => {
          await menu(id);
          await item(w.adv).click();
          await item(head).click();
          await page.locator(".proto-menu").waitFor();
          assert.equal((await page.locator(".proto-menu .pm-head").textContent()).trim(), head);
        };
        const memTag = (id) => row(id).locator(".key-memory");
        const memories = () => events.filter((e) => e.action === "memory-key").map((e) => e.body);
        const admins = () => events.filter((e) => e.action === "admin-key").map((e) => e.body);
        const listed = () => events.filter((e) => e.action === "kinds-key").map((e) => e.body);

        // a key that can manage magpie says so always, not only on hover
        await page.mouse.move(0, 0);
        assert.equal((await tag("ops").textContent()).trim(), w.tag);
        // read in one look at the row as drawn last: boundingBox after the
        // read above can find the row just replaced, and read null (#9099)
        assert.ok(await page.waitForFunction(() => document.querySelector('#gatewayKeys .acc[data-key="ops"] .key-admin')?.getBoundingClientRect().width > 0).then(() => true, () => false), "the tag is hidden");
        assert.ok((await tag("ops").getAttribute("title")).length > 10, "the tag says what it means");
        assert.equal(await tag("server").count(), 0);

        const view = page.locator("#view-gateway");
        const scrolled = async () => [await view.evaluate((v) => v.scrollTop), await page.evaluate(() => window.scrollY)];
        const before = await scrolled();

        // folded: the levels aren't in the row menu itself
        await menu("server");
        assert.equal(await page.locator(".row-menu").getByText(w.local, { exact: true }).count(), 0);
        await page.keyboard.press("Escape");
        await levels("server");
        assert.equal(await level(w.off).getAttribute("aria-checked"), "true");
        assert.equal(await level(w.any).getAttribute("aria-checked"), "false");
        await level(w.local).click();
        await page.waitForFunction(() => !!document.querySelector('#gatewayKeys .acc[data-key="server"] .key-admin'));
        assert.deepEqual(admins(), [{ key: "server", admin: "local" }]);
        assert.equal((await page.locator("#status").textContent()).trim(), w.madeLocal);

        await levels("server");
        assert.equal(await level(w.local).getAttribute("aria-checked"), "true");
        await level(w.off).click();
        await page.waitForFunction(() => !document.querySelector('#gatewayKeys .acc[data-key="server"] .key-admin'));
        assert.deepEqual(admins().at(-1), { key: "server", admin: "" });
        assert.equal((await page.locator("#status").textContent()).trim(), w.madeOff);

        // the level a key has is ticked
        await levels("ops");
        assert.equal(await level(w.any).getAttribute("aria-checked"), "true");
        await page.keyboard.press("Escape");

        // Magpie Memory from other computers: off unless given, and said
        // in the row while on
        assert.equal((await memTag("ops").textContent()).trim(), w.memTag);
        assert.equal(await memTag("ops").getAttribute("title"), w.memTip, "the memory tag says what it gives");
        assert.equal(await memTag("server").count(), 0);
        await levels("server", w.mem);
        assert.equal(await level(w.local).getAttribute("aria-checked"), "true");
        await level(w.any).click();
        await page.waitForFunction(() => !!document.querySelector('#gatewayKeys .acc[data-key="server"] .key-memory'));
        assert.deepEqual(memories(), [{ key: "server", memory: true }]);
        assert.equal((await page.locator("#status").textContent()).trim(), w.memOn);
        await levels("server", w.mem);
        assert.equal(await level(w.any).getAttribute("aria-checked"), "true");
        await level(w.local).click();
        await page.waitForFunction(() => !document.querySelector('#gatewayKeys .acc[data-key="server"] .key-memory'));
        assert.deepEqual(memories().at(-1), { key: "server", memory: false });
        assert.equal((await page.locator("#status").textContent()).trim(), w.memOff);

        // the models a key's /v1/models lists: chat models unless set
        await levels("server", w.list);
        assert.equal(await level(w.chat).getAttribute("aria-checked"), "true");
        assert.equal(await level(w.media).getAttribute("aria-checked"), "false");
        await level(w.media).click();
        await page.waitForFunction((want) => document.querySelector("#status")?.textContent.trim() === want, w.listOn);
        assert.deepEqual(listed(), [{ key: "server", kinds: true }]);
        await levels("server", w.list);
        assert.equal(await level(w.media).getAttribute("aria-checked"), "true");
        await level(w.chat).click();
        await page.waitForFunction((want) => document.querySelector("#status")?.textContent.trim() === want, w.listOff);
        assert.deepEqual(listed().at(-1), { key: "server", kinds: false });

        // the sharing key's Advanced has Magpie Memory off, and says why, and
        // the efforts it can be held to
        await menu("magpie");
        await item(w.adv).click();
        await page.waitForFunction((n) => [...document.querySelectorAll(".row-menu [role=menuitem]")].some((b) => b.textContent.includes(n)), w.mem);
        assert.deepEqual(await page.locator(".row-menu [role=menuitem]").evaluateAll((bs) => bs.map((b) => b.querySelector(".rm-name").firstChild.textContent.trim())), [await page.evaluate(() => t("Effort")), w.mem], "the sharing key's Advanced offers what it can't hold");
        const lanMem = item(w.mem);
        assert.equal(await lanMem.isDisabled(), true, "Magpie Memory is on offer on the sharing key");
        assert.equal((await lanMem.locator(".rm-why").textContent()).trim(), w.lanWhy);
        assert.equal(await lanMem.getAttribute("title"), w.lanWhy);
        await lanMem.click({ force: true });
        assert.equal(await page.locator(".proto-menu").count(), 0, "Magpie Memory opened on the sharing key");
        await page.keyboard.press("Escape");
        assert.equal(await memTag("magpie").count(), 0);
        assert.equal(await tag("magpie").count(), 0);

        // keys that can't hold it aren't offered it
        for (const id of ["laptop", "ext"]) {
          await menu(id);
          assert.equal(await item(w.adv).count(), 0, `${id} offers the management API`);
          await page.keyboard.press("Escape");
          assert.equal(await tag(id).count(), 0);
          assert.equal(await memTag(id).count(), 0);
        }
        assert.equal(admins().length, 2);
        assert.equal(memories().length, 2);
        assert.equal(listed().length, 2);
        assert.deepEqual(await scrolled(), before, "a click moved the page");

        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(over <= 0, `the page scrolls sideways by ${over}px`);
        const rowBox = await row("ops").boundingBox(), b = await tag("ops").boundingBox();
        assert.ok(b.x >= rowBox.x && b.x + b.width <= rowBox.x + rowBox.width + 1, "the tag runs out of its row");
        assert.equal(await page.locator("select").count(), 0, "no native select");
        const borders = await page.locator("#gatewayKeys .key-admin, #gatewayKeys .key-memory").evaluateAll((els) => els.map((e) => {
          const c = getComputedStyle(e);
          return { left: c.borderLeftStyle, right: c.borderRightStyle, leftColor: c.borderLeftColor, rightColor: c.borderRightColor };
        }));
        for (const b of borders) assert(b.left === "none" || (b.left === b.right && b.leftColor === b.rightColor), `a coloured left border: ${JSON.stringify(b)}`);
        assert.deepEqual(errors, []);
      });
    }
  }
}
