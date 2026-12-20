// Run with Node's test runner and Playwright on the module path; see README.md.
// Each plugin's own Automatic updates switch (@ApocalypseYun on X: 插件能不能
// 允许用户来设置是否自动更新呢？): on a plugin's page, in its facts, on for
// the community's and off for anyone else's until the user picks; a click
// keeps their choice (/api/plugins/autoupdate) and the switch follows the
// answer. Off, a plugin a subscription was moved onto says that
// subscription still gets the version it needs. One pinned to a version,
// or a folder, has no switch. The row's Update says it would come by
// itself only when it would. A plugin turned off shows its choice, and a
// click sticks (jjiabdhhdhjiann on X: 不能启用自动更新): the switch drew
// whether magpie updates it now, false while it is off, so "on" came back
// off every time; its hover says it waits until the plugin is on. Every
// language, wide and narrow; the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const OURS = "@magpie-community/opencode-zed-auth", THEIRS = "opencode-gemini-auth", PINNED = "@magpie-community/opencode-kiro-auth";
const FOLDER = "/Users/me/plugins/opencode-mine", OFFP = "opencode-off-auth";

function server(lang, posted) {
  const installed = [
    { spec: OURS + "@latest", providers: ["Zed"], version: "0.1.3", latest: "0.1.4", moved: ["zed"], auto: true },
    { spec: THEIRS + "@latest", providers: ["Gemini"], version: "1.0.0", latest: "1.1.0", moved: [], auto: false },
    { spec: PINNED + "@0.1.2", providers: ["Kiro"], version: "0.1.2", latest: "0.1.4", moved: [], auto: false, pinned: true },
    { spec: FOLDER, ownName: "Mine", providers: ["Mine"], version: "1.0.0", moved: [], auto: false },
    // turned off: magpie updates it by itself never while off (auto), and
    // its switch shows the choice (autoWanted)
    { spec: OFFP + "@latest", providers: ["Off"], version: "1.0.0", moved: [], off: true, auto: false, autoWanted: false },
  ];
  const state = () => ({ bun: true, bunVersion: "1.3.0", plugins: installed, movable: [] });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/plugins/updates") return json({ checked: "2026-11-30T00:00:00Z", waiting: [], updated: [] });
    if (url.pathname === "/api/plugins/npm") return json({ npm: {} });
    if (url.pathname === "/api/plugins/autoupdate") {
      const body = JSON.parse(route.request().postData() || "{}");
      posted.push(body);
      const e = installed.find((x) => x.spec.startsWith(body.spec));
      e.autoUpdate = body.value;
      e.autoWanted = body.value === "on" || (body.value === "" && e.spec.startsWith("@magpie-community/"));
      e.auto = !e.off && e.autoWanted;
      return json(state());
    }
    if (url.pathname === "/api/plugins") return json(state());
    if (url.pathname === "/api/plugins/listings") return json({ listings: [] });
    if (url.pathname === "/api/plugins/page") return json({ readme: "# README", updated: "2026-11-30T00:00:00Z" });
    if (url.pathname === "/api/plugins/changes") return json({ changes: {} });
    if (url.pathname.startsWith("/api/")) return json({});
    if (!/^\/[\w./-]*$/.test(url.pathname) || url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// what the window says, as i18n.js has it: checked here word for word, so
// a key renamed in one place and not the other turns this red
const L = {
  en: { installed: "Installed", auto: "Automatic updates", on: "Updates by itself within the hour", off: "Waits for you to update it", still: "still gets the version it needs", close: "Close", comes: "magpie updates it by itself within the hour", offNow: "Off for now: updates by itself within the hour once it is switched on" },
  zh: { installed: "已安装", auto: "自动更新", on: "一小时内自动更新", off: "等你手动更新", still: "仍会更新到它需要的版本", close: "关闭", comes: "一小时内自动更新；点“更新”立即更新", offNow: "停用中，启用后一小时内自动更新" },
  "zh-TW": { installed: "已安裝", auto: "自動更新", on: "一小時內自動更新", off: "等你手動更新", still: "仍會更新到它需要的版本", close: "關閉", comes: "一小時內自動更新；點「更新」立即更新", offNow: "停用中，啟用後一小時內自動更新" },
  ja: { installed: "インストール済み", auto: "自動アップデート", on: "1時間以内に自動でアップデート", off: "手動でアップデートするまで待ちます", still: "に必要なバージョンにはアップデートされます", close: "閉じる", comes: "magpie が1時間以内に自動でアップデートします", offNow: "オフの間はアップデートしません。オンにすると1時間以内に自動でアップデート" },
  de: { installed: "Installiert", auto: "Automatische Updates", on: "Aktualisiert sich innerhalb einer Stunde selbst", off: "Wartet, bis du es aktualisierst", still: "bekommt trotzdem die Version, die es braucht", close: "Schließen", comes: "magpie aktualisiert es innerhalb einer Stunde selbst", offNow: "Gerade aus: aktualisiert sich innerhalb einer Stunde selbst, sobald es eingeschaltet ist" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a plugin's page has its own Automatic updates switch", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of (process.env.GUI_LANG ? [process.env.GUI_LANG] : Object.keys(L))) for (const width of [980, 420]) {
      await t.test(lang + " " + width, async () => {
        const w = L[lang];
        const where = `${engine} ${lang} ${width}`;
        const posted = [];
        const context = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, posted));
        await page.goto("http://magpie.test/?view=plugins");
        const view = page.locator("#view-plugins");
        await page.locator(":is(.lib-tabs .opt, .nav-s):visible", { hasText: w.installed }).click();
        const row = (spec) => view.locator(".pm-row").filter({ has: page.locator(".name span", { hasText: new RegExp("^" + spec.replace(/[/@.-]/g, "\\$&") + "$") }) });
        await row(OURS).waitFor();
        // the ones switched off are folded under Turned off (plugin-off-fold.test.cjs)
        const offFold = view.locator(".pm-offhead .fold[aria-expanded=false]");
        if (await offFold.isVisible()) await offFold.click();
        // the row's Update says it would come by itself only for the one
        // that would
        const comes = w.comes;
        assert.match(await row(OURS).locator(".pm-up").getAttribute("title"), new RegExp(comes.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")), where);
        assert.doesNotMatch(await row(THEIRS).locator(".pm-up").getAttribute("title"), new RegExp(comes.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")), where);

        const detail = page.locator(".pm-detail");
        const fact = detail.locator(".pm-fact").filter({ has: page.locator(".k", { hasText: new RegExp("^" + w.auto + "$") }) });
        const sw = fact.locator("button.lib-switch.pm-auto[role=switch]");
        const open = async (spec) => {
          await row(spec).locator(".name span").first().click();
          await detail.waitFor();
        };
        const close = async () => {
          await detail.getByRole("button", { name: w.close, exact: true }).click();
          await detail.waitFor({ state: "detached" });
        };

        // the community's: on until switched off, which is kept
        await open(OURS);
        await sw.waitFor();
        assert.equal(await sw.getAttribute("aria-checked"), "true", where);
        assert.equal(await sw.getAttribute("aria-label"), w.auto, where);
        assert.equal(await sw.getAttribute("title"), w.on, where);
        // it fits the page, wide or narrow
        assert.ok(await sw.evaluate((b) => { const r = b.getBoundingClientRect(), d = b.closest(".pm-detail").getBoundingClientRect(); return r.width > 0 && r.left >= d.left && r.right <= d.right + 0.5; }), `${where}: the switch fits`);
        await sw.click();
        await page.waitForFunction(() => document.querySelector(".pm-detail button.pm-auto")?.getAttribute("aria-checked") === "false");
        assert.deepEqual(posted, [{ spec: OURS + "@latest", value: "off" }], where);
        // off, a subscription moved onto it still gets what it needs
        const title = await sw.getAttribute("title");
        assert.ok(title.startsWith(w.off), `${where}: ${title}`);
        assert.ok(title.includes(w.still), `${where}: ${title}`);
        await close();
        // the row's Update no longer says it comes by itself
        assert.doesNotMatch(await row(OURS).locator(".pm-up").getAttribute("title"), new RegExp(comes.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")), `${where}: switched off, its Update doesn't say it would come by itself`);

        // anyone else's: off until switched on
        await open(THEIRS);
        await sw.waitFor();
        assert.equal(await sw.getAttribute("aria-checked"), "false", where);
        assert.equal(await sw.getAttribute("title"), w.off, where);
        await sw.click();
        await page.waitForFunction(() => document.querySelector(".pm-detail button.pm-auto")?.getAttribute("aria-checked") === "true");
        assert.deepEqual(posted.at(-1), { spec: THEIRS + "@latest", value: "on" }, where);
        await close();
        assert.match(await row(THEIRS).locator(".pm-up").getAttribute("title"), new RegExp(comes.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")), `${where}: switched on, its Update says it would come by itself`);

        // turned off: the switch shows the choice, and a click on it
        // sticks; its hover says it waits until the plugin is on
        await open(OFFP);
        await sw.waitFor();
        assert.equal(await sw.getAttribute("aria-checked"), "false", where);
        assert.equal(await sw.getAttribute("title"), w.off, where);
        await sw.click();
        await page.waitForFunction(() => document.querySelector(".pm-detail button.pm-auto")?.getAttribute("aria-checked") === "true");
        assert.deepEqual(posted.at(-1), { spec: OFFP + "@latest", value: "on" }, where);
        assert.equal(await sw.getAttribute("title"), w.offNow, where);
        assert.ok(await sw.evaluate((b) => { const r = b.getBoundingClientRect(), d = b.closest(".pm-detail").getBoundingClientRect(); return r.width > 0 && r.left >= d.left && r.right <= d.right + 0.5; }), `${where}: the turned-off one's switch fits`);
        // and a second click switches it off again, not "on" once more
        await sw.click();
        await page.waitForFunction(() => document.querySelector(".pm-detail button.pm-auto")?.getAttribute("aria-checked") === "false");
        assert.deepEqual(posted.at(-1), { spec: OFFP + "@latest", value: "off" }, where);
        await close();

        // pinned to a version, or a folder: no switch
        for (const spec of [PINNED, "Mine"]) {
          await open(spec);
          await detail.locator(".pm-fact").first().waitFor();
          await page.waitForTimeout(300);
          assert.equal(await fact.count(), 0, `${where}: ${spec} has no switch`);
          await close();
        }
        assert.equal(posted.length, 4, where);
        assert.deepEqual(errors, [], where);
        await context.close();
      });
    }
  });
}
