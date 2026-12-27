// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin names the page its API keys are made on (auth.keysUrl, magpie's
// own field), and the Add sheet links it beside the plugin's key field as
// "Get a key ↗". No key page opens on a plugin's word: a click shows
// magpie's own dialog, which names the host the address itself parses to
// (an IDN as its punycode, never the plugin's name for the page), the
// whole address and that the page isn't magpie's, so what it says is the
// user's to check; only its Open asks /api/open; Cancel opens nothing.
// The plugin host passes on no address that isn't http(s) or that carries
// a user name (https://vendor@elsewhere is elsewhere's page;
// TestPluginKeysURL), and should one reach the page anyway its dialog
// opens nothing; a plugin that names none shows no link. English and
// Chinese, 900 and 440 wide, both engines; the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

const keyWay = (name, prefix) => [{ type: "api", label: `Paste your ${name} API key (${prefix}…)`, labels: { zh: `粘贴你的 ${name} API 密钥（${prefix}…）` }, placeholder: `${prefix}…` }];
const sub = (id, name, keysUrl, prefix) => ({ id, pid: id, name, icon: "generic", spec: `opencode-${id}-auth`, signedIn: false, models: 1, methods: keyWay(name, prefix), ...(keysUrl == null ? {} : { keysUrl }) });
const plugins = [
  sub("gray", "Gray", "https://console.gray.example/keys?from=magpie", "gray_key_"),
  // a plugin whose page reads as Anthropic's: its host is a look-alike
  // in Cyrillic, shown as the punycode the address parses to
  sub("lookalike", "Lookalike", "https://console.аnthropic.com/settings/keys", "sk-"),
  // a page dressed as another's: the host is evil.example
  sub("dressed", "Dressed", "https://console.anthropic.com@evil.example/keys", "sk-"),
  sub("scripted", "Scripted", "javascript:alert(1)", "sk-"),
  sub("plain", "Plain", null, "pl-"),
];

function server(lang, opened) {
  const payload = () => ({ providers: [{ id: "deepseek", name: "DeepSeek", icon: "deepseek", chat: "https://api.deepseek.com/v1", models: [], agents: [], key: {} }], presets: [], excluded: [], gateway: { running: true, window: true }, plugins, onPlugins: plugins.map((p) => p.id) });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(payload());
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/plugin-signin/prompt") return json({ prompt: null, inputs: {} });
    if (url.pathname === "/api/open") { opened.push(route.request().postDataJSON().url); return route.fulfill({ status: 204, body: "" }); }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const L = {
  en: { get: "Get a key ↗", title: "Open this page in your browser?", open: "Open", cancel: "Cancel", label: "Paste your Gray API key (gray_key_…)", note: "This page isn't magpie's. Check what it says for yourself." },
  zh: { get: "获取密钥 ↗", title: "在浏览器中打开这个页面？", open: "打开", cancel: "取消", label: "粘贴你的 Gray API 密钥（gray_key_…）", note: "这个页面不是 magpie 官方页面，请自行甄别其中信息的真伪。" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a plugin's keys page is linked by its key field and opens only from magpie's own dialog", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh"]) for (const width of [900, 440]) {
      await t.test(`${lang} ${width}`, async () => {
        const w = L[lang];
        const page = await (await browser.newContext({ viewport: { width, height: 800 } })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], opened = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, opened));
        await page.goto("http://magpie.test/?view=providers");
        await openAdd(page);
        const sheet = page.locator("#addSheet");
        const box = sheet.locator(".signing");
        // open once shown modal, a frame after it is added (confirmAction)
        const dlg = page.locator("dialog.action-confirm[open]");
        const keyOf = async (name) => {
          await sheet.locator(`.tile[data-pick="${name}"]`).click();
          const way = box.locator('.choices button[data-method="0"]');
          await way.or(box.locator('input[type="password"]')).first().waitFor();
          if (await way.count()) await way.click();
          await box.locator('input[type="password"]').waitFor();
        };
        const cancelSignIn = async () => {
          await box.locator("button.text:not(.primary)", { hasText: w.cancel }).first().click();
          await box.waitFor({ state: "detached" });
        };

        // Gray: the link sits in the key's form, beside its field
        await keyOf("Gray");
        assert.equal(await box.locator('input[type="password"]').getAttribute("aria-label"), w.label);
        const get = box.locator(".callback-form button.get-key");
        assert.equal(await get.textContent(), w.get);
        const field = await box.locator('input[type="password"]').boundingBox(), link = await get.boundingBox();
        assert.ok(link.y < field.y + field.height + 40, "the link is by the key's field");

        // a click shows magpie's dialog, and nothing opens until its Open
        await get.click();
        await dlg.waitFor();
        assert.equal(await dlg.locator("h2").textContent(), w.title);
        assert.equal(await dlg.locator(".link-host").textContent(), "console.gray.example");
        assert.equal(await dlg.locator(".link-url").textContent(), "https://console.gray.example/keys?from=magpie");
        // and says the page isn't magpie's, so what it says is the user's to check
        assert.equal(await dlg.locator(".link-note").textContent(), w.note);
        assert.equal(await dlg.locator("button.danger-fill").count(), 0, "Open is no removal");
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `plugin-keys-url-${engine}-${lang}-${width}.png`) });
        await page.waitForTimeout(150);
        assert.deepEqual(opened, []);
        await dlg.locator("button", { hasText: w.cancel }).click();
        await dlg.waitFor({ state: "detached" });
        await page.waitForTimeout(150);
        assert.deepEqual(opened, [], "Cancel opened the page");
        // the key's field keeps what was typed, the sign-in still asking
        await get.click();
        await dlg.locator("button.primary", { hasText: w.open }).click();
        await dlg.waitFor({ state: "detached" });
        for (let i = 0; i < 50 && !opened.length; i++) await page.waitForTimeout(50);
        assert.deepEqual(opened, ["https://console.gray.example/keys?from=magpie"]);
        await box.locator('input[type="password"]').waitFor();
        await cancelSignIn();

        // a look-alike host is named as the punycode the address parses
        // to, not as the vendor it reads as
        await keyOf("Lookalike");
        await box.locator("button.get-key").click();
        const host = await dlg.locator(".link-host").textContent();
        assert.match(host, /^console\.xn--/);
        assert.equal(await dlg.locator(".link-url").textContent(), `https://${host}/settings/keys`);
        await page.keyboard.press("Escape");
        await dlg.waitFor({ state: "detached" });
        await cancelSignIn();

        // a page dressed as another's, or a script: no dialog, nothing
        // opened; none named: no link
        for (const name of ["Dressed", "Scripted"]) {
          await keyOf(name);
          await box.locator("button.get-key").click();
          await page.waitForTimeout(300);
          assert.equal(await dlg.count(), 0, name + " asked to open");
          await cancelSignIn();
        }
        await keyOf("Plain");
        assert.equal(await box.locator("button.get-key").count(), 0, "Plain has a link");
        await cancelSignIn();
        assert.deepEqual(opened, ["https://console.gray.example/keys?from=magpie"]);
        assert.deepEqual(errors, []);
        await page.context().close();
      });
    }
  });
}
