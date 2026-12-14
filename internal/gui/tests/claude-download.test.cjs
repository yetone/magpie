// Run with Node's test runner and Playwright on the module path; see README.md.
// Download Claude Code automatically (Alex on Discord): in the Claude
// editor's Advanced, folded by default, a tick under "Claude Code", on
// unless the user turned it off. Unticking posts settings/claude-code-
// download off; with a copy magpie downloaded before, a button offers to
// delete it, which posts claude-code/remove and goes once it is gone.
// Ticking again posts it on. With Only switch on it is offered too. In
// English, Chinese (both), Japanese and German, Chromium and WebKit, at 1100 and
// 420 wide.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const claude = ({ switchOnly = false } = {}) => ({
  id: "claude", name: "Claude", icon: "claude-color", chat: "", responses: "", anthropic: "", catalog: "", routing: "", switchOnly, isolated: false,
  models: [{ id: "claude-sonnet-5", name: "Claude Sonnet 5", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: {
    agent: "claude", agentName: "Claude Code", user: "work@example.com", plan: "MAX",
    logins: [{ user: "work@example.com", plan: "MAX", active: true, on: true }],
  },
});

function serve(lang, first, posts) {
  let prefs = { lang, theme: "light", claudeCodeKept: true };
  const state = { agents: [], profiles: [], settings: prefs };
  const providers = () => ({ providers: [first], presets: [], excluded: [], gateway: { running: true, window: true } });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") return json(prefs);
    if (url.pathname === "/api/settings/claude-code-download") {
      const body = route.request().postDataJSON();
      posts.push(["download", body]);
      prefs = { ...prefs, claudeCodeNoDownload: !body.on || undefined };
      return json(prefs);
    }
    if (url.pathname === "/api/claude-code/remove") {
      posts.push(["remove"]);
      prefs = { ...prefs, claudeCodeKept: undefined };
      return json(prefs);
    }
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const label = {
  en: "Download Claude Code automatically",
  zh: "自动下载 Claude Code",
  "zh-TW": "自動下載 Claude Code",
  ja: "Claude Code を自動でダウンロード",
  de: "Claude Code automatisch herunterladen",
};
const strings = [
  "Download Claude Code automatically",
  "Delete downloaded Claude Code",
  "magpie downloads Claude Code when this computer has none",
  "magpie no longer downloads Claude Code",
  "Deleted the Claude Code magpie downloaded",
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
        const adv = page.locator(".editor details.advanced");
        await adv.waitFor({ state: "attached" });
        assert.equal(await adv.evaluate((d) => d.open), false, "Advanced is folded");
        await adv.locator(":scope > summary").click();
        const l = page.locator(tickSel, { hasText: label[lang] });
        await l.waitFor();
        return { page, errors, posts, l };
      };

      test(`${engine} ${width} ${lang}: Download Claude Code automatically, off and on, and the download deleted`, async (t) => {
        const { page, errors, posts, l } = await open(t, {});
        assert.equal(await l.locator("input").isChecked(), true, "on by default");
        const del = page.locator(".editor .claude-dl button");
        assert.equal(await del.count(), 0, "no delete while the download is on");
        if (lang === "en") {
          const missing = await page.evaluate((ks) => ["zh", "zh-TW", "ja", "de"].flatMap((l) => ks.filter((k) => !I18N[l][k]).map((k) => `${l}: ${k}`)), strings);
          assert.deepEqual(missing, [], "every string has its translations");
        }
        await l.scrollIntoViewIfNeeded();
        const box = await l.boundingBox();
        assert.ok(box.x >= 0 && box.x + box.width <= width, `the tick fits across ${width}`);
        // no line under it saying what it does
        assert.equal(await page.locator(".editor details.advanced .claude-dl").evaluate((b) => b.parentElement.querySelectorAll(".hint").length), 0);

        await l.locator("input").click();
        await del.waitFor();
        assert.deepEqual(posts, [["download", { on: false }]]);
        assert.equal(await page.locator(tickSel, { hasText: label[lang] }).locator("input").isChecked(), false);
        const words = await page.evaluate(() => t("Delete downloaded Claude Code"));
        assert.equal((await del.textContent()).trim(), words);
        await del.scrollIntoViewIfNeeded();
        const dbox = await del.boundingBox();
        assert.ok(dbox.x >= 0 && dbox.x + dbox.width <= width, `the delete button fits across ${width}`);

        await del.click();
        await del.waitFor({ state: "detached" });
        assert.deepEqual(posts, [["download", { on: false }], ["remove"]]);

        await page.locator(tickSel, { hasText: label[lang] }).locator("input").click();
        await page.waitForFunction(([s, w]) => [...document.querySelectorAll(s)].some((e) => e.textContent.includes(w) && e.querySelector("input").checked), [tickSel, label[lang]]);
        assert.deepEqual(posts, [["download", { on: false }], ["remove"], ["download", { on: true }]]);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${width} ${lang}: offered with Only switch on too`, async (t) => {
        const { l, errors } = await open(t, { switchOnly: true });
        assert.equal(await l.locator("input").isChecked(), true);
        assert.deepEqual(errors, []);
      });
    }
  }
}
