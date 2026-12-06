// Run with Node's test runner and Playwright on the module path; see README.md.
// The tray panel's Arrange calls a subscription hidden only when a setting
// hides it: the panel's own Hide, or the Usage page hiding its every card
// (FakeshadowzZ on X). Devin, whose day and week windows the account
// serves none of (modelsOff, as a server before the fix sent them), was
// left with no card, and Arrange called it hidden with a Show that wrote
// nothing and changed nothing. Its row says it isn't hidden, and its pill
// hides it from the panel and shows it again. APIs are mocked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const off = (name, used) => ({ name, used, modelsOff: true });
const quotas = [
  { provider: "devin", name: "Devin", icon: "devin-color", user: "me@x.y", plan: "Pro", windows: [off("1 day", 20), off("7 days", 35)] },
  { provider: "codex", name: "Codex", icon: "codex-color", user: "x@y.z", windows: [{ name: "5-hour", used: 8 }] },
  { provider: "kimi", name: "Kimi Code", icon: "kimi-color", windows: [{ name: "Weekly", used: 30 }] },
];

function serve(lang, posts, settings) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/usage/arrange") {
      const body = route.request().postDataJSON();
      posts.push(body);
      if (body.panelHidden) settings.panelUsageHidden = body.panelHidden;
      if (body.cardsHidden) settings.usageCardsHidden = body.cardsHidden;
      return json(settings);
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/usage") return json({ days: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: Arrange calls hidden only what a setting hides`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(async () => { await browser.close(); });
      const errors = [], posts = [];
      const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", usageOrder: [], panelUsageHidden: [], usageCardsHidden: ["kimi|plan"], usageWindowsHidden: [] };
      const context = await browser.newContext({ viewport: { width: 440, height: 600 }, reducedMotion: "reduce" });
      await context.addInitScript(() => { try { localStorage.setItem("magpie.panelTab", "usage"); } catch {} });
      const page = await context.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, posts, settings));
      await page.goto("http://magpie.test/?mode=panel");
      await page.waitForFunction(() => document.querySelectorAll("#panelQuota .pq-card").length >= 1);
      const tr = (s, v) => page.evaluate(([s, v]) => t(s, v), [s, v]);
      const row = (key) => page.locator(`#panelQuota .pq-arow[data-key="${key}"]`);
      const away = (key) => row(key).evaluate((r) => r.classList.contains("put-away"));

      await page.locator("#panelQuota .pq-arrange").click();
      await page.waitForSelector("#panelQuota .pq-arow");
      // no setting hides Devin: not hidden, and its pill hides it
      assert.equal(await away("devin"), false, "Devin shows as hidden though nothing hides it");
      assert.equal(await row("devin").locator(".pq-hidden").count(), 0);
      assert.equal(await row("devin").locator(".pq-show").textContent(), await tr("Hide"));
      // the Usage page hid Kimi's every card: hidden, as before
      assert.equal(await away("kimi"), true);
      assert.equal(await row("kimi").locator(".pq-show").textContent(), await tr("Show"));

      // Devin's pill hides it from the panel, and shows it again
      await row("devin").locator(".pq-show").click();
      await page.waitForFunction(() => document.querySelector('#panelQuota .pq-arow[data-key="devin"]').classList.contains("put-away"));
      assert.equal(await row("devin").locator(".pq-show").textContent(), await tr("Show"));
      await row("devin").locator(".pq-show").click();
      await page.waitForFunction(() => !document.querySelector('#panelQuota .pq-arow[data-key="devin"]').classList.contains("put-away"));
      assert.deepEqual(posts.splice(0), [{ panelHidden: ["devin"] }, { panelHidden: [] }]);
      assert.deepEqual(settings.usageCardsHidden, ["kimi|plan"], "the page's own list is left as it was");
      assert.deepEqual(errors, []);
    });
  }
}
