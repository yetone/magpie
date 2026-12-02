// Run with Node's test runner and Playwright on the module path; see README.md.
// A key pasted into Add another key can be read back before it is added
// (#8205): Show beside the field turns it from password to text, Hide turns
// it back, and the key typed stays as it was and is the one posted. The
// field keeps most of the row at a narrow width. The editor's API key
// shares the button: Show reads the saved key into its empty field, and
// Hide takes it out again. In every language.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const relay = () => ({
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "big", name: "", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, balanceToken: { takes: false, set: false }, proxy: "",
  keyList: [
    { id: "aaaaaaaaaa", name: "", masked: "sk-…one", on: true, active: true },
    { id: "bbbbbbbbbb", name: "", masked: "sk-…two", on: true },
  ],
});

function serve(lang, posts) {
  const p = relay();
  // a provider with its one key: the editor's own API key field
  const solo = { ...relay(), id: "solo", name: "Solo", key: { set: true, masked: "sk-…sol" }, keyList: [] };
  const providers = { providers: [p, solo], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/provider/key") return json({ key: "sk-saved-one" });
    if (url.pathname === "/api/keys/add" && route.request().method() === "POST") {
      posts.push(route.request().postDataJSON());
      p.keyList = [...p.keyList, { id: "cccccccccc", name: "", masked: "sk-…ret", on: true }];
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { another: "Add another key", add: "Add", show: "Show", hide: "Hide" },
  zh: { another: "添加另一个密钥", add: "添加", show: "显示", hide: "隐藏" },
  "zh-TW": { another: "新增另一個金鑰", add: "新增", show: "顯示", hide: "隱藏" },
  ja: { another: "別のキーを追加", add: "追加", show: "表示", hide: "非表示" },
  de: { another: "Weiteren Schlüssel hinzufügen", add: "Hinzufügen", show: "Anzeigen", hide: "Ausblenden" },
};

// typeIs waits for the field's type: the click's script loads first
const typeIs = async (key, want, why) => {
  let got;
  for (let i = 0; i < 200 && (got = await key.getAttribute("type")) !== want; i++) await new Promise((r) => setTimeout(r, 50));
  assert.equal(got, want, why);
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) {
    test(`${engine} ${lang}: the editor's Show reads the saved key in, and Hide takes it out`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 900, height: 760 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(15000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, []));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator(".row.provider", { hasText: "Solo" }).first().click();
      await page.locator(".editor input[type=password]").first().waitFor();
      // held by a mark of its own: its type is what changes
      await page.locator(".editor input[type=password]").first().evaluate((e) => { e.dataset.k8205 = "1"; });
      const key = page.locator("[data-k8205]");
      assert.equal(await key.inputValue(), "");
      const pair = page.locator(".editor .pair").filter({ has: key });
      await pair.getByRole("button", { name: w.show, exact: true }).click();
      await typeIs(key, "text", "Show");
      assert.equal(await key.inputValue(), "sk-saved-one", "the saved key is read in");
      await pair.getByRole("button", { name: w.hide, exact: true }).click();
      await typeIs(key, "password", "Hide");
      assert.equal(await key.inputValue(), "", "the saved key goes again on Hide");
      // a key typed over it stays through Hide
      await key.fill("sk-typed");
      await pair.getByRole("button", { name: w.show, exact: true }).click();
      await typeIs(key, "text", "Show again");
      await pair.getByRole("button", { name: w.hide, exact: true }).click();
      await typeIs(key, "password", "Hide again");
      assert.equal(await key.inputValue(), "sk-typed");
      assert.deepEqual(errors, []);
    });
    for (const width of [900, 420]) {
      test(`${engine} ${lang} ${width}px: Add another key shows and hides the key pasted`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        let page;
        t.after(async () => {
          if (process.env.ARTIFACT_DIR && page) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-add-key-show.png`) });
          }
          await browser.close();
        });
        page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(15000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const posts = [];
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Relay" }).first().click();
        await page.locator(".editor .accts .acc.add").waitFor();
        await page.getByRole("button", { name: w.another }).click();
        const row = page.locator(".acc.adding");
        const key = row.locator(".kf input").nth(1);
        await key.waitFor();
        assert.equal(await key.getAttribute("type"), "password", "the key starts hidden");
        await key.fill("sk-secret-8205");
        const eye = row.getByRole("button", { name: w.show, exact: true });
        await eye.click();
        await typeIs(key, "text", "Show reads the key");
        assert.equal(await key.inputValue(), "sk-secret-8205");
        const hide = row.getByRole("button", { name: w.hide, exact: true });
        // the field keeps most of the row beside its button
        const [kb, rb] = [await key.boundingBox(), await row.locator(".kf").boundingBox()];
        assert.ok(kb.width >= rb.width * (width < 520 ? 0.6 : 0.4), `key ${kb.width}px of ${rb.width}px`);
        const hb = await hide.boundingBox();
        assert.ok(hb.x >= kb.x && hb.x + hb.width <= kb.x + kb.width + 0.5 && hb.y >= kb.y - 0.5 && hb.y + hb.height <= kb.y + kb.height + 0.5, `Hide sits in the field: ${JSON.stringify([hb, kb])}`);
        // the key's text stops before the button
        const room = await key.evaluate((e) => parseFloat(getComputedStyle(e).paddingInlineEnd) || parseFloat(getComputedStyle(e).paddingRight));
        assert.ok(kb.x + kb.width - room <= hb.x + 0.5, `text runs under Hide: padding ${room}px, Hide ${hb.width}px`);
        await hide.click();
        await typeIs(key, "password", "Hide hides it again");
        assert.equal(await key.inputValue(), "sk-secret-8205");
        await row.getByRole("button", { name: w.add, exact: true }).click();
        for (let i = 0; i < 300 && !posts.length; i++) await new Promise((r) => setTimeout(r, 50));
        assert.equal(posts[0]?.key, "sk-secret-8205");

        assert.deepEqual(errors, []);
      });
    }
  }
}
