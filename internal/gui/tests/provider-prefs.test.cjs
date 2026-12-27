// Run with Node's test runner and Playwright on the module path; see README.md.
// The owner, 11-07: "这些配置难道不是应该在对应的Provider那个弹窗里面吗？为什么会散落在Settings里？"
// A subscription's warm-up, daily check-in and Codex's auto-use resets are
// in its provider's editor (PROV_PREFS), not in Settings › Allowances:
// Codex's has its resets and warm-up, Claude's its warm-up and short
// system prompt, WorkBuddy's its check-in, a plugin's that checks in itself
// its own row; Settings' search still finds them, each a row that opens the
// editor. The agy CLI's has none: magpie sends agy no request only to start
// a window (xuanwo on X). Chromium and WebKit, at 1100 and 420, in every
// language; the API is faked here. Their switches are there too when a switch
// on another page (Used or Left on Usage) was the first thing to set the
// settings, with Settings never opened: ChatGPT's "Warm up on reset" and
// "Daily warm-up" stood as two names with nothing beside them (yijinyexingkk
// on X).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { provPrefsProviders, openProvPrefs, watchSettingsReads, settingsDrawn, recordNavigationErrors } = require("./reader.cjs");
// overName: each shown row of the editor whose control lies over its
// name. Each control stands beside its name: at 420, Warm up on reset's
// switch, "Weekly and 5-hour" kept on one line, ran past its column and
// over its name in en and de.
const overName = (page) => page.evaluate(() => [...document.querySelectorAll(".editor .prov-prefs .row.pref")].filter((r) => r.offsetParent).flatMap((r) => {
  const n = r.querySelector(":scope > .who > .name")?.getBoundingClientRect();
  if (!n) return [];
  return [...r.children].filter((c) => !c.classList.contains("who")).map((c) => [c, c.getBoundingClientRect()])
    .filter(([, p]) => p.width && p.left < n.right - 0.5 && p.top < n.bottom - 0.5 && p.bottom > n.top + 0.5)
    .map(([c, p]) => `${c.id || c.className}: the name to ${n.right.toFixed(1)}, the control from ${p.left.toFixed(1)}`);
}));

const assets = path.resolve(__dirname, "../assets");

function serve(lang, posted) {
  const settings = { theme: "light", lang, currency: "usd", guideHidden: true,
    codexUsers: ["ann@example.test"], claudeUsers: ["ann@example.test"], codexWarmup: "week",
    workbuddy: true, workbuddyCheckin: true,
    checkinAccounts: [{ key: "workbuddy|u1", by: "", user: "Ann", on: true }],
    checkinPlugins: [{ id: "fakeco", name: "FakeCo", on: true }] };
  const providers = provPrefsProviders(["codex", "claude", "agy-cli", "workbuddy", "fakeco", "relayco"], { codex: "Codex", claude: "Claude Code", "agy-cli": "Antigravity CLI", workbuddy: "WorkBuddy", fakeco: "FakeCo", relayco: "RelayCo" });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings" && req.method() === "POST") {
      const b = req.postDataJSON();
      posted.push(b);
      Object.assign(settings, b);
      return json(settings);
    }
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const LANGS = ["en", "zh", "zh-TW", "ja", "de"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 420]) {
    for (const lang of LANGS) {
      test(`${engine} ${width} ${lang}: each subscription's warm-up, check-in and resets are in its provider's editor`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posted = [];
        recordNavigationErrors(page, engine, errors);
        await page.route("**/*", serve(lang, posted));

        await openProvPrefs(page, "codex");
        const box = page.locator(".editor .prov-prefs");
        await box.locator("#codexWarmList #warmSegs .opt").first().waitFor();
        assert.equal(await box.locator("#codexResetList").count(), 1, "Codex's resets");
        // the editor's own fields under Advanced, not cards over the
        // editor's first fields (the owner, 11-09)
        assert.equal(await page.locator(".editor details.advanced .prov-prefs #codexWarmList, .editor details.advanced .prov-prefs #codexResetList").count(), 2, "under Advanced");
        assert.equal(await page.locator(".editor .prov-prefs").evaluateAll((bs) => bs.length > 0 && bs.every((b) => b.closest("details.advanced"))), true, "every field under Advanced");
        assert.equal(await box.locator("#claudeWarmList, #wbList, .ci-plugin").count(), 0, "only Codex's own");
        const fits = await box.evaluateAll((bs) => bs.filter((b) => b.offsetParent).every((b) => { const r = b.getBoundingClientRect(); return r.width > 0 && r.right <= innerWidth; }));
        assert.equal(fits, true, "each field fits the window");
        assert.deepEqual(await overName(page), [], "Codex's controls lie over their names");
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "no sideways scroll");
        if (process.env.ARTIFACT_DIR) await page.locator(".editor").first().screenshot({ path: path.join(process.env.ARTIFACT_DIR, `provider-prefs-${engine}-${width}-${lang}-codex.png`) });
        // written from the editor as from Settings
        const weekly = box.locator("#warmSegs .opt").nth(2);
        await weekly.scrollIntoViewIfNeeded();
        const saved = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/settings" && r.request().method() === "POST");
        await weekly.click();
        await saved;
        assert.equal(posted.at(-1).codexWarmup, "all");
        await page.waitForFunction(() => document.querySelector(".editor .prov-prefs #warmSegs .opt.on") === document.querySelectorAll(".editor .prov-prefs #warmSegs .opt")[2]);

        await openProvPrefs(page, "claude");
        await box.locator("#claudeWarmSegs .opt").first().waitFor();
        assert.deepEqual(await overName(page), [], "Claude's controls lie over their names");
        assert.equal(await box.locator("#claudeWarmList").count(), 1, "Claude's warm-up");
        assert(await box.locator("#claudeRunList #claudeLeanRow").isVisible(), "Claude's short system prompt");
        assert(await box.locator("#claudeRunList #claudeExtraRow").isVisible(), "Claude's extra usage");
        assert.equal(await box.locator("#codexWarmList, #codexResetList").count(), 0);

        // the agy CLI's editor: no warm-up, no Warm up now (xuanwo on X)
        await page.goto("http://magpie.test/?view=providers&edit=agy-cli");
        await page.locator(".editor").first().waitFor();
        assert.equal(await page.locator("#agyWarmList, #agyWarmSegs, #agyWarmNowRow").count(), 0, "no agy warm-up anywhere");
        assert.equal(await page.locator(".editor .prov-prefs:not([hidden])").count(), 0, "nothing for the agy CLI");

        await openProvPrefs(page, "workbuddy");
        await box.locator("#wbCheckinSegs .opt").first().waitFor();
        assert.equal(await box.locator("#wbCheckinSegs .opt").count(), 2, "WorkBuddy's check-in switch");

        await openProvPrefs(page, "fakeco");
        assert.equal(await box.locator('.ci-plugin[data-provider="fakeco"]').count(), 1, "the plugin's own check-in");

        // a subscription with none of them: no box
        await page.goto("http://magpie.test/?view=providers&edit=relayco");
        await page.locator(".editor").first().waitFor();
        assert.equal(await page.locator(".editor .prov-prefs:not([hidden])").count(), 0, "nothing for RelayCo");

        // Settings › Allowances has none of them, and its search still finds them
        await watchSettingsReads(page);
        await page.goto("http://magpie.test/?view=settings&tab=usage");
        await settingsDrawn(page);
        assert.equal(await page.locator("#setPage-usage #warmSegs, #setPage-usage #codexAutoResetRow, #setPage-usage #wbCheckinSegs").count(), 0, "none left in Settings");
        assert.equal(await page.locator("#provPrefLinks").isVisible(), false, "the links show only while searching");
        const name = await page.evaluate(() => document.querySelector("#codexWarmList .row .name").textContent);
        await page.locator("#setQ").fill(name);
        const link = page.locator("#provPrefLinks .agent-pref-link", { hasText: name }).first();
        await link.waitFor();
        await link.locator("button").click();
        await page.waitForFunction(() => new URL(location.href).searchParams.get("edit") === "codex");
        await page.locator(".editor .prov-prefs #codexWarmList").waitFor();
        assert.deepEqual(errors, []);
      });
    }
  }
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a subscription's switches are drawn after another page set the settings`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" })).newPage();
    page.setDefaultTimeout(10000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [], posted = [], asked = [];
    recordNavigationErrors(page, engine, errors);
    const api = serve("en", posted);
    await page.route("**/*", async (route) => {
      const at = new URL(route.request().url()).pathname;
      if (at === "/api/settings") asked.push(route.request().method());
      if (at === "/api/usage/quotas") return route.fulfill({ json: [{ id: "codex:ann", provider: "codex", agent: "codex", name: "Codex", icon: "generic", user: "ann@example.test", plan: "Pro",
        windows: [{ name: "5 hours", used: 40, resetsAt: new Date(Date.now() + 3600e3).toISOString() }] }] });
      if (at === "/api/settings/quota-left") return route.fulfill({ json: { theme: "light", lang: "en", currency: "usd", guideHidden: true, quotaLeft: true,
        codexUsers: ["ann@example.test"], claudeUsers: ["ann@example.test"], codexWarmup: "week", checkinAccounts: [], checkinPlugins: [] } });
      return api(route);
    });
    await page.goto("http://magpie.test/?view=usage");
    const left = page.locator("#quotaMode .opt").nth(1);
    await left.waitFor();
    const saved = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/settings/quota-left");
    await left.click();
    await saved;
    await page.locator("#quotaMode .opt.on", { hasText: "Left" }).waitFor();
    assert.deepEqual(asked, [], "Settings was not read yet");
    // no reload: the settings stay what the switch set
    await page.locator('[data-view="providers"]').first().click();
    await page.locator('#providers .row.provider[data-id="codex"]').click();
    const adv = page.locator(".editor details.advanced");
    await adv.waitFor();
    if (!(await adv.evaluate((d) => d.open))) await adv.locator(":scope > summary").click();
    const box = page.locator(".editor .prov-prefs");
    await box.locator("#codexWarmList .row").filter({ visible: true }).first().waitFor();
    await box.locator("#warmSegs .opt").first().waitFor();
    assert((await box.locator("#warmSegs .opt").count()) > 1, "Warm up on reset has its choices");
    assert((await box.locator("#warmAtSegs .opt").count()) > 1, "Daily warm-up has its choices");
    assert.equal(await box.locator("#warmSegs .opt.on").count(), 1, "one of them picked");
    // every warm-up row shown has something beside its name
    assert.deepEqual(await box.evaluateAll((bs) => bs.flatMap((b) => [...b.querySelectorAll("#codexWarmList .row.pref")]).filter((r) => r.offsetParent && ![...r.children].some((c) => !c.classList.contains("who") && c.getBoundingClientRect().width > 0)).map((r) => r.querySelector(".name")?.textContent)), [], "a name with nothing beside it");
    assert.deepEqual(errors, []);
  });
}
