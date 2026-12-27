// Run with Node's test runner and Playwright on the module path; see README.md.
// The window, already up, asked for a page again keeps what is open in it
// (gpt666666 on X: a custom provider half filled in while signing in in the
// browser was gone once the panel's Manage accounts brought the window
// back; the window was loaded again at the address). Each step runs what
// openMain hands the page (goJS in lightweight_rule.go). The page asked
// for, when shown, stays as it is, the sheet and its typed text too;
// another page asks before typed text goes, Cancel keeps it and Discard
// goes there; a sign-in waiting on the browser asks too; with nothing
// typed it goes there at once, as before. Every
// language, Chromium and WebKit, wide and narrow; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const providers = [{ id: "openrouter", name: "OpenRouter", icon: "openai", models: [], agents: [], key: { set: true, masked: "sk-…ab12" } }];

function server(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers, presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// what openMain runs in a window whose page has come (goJS)
const goJS = (url) => `window.magpieGo ? magpieGo(${JSON.stringify(url)}) : location.replace(${JSON.stringify(url)})`;

const L = {
  en: { custom: "Custom provider", discard: "Discard unsaved changes? Your changes will be lost." },
  zh: { custom: "自定义供应商", discard: "是否放弃未保存的修改？放弃后，这些修改将丢失。" },
  "zh-TW": { custom: "自定義供應商", discard: "是否放棄未儲存的修改？放棄後，這些修改將丟失。" },
  ja: { custom: "カスタムプロバイダ", discard: "未保存の変更を破棄しますか？変更は失われます。" },
  de: { custom: "Benutzerdefinierter Anbieter", discard: "Nicht gespeicherte Änderungen verwerfen? Ihre Änderungen gehen verloren." },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the window asked for a page again keeps the sheet being filled in", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(L);
    for (const lang of langs) for (const width of [980, 420]) {
      await t.test(lang + " " + width, async () => {
        const w = L[lang];
        const ctx = await browser.newContext({ viewport: { width, height: 640 }, reducedMotion: "reduce" });
        t.after(() => ctx.close());
        const page = await ctx.newPage();
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang));
        await page.goto("http://magpie.test/?view=providers");
        await openAdd(page);
        const sheet = page.locator("#addSheet");
        await sheet.locator(".row-head .custom", { hasText: w.custom }).click();
        const editor = page.locator(".editor.new");
        await editor.waitFor();
        const field = editor.locator("input:not([type=hidden]):not([type=checkbox]):not([type=radio]):not([type=search])").first();
        await field.fill("This is a test");
        // the page as it is: one loaded again has no mark
        await page.evaluate(() => { window.keptMark = 1; });
        // as Wails' ExecJS runs it: not waited on, and a page loaded again ends it
        const go = (url) => page.evaluate((js) => { (0, eval)(js); }, goJS(url)).catch(() => {});
        const kept = async (why) => {
          assert.equal(await page.evaluate(() => window.keptMark), 1, why + ": the page was loaded again");
          assert(await editor.isVisible(), why + ": the sheet is gone");
          assert.equal(await field.inputValue(), "This is a test", why + ": the typed text is gone");
        };

        // the panel's Manage accounts, its Add a provider: the page shown
        await go("/?view=providers");
        await page.waitForTimeout(300);
        await kept("Providers asked for");
        assert.equal(await page.locator("dialog.action-confirm").count(), 0, "nothing asked for the page shown");

        // the panel's Settings: asked first, Cancel keeps it all
        await go("/?view=settings");
        const ask = page.locator("dialog.action-confirm");
        await ask.waitFor();
        assert.equal((await ask.locator("p").textContent()).trim(), w.discard);
        await ask.locator(".bar button:not(.primary)").click();
        await ask.waitFor({ state: "detached" });
        await page.waitForTimeout(300);
        await kept("Settings asked for, Cancel");

        // Discard goes there
        await go("/?view=settings");
        await ask.waitFor();
        await Promise.all([page.waitForURL(/view=settings/), ask.locator(".bar button.primary").click()]);
        await page.locator("#view-settings").waitFor();
        assert.equal(await page.evaluate(() => window.keptMark), undefined);

        // a page left while its reads are out has WebKit report each one cut
        // off as an error ("due to access control checks"): let them come
        await page.waitForLoadState("networkidle");

        // with nothing open it goes there at once, as before
        await page.evaluate(() => { window.keptMark = 2; });
        await Promise.all([page.waitForURL(/view=providers/), go("/?view=providers&edit=openrouter")]);
        await page.locator("#addProvider").waitFor();
        assert.equal(await page.evaluate(() => window.keptMark), undefined);
        assert.equal(await page.locator("dialog.action-confirm").count(), 0);

        // a sign-in waiting on the browser asks too; one that failed doesn't
        await page.waitForLoadState("networkidle");
        await page.evaluate(() => { window.keptMark = 3; signing = { agent: "codex", state: "waiting" }; });
        await go("/?view=settings");
        await ask.waitFor();
        await ask.locator(".bar button:not(.primary)").click();
        await ask.waitFor({ state: "detached" });
        await page.waitForTimeout(300);
        assert.equal(await page.evaluate(() => window.keptMark), 3, "a sign-in under way was let go");
        await page.evaluate(() => { signing.state = "failed"; });
        await Promise.all([page.waitForURL(/view=settings/), go("/?view=settings")]);
        await page.locator("#view-settings").waitFor();
        assert.equal(await page.evaluate(() => window.keptMark), undefined);
        assert.deepEqual(errors, []);
      });
    }
  });
}
