// Run with Node's test runner and Playwright on the module path; see README.md.
// #9811 (recih): Claude's accounts kept apart from Claude Code. In the
// Claude editor's Advanced, folded by default, a tick under "Claude Code's
// sign-in" posts provider/isolated, and the redraw keeps it ticked;
// unticking posts it off. Kept apart, nothing on the page moves Claude
// Code's own sign-in: no Use, no "Only switch Claude Code's sign-in", no
// auto-switch box, and no account is the one Claude Code is on. With Only
// switch on, the opposite ask, the tick isn't offered. In English,
// Chinese, Japanese and German, Chromium and WebKit, at 1100 and 420 wide.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const claude = ({ isolated = false, switchOnly = false } = {}) => ({
  id: "claude", name: "Claude", icon: "claude-color", chat: "", responses: "", anthropic: "", catalog: "", routing: "", switchOnly, isolated,
  models: [{ id: "claude-sonnet-5", name: "Claude Sonnet 5", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: {
    agent: "claude", agentName: "Claude Code", user: "work@example.com", plan: "MAX",
    // kept apart, none is the one Claude Code is on (provider.claudeApart)
    logins: [{ user: "work@example.com", plan: "MAX", active: !isolated, on: true }, { user: "spare@example.com", plan: "PRO", on: true }],
  },
});

function serve(lang, first, posts) {
  let list = [first];
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  const providers = () => ({ providers: list, presets: [], excluded: [], gateway: { running: true, window: true } });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname === "/api/provider/isolated") {
      const body = route.request().postDataJSON();
      posts.push(body);
      list = [claude({ isolated: body.isolated })];
      return json(providers());
    }
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const label = {
  en: "Keep accounts apart from Claude Code",
  zh: "账号与 Claude Code 分开",
  ja: "アカウントを Claude Code と分ける",
  de: "Konten von Claude Code getrennt halten",
};
const strings = [
  "Keep accounts apart from Claude Code",
  "Claude Code's sign-in",
  "magpie never reads or switches Claude Code's own sign-in: each account is signed in in magpie, and the order only says which the gateway uses first.",
  "magpie no longer reads or switches Claude Code's own sign-in",
  "magpie reads and switches Claude Code's sign-in again",
  "Claude Code on this computer keeps this sign-in; sign in again in magpie to give magpie one of its own",
  "magpie keeps its Claude accounts apart from Claude Code's own sign-in: turn off \"Keep accounts apart from Claude Code\" first",
  "The gateway uses this account first",
];
const tickSel = ".editor details.advanced label.tick:has(input)";

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 420]) {
    for (const lang of Object.keys(label)) {
      const open = async (t, opts) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, claude(opts), posts));
        await page.goto("http://magpie.test/?view=providers");
        // the first draw waits on the page's first reads: a load's room, not a click's (#4470)
        const row = page.locator(".row.provider", { hasText: "Claude" }).first();
        await row.waitFor({ timeout: 60000 });
        await row.click();
        await page.locator(".editor .acc").first().waitFor();
        return { page, errors, posts };
      };
      // the tick, from Advanced unfolded: folded by default, as a rare choice is
      const apart = async (page) => {
        const adv = page.locator(".editor details.advanced");
        await adv.waitFor({ state: "attached" });
        assert.equal(await adv.evaluate((d) => d.open), false, "Advanced is folded");
        await adv.locator(":scope > summary").click();
        const l = page.locator(tickSel, { hasText: label[lang] });
        await l.waitFor();
        return l;
      };

      test(`${engine} ${width} ${lang}: a tick in Advanced keeps Claude's accounts apart from Claude Code`, async (t) => {
        const { page, errors, posts } = await open(t, {});
        // not kept apart: Claude Code's sign-in is switched as before
        await page.locator(".editor .accts .switch-only").waitFor();
        const l = await apart(page);
        assert.equal(await l.locator("input").isChecked(), false);
        if (lang === "en") {
          const missing = await page.evaluate((ks) => ["zh", "zh-TW", "ja", "de"].flatMap((l) => ks.filter((k) => !I18N[l][k]).map((k) => `${l}: ${k}`)), strings);
          assert.deepEqual(missing, [], "every string has its translations");
        }
        await l.scrollIntoViewIfNeeded();
        const box = await l.boundingBox();
        assert.ok(box.x >= 0 && box.x + box.width <= width, `the tick fits across ${width}`);
        await l.locator("input").click();
        // Advanced has Download Claude Code automatically's tick too, ticked by default: only this one counts
        await page.waitForFunction(([s, w]) => [...document.querySelectorAll(s)].some((e) => e.textContent.includes(w) && e.querySelector("input").checked), [tickSel, label[lang]]);
        assert.deepEqual(posts, [{ id: "claude", isolated: true }]);
        // kept apart, nothing moves Claude Code's sign-in, once redrawn
        await page.locator(".editor .accts .switch-only").waitFor({ state: "detached" });
        assert.equal(await page.locator(".editor .accts .switch-only").count(), 0, "no Only switch");
        assert.equal(await page.locator(".editor .accts .auto-switch").count(), 0, "no auto-switch");
        const use = await page.evaluate(() => t("Use"));
        assert.equal(await page.locator(".editor .accts .acc button").filter({ hasText: new RegExp(`^${use}$`) }).count(), 0, "no Use");
        await page.locator(tickSel, { hasText: label[lang] }).locator("input").click();
        await page.waitForFunction(([s, w]) => ![...document.querySelectorAll(s)].some((e) => e.textContent.includes(w) && e.querySelector("input").checked), [tickSel, label[lang]]);
        assert.deepEqual(posts, [{ id: "claude", isolated: true }, { id: "claude", isolated: false }]);
        await page.locator(".editor .accts .switch-only").waitFor();
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${width} ${lang}: kept apart is drawn ticked; with Only switch on it isn't offered`, async (t) => {
        const kept = await open(t, { isolated: true });
        assert.equal(await (await apart(kept.page)).locator("input").isChecked(), true);
        assert.equal(await kept.page.locator(".editor .accts .switch-only").count(), 0);
        assert.equal(await kept.page.locator(".editor .accts .auto-switch").count(), 0);
        const only = await open(t, { switchOnly: true });
        await only.page.locator(".editor details.advanced > summary").click();
        await only.page.locator(".editor details.advanced[open]").waitFor();
        // claudeapart.js would draw it from its own import, by now loaded
        await only.page.evaluate(() => import("./claudeapart.js"));
        assert.equal(await only.page.locator(tickSel, { hasText: label[lang] }).count(), 0);
        assert.deepEqual([...kept.errors, ...only.errors], []);
      });
    }
  }
}
