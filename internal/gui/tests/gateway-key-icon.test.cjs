// A gateway key's icon (chen on Discord): "Icon" in the key's ⋯ menu opens
// magpie's own icons and the way to a picture of the user's; the row then
// shows it before the name. With one key showing an icon the others show
// the plain box, so the names stay in line; with none, no row has one.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

const words = {
  en: { item: "Icon", find: "Find an icon…", own: "Choose a picture…", none: "Default", cancel: "Cancel" },
  zh: { item: "图标", find: "查找图标…", own: "选择图片…", none: "默认", cancel: "取消" },
  "zh-TW": {}, ja: {}, de: {}, ko: {},
};
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64");

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) for (const width of [1000, 420]) {
    test(`${engine} ${lang} ${width}: a gateway key takes an icon and gives it up`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(6000);
      page.setDefaultNavigationTimeout(60000);
      const events = [], errors = [], pictures = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", fixture(lang, "light", events, { lan: true }));
      await page.route("**/api/icons", (route) => {
        pictures.push(route.request().postDataJSON().data);
        return route.fulfill({ json: { icon: "file:0123456789abcdef.png" } });
      });
      await page.route("**/api/icons/*", (route) => route.fulfill({ contentType: "image/png", body: PNG }));
      await page.goto("http://magpie.test/?view=gateway");
      await page.locator("#gatewayKeys .acc[data-key]").last().waitFor();
      const word = (en) => page.evaluate((en) => t(en), en);
      for (const [k, en] of Object.entries({ item: "Icon", find: "Find an icon…", own: "Choose a picture…", none: "Default", cancel: "Cancel" })) {
        const said = await word(en);
        if (w[k]) assert.equal(said, w[k]);
        else assert.notEqual(said, en === "Icon" && lang === "de" ? "" : en, `${lang} has no word for ${en}`);
        w[k] = said;
      }
      const row = (id) => page.locator(`#gatewayKeys .acc[data-key="${id}"]`);
      const ask = page.locator("#modal .key-icon");
      const sent = () => events.filter((e) => e.action === "icon-key").map((e) => e.body);
      const open = async (id) => {
        await row(id).hover();
        await row(id).locator(".gw-key-more").click();
        await page.locator(".row-menu").getByRole("menuitem", { name: w.item, exact: true }).click();
        await ask.waitFor();
      };
      const icons = () => page.locator("#gatewayKeys .acc[data-key] > .ic").count();
      // the names' left edges: one line down the list
      const lefts = async () => new Set(await page.locator("#gatewayKeys .acc[data-key] > .rename").evaluateAll((l) => l.map((e) => Math.round(e.getBoundingClientRect().left))));

      assert.equal(await icons(), 0, "a list with no icon set shows none");

      // one of magpie's own, found by its name
      await open("server");
      assert.equal(await ask.getByRole("button", { name: w.none, exact: true }).count(), 0, "nothing to give up yet");
      const find = ask.getByRole("textbox", { name: w.find, exact: true });
      assert.equal(await find.evaluate((e) => e === document.activeElement), true);
      const all = await ask.locator(".icon-grid button").count();
      assert.ok(all > 20, `${all} icons to pick from`);
      const box = await ask.boundingBox();
      assert.ok(box.x >= 0 && box.x + box.width <= width + 1, `the dialog runs out of the window: ${JSON.stringify(box)}`);
      if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/key-icon-${engine}-${lang}-${width}-ask.png` });
      await find.fill("github");
      assert.ok(await ask.locator(".icon-grid button:visible").count() < all);
      await ask.locator('.icon-grid button[title="github"]').click();
      await ask.waitFor({ state: "detached" });
      assert.deepEqual(sent(), [{ key: "server", icon: "github" }]);
      assert.equal(await icons(), 3, "every key shows one now");
      assert.equal((await lefts()).size, 1, "the names are out of line");
      const size = await row("server").locator(":scope > .ic").boundingBox();
      assert.deepEqual([Math.round(size.width), Math.round(size.height)], [16, 16]);
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "the page scrolls sideways");
      if (process.env.SHOTS) await page.locator("#gatewayKeys").screenshot({ path: `${process.env.SHOTS}/key-icon-${engine}-${lang}-${width}.png` });

      // a picture of the user's
      await open("work");
      const chooser = page.waitForEvent("filechooser");
      await ask.getByRole("button", { name: w.own, exact: true }).click();
      await (await chooser).setFiles({ name: "me.png", mimeType: "image/png", buffer: PNG });
      await ask.waitFor({ state: "detached" });
      assert.deepEqual(pictures, [PNG.toString("base64")]);
      assert.deepEqual(sent().at(-1), { key: "work", icon: "file:0123456789abcdef.png" });

      // Cancel and Escape send nothing; Default gives the icon up
      await open("work");
      await ask.getByRole("button", { name: w.cancel, exact: true }).click();
      await ask.waitFor({ state: "detached" });
      await open("work");
      await page.keyboard.press("Escape");
      await ask.waitFor({ state: "detached" });
      assert.equal(sent().length, 2);
      for (const id of ["work", "server"]) {
        await open(id);
        await ask.getByRole("button", { name: w.none, exact: true }).click();
        await ask.waitFor({ state: "detached" });
      }
      assert.deepEqual(sent().slice(2), [{ key: "work", icon: "" }, { key: "server", icon: "" }]);
      assert.equal(await icons(), 0);
      assert.deepEqual(errors, []);
    });
  }
}
