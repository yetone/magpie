// Run with Node's test runner and Playwright on the module path; see README.md.
// A key's own Baidu account's console sign-in (enocxzlw on X: Qianfan keys
// of two accounts in one provider, its one sign-in showing one account's
// usage). In a Qianfan Token Plan Personal provider with more than one
// key, a key's Change key box has an Advanced fold, shut until the key has
// its own: the provider's steps (open the console, drag the bookmarklet,
// a chip, to the bookmarks bar, paste) and why, the drag starting with the
// key's box left open, and a field for what it copied. Enter
// (or Save) posts qianfan/{id}/session with the key's ref; a click on the
// fold leaves the key's box open; nothing typed posts nothing. A key with
// its own says it is signed in, never the cookie, and Remove posts
// qianfan/{id}/signout with its ref; one Baidu ended says so and asks
// again. A provider with one key has no fold. In every language, at a wide
// and a narrow window; nothing scrolls.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const qianfan = (many) => ({
  id: "baidu-qianfan", name: "Qianfan", icon: "baiducloud-color", preset: "baidu-qianfan", chat: "https://qianfan.baidubce.com/v2/tokenplan/personal", responses: "", anthropic: "", catalog: "",
  models: [{ id: "ernie-5.0", name: "", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "bce-…one" }, proxy: "",
  qianfanPlan: { site: "", signedIn: true, url: "https://console.bce.baidu.com/qianfan/resource/token-plan", bookmarklet: "javascript:void 0" },
  keyList: [
    { id: "aaaaaaaaaa", name: "Main", masked: "bce-…one", on: true, active: true },
    ...(many ? [
      { id: "bbbbbbbbbb", name: "Team", masked: "bce-…two", on: true },
      { id: "dddddddddd", name: "Other", masked: "bce-…six", on: true, qianfan: {} },
      { id: "eeeeeeeeee", name: "Old", masked: "bce-…old", on: true, qianfan: { ended: true } },
    ] : []),
  ],
});

function serve(lang, posts, many) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  const providers = () => ({ providers: [qianfan(many)], presets: [], excluded: [], gateway: { running: true, window: true } });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname.startsWith("/api/qianfan/") || url.pathname.startsWith("/api/keys/")) {
      posts.push({ path: url.pathname, ...JSON.parse(route.request().postData() || "{}") });
      return json(providers());
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const want = {
  en: { edit: "Change key", adv: "Advanced", paste: "This key's account's console sign-in", save: "Save", remove: "Remove", signed: "Signed in to the Baidu Cloud console", ended: "Baidu Cloud ended this sign-in. Bring a new one:", note: "Team's plan is read with its own console sign-in", cleared: "Other's plan is read with the provider's console sign-in" },
  zh: { edit: "更换密钥", adv: "高级", paste: "这个 Key 所属账号的控制台登录", save: "保存", remove: "移除", signed: "已登录百度智能云控制台", ended: "百度智能云已结束这次登录，请重新带入：", note: "Team 的套餐用量改用它自己账号的控制台登录查询", cleared: "Other 的套餐用量按供应商的控制台登录查询" },
  "zh-TW": { edit: "更換金鑰", adv: "進階", paste: "這個 Key 所屬帳號的主控台登入", save: "儲存", remove: "移除", signed: "已登入百度智慧雲主控台", ended: "百度智慧雲已結束這次登入，請重新帶入：", note: "Team 的方案用量改用它自己帳號的主控台登入查詢", cleared: "Other 的方案用量按供應商的主控台登入查詢" },
  ja: { edit: "キーを変更", adv: "詳細設定", paste: "このキーのアカウントのコンソールサインイン", save: "保存", remove: "削除", signed: "Baidu Cloud コンソールにサインイン済み", ended: "Baidu Cloud がこのサインインを終了しました。新しいサインインを渡してください：", note: "Team のプラン使用量は自身のアカウントのコンソールサインインで照会します", cleared: "Other のプラン使用量はプロバイダーのコンソールサインインで照会します" },
  de: { edit: "Schlüssel ändern", adv: "Erweitert", paste: "Konsolen-Anmeldung des Kontos dieses Schlüssels", save: "Speichern", remove: "Entfernen", signed: "Bei der Baidu-Cloud-Konsole angemeldet", ended: "Baidu Cloud hat diese Anmeldung beendet. Bringen Sie eine neue mit:", note: "Die Plannutzung von Team wird mit der Konsolen-Anmeldung seines eigenen Kontos abgefragt", cleared: "Die Plannutzung von Other wird mit der Konsolen-Anmeldung des Anbieters abgefragt" },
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
        const context = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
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
        await page.locator(".row.provider", { hasText: "Qianfan" }).first().click();
        const row = page.locator(`.acc[data-account-id="${id}"]`);
        await row.waitFor();
        await reach(page, row);
        const sc = await scrolled(page);
        await row.getByRole("button", { name: w.edit, exact: true }).click();
        await row.locator("input.key-value-in").waitFor();
        return { page, errors, posts, row, sc };
      };

      test(`${engine} ${lang} ${width}px: a key's own Baidu console sign-in, under Advanced`, async (t) => {
        const { page, errors, posts, row, sc } = await open(t, "qianfan-key", "bbbbbbbbbb");
        const fold = row.locator("details.key-qianfan");
        assert.equal((await fold.locator("summary").textContent()).trim(), w.adv);
        assert.equal(await fold.evaluate((d) => d.open), false, "the fold is open on a key with none");
        await fold.locator("summary").click();
        await page.waitForFunction(() => document.querySelector("details.key-qianfan")?.open);
        assert.equal(await row.locator("input.key-value-in").count(), 1, "the key's box closed on a click on Advanced");
        assert.equal(await scrolled(page), sc, "opening the fold scrolled");
        // the provider's own steps and why (enocxzlw on X: a bare link and a
        // field, nothing a new user could follow, and the link not draggable)
        const bm = fold.locator(".stepplan ol.steps a.bookmarklet");
        assert.match(await bm.getAttribute("href"), /^javascript:/);
        assert.equal(await bm.evaluate((a) => a.draggable), true);
        const look = await bm.evaluate((a) => { const s = getComputedStyle(a); return [s.textDecorationLine, s.borderTopStyle, s.display]; });
        assert.deepEqual(look, ["none", "solid", "inline-block"], "the bookmarklet isn't the provider's chip");
        const words = await page.evaluate(() => [t("Sign in to the Baidu Cloud console in your browser ↗"), t("Drag "), t(" to the bookmarks bar (or "), t(" as a bookmark's URL), then click it on the signed-in page"), t("A key tells nothing of the plan's usage. Its month is told only to a sign-in on Baidu Cloud's console: bring yours here once and magpie keeps it, used for nothing else. If magpie can't use what the bookmarklet copied, paste the Cookie header of the console's request from your browser's developer tools.")]);
        const said = (await fold.locator(".inner").textContent()).replace(/\s+/g, " ");
        for (const s of words) assert(said.includes(s.trim().replace(/\s+/g, " ")), `the fold doesn't say ${JSON.stringify(s)}: ${said}`);
        assert(!said.includes("StepFun"), `the Baidu steps name StepFun: ${said}`);
        assert.equal(await fold.locator(".stepplan ol.steps > li").count(), 3);
        // a drag of the bookmarklet starts, and the key's box stays open
        await bm.evaluate((a) => { window.dragged = false; a.addEventListener("dragstart", () => { window.dragged = true; }); });
        const at = await bm.boundingBox();
        await page.mouse.move(at.x + at.width / 2, at.y + at.height / 2);
        await page.mouse.down();
        // up, out of the fold, as toward a bookmarks bar: dropped on its
        // field, the link would be typed into it
        await page.mouse.move(at.x + at.width / 2 + 10, at.y - 20, { steps: 6 });
        await page.mouse.move(at.x + at.width / 2 + 20, at.y - 60, { steps: 6 });
        await page.mouse.up();
        assert.equal(await page.evaluate(() => window.dragged), true, "the bookmarklet can't be dragged");
        await page.waitForTimeout(150);
        assert.equal(await row.locator("input.key-value-in").count(), 1, "the key's box closed under a drag of the bookmarklet");
        // the steps can run past the window's foot (de at 420px): the wheel
        // brings them, as it would for whoever reads them
        await reach(page, fold);
        const near = await scrolled(page);
        const paste = fold.getByLabel(w.paste, { exact: true });
        assert.equal(await paste.getAttribute("type"), "password");
        assert.equal(await paste.getAttribute("placeholder"), w.paste);
        // nothing pasted: Save points at the field and posts nothing
        await fold.getByRole("button", { name: w.save, exact: true }).click();
        await page.waitForTimeout(150);
        assert.deepEqual(posts, []);
        assert.equal(await paste.evaluate((e) => e === document.activeElement), true, "Save with nothing pasted didn't point at the field");
        assert.equal(await row.locator("input.key-value-in").count(), 1, "the key's box closed as the field took the focus");
        assert(!(await sideways(page)), "the fold scrolls the page sideways");
        await paste.fill("BDUSS=team");
        assert.equal(await scrolled(page), near, "Save or typing in the fold scrolled");
        await paste.press("Enter");
        await posted(page, posts);
        assert.deepEqual(posts, [{ path: "/api/qianfan/baidu-qianfan/session", ref: "bbbbbbbbbb", text: "BDUSS=team" }]);
        await page.waitForFunction((n) => document.querySelector("#status")?.textContent.trim() === n, w.note);
        const box = await row.boundingBox();
        assert(box && box.y >= 0 && box.y + box.height <= 800, `the key's row left the window: ${JSON.stringify(box)}`);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: a key signed in says so, and Remove signs it out`, async (t) => {
        const { page, errors, posts, row } = await open(t, "qianfan-key-signed", "dddddddddd");
        const fold = row.locator("details.key-qianfan");
        assert.equal(await fold.evaluate((d) => d.open), true, "the fold is shut on a key with its own");
        assert.equal((await fold.locator(".state").textContent()).trim(), w.signed);
        assert.equal(await fold.locator("input").count(), 0, "a signed-in key asks for a sign-in");
        assert(!(await sideways(page)), "the fold scrolls the page sideways");
        await fold.getByRole("button", { name: w.remove, exact: true }).click();
        await posted(page, posts);
        assert.deepEqual(posts, [{ path: "/api/qianfan/baidu-qianfan/signout", ref: "dddddddddd" }]);
        await page.waitForFunction((n) => document.querySelector("#status")?.textContent.trim() === n, w.cleared);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: a key whose sign-in Baidu ended asks for a new one`, async (t) => {
        const { page, errors, posts, row } = await open(t, "qianfan-key-ended", "eeeeeeeeee");
        const fold = row.locator("details.key-qianfan");
        assert.equal(await fold.evaluate((d) => d.open), true);
        assert.equal((await fold.locator(".state").textContent()).trim(), w.ended);
        const paste = fold.getByLabel(w.paste, { exact: true });
        await paste.fill("BDUSS=new");
        await fold.getByRole("button", { name: w.save, exact: true }).click();
        await posted(page, posts);
        assert.deepEqual(posts, [{ path: "/api/qianfan/baidu-qianfan/session", ref: "eeeeeeeeee", text: "BDUSS=new" }]);
        assert(!(await sideways(page)), "the fold scrolls the page sideways");
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: Escape in the sign-in fold leaves the key as it was`, async (t) => {
        const { page, errors, posts, row } = await open(t, "qianfan-key-esc", "bbbbbbbbbb");
        const fold = row.locator("details.key-qianfan");
        await fold.locator("summary").click();
        const paste = fold.getByLabel(w.paste, { exact: true });
        await paste.fill("BDUSS=x");
        await paste.press("Escape");
        await row.locator("input.key-value-in").waitFor({ state: "detached" });
        await page.waitForTimeout(150);
        assert.deepEqual(posts, []);
        assert.equal(await page.locator("details.key-qianfan").count(), 0);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: a Qianfan provider with one key has no sign-in fold`, async (t) => {
        const { page, errors, posts, row } = await open(t, "qianfan-key-one", "aaaaaaaaaa", false);
        assert.equal(await row.locator("details.key-qianfan").count(), 0);
        const field = row.locator("input.key-value-in");
        await field.fill("bce-v3/new");
        await field.press("Enter");
        await posted(page, posts);
        assert.deepEqual(posts, [{ path: "/api/keys/replace", id: "baidu-qianfan", ref: "aaaaaaaaaa", key: "bce-v3/new" }]);
        assert.deepEqual(errors, []);
      });
    }
  }
}
