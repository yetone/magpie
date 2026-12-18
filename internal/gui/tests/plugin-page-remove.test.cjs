// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin's page tab in the sidebar has a right-click menu (chen on
// Discord, 12-18): the app's own row menu, View in Plugins and then
// Remove, naming the plugin. View in Plugins opens Plugins › Installed
// with the plugin's row scrolled into sight and lit (the app's flash), and
// Back returns to the page. Remove asks in the dialog the Plugins page's row asks in,
// with the row's words, and only a yes calls plugins/remove with that
// plugin's spec; Cancel (or Escape) calls nothing. A plugin a
// subscription runs on names it in the ask, as the row's own ask does.
// The dialog opens on Cancel, from the tab and from the Plugins page's
// rows (that one's too): Enter, or a double click's second click, keeps
// the plugin.
// The menu is stepped by the keyboard as the agent rows' is. A built-in
// page's tab has no such menu. At 1200px and in the narrow sidebar
// (800px, picked as a reader picks it), in every language, on Chromium and WebKit; `MAGPIE_ASSETS` points at
// older assets to see it fail, `BROWSER`, `LANGS` and `WIDTHS` narrow a
// run. The API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1200, 800];

const W = {
  en: {
    view: "View in Plugins", item: (n) => `Remove ${n}…`, title: (n) => `Remove ${n}?`, yes: "Remove", no: "Cancel",
    plain: "Removes the plugin and what it installed; its sign-ins are kept until you sign out",
    moved: "Cursor stops working until the plugin is installed again. Its accounts are kept.",
  },
  zh: {
    view: "在插件中查看", item: (n) => `移除 ${n}…`, title: (n) => `移除 ${n}？`, yes: "移除", no: "取消",
    plain: "移除插件及其安装的内容；它的登录会保留，直到你退出登录",
    moved: "Cursor 会停用，直到再次安装插件。它的账号会保留。",
  },
  "zh-TW": {
    view: "在外掛中查看", item: (n) => `移除 ${n}…`, title: (n) => `移除 ${n}？`, yes: "移除", no: "取消",
    plain: "移除外掛及其安裝的內容；它的登入會保留，直到你退出登入",
    moved: "Cursor 會停用，直到再次安裝外掛。它的帳號會保留。",
  },
  ja: {
    view: "プラグインで表示", item: (n) => `${n} を削除…`, title: (n) => `${n} を削除しますか？`, yes: "削除", no: "キャンセル",
    plain: "プラグインとそれがインストールしたものを削除します。サインインはサインアウトするまで残ります",
    moved: "Cursor はプラグインを再インストールするまで使えなくなります。アカウントは保持されます。",
  },
  de: {
    view: "In Erweiterungen anzeigen", item: (n) => `${n} entfernen…`, title: (n) => `${n} entfernen?`, yes: "Entfernen", no: "Abbrechen",
    plain: "Entfernt die Erweiterung und alles, was sie installiert hat; ihre Anmeldungen bleiben bis zur Abmeldung erhalten",
    moved: "Cursor funktioniert erst wieder, wenn die Erweiterung erneut installiert ist. Die Konten bleiben erhalten.",
  },
  ko: {
    view: "플러그인에서 보기", item: (n) => `${n} 제거…`, title: (n) => `${n}을(를) 제거할까요?`, yes: "제거", no: "취소",
    plain: "플러그인과 그 플러그인이 설치한 항목을 제거해요. 로그인 정보는 로그아웃할 때까지 남아요",
    moved: "Cursor: 플러그인을 다시 설치할 때까지 작동하지 않아요. 계정은 유지돼요.",
  },
};
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(W);

// two plugins with a page each, the chat one serving Cursor's accounts,
// and thirty with none, listed before Fingerprint so its row on Plugins is
// out of sight until scrolled to
const FILLERS = Array.from({ length: 30 }, (_, i) => ({ spec: `@acme/opencode-filler-${i}`, ownName: `Filler ${String(i).padStart(2, "0")}`, version: "1.0.0", providers: [] }));
function server(lang, asked) {
  const installed = [
    { spec: "@acme/opencode-fingerprint", ownName: "Fingerprint", version: "1.0.0", providers: [], page: true },
    { spec: "@acme/opencode-chat", ownName: "Chat", version: "2.0.0", providers: ["cursor"], moved: ["cursor"], page: true },
    ...FILLERS,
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
    if (url.pathname === "/api/plugins/remove") {
      const b = req.postDataJSON();
      asked.push(b);
      installed.splice(installed.findIndex((e) => e.spec === b.spec), 1);
      return json({});
    }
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

const tab = (page, key) => page.locator(`#nav button[data-view="${key}"]`);
const menu = (page) => page.locator(".pop.row-menu");
const dialog = (page) => page.locator("dialog.action-confirm[open]");
// two frames: what a right-click draws at once is drawn by then
const frames = (page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a plugin's page tab removes its plugin from a right-click`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) for (const width of widths) await t.test(`${lang} ${width}px`, async () => {
      const w = W[lang], asked = [];
      const context = await browser.newContext({ viewport: { width, height: 760 } });
      // under 1000px the sidebar is the reader's pick (the top strip folds
      // plugin pages under More)
      if (width < 1000) await context.addInitScript(() => { try { localStorage.setItem("magpie.navLayout", "side"); } catch {} });
      const page = await context.newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, asked));
      await page.goto("http://magpie.test/");
      await tab(page, "plugin-chat").waitFor();
      assert.equal(await page.evaluate(() => document.body.classList.contains("side-nav")), true, "the sidebar");
      // whether the right-click's own menu was kept from showing
      await page.evaluate(() => document.addEventListener("contextmenu", (e) => { window.cmTaken = e.defaultPrevented; }));

      // a built-in page's tab: no menu of magpie's, the browser's own left alone
      for (const key of ["agents", "plugins"]) {
        await tab(page, key).click({ button: "right" });
        await frames(page);
        assert.equal(await page.evaluate(() => window.cmTaken), false, key + ": the right-click is left to the browser");
        assert.equal(await menu(page).count(), 0, key + ": no menu");
        await page.keyboard.press("Escape");
      }

      // the menu: View in Plugins, then Remove naming the plugin, inside
      // the window
      const fp = tab(page, "plugin-fingerprint");
      await fp.click({ button: "right" });
      await menu(page).waitFor();
      assert.equal(await page.evaluate(() => window.cmTaken), true);
      const items = menu(page).locator(".rm-item");
      assert.deepEqual(await items.allInnerTexts(), [w.view, w.item("Fingerprint")]);
      const box = await menu(page).boundingBox();
      assert.ok(box.x >= 0 && box.y >= 0 && box.x + box.width <= width && box.y + box.height <= 760, "the menu is in the window");
      assert.equal(await page.evaluate(() => document.activeElement?.classList.contains("rm-item")), true, "the menu takes the focus, as an agent row's does");

      // View in Plugins, from the plugin's own page: Installed, the row
      // scrolled to and lit, that row only; Back returns to the page
      await page.keyboard.press("Escape");
      await fp.click();
      const shownView = () => page.evaluate(() => document.querySelector("main.view:not([hidden])")?.id);
      await page.waitForFunction(() => document.querySelector("main.view:not([hidden])")?.id !== "view-agents");
      const from = await shownView();
      await fp.click({ button: "right" });
      await items.first().click();
      const pv = page.locator("#view-plugins");
      await pv.waitFor();
      const row = pv.locator('.pm-row[data-spec="@acme/opencode-fingerprint"]');
      await row.and(page.locator(".find-lit")).waitFor();
      assert.equal(await page.locator(".find-lit").count(), 1, "one row lit");
      assert.equal(await pv.locator(".lib-tabs .opt.on").getAttribute("data-seg"), "installed");
      assert.ok(await row.evaluate((r) => { const b = r.getBoundingClientRect(); return b.top >= 0 && b.bottom <= innerHeight; }), "the row is in sight");
      assert.equal(await row.evaluate((r) => getComputedStyle(r).animationName), "pm-lit", "the plugin row's flash");
      assert.ok(await row.evaluate((r) => parseFloat(getComputedStyle(r).animationDuration)) >= 2.5, "held long enough to find (chen: 1s was too short)");
      await row.and(page.locator(".find-lit")).waitFor({ state: "detached" });
      await page.locator("#navBack").click();
      await page.waitForFunction((id) => document.querySelector("main.view:not([hidden])")?.id === id, from);

      // View in Plugins for another plugin while the first is still lit
      // (chen: both rows were lit): only the one asked for last is, and the
      // first isn't lit again as the list is drawn again
      await fp.click({ button: "right" });
      await items.first().click();
      await row.and(page.locator(".find-lit")).waitFor();
      await tab(page, "plugin-chat").click({ button: "right" });
      await menu(page).locator(".rm-item", { hasText: w.view }).click();
      const chatRow = pv.locator('.pm-row[data-spec="@acme/opencode-chat"]');
      await chatRow.and(page.locator(".find-lit")).waitFor();
      assert.equal(await page.locator(".find-lit").count(), 1, "only the last plugin asked for is lit");
      assert.equal(await row.and(page.locator(".find-lit")).count(), 0, "the first plugin's light is out");
      await chatRow.and(page.locator(".find-lit")).waitFor({ state: "detached" });

      // Cancel: nothing removed, the tab stays
      await fp.click({ button: "right" });
      await items.last().click();
      await dialog(page).waitFor();
      assert.equal(await menu(page).count(), 0, "the menu closes");
      assert.equal((await dialog(page).locator("h2").innerText()).trim(), w.title("Fingerprint"));
      assert.equal((await dialog(page).locator("p").innerText()).trim(), w.plain);
      assert.deepEqual(await dialog(page).locator(".bar button").allInnerTexts(), [w.no, w.yes]);
      await dialog(page).locator("button", { hasText: w.no }).click();
      await dialog(page).waitFor({ state: "detached" });
      // ...and Escape, from the keyboard: down to Remove, then Enter
      await fp.click({ button: "right" });
      await menu(page).waitFor();
      await page.keyboard.press("ArrowDown");
      await page.keyboard.press("Enter");
      await dialog(page).waitFor();
      await page.keyboard.press("Escape");
      await dialog(page).waitFor({ state: "detached" });
      assert.deepEqual(asked, [], "nothing is removed without a yes");
      assert.equal(await fp.count(), 1);

      // a plugin a subscription runs on: the ask names it, as the row's does
      await tab(page, "plugin-chat").click({ button: "right" });
      await menu(page).locator(".rm-item", { hasText: w.item("Chat") }).click();
      await dialog(page).waitFor();
      assert.equal((await dialog(page).locator("p").innerText()).trim(), w.moved);
      await dialog(page).locator("button", { hasText: w.no }).click();
      await dialog(page).waitFor({ state: "detached" });
      assert.deepEqual(asked, []);

      // the dialog opens on Cancel, so a reflex Enter keeps the plugin
      // (chen on Discord: "插件被不小心卸载的后果很严重")
      const focused = () => page.evaluate(() => { const a = document.activeElement; return a?.closest("dialog.action-confirm") ? a.innerText.trim() : a?.tagName; });
      await fp.click({ button: "right" });
      await items.last().click();
      await dialog(page).waitFor();
      await frames(page);
      assert.equal(await focused(), w.no, "the sidebar's ask opens on Cancel");
      await page.keyboard.press("Enter");
      await dialog(page).waitFor({ state: "detached" });
      // Plugins › Installed asks in the same dialog, a row a subscription
      // runs on too: its ask came up in the row, its Remove where the
      // row's had been, and a double click removed the plugin (WebKit).
      // Each row's Remove, clicked twice 150ms apart at one point, removes
      // nothing (the second click meets the dialog, its backdrop cancelling,
      // not a Remove); clicked once, the dialog opens on Cancel and Enter
      // cancels
      await tab(page, "plugin-chat").click({ button: "right" });
      await menu(page).locator(".rm-item", { hasText: w.view }).click();
      for (const [spec, name, why] of [["@acme/opencode-chat", "Chat", w.moved], ["@acme/opencode-fingerprint", "Fingerprint", w.plain]]) {
        const rm = pv.locator(`.pm-row[data-spec="${spec}"]`).locator("button", { hasText: new RegExp("^" + w.yes + "$") });
        await rm.evaluate((b) => b.scrollIntoView({ block: "center" }));
        await frames(page);
        const b = await rm.boundingBox(), x = b.x + b.width / 2, y = b.y + b.height / 2;
        await page.mouse.click(x, y);
        await page.waitForTimeout(150);
        await page.mouse.click(x, y);
        await page.waitForTimeout(400);
        assert.deepEqual(asked, [], name + ": a double click removes nothing");
        if (await dialog(page).count()) await page.keyboard.press("Escape");
        await dialog(page).waitFor({ state: "detached" });
        await rm.click();
        await dialog(page).waitFor();
        await frames(page);
        assert.equal((await dialog(page).locator("h2").innerText()).trim(), w.title(name));
        assert.equal((await dialog(page).locator("p").innerText()).trim(), why);
        assert.equal(await focused(), w.no, name + ": the row's ask opens on Cancel");
        await page.keyboard.press("Enter");
        await dialog(page).waitFor({ state: "detached" });
        assert.deepEqual(asked, [], name + ": Enter cancels");
      }

      // yes: that plugin, and only it, is removed, and its tab goes
      await fp.click({ button: "right" });
      await items.last().click();
      await dialog(page).locator("button", { hasText: w.yes }).click();
      await fp.waitFor({ state: "detached" });
      assert.deepEqual(asked, [{ spec: "@acme/opencode-fingerprint" }]);
      assert.equal(await tab(page, "plugin-chat").count(), 1, "the other plugin's tab stays");
      assert.deepEqual(errors, []);
      await context.close();
    });
  });
}
