// Run with Node's test runner and Playwright on the module path; see README.md.
// cxzlw on Discord: a card ticked or unticked under Settings › Allowances in
// the menu bar took seconds to show or go. The menu saved nothing until it
// was shut, and the menu bar was drawn only after every vendor was read
// again. Each tick is saved as it is made, with the menu still open, and the
// pill names what is ticked at once, before the save is answered; the menu
// stays open on the same pill through the save, and its ticks hold. English
// and Chinese, Chromium and WebKit; no backend, the API is faked here.
// MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openPart } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

const quotas = [
  { provider: "claude", name: "Claude Code", icon: "claude-color", user: "a@b.c", plan: "Max", windows: [{ name: "5-hour", used: 42 }] },
  { provider: "kimi", name: "Kimi Code", icon: "kimi-color", windows: [{ name: "Weekly", used: 8 }] },
];

// the save is answered only when the test lets it go, as a slow one is
function server(lang, posts, held) {
  let cur = {
    theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd",
    dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
    codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "", workbuddyCheckin: false, noStats: false,
    trayUsage: "", trayUsages: [], trayUsageEvery: 3, vision: "", imageGen: "",
    version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", login: false,
    visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
  };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") {
        const body = req.postDataJSON();
        posts.push(body);
        await held.gate;
        cur = { ...cur, ...body, trayUsage: (body.trayUsages || [])[0] || "" };
      }
      return json(cur);
    }
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const W = { en: { off: "Off", two: "2 subscriptions" }, zh: { off: "关闭", two: "2 个订阅" } };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh"])) {
    test(`${engine} ${lang}: a tick in the menu bar's menu is saved and shown at once`, async (t) => {
      const w = W[lang];
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 900, height: 700 }, reducedMotion: "reduce" })).newPage();
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-tray-tick-live.png`) });
        }
        await browser.close();
      });
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], posts = [];
      const held = { gate: Promise.resolve() };
      let release = () => {};
      const hold = () => { held.gate = new Promise((r) => { release = r; }); };
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, posts, held));
      await page.goto("http://magpie.test/?view=usage");
      await page.locator("#prefs").click();
      await openPart(page, "usage");
      const pill = page.locator("#trayUsagePick button");
      await pill.waitFor();
      await pill.scrollIntoViewIfNeeded();
      const pillText = () => pill.evaluate((b) => b.textContent.trim());
      assert.equal(await pillText(), w.off);

      await pill.click();
      const menu = page.locator(".proto-menu");
      const items = menu.locator(".pm-item");
      await items.first().waitFor();
      const names = (await items.locator(".pm-name").allTextContents()).map((s) => s.trim());
      const claude = names.indexOf("Claude Code"), kimi = names.indexOf("Kimi Code");
      assert.ok(claude > 0 && kimi > 0, names.join(", "));

      // ticked: saved with the menu still open, the pill named before the
      // save is answered
      hold();
      await items.nth(claude).click();
      for (let i = 0; i < 50 && !posts.length; i++) await page.waitForTimeout(20);
      assert.deepEqual(posts.at(-1)?.trayUsages, ["claude|a@b.c"], "saved as it was ticked, the menu open");
      assert.equal(await menu.isVisible(), true, "the menu stays open");
      assert.equal(await pillText(), "Claude Code", "the pill says it before the save is answered");
      release();

      // a second tick in the same menu, after the save came back
      await page.waitForFunction(() => document.querySelector(".proto-menu"));
      hold();
      await items.nth(kimi).click();
      for (let i = 0; i < 50 && posts.length < 2; i++) await page.waitForTimeout(20);
      assert.deepEqual(posts.at(-1)?.trayUsages, ["claude|a@b.c", "kimi"]);
      assert.equal(await pillText(), w.two);
      release();
      await page.waitForTimeout(200); // the save's re-render
      assert.equal(await menu.isVisible(), true, "the menu stays open through the save");
      assert.deepEqual(await items.evaluateAll((bs) => bs.map((b) => b.getAttribute("aria-checked"))).then((a) => [a[claude], a[kimi]]), ["true", "true"], "both still ticked");

      // unticked: gone from the pill and saved at once
      hold();
      await items.nth(claude).click();
      for (let i = 0; i < 50 && posts.length < 3; i++) await page.waitForTimeout(20);
      assert.deepEqual(posts.at(-1)?.trayUsages, ["kimi"]);
      assert.equal(await pillText(), "Kimi Code");
      release();
      await page.keyboard.press("Escape");
      await page.waitForTimeout(200);
      assert.equal(posts.length, 3, "shutting the menu saves nothing more");
      assert.equal(await pillText(), "Kimi Code");
      assert.deepEqual(errors, []);
    });
  }
}
