// Run with Node's test runner and Playwright on the module path; see README.md.
// A provider is removed from the list, without opening its editor
// (@Mon01759765219 on X: an API-key provider, one under "Turned off" too,
// was removed only from the editor's bottom-left corner). A row's
// right-click menu ends in Remove, on a provider that is on and on one
// switched off; it asks the editor's own question first, removes nothing
// on Cancel, and on Remove posts provider/delete for that provider alone.
// The rows look as they did: no button is added to them. In every
// language, Chromium and WebKit. MAGPIE_ASSETS runs it on other assets
// (the old ones, to see it fail).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const provider = (i, off) => ({
  id: "p" + i, name: "Provider " + i, icon: "generic", chat: "https://p" + i + ".example.com/v1", responses: "", anthropic: "", catalog: "",
  host: "p" + i + ".example.com", models: [{ id: "model-" + i, name: "Model " + i, on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…" + i }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", off,
});

function serve(lang, deleted) {
  let list = Array.from({ length: 4 }, (_, i) => provider(i, i === 3));
  const providers = () => ({ providers: list, presets: [], excluded: [], gateway: { running: true, window: true } });
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/provider/delete") {
      const { id } = route.request().postDataJSON();
      deleted.push(id);
      list = list.filter((p) => p.id !== id);
      return json(providers());
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { remove: "Remove", ask: "Remove Provider 1?", cancel: "Cancel" },
  zh: { remove: "移除", ask: "移除 Provider 1？", cancel: "取消" },
  "zh-TW": { remove: "移除", ask: "移除 Provider 1？", cancel: "取消" },
  ja: { remove: "削除", ask: "Provider 1 を削除しますか？", cancel: "キャンセル" },
  de: { remove: "Entfernen", ask: "Provider 1 entfernen?", cancel: "Abbrechen" },
};
const ids = (page, sel) => page.locator(sel + " > .row.provider").evaluateAll((rs) => rs.map((r) => r.dataset.id));
const menuNames = (page) => page.locator(".row-menu .rm-item .rm-name").allTextContents();

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    const w = words[lang];
    test(`${engine} ${lang}: a provider's right-click menu removes it, on or switched off`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 900, height: 560 }, reducedMotion: "reduce" })).newPage();
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-provider-remove-menu.png`) });
        }
        await browser.close();
      });
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], deleted = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, deleted));

      await page.goto("http://magpie.test/?view=providers");
      await page.locator("#providers .row.provider[data-id]").first().waitFor();
      assert.deepEqual(await ids(page, "#providers"), ["p0", "p1", "p2"]);
      // the row holds no Remove of its own
      assert.equal(await page.locator("#providers .row.provider button.danger, #providers .row.provider .rm-item").count(), 0);

      // a provider on: Remove ends its menu, and Cancel keeps it
      await page.locator('#providers .row.provider[data-id="p1"] .who').click({ button: "right" });
      await page.locator(".row-menu").waitFor();
      assert.equal((await menuNames(page)).at(-1), w.remove, "Remove ends the menu");
      await page.locator(".row-menu .rm-item").last().click();
      const ask = page.locator("dialog.action-confirm");
      await ask.waitFor();
      assert.equal((await ask.locator("h2").textContent()).trim(), w.ask);
      await ask.locator("button", { hasText: w.cancel }).click();
      await page.waitForTimeout(200);
      assert.deepEqual(deleted, [], "Cancel removes nothing");
      assert.equal(await page.locator("#editor .editor, .editor").count(), 0, "the editor stays closed");

      // and Remove, past the question, removes it alone
      await page.locator('#providers .row.provider[data-id="p1"] .who').click({ button: "right" });
      await page.locator(".row-menu .rm-item").last().click();
      await ask.waitFor();
      await ask.locator("button.danger-fill").click();
      await page.waitForFunction(() => !document.querySelector('#providers .row.provider[data-id="p1"]'));
      assert.deepEqual(deleted, ["p1"]);
      assert.deepEqual(await ids(page, "#providers"), ["p0", "p2"]);

      // a provider switched off, under the fold: Move to group, then Remove
      await page.locator("#foldOff").click();
      await page.locator('#offProviders .row.provider[data-id="p3"]').waitFor();
      await page.locator('#offProviders .row.provider[data-id="p3"] .who').click({ button: "right" });
      await page.locator(".row-menu").waitFor();
      assert.equal((await menuNames(page)).at(-1), w.remove);
      await page.locator(".row-menu .rm-item").last().click();
      await ask.waitFor();
      await ask.locator("button.danger-fill").click();
      await page.waitForFunction(() => !document.querySelector('#offProviders .row.provider[data-id="p3"]'));
      assert.deepEqual(deleted, ["p1", "p3"]);
      assert.deepEqual(errors, []);
    });
  }
}
