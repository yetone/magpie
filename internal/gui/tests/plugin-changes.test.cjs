// Run with Node's test runner and Playwright on the module path; see README.md.
// What a plugin's versions changed (plugins#1736, Masikomoore: 几个插件同时
// 有更新时不知道改了什么): a row with an update has What's new, folded,
// listing the versions after the one installed up to the one out, each as
// its author wrote it, with an issue's "#1613" linked to the plugins repo;
// a plugin's page has its Changelog, folded, with every version. A
// plugin with no update says nothing, a folder plugin isn't asked about,
// and nothing known (an empty answer) shows nothing. English and Chinese;
// the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const AGY = "@magpie-community/opencode-agy-cli-auth", ZED = "@magpie-community/opencode-zed-auth", NONE = "@magpie-community/opencode-none-auth";
const FOLDER = "/Users/me/plugins/opencode-mine";

const CHANGES = {
  [AGY]: [
    // newer than the one out: not this update's
    { version: "0.1.177", date: "2026-12-01", text: "not out yet" },
    { version: "0.1.176", date: "2026-11-30", text: "a resumed session's folder is no longer removed" },
    { version: "0.1.175", date: "2026-11-29", text: "### Fixed\n\n- the 4x model is said as such (#1613)" },
    { version: "0.1.174", date: "", text: "an account that lacks a model fails fast" },
    // the one installed, and before
    { version: "0.1.173", date: "2026-11-20", text: "installed already" },
    { version: "0.1.172", date: "2026-11-19", text: "older" },
  ],
  [ZED]: [
    { version: "0.1.4", date: "2026-11-02", text: "zed's newest" },
    { version: "0.1.3", date: "2026-10-30", text: "zed's older" },
  ],
};

function server(lang, asked) {
  const installed = [
    { spec: AGY, providers: ["Antigravity"], version: "0.1.173", latest: "0.1.176", moved: [] },
    { spec: ZED, providers: ["Zed"], version: "0.1.4", latest: "0.1.4", moved: [] },
    // an update the file has nothing for
    { spec: NONE, providers: ["None"], version: "0.1.0", latest: "0.1.1", moved: [] },
    { spec: FOLDER, ownName: "Mine", providers: ["Mine"], version: "1.0.0", moved: [] },
  ];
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
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.3.0", plugins: installed, movable: [] });
    if (url.pathname === "/api/plugins/listings") return json({ listings: [] });
    if (url.pathname === "/api/plugins/page") return json({ readme: "# README\n\nThe plugin's README.", updated: "2026-11-30T00:00:00Z" });
    if (url.pathname === "/api/plugins/changes") {
      const names = (url.searchParams.get("names") || "").split(",").filter(Boolean);
      asked.push(...names);
      return json({ changes: Object.fromEntries(names.filter((n) => CHANGES[n]).map((n) => [n, CHANGES[n]])) });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    if (!/^\/[\w./-]*$/.test(url.pathname) || url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const L = {
  en: { installed: "Installed", whatsNew: "What's new", changelog: "Changelog", day: "Nov 30, 2026", close: "Close" },
  zh: { installed: "已安装", whatsNew: "更新内容", changelog: "更新日志", day: "2026年11月30日", close: "关闭" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a plugin's update says what changed", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh"]) {
      await t.test(lang, async () => {
        const w = L[lang];
        const asked = [];
        const page = await (await browser.newContext({ viewport: { width: 980, height: 760 } })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, asked));
        await page.goto("http://magpie.test/?view=plugins");
        const view = page.locator("#view-plugins");
        await page.locator(":is(.lib-tabs .opt, .nav-s):visible", { hasText: w.installed }).click();
        const row = (spec) => view.locator(".pm-row").filter({ has: page.locator(".name span", { hasText: new RegExp("^" + spec.replace(/[/@.-]/g, "\\$&") + "$") }) });

        // the update's What's new, folded
        const fold = row(AGY).locator("details.pm-chgs");
        await fold.waitFor();
        assert.equal((await fold.locator("summary").textContent()).trim(), w.whatsNew);
        assert.equal(await fold.evaluate((d) => d.open), false, "What's new starts folded");
        assert.equal(await fold.locator(".pm-chg").first().isVisible(), false);
        // no update, or nothing known for one: nothing said
        assert.equal(await row(ZED).locator(".pm-chgs").count(), 0);
        assert.equal(await row(NONE).locator(".pm-chgs").count(), 0);
        assert.equal(await row("Mine").locator(".pm-chgs").count(), 0);
        // only npm packages with an update were asked about, once
        assert.deepEqual([...asked].sort(), [AGY, NONE].sort());

        // opened: the versions after the one installed, up to the one out
        await fold.locator("summary").click();
        assert.equal(await fold.evaluate((d) => d.open), true);
        assert.deepEqual(await fold.locator(".pm-chg .pm-chg-h .pm-ver").allTextContents(), ["v0.1.176", "v0.1.175", "v0.1.174"]);
        assert.equal((await fold.locator(".pm-chg").first().locator(".pm-chg-day").textContent()).trim(), w.day);
        // a version with no date says none
        assert.equal(await fold.locator(".pm-chg").nth(2).locator(".pm-chg-day").count(), 0);
        // as its author wrote it, untranslated, its issue linked to the plugins repo
        assert.match(await fold.locator(".pm-chg").nth(1).textContent(), /the 4x model is said as such \(#1613\)/);
        const issue = fold.locator(".pm-chg").nth(1).locator("a", { hasText: "#1613" });
        assert.equal(await issue.getAttribute("href"), "https://github.com/magpie-community/plugins/issues/1613");
        // opening it opened nothing else: not the plugin's page
        assert.equal(await page.locator(".pm-detail").count(), 0);
        // the fold stays open when the list is drawn again
        await fold.evaluate((d) => { d.dataset.before = "1"; });
        await page.locator(":is(.lib-tabs .opt, .nav-s):visible", { hasText: w.installed }).click();
        await page.waitForFunction(() => { const d = document.querySelector("#view-plugins .pm-row details.pm-chgs"); return d && !d.dataset.before; });
        assert.equal(await fold.evaluate((d) => d.open), true, "What's new stays open over a redraw");

        // a plugin's page: its Changelog, folded, every version
        await row(ZED).locator(".name span").first().click();
        const detail = page.locator(".pm-detail");
        const hist = detail.locator("details.pm-chgs");
        await hist.waitFor();
        assert.equal((await hist.locator("summary").textContent()).trim(), w.changelog);
        assert.equal(await hist.evaluate((d) => d.open), false, "the Changelog starts folded");
        await hist.locator("summary").click();
        assert.deepEqual(await hist.locator(".pm-chg .pm-ver").allTextContents(), ["v0.1.4", "v0.1.3"]);
        assert.match(await hist.textContent(), /zed's newest/);
        await detail.getByRole("button", { name: w.close, exact: true }).click();
        await detail.waitFor({ state: "detached" });

        // a folder plugin has no versions to tell: its page says nothing of them
        const before = asked.length;
        await row("Mine").locator(".name span").first().click();
        await detail.waitFor();
        await page.waitForTimeout(400);
        assert.equal(await detail.locator(".pm-chgs").count(), 0);
        assert.equal(asked.length, before, "a folder plugin isn't asked about");
        await detail.getByRole("button", { name: w.close, exact: true }).click();
        await detail.waitFor({ state: "detached" });
        assert.deepEqual(errors, []);
      });
    }
  });
}
