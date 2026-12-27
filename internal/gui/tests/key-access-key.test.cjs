// Run with Node's test runner and Playwright on the module path; see README.md.
// A key's own Volcengine account's access key (HeavenZhi on X: Ark keys
// of several accounts in one provider, every key showing the plan of the
// account whose access key the provider has). In an Ark provider with
// more than one key, a key's Change key box has an Advanced fold, shut
// until the key has its own: AccessKey ID and Secret Access Key. Enter
// (or Save) posts keys/accesskey with the key's id; a click on the fold
// leaves the key's box open; the saved Secret is never shown, its field
// saying one is saved, and Save with it blank keeps it; Remove posts
// clear. An Ark provider with one key has no fold. In every language, at
// a wide and a narrow window; nothing scrolls.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const ark = (many) => ({
  id: "ark", name: "Ark", icon: "generic", chat: "https://ark.example.com/api/coding/v3", responses: "", anthropic: "", catalog: "",
  models: [{ id: "big", name: "", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "ark-…one" }, proxy: "", keyAccessKey: true,
  keyList: [
    { id: "aaaaaaaaaa", name: "Main", masked: "ark-…one", on: true, active: true },
    ...(many ? [
      { id: "bbbbbbbbbb", name: "Team", masked: "ark-…two", on: true },
      { id: "dddddddddd", name: "Other", masked: "ark-…six", on: true, accessKey: { id: "AKOTHER", secret: true } },
    ] : []),
  ],
});

function serve(lang, posts, many) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  const providers = () => ({ providers: [ark(many)], presets: [], excluded: [], gateway: { running: true, window: true } });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname.startsWith("/api/keys/")) {
      posts.push({ path: url.pathname, ...JSON.parse(route.request().postData() || "{}") });
      return json(providers());
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const want = {
  en: { edit: "Change key", adv: "Advanced", id: "AccessKey ID", secret: "Secret Access Key", saved: "Secret Access Key saved", save: "Save", remove: "Remove", note: "Team's plan is read with its own access key", kept: "Other's plan is read with its own access key", cleared: "Other's plan is read with the provider's access key" },
  zh: { edit: "更换密钥", adv: "高级", id: "AccessKey ID", secret: "Secret Access Key", saved: "Secret Access Key 已保存", save: "保存", remove: "移除", note: "Team 的套餐用量改用它自己的访问密钥查询", kept: "Other 的套餐用量改用它自己的访问密钥查询", cleared: "Other 的套餐用量按供应商的访问密钥查询" },
  "zh-TW": { edit: "更換金鑰", adv: "進階", id: "AccessKey ID", secret: "Secret Access Key", saved: "Secret Access Key 已儲存", save: "儲存", remove: "移除", note: "Team 的方案用量改用它自己的存取金鑰查詢", kept: "Other 的方案用量改用它自己的存取金鑰查詢", cleared: "Other 的方案用量按供應商的存取金鑰查詢" },
  ja: { edit: "キーを変更", adv: "詳細設定", id: "AccessKey ID", secret: "シークレットアクセスキー", saved: "シークレットアクセスキー保存済み", save: "保存", remove: "削除", note: "Team のプラン使用量は自身のアクセスキーで照会します", kept: "Other のプラン使用量は自身のアクセスキーで照会します", cleared: "Other のプラン使用量はプロバイダーのアクセスキーで照会します" },
  de: { edit: "Schlüssel ändern", adv: "Erweitert", id: "AccessKey ID", secret: "Secret Access Key", saved: "Secret Access Key gespeichert", save: "Speichern", remove: "Entfernen", note: "Die Plannutzung von Team wird mit seinem eigenen Zugriffsschlüssel abgefragt", kept: "Die Plannutzung von Other wird mit seinem eigenen Zugriffsschlüssel abgefragt", cleared: "Die Plannutzung von Other wird mit dem Zugriffsschlüssel des Anbieters abgefragt" },
};

// .holds comes and goes with the wheel (app.js), and is no scroll
const scrolled = (page) => page.evaluate(() => [window.scrollY, ...[...document.querySelectorAll("*")].filter((e) => e.scrollTop > 0).map((e) => `${e.className.replace(/\s*\bholds\b/, "")}:${e.scrollTop}`)].join(" "));
const sideways = (page) => page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth + 1);
async function reach(page, row) {
  await page.mouse.move(200, 300);
  for (let i = 0; i < 30 && !(await row.evaluate((e) => e.getBoundingClientRect().bottom < innerHeight - 160)); i++) await page.mouse.wheel(0, 200);
  await page.waitForTimeout(200);
  await row.hover();
}
const posted = async (page, posts, n = 1) => { for (let i = 0; i < 60 && posts.length < n; i++) await page.waitForTimeout(50); };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(want)) {
    for (const width of [1100, 420]) {
      const w = want[lang];
      const open = async (t, name, id, many = true) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const context = await browser.newContext({ viewport: { width, height: 1100 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts, many));
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${name}.png`), fullPage: true });
          }
          await browser.close();
        });
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Ark" }).first().click();
        const row = page.locator(`.acc[data-account-id="${id}"]`);
        await row.waitFor();
        await reach(page, row);
        const sc = await scrolled(page);
        await row.getByRole("button", { name: w.edit, exact: true }).click();
        await row.locator("input.key-value-in").waitFor();
        return { page, errors, posts, row, sc };
      };

      test(`${engine} ${lang} ${width}px: a key's own Volcengine access key, under Advanced`, async (t) => {
        const { page, errors, posts, row, sc } = await open(t, "key-access-key", "bbbbbbbbbb");
        const fold = row.locator("details.key-access-key");
        assert.equal((await fold.locator("summary").textContent()).trim(), w.adv);
        assert.equal(await fold.evaluate((d) => d.open), false, "the fold is open on a key with none");
        await fold.locator("summary").click();
        await page.waitForFunction(() => document.querySelector("details.key-access-key")?.open);
        assert.equal(await row.locator("input.key-value-in").count(), 1, "the key's box closed on a click on Advanced");
        const id = fold.getByRole("textbox", { name: w.id, exact: true });
        const secret = fold.getByLabel(w.secret, { exact: true });
        assert.equal(await id.getAttribute("placeholder"), w.id);
        assert.equal(await secret.getAttribute("type"), "password");
        assert.equal(await secret.getAttribute("placeholder"), w.secret);
        // nothing typed: Save asks for the ID, then for the Secret
        const save = fold.getByRole("button", { name: w.save, exact: true });
        await save.click();
        await page.waitForTimeout(150);
        assert.equal(await id.evaluate((e) => e === document.activeElement), true, "Save with no ID didn't point at it");
        assert.equal(await row.locator("input.key-value-in").count(), 1, "the key's box closed as the ID took the focus");
        await id.fill("AKTEAM");
        await save.click();
        await page.waitForTimeout(150);
        assert.deepEqual(posts, []);
        assert.equal(await secret.evaluate((e) => e === document.activeElement), true, "Save with no Secret didn't point at it");
        assert(!(await sideways(page)), "the fold scrolls the page sideways");
        await secret.fill("sk-team");
        assert.equal(await scrolled(page), sc, "opening the fold or typing in it scrolled");
        await secret.press("Enter");
        await posted(page, posts);
        assert.deepEqual(posts, [{ path: "/api/keys/accesskey", id: "ark", ref: "bbbbbbbbbb", accessKeyID: "AKTEAM", secret: "sk-team" }]);
        await page.waitForFunction((n) => document.querySelector("#status")?.textContent.trim() === n, w.note);
        const box = await row.boundingBox();
        assert(box && box.y >= 0 && box.y + box.height <= 800, `the key's row left the window: ${JSON.stringify(box)}`);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: a key's saved Secret is never shown, Save keeps it, and Remove takes it off`, async (t) => {
        const { page, errors, posts, row } = await open(t, "key-access-key-saved", "dddddddddd");
        const fold = row.locator("details.key-access-key");
        assert.equal(await fold.evaluate((d) => d.open), true, "the fold is shut on a key with its own");
        assert.equal(await fold.getByRole("textbox", { name: w.id, exact: true }).inputValue(), "AKOTHER");
        const secret = fold.getByLabel(w.secret, { exact: true });
        assert.equal(await secret.inputValue(), "");
        assert.equal(await secret.getAttribute("placeholder"), w.saved);
        assert(!(await sideways(page)), "the fold scrolls the page sideways");
        await fold.getByRole("button", { name: w.save, exact: true }).click();
        await posted(page, posts);
        assert.deepEqual(posts, [{ path: "/api/keys/accesskey", id: "ark", ref: "dddddddddd", accessKeyID: "AKOTHER", secret: "" }]);
        await page.waitForFunction((n) => document.querySelector("#status")?.textContent.trim() === n, w.kept);
        posts.length = 0;
        await row.hover();
        await row.getByRole("button", { name: w.edit, exact: true }).click();
        await row.locator("details.key-access-key").getByRole("button", { name: w.remove, exact: true }).click();
        await posted(page, posts);
        assert.deepEqual(posts, [{ path: "/api/keys/accesskey", id: "ark", ref: "dddddddddd", clear: true }]);
        await page.waitForFunction((n) => document.querySelector("#status")?.textContent.trim() === n, w.cleared);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: Escape in the access key fold leaves the key as it was`, async (t) => {
        const { page, errors, posts, row } = await open(t, "key-access-key-esc", "dddddddddd");
        const id = row.locator("details.key-access-key").getByRole("textbox", { name: w.id, exact: true });
        await id.fill("AKNEW");
        await id.press("Escape");
        await row.locator("input.key-value-in").waitFor({ state: "detached" });
        await page.waitForTimeout(150);
        assert.deepEqual(posts, []);
        assert.equal(await page.locator("details.key-access-key").count(), 0);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: an Ark provider with one key has no access key fold`, async (t) => {
        const { page, errors, posts, row } = await open(t, "key-access-key-one", "aaaaaaaaaa", false);
        assert.equal(await row.locator("details.key-access-key").count(), 0);
        const field = row.locator("input.key-value-in");
        await field.fill("ark-new");
        await field.press("Enter");
        await posted(page, posts);
        assert.deepEqual(posts, [{ path: "/api/keys/replace", id: "ark", ref: "aaaaaaaaaa", key: "ark-new" }]);
        assert.deepEqual(errors, []);
      });
    }
  }
}
