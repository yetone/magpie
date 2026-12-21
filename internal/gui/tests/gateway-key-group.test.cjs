// A gateway key's group (Firefox on Discord: a key for each person, set
// up once). The row's menu puts a key in a group, a new one typed in
// place or one there is; the group's name then shows on the row and opens
// the same menu (the app's, no native select), where No group takes it
// out. A key joining takes the group's settings, and a change to one key
// of a group shows on the others (the fixture shares as access.shareGroup
// does). A new key can be made in a group. A read-only key uses no model
// and can't be in one.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

const words = {
  en: { label: "Key group", none: "No group", fresh: "New group…", sessions: "Sessions at once", at: (n) => `${n} sessions at once`, create: "Create" },
  zh: { label: "密钥分组", none: "不分组", fresh: "新建分组…", sessions: "同时会话数", at: (n) => `同时 ${n} 个会话`, create: "创建" },
  "zh-TW": { label: "金鑰分組", none: "不分組", fresh: "新增分組…", sessions: "同時會話數", at: (n) => `同時 ${n} 個會話`, create: "建立" },
  ja: { label: "キーグループ", none: "グループなし", fresh: "新しいグループ…", sessions: "同時セッション数", at: (n) => `同時 ${n} セッション`, create: "作成" },
  de: { label: "Schlüsselgruppe", none: "Keine Gruppe", fresh: "Neue Gruppe…", sessions: "Sitzungen gleichzeitig", at: (n) => `${n} Sitzungen gleichzeitig`, create: "Erstellen" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 420]) {
    for (const [lang, w] of Object.entries(words)) {
      test(`${engine} ${width} ${lang}: keys are put in a group and share its settings`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(6000);
        page.setDefaultNavigationTimeout(60000);
        const events = [], errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", fixture(lang, "light", events, { lan: true, keyHolds: { work: { maxSessions: 3 }, laptop: { readOnly: true } } }));
        await page.goto("http://magpie.test/?view=gateway");
        await page.locator("#gatewayKeys .acc[data-key]").last().waitFor();
        const row = (id) => page.locator(`#gatewayKeys .acc[data-key="${id}"]`);
        const badge = (id) => row(id).locator(".key-group");
        const item = (name) => page.locator(".proto-menu .pm-item", { has: page.locator(".pm-name", { hasText: new RegExp(`^${name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}$`) }) });
        const sent = () => events.filter((e) => e.action === "group-key").map((e) => e.body);
        const text = async (sel, want) => page.waitForFunction(([sel, want]) => (document.querySelector(sel)?.textContent ?? "") === want, [sel, want]);
        const fromMenu = async (id, label) => {
          await row(id).locator(".gw-key-more").click();
          await page.locator(".row-menu").getByRole("menuitem", { name: label, exact: true }).click();
          await page.locator(".proto-menu").waitFor();
        };
        const view = page.locator("#view-gateway");
        const scrolled = async () => [await view.evaluate((v) => v.scrollTop), await page.evaluate(() => window.scrollY)];
        const before = await scrolled();

        // no group: nothing on the row; a read-only key isn't offered one
        await page.mouse.move(0, 0);
        assert.equal(await badge("work").count(), 0, "a key in no group adds nothing to its row");
        await row("laptop").locator(".gw-key-more").click();
        assert.equal(await page.locator(".row-menu").getByRole("menuitem", { name: w.label, exact: true }).count(), 0, "a read-only key uses no model");
        await page.keyboard.press("Escape");

        // a new group, its name typed in place
        await fromMenu("work", w.label);
        assert.equal((await page.locator(".proto-menu .pm-head").textContent()).trim(), w.label);
        assert.equal(await item(w.none).count(), 1);
        await item(w.fresh).click();
        const box = row("work").locator("input.key-group-in");
        await box.fill("  Design team ");
        await box.press("Enter");
        await text(`#gatewayKeys .acc[data-key="work"] .key-group`, "Design team");
        assert.deepEqual(sent(), [{ key: "work", group: "Design team" }]);
        assert.equal(await badge("work").getAttribute("aria-label"), w.label);
        assert.equal(await badge("work").evaluate((b) => getComputedStyle(b).opacity), "1");

        // another key joins the group from its menu and takes its settings
        await fromMenu("server", w.label);
        await item("Design team").click();
        await text(`#gatewayKeys .acc[data-key="server"] .key-group`, "Design team");
        assert.deepEqual(sent().at(-1), { key: "server", group: "Design team" });
        await text(`#gatewayKeys .acc[data-key="server"] .key-sessions`, w.at(3));

        // a change to one key of the group shows on the other
        await fromMenu("server", w.sessions);
        await item("2").click();
        await text(`#gatewayKeys .acc[data-key="work"] .key-sessions`, w.at(2));
        await text(`#gatewayKeys .acc[data-key="server"] .key-sessions`, w.at(2));

        // a new key made in the group
        await page.locator("#addGatewayKey").click();
        const pick = page.locator("#gatewayKeys .adding .key-group-draft");
        assert.equal(await pick.textContent(), w.none);
        await pick.click();
        await item("Design team").click();
        assert.equal(await pick.textContent(), "Design team");
        await page.locator("#gatewayKeys .adding input").first().fill("Alice");
        await page.locator("#gatewayKeys .adding").getByRole("button", { name: w.create, exact: true }).click();
        await page.locator('#gatewayKeys .acc[data-key="new-key-1"]').waitFor();
        assert.deepEqual(events.filter((e) => e.action === "add-key").map((e) => e.body), [{ name: "Alice", group: "Design team" }]);
        await text(`#gatewayKeys .acc[data-key="new-key-1"] .key-group`, "Design team");
        await text(`#gatewayKeys .acc[data-key="new-key-1"] .key-sessions`, w.at(2));

        // No group, from the badge, takes the key out
        await badge("server").click();
        await item(w.none).click();
        await page.waitForFunction(() => !document.querySelector(`#gatewayKeys .acc[data-key="server"] .key-group`));
        assert.deepEqual(sent().at(-1), { key: "server", group: "" });

        assert.deepEqual(await scrolled(), before, "a click moved the page");
        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(over <= 0, `the page scrolls sideways by ${over}px`);
        const rowBox = await row("work").boundingBox(), b = await badge("work").boundingBox();
        assert.ok(b.x >= rowBox.x && b.x + b.width <= rowBox.x + rowBox.width + 1, "the badge runs out of its row");
        assert.equal(await page.locator("select").count(), 0, "no native select");
        const lefts = await page.locator("#gatewayKeys .key-group").evaluateAll((els) => els.map((e) => getComputedStyle(e).borderLeftStyle));
        assert(lefts.every((s) => s === "none"), "a coloured left border");
        const missing = await page.evaluate(() => [
          "Key group", "Group name", "No group", "New group…", "{who}: in group {group}", "{who}: in no group",
          "Shares its models, accounts, MCP servers, limits and request settings with the other keys of this group; each key counts its own usage",
        ].flatMap((k) => ["zh", "zh-TW", "ja", "de", "ko"].filter((l) => !I18N[l][k]).map((l) => `${l}: ${k}`)));
        assert.deepEqual(missing, [], "every string has its translations");
        assert.deepEqual(errors, []);
      });
    }
  }
}
