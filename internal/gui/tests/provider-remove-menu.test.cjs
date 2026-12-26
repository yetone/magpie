// Run with Node's test runner and Playwright on the module path; see README.md.
// A provider is removed from the list, without opening its editor
// (@Mon01759765219 on X: an API-key provider, one under "Turned off" too,
// was removed only from the editor's bottom-left corner). A row's
// right-click menu ends in Remove, on a provider that is on and on one
// switched off; it asks the editor's own question first, removes nothing
// on Cancel, and on Remove posts provider/delete for that provider alone.
// The rows look as they did: no button is added to them. One a setting is
// on a model of (#11601) stays, and the status names the setting in the
// page's words, removed alone or with others from Select. In every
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

function serve(lang, deleted, used) {
  let list = Array.from({ length: 4 }, (_, i) => provider(i, i === 3));
  const providers = () => ({ providers: list, presets: [], excluded: [], gateway: { running: true, window: true } });
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/provider/delete") {
      const { id } = route.request().postDataJSON();
      deleted.push(id);
      if (used?.[0].id === id) return json({ error: "Provider 1 is used by Settings › Models › Image recognition", used: JSON.stringify(used) }, 400);
      list = list.filter((p) => p.id !== id);
      return json(providers());
    }
    if (url.pathname === "/api/providers/delete") {
      const { ids } = route.request().postDataJSON();
      list = list.filter((p) => !ids.includes(p.id) || p.id === used[0].id);
      return json({ ...providers(), unremoved: [{ id: used[0].id, error: "Provider 1 is used by Settings › Models › Image recognition", used }] });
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
// what the status says of a provider kept for the settings on it, and of the
// one that went beside it
const kept = {
  en: ["Provider 1 is used by Settings › Models › Image recognition, Agents › Codex compaction model: pick another model there first", "Provider 0 removed"],
  zh: ["Provider 1 正用于：设置 › 模型 › 识图模型、Agent › Codex 压缩模型。请先在那里换一个模型", "已移除 Provider 0"],
  "zh-TW": ["Provider 1 正用於：設定 › 模型 › 識圖模型、Agent › Codex 壓縮模型。請先在那裡換一個模型", "已移除 Provider 0"],
  ja: ["Provider 1 は 設定 › モデル › 画像認識、エージェント › Codex 圧縮モデル で使われています。先にそちらで別のモデルを選んでください", "Provider 0 を削除しました"],
  de: ["Provider 1 wird noch verwendet: Einstellungen › Modelle › Bilderkennung, Agenten › Codex Komprimierungsmodell. Dort zuerst ein anderes Modell wählen", "Provider 0 entfernt"],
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

    test(`${engine} ${lang}: a provider a setting is on stays, and the status names the setting`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const used = [{ id: "p1", name: "Provider 1", places: [{ label: "Image recognition", in: ["Settings", "Models"] }, { agent: "Codex", label: "compaction model", in: ["Agents"] }] }];
      for (const width of [420, 980]) {
        const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], deleted = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, deleted, used));
        await page.goto("http://magpie.test/?view=providers");
        const row = (id) => page.locator(`#providers .row.provider[data-id="${id}"]`);
        const says = (text) => page.waitForFunction((s) => document.querySelector("#status").textContent.includes(s), text)
          .catch(async () => assert.equal(await page.locator("#status").textContent(), text));
        await row("p1").waitFor();

        // alone, from its menu
        await row("p1").locator(".who").click({ button: "right" });
        await page.locator(".row-menu .rm-item").last().click();
        await page.locator("dialog.action-confirm button.danger-fill").click();
        await says(kept[lang][0]);
        assert.deepEqual(deleted, ["p1"]);
        assert.deepEqual(await ids(page, "#providers"), ["p0", "p1", "p2"]);
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-provider-in-use.png`) });
        }

        // with another, which goes; it stays picked
        await page.locator("#pvSelect").click();
        await row("p0").click();
        await row("p1").click();
        await page.locator("#pvSel .pv-remove").click();
        await page.locator("dialog.action-confirm button.danger-fill").click();
        await says(kept[lang][1] + " · " + kept[lang][0]);
        assert.deepEqual(await ids(page, "#providers"), ["p1", "p2"]);
        assert.equal(await page.locator("#providers .row.pv-pick.picked").count(), 1);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth), true, "no sideways scroll");
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-providers-in-use.png`) });
        assert.deepEqual(errors, []);
        await page.context().close();
      }
    });
  }
}
