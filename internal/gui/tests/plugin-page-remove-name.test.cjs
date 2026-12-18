// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin's Remove names it as its page's tab in the sidebar does (chen
// on Discord, 12-18: "移除 @magpie-community/page-fingerprint…" under a tab
// that says 模型指纹). A page plugin whose package names no magpie.name,
// with its page's title by language, is named by that title in the tab's
// right-click menu, in the dialog that menu opens, and in the dialog its
// row on Plugins opens, in the window's language; the package's name only
// when nothing names it. A long name ends in an ellipsis on its one line
// in the menu, whole in the item's title, and the dialog stays in the
// window. A plugin the community's list names keeps that name on its row
// and in the row's dialog, and its tab's menu and dialog still say what
// the tab says. At 1200px and 800px, in every language, on Chromium and WebKit;
// `MAGPIE_ASSETS` points at older assets to see it fail, `BROWSER`,
// `LANGS` and `WIDTHS` narrow a run. The API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1200, 800];

const W = {
  en: { view: "View in Plugins", item: (n) => `Remove ${n}…`, title: (n) => `Remove ${n}?`, yes: "Remove" },
  zh: { view: "在插件中查看", item: (n) => `移除 ${n}…`, title: (n) => `移除 ${n}？`, yes: "移除" },
  "zh-TW": { view: "在外掛中查看", item: (n) => `移除 ${n}…`, title: (n) => `移除 ${n}？`, yes: "移除" },
  ja: { view: "プラグインで表示", item: (n) => `${n} を削除…`, title: (n) => `${n} を削除しますか？`, yes: "削除" },
  de: { view: "In Erweiterungen anzeigen", item: (n) => `${n} entfernen…`, title: (n) => `${n} entfernen?`, yes: "Entfernen" },
  ko: { view: "플러그인에서 보기", item: (n) => `${n} 제거…`, title: (n) => `${n}을(를) 제거할까요?`, yes: "제거" },
};
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(W);

// the fingerprint page's package.json as published (plugins repo,
// packages/fingerprint): magpie.page.title and titles, no magpie.name
const FP = { spec: "@magpie-community/page-fingerprint", key: "plugin-fingerprint", page: { title: "Fingerprint", titles: { zh: "模型指纹", "zh-TW": "模型指紋", ja: "モデル指紋", de: "Modell-Fingerabdruck" }, reads: [] } };
const LONG_TITLE = "A page whose title goes on and on, well past the room any menu has for it";
const LONG = { spec: "@acme/page-long", key: "plugin-long", page: { title: LONG_TITLE, reads: [] } };
// listed by the community under a name of its own: its row on Plugins
// says that, its tab its page's title, and each asks in its own
const LISTED = { spec: "@acme/page-listed", key: "plugin-listed", listing: "Listed", page: { title: "Listed page", titles: { zh: "已列出页" }, reads: [] } };
const ALL = [FP, LONG, LISTED];
const shown = (lang) => FP.page.titles[lang] || FP.page.titles[lang.split("-")[0]] || FP.page.title;

function server(lang, asked) {
  const installed = ALL.map((e) => ({ spec: e.spec, version: "1.0.0", providers: [], page: e.page }));
  const pageOf = (e) => {
    const k = ALL.find((x) => x.spec === e.spec).key;
    return { spec: e.spec, name: e.spec, key: k, title: e.page.title, titles: e.page.titles, reads: [], url: `/_magpie/plugin/${"a".repeat(32)}/${k}.html` };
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
    if (url.pathname === "/api/plugins/remove") { asked.push(req.postDataJSON()); return json({}); }
    if (url.pathname === "/api/plugins/listings") return json({ listings: [{ package: LISTED.spec, name: LISTED.listing, kind: "page" }] });
    if (url.pathname === "/api/plugin-pages") return json(installed.map(pageOf));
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
const frames = (page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a plugin's Remove names it as its tab does`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) for (const width of widths) await t.test(`${lang} ${width}px`, async () => {
      const w = W[lang], asked = [], n = shown(lang);
      const context = await browser.newContext({ viewport: { width, height: 760 } });
      if (width < 1000) await context.addInitScript(() => { try { localStorage.setItem("magpie.navLayout", "side"); } catch {} });
      const page = await context.newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, asked));
      await page.goto("http://magpie.test/");
      const fp = tab(page, FP.key);
      await fp.waitFor();
      assert.equal((await fp.innerText()).trim(), n, "the tab's name");

      // the tab's menu and its dialog
      await fp.click({ button: "right" });
      await menu(page).waitFor();
      const items = menu(page).locator(".rm-item");
      assert.deepEqual(await items.allInnerTexts(), [w.view, w.item(n)]);
      await items.last().click();
      await dialog(page).waitFor();
      assert.equal((await dialog(page).locator("h2").innerText()).trim(), w.title(n), "the sidebar's dialog");
      assert.ok(!(await dialog(page).innerText()).includes("@magpie-community"), "no package name in the dialog");
      await page.keyboard.press("Escape");
      await dialog(page).waitFor({ state: "detached" });

      // a long name: one line, an ellipsis, whole in the title; the
      // dialog stays in the window
      await tab(page, LONG.key).click({ button: "right" });
      await menu(page).waitFor();
      const it = menu(page).locator(".rm-item").last();
      const m = await it.evaluate((b) => {
        const s = b.querySelector(".rm-name"), r = b.getBoundingClientRect(), box = b.closest(".row-menu").getBoundingClientRect(), cs = getComputedStyle(s);
        return { clipped: s.scrollWidth > s.clientWidth, sw: s.scrollWidth, cw: s.clientWidth, bw: box.width, ellipsis: cs.textOverflow, wrap: cs.whiteSpace, h: r.height, title: b.title, right: box.right, left: box.left };
      });
      assert.equal(m.clipped, true, "the long name is cut: " + JSON.stringify(m));
      assert.equal(m.ellipsis, "ellipsis");
      assert.equal(m.wrap, "nowrap");
      assert.ok(m.h <= 30, "one line: " + m.h);
      assert.equal(m.title, w.item(LONG_TITLE), "whole in its title");
      assert.ok(m.left >= 0 && m.right <= width, "the menu is in the window");
      await it.click();
      await dialog(page).waitFor();
      const d = await dialog(page).evaluate((x) => { const r = x.getBoundingClientRect(), h = x.querySelector("h2"); return { left: r.left, right: r.right, over: h.scrollWidth - h.clientWidth, text: h.innerText.trim() }; });
      assert.equal(d.text, w.title(LONG_TITLE), "the dialog names it whole");
      assert.ok(d.left >= 0 && d.right <= width && d.over <= 1, "the dialog's title stays in it: " + JSON.stringify(d));
      await page.keyboard.press("Escape");
      await dialog(page).waitFor({ state: "detached" });

      // its row on Plugins asks in the same words
      await fp.click({ button: "right" });
      await menu(page).locator(".rm-item", { hasText: w.view }).click();
      const row = page.locator(`#view-plugins .pm-row[data-spec="${FP.spec}"]`);
      await row.waitFor();
      await row.locator("button", { hasText: new RegExp("^" + w.yes + "$") }).click();
      await dialog(page).waitFor();
      assert.equal((await dialog(page).locator("h2").innerText()).trim(), w.title(n), "the Plugins row's dialog");
      await page.keyboard.press("Escape");
      await dialog(page).waitFor({ state: "detached" });
      const lrow = page.locator(`#view-plugins .pm-row[data-spec="${LISTED.spec}"]`);
      await lrow.locator("button", { hasText: new RegExp("^" + w.yes + "$") }).click();
      await dialog(page).waitFor();
      assert.equal((await dialog(page).locator("h2").innerText()).trim(), w.title(LISTED.listing), "a listed row's dialog: its listing's name");
      await page.keyboard.press("Escape");
      await dialog(page).waitFor({ state: "detached" });

      // the listing read, a tab still names its plugin as it shows it
      const lt = tab(page, LISTED.key), ln = LISTED.page.titles[lang] || LISTED.page.titles[lang.split("-")[0]] || LISTED.page.title;
      assert.equal((await lt.innerText()).trim(), ln);
      await lt.click({ button: "right" });
      await menu(page).waitFor();
      assert.equal(await menu(page).locator(".rm-item").last().innerText(), w.item(ln), "the listed tab's menu");
      await menu(page).locator(".rm-item").last().click();
      await dialog(page).waitFor();
      assert.equal((await dialog(page).locator("h2").innerText()).trim(), w.title(ln), "the listed tab's dialog");
      await page.keyboard.press("Escape");
      await dialog(page).waitFor({ state: "detached" });
      assert.deepEqual(asked, []);
      assert.deepEqual(errors, []);
      await context.close();
    });
  });
}
