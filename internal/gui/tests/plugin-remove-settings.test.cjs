// Run with Node's test runner and Playwright on the module path; see README.md.
// A removed plugin's options are kept for when it is installed again, a key
// typed on its page among them, and Remove didn't say so. Its dialog has a
// tick box for a plugin with options, which deletes them too: off when it
// opens, reached by Tab both ways round, and forgotten when the dialog is
// cancelled. Ticked, plugins/remove is sent all: true with the spec; not
// ticked, or for a plugin with no options (which has no box), the spec
// alone. The sidebar tab's Remove asks the same. At 1200px and 420px, in
// every language, on Chromium and WebKit; `MAGPIE_ASSETS` points at older
// assets to see it fail, `BROWSER`, `LANGS` and `WIDTHS` narrow a run. The
// API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1200, 420];

const W = {
  en: { yes: "Remove", no: "Cancel", also: "Delete its settings too, any keys in them included. Otherwise they are kept for when you install it again" },
  zh: { yes: "移除", no: "取消", also: "同时删除它的设置，包括里面的密钥。不勾选就会保留，重新安装后还在" },
  "zh-TW": { yes: "移除", no: "取消", also: "同時刪除它的設定，包括裡面的金鑰。不勾選就會保留，重新安裝後還在" },
  ja: { yes: "削除", no: "キャンセル", also: "設定も削除する（その中のキーも含む）。チェックしなければ残り、もう一度インストールすると元に戻ります" },
  de: { yes: "Entfernen", no: "Abbrechen", also: "Auch ihre Einstellungen löschen, samt allen Schlüsseln darin. Sonst bleiben sie für eine erneute Installation erhalten" },
  ko: { yes: "제거", no: "취소", also: "설정도 삭제해요. 그 안의 키도 포함돼요. 선택하지 않으면 남아 있어 다시 설치하면 그대로예요" },
};
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(W);

const MIX = "@acme/opencode-mix", PLAIN = "@acme/opencode-plain";
function server(lang, asked) {
  const installed = [
    { spec: MIX, ownName: "Mix", version: "1.0.0", providers: [], page: true, options: { keys: { tavily: "tvly-typed" } } },
    { spec: PLAIN, ownName: "Plain", version: "1.0.0", providers: [], page: true },
  ];
  const pageOf = (e) => {
    const n = e.ownName.toLowerCase();
    return { spec: e.spec, name: e.spec, key: "plugin-" + n, title: e.ownName, reads: [], url: `/_magpie/plugin/${"a".repeat(32)}/${n}.html` };
  };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.3.0", plugins: installed });
    if (url.pathname === "/api/plugins/remove") { asked.push(req.postDataJSON()); return json({ bun: true, bunVersion: "1.3.0", plugins: installed }); }
    if (url.pathname === "/api/plugin-pages") return json(installed.filter((e) => e.page).map(pageOf));
    if (url.pathname === "/api/plugin-panels") return json([]);
    if (url.pathname.startsWith("/_magpie/plugin/")) return route.fulfill({ contentType: "text/html", body: "<!doctype html><p>page</p>" });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const dialog = (page) => page.locator("dialog.action-confirm[open]");
const frames = (page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Remove can delete a plugin's settings too`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) for (const width of widths) await t.test(`${lang} ${width}px`, async () => {
      const w = W[lang], asked = [];
      const context = await browser.newContext({ viewport: { width, height: 760 } });
      const page = await context.newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, asked));
      await page.goto("http://magpie.test/");
      await page.locator('#nav button[data-view="plugin-mix"]').waitFor({ state: "attached" });
      await page.evaluate(() => { window.pluginTabTo?.("installed", true); return show("plugins"); });
      await page.locator(`#view-plugins .pm-row[data-spec="${MIX}"]`).waitFor();
      const tick = dialog(page).locator('input[type="checkbox"]');
      const button = (name) => dialog(page).locator(".bar button", { hasText: name });
      const ask = async (spec) => {
        await page.locator(`#view-plugins .pm-row[data-spec="${spec}"]`).locator("button", { hasText: new RegExp("^" + w.yes + "$") }).click();
        await dialog(page).waitFor();
        await frames(page);
      };
      const shut = () => dialog(page).waitFor({ state: "detached" });
      // what has the focus, of the dialog's box and its two buttons
      const focused = () => page.evaluate(() => { const a = document.activeElement; return !a?.closest("dialog.action-confirm") ? "elsewhere" : a.type === "checkbox" ? "tick" : a.innerText.trim(); });

      // with no options there is nothing to keep: no box, as before
      await ask(PLAIN);
      assert.equal(await tick.count(), 0, "no box");
      await button(w.yes).click();
      await shut();
      assert.deepEqual(asked.splice(0), [{ spec: PLAIN }]);

      // with some, the box says they are kept unless it is ticked; it is off,
      // the dialog opens on Cancel, and both fit the window
      await ask(MIX);
      assert.equal(await tick.count(), 1);
      assert.equal(await tick.isChecked(), false, "off when it opens");
      assert.equal((await dialog(page).locator("label").innerText()).trim(), w.also);
      assert.equal(await focused(), w.no, "the dialog opens on Cancel");
      const fits = await dialog(page).evaluate((d) => { const b = d.getBoundingClientRect(), l = d.querySelector("label").getBoundingClientRect(); return b.left >= 0 && b.right <= innerWidth && l.left >= b.left && l.right <= b.right && d.scrollWidth <= d.clientWidth + 1; });
      assert.ok(fits, "the box and its words are inside the dialog");

      // Tab goes round all three, both ways
      const round = [];
      for (const key of ["Tab", "Tab", "Tab", "Shift+Tab", "Shift+Tab", "Shift+Tab"]) { await page.keyboard.press(key); round.push(await focused()); }
      assert.deepEqual(round, [w.yes, "tick", w.no, "tick", w.yes, w.no]);

      // ticked, then cancelled: nothing is removed, and it is off the next time
      await dialog(page).locator("label").click();
      assert.equal(await tick.isChecked(), true, "its words tick it");
      await page.keyboard.press("Escape");
      await shut();
      assert.deepEqual(asked, [], "cancelled");
      await ask(MIX);
      assert.equal(await tick.isChecked(), false, "off again");
      await button(w.yes).click();
      await shut();
      assert.deepEqual(asked.splice(0), [{ spec: MIX }], "not ticked, its settings are kept");

      await ask(MIX);
      await tick.focus();
      await page.keyboard.press("Space");
      await button(w.yes).click();
      await shut();
      assert.deepEqual(asked.splice(0), [{ spec: MIX, all: true }], "ticked, they go too");

      // the sidebar's tab asks in the same dialog
      if (width >= 1000) {
        await page.locator('#nav button[data-view="plugin-mix"]').click({ button: "right" });
        await page.locator(".pop.row-menu .rm-item").last().click();
        await dialog(page).waitFor();
        await tick.check();
        await button(w.yes).click();
        await shut();
        assert.deepEqual(asked.splice(0), [{ spec: MIX, all: true }], "from the sidebar");
      }
      assert.deepEqual(errors, []);
      await context.close();
    });
  });
}
