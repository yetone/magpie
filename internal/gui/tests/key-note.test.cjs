// Run with Node's test runner and Playwright on the module path; see README.md.
// marovole on X: creating a provider's first API key had no remark/name box,
// unnamed saved keys hid renaming behind clicking the masked key text, and
// the pencil icon only rotated the key value. Verifies:
// 1. New API-key provider form offers an optional key name input and posts
//    keyName on provider/save (hidden when pasting multiple keys).
// 2. Unnamed saved key rows display an explicit Add note button that opens
//    the inline rename input and posts keys/rename.
// 3. The pencil editor allows editing the key's name alone (posts only
//    keys/rename) or both name and key value (posts keys/rename then
//    keys/replace), with zero horizontal overflow at 1100px and 420px.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

function serve(lang, posts) {
  const keys = [
    { id: "aaaaaaaaaa", name: "", masked: "sk-…one", on: true, active: true },
    { id: "bbbbbbbbbb", name: "Team", masked: "sk-…two", on: true },
  ];
  const relay = () => ({
    id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
    models: [{ id: "big", name: "", on: true }], agents: [], fallback: [], headers: {},
    key: { set: true, masked: "sk-…one" }, balanceToken: { takes: false, set: false }, proxy: "",
    keyList: keys.map((k) => ({ ...k })),
  });
  const preset = {
    id: "deepseek", name: "DeepSeek", icon: "deepseek", kind: "vendor",
    chat: "https://api.deepseek.com/v1", anthropic: "https://api.deepseek.com/anthropic",
    added: false,
  };
  const providers = () => ({ providers: [relay()], presets: [preset], excluded: [], gateway: { running: true, window: true } });
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };

  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname === "/api/provider/save") {
      posts.push({ path: url.pathname, body: req.postDataJSON() });
      return json(providers());
    }
    if (url.pathname === "/api/keys/rename") {
      const b = req.postDataJSON();
      posts.push({ path: url.pathname, body: b });
      const k = keys.find((x) => x.id === b.ref);
      if (k) k.name = b.name;
      return json(providers());
    }
    if (url.pathname === "/api/keys/replace") {
      const b = req.postDataJSON();
      posts.push({ path: url.pathname, body: b });
      const k = keys.find((x) => x.id === b.ref);
      if (k) { k.id = "cccccccccc"; k.masked = "sk-…new"; }
      return json(providers());
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

const want = {
  en: { addNote: "Add note", addBtn: "Add", edit: "Change key", rename: "Rename" },
  zh: { addNote: "加备注", addBtn: "添加", edit: "更换密钥", rename: "重命名" },
};

const sideways = (page) => page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth + 1);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(want)) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: first-key note, explicit Add note button, and pencil rename`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=providers");

        // 1. Creating a new preset provider shows optional key-note-field and posts keyName.
        await openAdd(page);
        await page.locator('#addSheet .tile[data-pick="DeepSeek"]').click();
        const ed = page.locator(".editor.new");
        await ed.waitFor();
        const keyIn = ed.locator('input[type="password"]').first();
        const noteIn = ed.locator("input.key-note-field");
        await noteIn.waitFor();
        assert(!(await sideways(page)), "new provider form scrolls sideways");
        // Pasting multiple keys hides the single-key note box; returning to one brings it back.
        await keyIn.fill("sk-1, sk-2");
        assert.equal(await noteIn.isVisible(), false, "multi-key paste should hide key-note-field");
        await keyIn.fill("sk-first-one");
        assert.equal(await noteIn.isVisible(), true, "single key should show key-note-field");
        await noteIn.fill("Personal");
        await ed.locator(".bar button.primary").click();
        for (let i = 0; i < 60 && !posts.some((p) => p.path === "/api/provider/save"); i++) await page.waitForTimeout(50);
        const saved = posts.find((p) => p.path === "/api/provider/save");
        assert(saved, "provider/save was not posted");
        assert.equal(saved.body.keyName, "Personal");
        await ed.waitFor({ state: "detached" });
        // Close addSheet if still open underneath.
        await page.keyboard.press("Escape");

        // 2. Open Relay: unnamed key shows explicit Add note button; clicking opens rename-in.
        posts.length = 0;
        await page.locator(".row.provider", { hasText: "Relay" }).first().click();
        const row1 = page.locator('.acc[data-account-id="aaaaaaaaaa"]');
        await row1.waitFor();
        const addNote = row1.locator("button.key-note");
        await addNote.waitFor();
        assert.equal((await addNote.textContent()).trim(), want[lang].addNote);
        assert.equal(await page.locator('.acc[data-account-id="bbbbbbbbbb"] button.key-note').count(), 0, "named key should not show Add note");
        assert(!(await sideways(page)), "saved keys view scrolls sideways");
        await addNote.click();
        const renIn = row1.locator("input.rename-in");
        await renIn.waitFor();
        await renIn.fill("Primary");
        await renIn.press("Enter");
        for (let i = 0; i < 60 && !posts.length; i++) await page.waitForTimeout(50);
        assert.deepEqual(posts, [{ path: "/api/keys/rename", body: { id: "relay", ref: "aaaaaaaaaa", name: "Primary" } }]);
        await page.waitForFunction(() => document.querySelector('.acc[data-account-id="aaaaaaaaaa"] .rename')?.textContent === "Primary");

        // 3. Pencil on Team: editing only name posts only keys/rename; editing both posts rename then replace.
        posts.length = 0;
        const row2 = page.locator('.acc[data-account-id="bbbbbbbbbb"]');
        await row2.getByRole("button", { name: want[lang].edit, exact: true }).click();
        const nameEdit = row2.locator("input.key-name-in");
        await nameEdit.waitFor();
        assert(!(await sideways(page)), "pencil edit scrolls sideways");
        await nameEdit.fill("Team-2");
        await nameEdit.press("Enter");
        for (let i = 0; i < 60 && !posts.length; i++) await page.waitForTimeout(50);
        assert.deepEqual(posts, [{ path: "/api/keys/rename", body: { id: "relay", ref: "bbbbbbbbbb", name: "Team-2" } }]);
        await page.waitForFunction(() => document.querySelector('.acc[data-account-id="bbbbbbbbbb"] .rename')?.textContent === "Team-2");

        posts.length = 0;
        await page.locator('.acc[data-account-id="bbbbbbbbbb"]').getByRole("button", { name: want[lang].edit, exact: true }).click();
        await page.locator('.acc[data-account-id="bbbbbbbbbb"] input.key-value-in').fill("sk-rotated");
        await page.locator('.acc[data-account-id="bbbbbbbbbb"] input.key-name-in').fill("Team-3");
        await page.locator('.acc[data-account-id="bbbbbbbbbb"] input.key-name-in').press("Enter");
        for (let i = 0; i < 60 && posts.length < 2; i++) await page.waitForTimeout(50);
        assert.deepEqual(posts, [
          { path: "/api/keys/rename", body: { id: "relay", ref: "bbbbbbbbbb", name: "Team-3" } },
          { path: "/api/keys/replace", body: { id: "relay", ref: "bbbbbbbbbb", key: "sk-rotated" } },
        ]);
        assert.deepEqual(errors, []);
      });
    }
  }
}
