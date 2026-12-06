// Run with Node's test runner and Playwright on the module path; see README.md.
// One model's own proxy (rigentei on X: 因为有些供应商的部分模型有地区限定，
// 能否单独设置供应商的某个模型是否使用代理？这样就不会影响能正常直连的模型):
// a model chip's right-click has Proxy, an app menu of the provider's
// (the default), Direct, Global proxy and each saved proxy. A pick is
// staged, tagged on the chip and sent with the editor's Save as
// modelPrefs; going back to the provider's sends "" so the server forgets
// it. A model saved with one shows its tag as the editor opens. In every
// language, both engines, wide and at a phone's width.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const relay = {
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "model-a", name: "model-a", on: true }, { id: "model-b", name: "model-b", on: true, proxy: "direct" }],
  agents: [], fallback: [], headers: {}, key: { set: true, masked: "sk-…one" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "",
};
const proxies = [{ id: "px1", name: "Tokyo", url: "http://10.0.0.1:8080" }];

function serve(lang, posts) {
  const providers = { providers: [relay], presets: [], excluded: [], gateway: { running: true, window: true } };
  const settings = { theme: "light", lang, proxy: "", proxySource: "off", proxies, version: "test", dir: "/test", lanURLs: [] };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/provider/save") { posts.push(route.request().postDataJSON()); return json(providers); }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { item: "Proxy: Provider's proxy…", own: "Provider's proxy", direct: "Direct", global: "Global proxy", staged: "model-a goes through Tokyo once saved" },
  zh: { item: "代理：供应商代理…", own: "供应商代理", direct: "直连", global: "全局代理", staged: "保存后 model-a 将通过 Tokyo" },
  "zh-TW": { item: "代理：供應商代理…", own: "供應商代理", direct: "直連", global: "全域代理", staged: "儲存後 model-a 將透過 Tokyo" },
  ja: { item: "プロキシ：プロバイダのプロキシ…", own: "プロバイダのプロキシ", direct: "直接接続", global: "グローバルプロキシ", staged: "保存後、model-a は Tokyo を通ります" },
  de: { item: "Proxy: Proxy des Anbieters…", own: "Proxy des Anbieters", direct: "Direkt", global: "Globaler Proxy", staged: "model-a geht nach dem Speichern über Tokyo" },
};

async function rclick(loc) {
  await loc.click({ button: "right", trial: true });
  await loc.page().evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
  await loc.click({ button: "right" });
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    for (const width of [900, 360]) {
      const w = words[lang];
      test(`${engine} ${lang} ${width}px: one model's own proxy`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-model-proxy.png`), fullPage: true });
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const posts = [];
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Relay" }).first().click();
        await page.locator(".editor .mchips .mchip").first().waitFor();
        const chip = (id) => page.locator(".editor .mchips .mchip", { hasText: id });

        // the one saved with its own way out says so; the other is quiet
        await chip("model-b").locator(".mproxy-tag").waitFor();
        assert.equal(await chip("model-b").locator(".mproxy-tag").textContent(), w.direct);
        assert.equal(await chip("model-a").locator(".mproxy-tag").count(), 0);

        await rclick(chip("model-a"));
        await page.locator(".pop.row-menu").getByRole("menuitem", { name: w.item }).click();
        const menu = page.locator(".pop.proto-menu.model-proxy-menu");
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".pm-name").allTextContents().then((n) => n.slice(-4)), [w.own, w.direct, w.global, "Tokyo"]);
        // the provider's own is named beside it: it follows Settings
        assert.equal(await menu.locator(".pm-item", { hasText: w.own }).locator(".pm-note").textContent(), w.global);
        // the menu stays on screen at a phone's width
        const box = await menu.boundingBox();
        assert.ok(box.x >= 0 && box.x + box.width <= width + 1, `menu at ${box.x}+${box.width} in ${width}px`);
        await menu.locator(".pm-item", { hasText: "Tokyo" }).click();
        await menu.waitFor({ state: "detached" });
        assert.equal(await chip("model-a").locator(".mproxy-tag").textContent(), "Tokyo");
        assert.equal(await page.locator("#status").textContent(), w.staged);
        assert.equal(posts.length, 0, "staged, not saved");

        // back to the provider's: its tag goes
        await rclick(chip("model-b"));
        await page.locator(".pop.row-menu").getByRole("menuitem", { name: new RegExp(w.direct) }).click();
        await menu.waitFor();
        await menu.locator(".pm-item", { hasText: w.own }).click();
        await menu.waitFor({ state: "detached" });
        assert.equal(await chip("model-b").locator(".mproxy-tag").count(), 0);
        // nothing sideways at a phone's width
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), "no page scrolling sideways");

        await page.locator(".editor button.text.primary").last().click();
        for (let i = 0; i < 40 && !posts.length; i++) await page.waitForTimeout(50);
        assert.deepEqual(posts[0]?.modelPrefs, { "model-a": { proxy: "@px1" }, "model-b": { proxy: "" } });
        assert.deepEqual(errors, []);
      });
    }
  }
}
