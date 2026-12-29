// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin's search API that takes no key (key: false in its search hook, as
// one whose keys are typed on the plugin's own page) is only picked and added:
// Settings' add row says "no key" in the key field's place, the picker where
// it was, with no Get a key or base URL. A key typed for the API picked before
// isn't sent with it (nor with one that signs in, which has no key field
// either), and no keys are listed under its row, unless it kept some
// from before, which can be removed there. One that asks for an address still
// does, and one that answers with no key (keyOptional) can still be given one.
// In all five languages, Chromium and WebKit, 980px and 420px wide, with the
// API faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, click } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const vendors = [
  { id: "tavily", name: "Tavily", keysURL: "https://app.tavily.com/home", base: "https://api.tavily.com" },
  { id: "free:web", name: "Free Web", keyOptional: true },
  { id: "paged:mix", name: "Paged Web", keyOptional: true, noKey: true, keysURL: "https://example.com/keys" },
  { id: "local:web", name: "Local Web", keyOptional: true, noKey: true, needURL: true },
  { id: "seek:web", name: "Seek Web", auth: { name: "SeekCo", signedIn: true, on: 1 } },
];
const words = {
  en: { add: "Add", addKey: "Add a key", none: "no key" },
  zh: { add: "添加", addKey: "添加密钥", none: "无需密钥" },
  "zh-TW": { add: "新增", addKey: "新增金鑰", none: "無需金鑰" },
  ja: { add: "追加", addKey: "キーを追加", none: "キー不要" },
  de: { add: "Hinzufügen", addKey: "Schlüssel hinzufügen", none: "kein Schlüssel" },
};

function serve(lang, posted) {
  let apis = [];
  const settings = () => ({ lang, theme: "light", searchVendors: vendors, searchAPIs: apis });
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, status = 200) => r.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: settings() });
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/settings/search-api") {
      const b = JSON.parse(r.request().postData());
      posted.push(b);
      // Paged Web, added a second time, kept a key from before its plugin took none
      const kept = b.vendor === "paged:mix" && posted.length > 1 ? [{ ref: "old", masked: "old…key" }] : [];
      apis = [...apis.filter((a) => a.vendor !== b.vendor), { vendor: b.vendor, name: vendors.find((v) => v.id === b.vendor).name, ready: true, url: b.url, keyList: kept }];
      return json(settings());
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) for (const width of [980, 420]) {
    const w = words[lang];
    test(`${engine} ${lang} ${width}px: a search API that takes no key is asked for none`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width, height: 1400 } })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const posted = [];
      await page.route("**/*", serve(lang, posted));
      await watchSettingsReads(page);
      await page.goto("http://magpie.test/?view=settings&tab=models");
      await settingsDrawn(page);
      const list = page.locator("#searchList");
      const head = list.locator(".row.search-add");
      const shown = async () => ({ key: await head.locator("input.search-key").isVisible(), url: await head.locator("input.search-url").isVisible(), get: await head.locator("button.link").isVisible(), says: await head.locator(".search-signs").isVisible() ? await head.locator(".search-signs").innerText() : "" });
      const pick = async (name) => {
        await click(page, head.locator("button.search-vendor"));
        await click(page, page.locator(".proto-menu .pm-item", { has: page.locator(".pm-name", { hasText: new RegExp(`^${name}$`) }) }));
        assert.equal(await head.locator("button.search-vendor").innerText(), name);
      };
      const add = async (n) => {
        await click(page, head.locator("button.text", { hasText: w.add }));
        await page.waitForFunction((n) => document.querySelectorAll("#searchList .row.search-api").length === n, n);
      };
      const unit = (v) => list.locator(`.search-unit[data-vendor="${v}"]`);
      await head.waitFor();

      // Tavily is picked first, and a key typed for it
      assert.deepEqual(await shown(), { key: true, url: true, get: true, says: "" });
      const at = (await head.locator("button.search-vendor").boundingBox()).x;
      await head.locator("input.search-key").fill("tvly-typed");

      // Paged Web takes none: it is picked and added, Tavily's key not sent along
      await pick("Paged Web");
      assert.deepEqual(await shown(), { key: false, url: false, get: false, says: w.none });
      assert(Math.abs((await head.locator("button.search-vendor").boundingBox()).x - at) <= 1, "the picker stays where it was");
      await add(1);
      assert.deepEqual(posted, [{ vendor: "paged:mix", key: "", url: "" }]);
      assert.equal(await unit("paged:mix").locator(".search-test").count(), 1, "it can be tested");
      assert.equal(await unit("paged:mix").locator(".row.search-keys").count(), 0, "no keys to list, nor one to add");

      // Local Web takes none either, but asks for its address
      await pick("Local Web");
      assert.deepEqual(await shown(), { key: false, url: true, get: false, says: w.none });
      await head.locator("input.search-url").fill("http://127.0.0.1:8080");
      await add(2);
      assert.deepEqual(posted[1], { vendor: "local:web", key: "", url: "http://127.0.0.1:8080" });

      // Free Web answers with no key and can be given one, as before
      await pick("Free Web");
      assert.deepEqual(await shown(), { key: true, url: true, get: false, says: "" });
      await add(3);
      assert.equal(await unit("free:web").locator(".row.search-keys").innerText().then((s) => s.includes(w.addKey)), true);

      // nor is a key typed for another sent with one that signs in
      await head.locator("input.search-key").fill("typed-for-free");
      await pick("Seek Web");
      await add(4);
      assert.deepEqual(posted[3], { vendor: "seek:web", key: "", url: "" });

      // a key Paged Web kept from before is listed, to be removed
      await pick("Paged Web");
      await click(page, head.locator("button.text", { hasText: w.add }));
      await unit("paged:mix").locator(".row.search-keys .acc[data-ref]").waitFor();
      assert.deepEqual(await unit("paged:mix").locator(".row.search-keys .acc[data-ref] code").allInnerTexts(), ["old…key"]);
      assert(await page.evaluate(() => document.scrollingElement.scrollWidth <= innerWidth), "nothing wider than the window");
      assert.deepEqual(errors, []);
    });
  }
}
