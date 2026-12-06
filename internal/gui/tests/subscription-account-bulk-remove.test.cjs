const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const first = "first@example.test", off = "off@example.test", lapsed = "lapsed@example.test", keep = "keep@example.test";
const alias = "Old workspace";
const words = {
  en: ["Select", "Remove", "Cancel", "Remove 2 accounts?"],
  zh: ["选择", "移除", "取消", "移除 2 个账号？"],
  "zh-TW": ["選擇", "移除", "取消", "移除 2 個帳號？"],
  ja: ["選択", "削除", "キャンセル", "2 個のアカウントを削除しますか？"],
  de: ["Auswählen", "Entfernen", "Abbrechen", "2 Konten entfernen?"],
};
const mime = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml" };

const extra = Array.from({ length: 8 }, (_, i) => `extra${i}@example.test`);

function serve(lang, id, posts, few) {
  const kiro = id === "kiro", name = kiro ? "Kiro" : "ChatGPT";
  let logins = few ? [{ user: first, active: true, on: true }, { user: keep, on: true }] : [
    { user: first, active: true, on: true },
    { user: off, on: false },
    { user: lapsed, on: true, lapsed: "sign-in has expired — sign in again" },
    { user: keep, on: true },
    ...extra.map((user) => ({ user, on: true })),
  ];
  const providers = () => ({
    providers: [{
      id, name, icon: "generic", chat: "", responses: "", anthropic: "", catalog: "",
      models: [], agents: [], fallback: [], headers: {}, keyList: [], key: {},
      accountNames: { [off]: alias },
      account: { agent: id, agentName: name, agentIcon: "generic", user: first, logins },
    }],
    presets: [], excluded: [], gateway: { running: true, window: true },
    plugins: kiro ? [{ id, pid: id, name, icon: "generic", signedIn: true, methods: [{ type: "oauth" }] }] : [],
    onPlugins: kiro ? [id] : [],
  });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    switch (url.pathname) {
      case "/boot.js": return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
      case "/wails/runtime.js": return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
      case "/api/state": return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
      case "/api/providers": return json(providers());
      case "/api/groups": return json({ groups: [], pools: [] });
      case "/api/login/forget-many": {
        const body = route.request().postDataJSON();
        posts.push(body);
        const results = body.users.map((user) => user === lapsed && posts.length === 1
          ? { user, error: "Fixture refused removal" } : { user });
        logins = logins.filter((login) => !results.some((r) => !r.error && r.user === login.user));
        return json({ providers: providers(), results });
      }
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    try { await route.fulfill({ body: await fs.readFile(file), contentType: mime[path.extname(file)] }); }
    catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: remove selected accounts from a plugin and a built-in subscription`, async (t) => {
    const browser = engine === "webkit" ? await webkit.launch() : await chromium.launch({ channel: "chromium" });
    t.after(() => browser.close());
    for (const [lang, [select, remove, cancel, confirmation]] of Object.entries(words)) {
      for (const [id, width] of [["kiro", 420], ["codex", 1100]]) {
        await t.test(`${lang}, ${id}, ${width}px`, async (t) => {
          const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
          t.after(() => ctx.close());
          const page = await ctx.newPage(), posts = [], errors = [];
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (error) => errors.push(error.message));
          await page.route("**/*", serve(lang, id, posts));
          await page.goto("http://magpie.test/?view=providers");
          await page.locator(`.row.provider[data-id="${id}"]`).click();
          const accounts = page.locator(`.editor .accts[data-provider="${id}"]`);
          const start = accounts.getByRole("button", { name: select, exact: true });
          await start.waitFor();
          if (lang === "zh" && process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await accounts.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `subscription-list-${engine}-${id}-${width}.png`) });
          }
          await start.click();
          const query = accounts.locator('input[type="search"]');
          await query.waitFor();
          assert.equal(await query.evaluate((input) => document.activeElement === input), true);
          // Escape: the search's clears it first, then Select is left, the editor kept
          await query.fill("x");
          await query.press("Escape");
          assert.equal(await query.inputValue(), "");
          await query.press("Escape");
          await start.waitFor();
          await start.click();
          await accounts.locator(".login-pick-all input").focus();
          await page.keyboard.press("Escape");
          await start.waitFor();
          await start.click();

          const rows = accounts.locator(".login-pick-row"), action = accounts.getByRole("button", { name: remove, exact: true });
          await rows.first().waitFor();
          assert.equal(await rows.count(), 12);
          assert.equal(await action.isDisabled(), true);
          assert.equal(await accounts.locator("select").count(), 0, "the status pick is the app's menu");
          await query.fill("no match");
          await accounts.locator(".login-pick-none").waitFor();
          await query.fill(alias.toLowerCase());
          assert.equal(await rows.count(), 1);
          await query.clear();
          // the status menu: All accounts, Switched off, Sign-in required
          const status = async (i) => {
            await accounts.locator(".login-pick-filter").click();
            await page.locator(".proto-menu .pm-item").nth(i).click();
          };
          await status(1);
          assert.equal(await rows.count(), 1);
          await accounts.locator(".login-pick-all input").check();
          await status(2);
          assert.equal(await rows.count(), 1);
          await rows.filter({ hasText: lapsed }).getByRole("checkbox").check();
          await status(0);
          assert.equal(await rows.count(), 12);
          assert.deepEqual(await rows.evaluateAll((rs) => rs.filter((r) => r.querySelector("input").checked).length), 2);
          assert.equal(await accounts.evaluate((list) => list.scrollWidth <= list.clientWidth), true);
          if (lang === "zh" && process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await accounts.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `subscription-pick-${engine}-${id}-${width}.png`) });
          }
          await action.click();
          const ask = page.locator("dialog.action-confirm[open]");
          await ask.waitFor();
          assert.equal(await ask.locator("h2").textContent(), confirmation);
          assert.deepEqual(await ask.locator(".confirm-names li").allTextContents(), [`${alias} (${off})`, lapsed]);
          assert.deepEqual(posts, []);
          await ask.getByRole("button", { name: cancel, exact: true }).click();
          assert.deepEqual(posts, []);
          await action.click();
          await ask.getByRole("button", { name: remove, exact: true }).click();

          const failure = accounts.locator(".login-pick-errors li");
          await failure.waitFor();
          assert.match(await failure.textContent(), /Fixture refused removal/);
          assert.deepEqual(posts, [{ agent: id, users: [off, lapsed] }]);
          assert.equal(await rows.filter({ hasText: lapsed }).getByRole("checkbox").isChecked(), true);
          await action.click();
          await ask.getByRole("button", { name: remove, exact: true }).click();
          await start.waitFor();
          assert.deepEqual(posts[1], { agent: id, users: [lapsed] });
          assert.equal(await accounts.locator(".acc").filter({ hasText: off }).count(), 0);
          assert.equal(await accounts.locator(".acc").filter({ hasText: lapsed }).count(), 0);
          for (const user of [first, keep, ...extra]) await accounts.locator(".acc").filter({ hasText: user }).waitFor();
          assert.deepEqual(errors, []);
        });
      }
      await t.test(`${lang}, two accounts: no Select`, async (t) => {
        const ctx = await browser.newContext({ viewport: { width: 1100, height: 800 }, reducedMotion: "reduce" });
        t.after(() => ctx.close());
        const page = await ctx.newPage(), errors = [];
        page.on("pageerror", (error) => errors.push(error.message));
        await page.route("**/*", serve(lang, "kiro", [], true));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator('.row.provider[data-id="kiro"]').click();
        const accounts = page.locator('.editor .accts[data-provider="kiro"]');
        await accounts.locator(".acc").filter({ hasText: keep }).waitFor();
        assert.equal(await accounts.locator(".login-pick-start").count(), 0);
        assert.deepEqual(errors, []);
      });
    }
  });
}
