// Run with Node's test runner and Playwright on the module path; see README.md.
// #8175: the Usage page's Allowances head fits a 420px desktop window in all
// five languages, with and without Used/Left; the Cards/Table switch and its
// neighboring buttons stay visible and usable. The API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const balance = { provider: "deepseek", name: "DeepSeek", icon: "deepseek", windows: [], balance: "¥17.41" };
const withUsedLeft = { ...balance, windows: [{ name: "5 hours", used: 20 }] };

function serve(lang, quota) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd" };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json([quota]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function geometry(page, at) {
  const got = await page.evaluate(() => {
    const view = document.querySelector("#view-usage");
    const head = document.querySelector("#quotaHead");
    const selectors = ["#usageToSet", "#usageMask", "#quotaView", "#quotaMode"];
    const controls = selectors.map((selector) => {
      const el = document.querySelector(selector), r = el.getBoundingClientRect();
      return { selector, hidden: el.hidden, disabled: !!el.disabled, left: r.left, right: r.right, top: r.top, bottom: r.bottom, width: r.width, height: r.height };
    }).filter((c) => !c.hidden);
    const hitTargets = [...document.querySelectorAll("#usageToSet, #usageMask, #quotaView .opt, #quotaMode .opt")].map((el) => {
      const r = el.getBoundingClientRect(), hit = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
      return { label: el.textContent.trim(), receivesPointer: hit === el || el.contains(hit) };
    });
    return { width: document.documentElement.clientWidth, pageWidth: document.documentElement.scrollWidth,
      viewWidth: view.clientWidth, viewScrollWidth: view.scrollWidth,
      headWidth: head.clientWidth, headScrollWidth: head.scrollWidth, controls, hitTargets };
  });
  assert.ok(got.pageWidth <= got.width + 1, `${at}: document scrolls sideways: ${JSON.stringify(got)}`);
  assert.ok(got.viewScrollWidth <= got.viewWidth + 1, `${at}: Usage view scrolls sideways: ${JSON.stringify(got)}`);
  assert.ok(got.headScrollWidth <= got.headWidth + 1, `${at}: Allowances head overflows: ${JSON.stringify(got)}`);
  for (const c of got.controls) {
    assert.equal(c.disabled, false, `${at}: ${c.selector} is disabled`);
    assert.ok(c.width > 0 && c.height > 0, `${at}: ${c.selector} is not visible: ${JSON.stringify(c)}`);
    assert.ok(c.left >= -1 && c.right <= got.width + 1, `${at}: ${c.selector} is outside the viewport: ${JSON.stringify(c)}`);
  }
  for (const target of got.hitTargets) assert.equal(target.receivesPointer, true, `${at}: ${target.label} is covered or outside its hit area`);
  return got;
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [900, 420]) {
      for (const [variant, quota] of [["balance only", balance], ["with Used/Left", withUsedLeft]]) {
        test(`${engine} ${lang} ${width}px ${variant}: Allowances controls fit and respond`, async (t) => {
          const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
          t.after(() => browser.close());
          const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, quota));
          await page.goto("http://magpie.test/?view=usage");
          await page.waitForSelector("#subscriptionUsage > .subscription-card[data-provider]");
          await geometry(page, `${lang} ${width}px ${variant} cards`);

          if (variant === "with Used/Left") {
            const modes = page.locator("#quotaMode .opt");
            assert.equal(await modes.count(), 2, `${lang} ${width}px: Used/Left is available`);
            await modes.nth(1).click();
            assert.equal(await modes.nth(1).evaluate((el) => el.classList.contains("on")), true, `${lang} ${width}px: Left is selected`);
            await geometry(page, `${lang} ${width}px ${variant} Left`);
          }

          const views = page.locator("#quotaView .opt");
          assert.equal(await views.count(), 2, `${lang} ${width}px: both Cards and Table are available`);
          await views.nth(1).click();
          await page.waitForSelector("#subscriptionUsage .qt");
          await geometry(page, `${lang} ${width}px ${variant} table`);
          await page.locator("#quotaView .opt").first().click();
          await page.waitForSelector("#subscriptionUsage > .subscription-card[data-provider]");
          await geometry(page, `${lang} ${width}px ${variant} cards again`);

          const mask = page.locator("#usageMask");
          const before = await mask.getAttribute("aria-pressed");
          await mask.click();
          assert.notEqual(await mask.getAttribute("aria-pressed"), before, `${lang} ${width}px: Mask button responds`);
          await geometry(page, `${lang} ${width}px ${variant} after Mask`);
          assert.deepEqual(errors, []);
        });
      }
    }
  }
}
