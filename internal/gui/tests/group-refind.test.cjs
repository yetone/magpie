// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord: a group magpie found that the user changed has
// "Restore magpie's auto-discovered group" in its right-click menu, right
// after History…; a group magpie found and left as it is, and a group of
// the user's, have none. It asks first, in the app's own sheet (never the
// browser's confirm); cancelled, nothing is posted. Restored, it posts
// groups/refind and the row says "found by magpie" again, and its History
// has the user's version under the restore. Every language, Chromium and
// WebKit, at 420px (and 1024px in English).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const models = ["a/x", "b/x", "a/y", "b/y", "a/m"].map((id) => ({ id, name: id.split("/")[1], providerName: id[0].toUpperCase(), icon: "generic" }));
const info = (ids) => ids.map((id) => ({ id, ready: true }));
const group = (id, name, members, more = {}) => ({ id, name, members, ready: true, memberInfo: info(members), ...more });

// [menu item, confirm title for "Mine X", its button, Cancel, the row's tag (unused: listed beside the user's own, a found group is under the Found by magpie line instead), the history's kind]
const words = {
  en: ["Restore magpie's auto-discovered group", "Restore Mine X to magpie's auto-discovered group?", "Restore", "Cancel", "found by magpie", "Restored magpie's auto-discovered group"],
  zh: ["恢复成 magpie 自动发现", "把 Mine X 恢复成 magpie 自动发现？", "恢复", "取消", "magpie 自动发现", "恢复成 magpie 自动发现"],
  "zh-TW": ["恢復成 magpie 自動發現", "把 Mine X 恢復成 magpie 自動發現？", "恢復", "取消", "magpie 自動發現", "恢復成 magpie 自動發現"],
  ja: ["magpie の自動作成に戻す", "Mine X を magpie の自動作成に戻しますか？", "元に戻す", "キャンセル", "magpie が自動作成", "magpie の自動作成に戻した"],
  de: ["Auf die von magpie gefundene Gruppe zurücksetzen", "Mine X auf die von magpie gefundene Gruppe zurücksetzen?", "Wiederherstellen", "Abbrechen", "von magpie gefunden", "Auf die von magpie gefundene Gruppe zurückgesetzt"],
};

function serve(lang, posts) {
  const mineX = { id: "auto-x", name: "Mine X", members: ["a/x"], routing: "order" };
  const foundX = { id: "auto-x", name: "x", members: ["a/x", "b/x"], auto: true, spelled: "x" };
  let x = group("auto-x", "Mine X", ["a/x"], { routing: "order", spelled: "x", refind: true });
  let versions = [{ v: 1, at: new Date(Date.now() - 3600e3).toISOString(), kind: "created", group: mineX }];
  const groups = () => ({ models, pools: [], deciders: [], found: true, links: {}, from: {}, groups: [
    x,
    group("auto-y", "y", ["a/y", "b/y"], { auto: true, spelled: "y" }),
    group("mine", "Mine", ["a/m"]),
  ] });
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    const body = () => JSON.parse(r.request().postData() || "{}");
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/groups/refind") {
      const b = body();
      posts.push(["refind", b]);
      x = group("auto-x", "x", ["a/x", "b/x"], { auto: true, spelled: "x" });
      versions = [...versions, { v: 2, at: new Date().toISOString(), kind: "found", group: foundX }];
      return json(groups());
    }
    if (url.pathname === "/api/groups/history") return json({ versions: body().group.id === "auto-x" ? versions : [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const inside = async (width, ...locs) => {
  for (const l of locs) {
    const b = await l.boundingBox();
    assert(b && b.x >= 0 && b.x + b.width <= width + 0.5, `off the window: ${JSON.stringify(b)}`);
  }
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    for (const width of lang === "en" ? [420, 1024] : [420]) {
      const [item, title, restore, cancel, , kind] = words[lang];
      test(`${engine} ${lang} ${width}px: a found group the user changed goes back to magpie`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 1000 }, reducedMotion: "reduce" })).newPage();
        t.after(() => browser.close());
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
        // the app's own sheet, never the browser's
        page.on("dialog", (d) => { errors.push(`native ${d.type()}: ${d.message()}`); d.dismiss().catch(() => {}); });
        await page.route("**/*", serve(lang, posts));
        // the found groups shown, not folded below the user's (group-pin-found.test.cjs)
        await page.addInitScript(() => localStorage.setItem("magpie.routingFoundOpen", "1"));
        await page.goto("http://magpie.test/?view=groups");
        await page.locator(".rt-groups > .rt-group[data-id=mine]").waitFor();
        await page.waitForTimeout(300);
        const menuOf = async (id) => {
          if (await page.locator(".row-menu").count()) {
            await page.keyboard.press("Escape");
            await page.locator(".row-menu").waitFor({ state: "detached" });
          }
          await page.locator(`.rt-group[data-id="${id}"] .main`).click({ button: "right" });
          const menu = page.locator(".row-menu");
          await menu.waitFor();
          return menu;
        };
        const names = async (menu) => (await menu.locator(".rm-item").allTextContents()).map((s) => s.trim());
        // magpie's own found group, and a group of the user's: none
        assert(!(await names(await menuOf("auto-y"))).includes(item), "offered for a group magpie found and nobody changed");
        assert(!(await names(await menuOf("mine"))).includes(item), "offered for a group the user made");
        assert.equal(await page.locator(".rt-group[data-id=auto-x] small.auto").count(), 0, "the changed group said found by magpie");
        assert(await page.evaluate(() => document.querySelector('.rt-group[data-id="auto-x"]').compareDocumentPosition(document.querySelector(".rt-groups .rt-gfoundfold")) & Node.DOCUMENT_POSITION_FOLLOWING), "the changed group isn't among the user's");

        const ask = async () => {
          const menu = await menuOf("auto-x");
          // Smart edit, History…, then it
          assert.equal((await names(menu)).indexOf(item), 2, `not right after History…: ${await names(menu)}`);
          const it = menu.getByRole("menuitem", { name: item, exact: true });
          await inside(width, it);
          await it.click();
          const confirm = page.getByRole("alertdialog");
          await confirm.waitFor();
          assert.equal((await confirm.locator("h2").textContent()).trim(), title);
          await inside(width, confirm);
          return confirm;
        };
        let confirm = await ask();
        await confirm.getByRole("button", { name: cancel, exact: true }).click();
        await page.getByRole("alertdialog").waitFor({ state: "detached" });
        assert.deepEqual(posts, [], "cancelled, nothing posted");
        assert.equal(await page.locator(".rt-group[data-id=auto-x] small.auto").count(), 0);

        confirm = await ask();
        await confirm.getByRole("button", { name: restore, exact: true }).click();
        // magpie's again: it leaves the user's groups for the found ones,
        // under the Found by magpie line, which says what it is
        await page.waitForFunction(() => {
          const f = document.querySelector(".rt-groups .rt-gfoundfold"), x = document.querySelector('.rt-group[data-id="auto-x"]');
          return f && x && f.compareDocumentPosition(x) & Node.DOCUMENT_POSITION_FOLLOWING;
        });
        assert.deepEqual(posts, [["refind", { id: "auto-x" }]]);
        // magpie's now: no longer offered
        assert(!(await names(await menuOf("auto-x"))).includes(item), "still offered once magpie's");

        // History: the restore on top, the user's version under it, which
        // can be gone back to
        await page.locator(".row-menu .rm-item").nth(1).click();
        const sheet = page.locator("#modal .rt-ghist");
        await sheet.waitFor();
        const vs = sheet.locator(".rt-ghist-v");
        assert.equal(await vs.count(), 2);
        assert.equal((await vs.nth(0).locator("b").textContent()).trim(), kind);
        await vs.nth(1).click();
        assert(!(await sheet.locator(".rt-ghist-go").isDisabled()), "the user's version can't be gone back to");
        assert.deepEqual(errors, []);
      });
    }
  }
}
