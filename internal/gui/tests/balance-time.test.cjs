// A balance time path is explained in the editor and kept through Check
// balance and Save, in every language and at narrow and wide widths
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const { I18N } = strings();
const tr = (lang, key) => lang === "en" ? key : I18N[lang][key];
const resetLabel = { en: "Reset", zh: "重置", "zh-TW": "重置", ja: "リセット", de: "Reset" };
const assets = path.resolve(__dirname, "../assets");
const balancePath = "Reset: quota.resetsAt@; $left";
const relay = {
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "model-a", name: "Model A", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, keyList: [],
  balanceURL: "https://relay.example.com/api/balance", balancePath,
};

function server(lang, posted) {
  const providers = { providers: [relay], presets: [], excluded: [], gateway: { running: true, window: true } };
  return async route => {
    const url = new URL(route.request().url());
    const json = data => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/provider/")) {
      posted.push({ action: url.pathname, body: route.request().postDataJSON() });
      return json(url.pathname.endsWith("/balance") ? { ok: true, amount: "Reset 2028-01-01 · $5.00" } : providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); }
    catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"]) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}: balance time paths stay explained and saved`, async t => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await browser.newPage({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posted = [];
        page.on("pageerror", error => errors.push(error.message));
        await page.route("**/*", server(lang, posted));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Relay" }).click();
        const input = page.locator(".editor .bal-path");
        await input.waitFor();
        assert.equal(await input.inputValue(), balancePath);
        const hint = input.locator("xpath=ancestor::div[contains(concat(' ',normalize-space(@class),' '),' fld ')]").locator(".hint.expl");
        const text = await hint.textContent();
        assert(text.includes('"@"') && text.includes("quota.resetsAt@"), "the field explains the time suffix and gives an example");
        assert(text.includes(resetLabel[lang] + ": quota.resetsAt@"), "the example label uses the reader's language");
        if (lang !== "en") assert(!text.startsWith("Paths, e.g."), "the hint is translated");
        await input.scrollIntoViewIfNeeded();
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false, "the editor stays within the viewport");
        await input.hover();
        const help = page.locator(".set-hint.on");
        await help.waitFor();
        assert.equal(await help.textContent(), text);
        assert(await help.evaluate(el => {
          const box = el.getBoundingClientRect();
          return box.left >= 0 && box.right <= innerWidth && box.top >= 0 && box.bottom <= innerHeight;
        }), "the date syntax hint fits on screen");
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-balance-time.png`) });
        }
        const checked = page.waitForResponse(response => new URL(response.url()).pathname === "/api/provider/balance");
        await page.locator(".editor").getByRole("button", { name: tr(lang, "Check balance"), exact: true }).click();
        await checked;
        assert.equal(posted.find(p => p.action.endsWith("/balance")).body.balancePath, balancePath);
        const saved = page.waitForResponse(response => new URL(response.url()).pathname === "/api/provider/save");
        await page.locator(".editor .bar").getByRole("button", { name: tr(lang, "Save"), exact: true }).click();
        await saved;
        assert.equal(posted.find(p => p.action.endsWith("/save")).body.balancePath, balancePath);
        assert.deepEqual(errors, []);
      });
    }
  }
}
