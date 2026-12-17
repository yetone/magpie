// Run with Node's test runner and Playwright on the module path; see README.md.
// The ways back to Providers' list from what opens under it (chen on
// Discord: 增加两个返回上一页的入口; 点击路径中的供应商 能跳转到上一页).
// Beside the sidebar, the header's path names the Add sheet or the
// provider whose editor is open ("My models / Providers / Add a provider"),
// and its "Providers" is a button back to the list, as Routing groups'
// gallery's path is. A provider's editor has "‹ Providers" at its head's
// leading edge, and one picked in the Add sheet "‹ Add a provider", back
// to the sheet. The sheet's Close is its Back for the mouse's Back button
// and Command-[ / Alt+←. The list alone has a plain path. No backend, the
// API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const presets = ["anthropic", "openai", "deepseek"].map((id) => ({ id, name: id, icon: "openai", kind: "vendor", chat: `https://api.${id}.example.com/v1`, added: false }));
const providers = Array.from({ length: 6 }, (_, i) => ({
  id: "p" + i, name: "Provider " + i, icon: "openai", preset: "", host: "api.example.com", chat: "https://api.example.com/v1",
  models: [{ id: "m", name: "", on: true }], agents: [], fallback: [], headers: {}, keyList: [], key: { set: true, masked: "sk-…ab12" },
}));
const words = {
  en: { group: "My models", tab: "Providers", add: "Add a provider" },
  zh: { group: "我的模型", tab: "供应商", add: "添加供应商" },
  "zh-TW": { group: "我的模型", tab: "供應商", add: "新增供應商" },
  ja: { group: "マイモデル", tab: "プロバイダ", add: "プロバイダを追加" },
  de: { group: "Meine Modelle", tab: "Anbieter", add: "Anbieter hinzufügen" },
};

function server(lang, width) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers, presets, excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const crumb = (page) => page.evaluate(() => {
  const c = document.querySelector("#crumb");
  return c.hidden ? null : [...c.children].filter((e) => e.tagName !== "I").map((e) => (e.matches("button.crumb-up") ? "^" : "") + e.textContent);
});
const sheetGone = (page) => page.waitForFunction(() => document.querySelector("#addSheet").hidden && !document.querySelector("#addSheet").getAnimations().length);
const modalGone = (page) => page.locator("#modal").waitFor({ state: "hidden" });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the path's Providers and the editor's back lead back to the list", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(words)) {
      for (const width of [1280, 420]) {
        await t.test(`${lang} ${width}`, async () => {
          const w = words[lang], side = width > 900;
          const page = await (await browser.newContext({ viewport: { width, height: 800 } })).newPage();
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, width));
          await page.goto("http://magpie.test/?view=providers");
          await page.locator("#providers .row").first().waitFor();
          await page.waitForTimeout(300);
          if (side) assert.deepEqual(await crumb(page), [w.group, w.tab], "the list alone: a plain path");
          else assert.equal(await crumb(page), null, "no path where there is no sidebar");

          // the Add sheet: the path names it, and its Providers closes it
          await page.locator("#addProvider").click();
          await page.locator("#addSheet .tile").first().waitFor();
          if (side) {
            await page.waitForFunction((want) => JSON.stringify([...document.querySelector("#crumb").children].filter((e) => e.tagName !== "I").map((e) => (e.matches("button.crumb-up") ? "^" : "") + e.textContent)) === want,
              JSON.stringify([w.group, "^" + w.tab, w.add]));
            await page.locator("#crumb .crumb-up").click();
            await sheetGone(page);
            assert.deepEqual(await crumb(page), [w.group, w.tab]);
            assert.equal(await page.locator("#view-providers").evaluate((v) => v.scrollTop), 0);
            await page.locator("#addProvider").click();
            await page.locator("#addSheet .tile").first().waitFor();
          }
          // Back (Command-[ / Alt+←, the mouse's Back) closes the sheet, as its Close does
          await page.waitForTimeout(400);
          await page.mouse.move(width / 2, 400);
          const mac = await page.evaluate(() => MAC);
          await page.keyboard.press(mac ? "Meta+BracketLeft" : "Alt+ArrowLeft");
          await sheetGone(page);

          // a provider's editor: its head leads back to the list
          await page.locator('#providers .row[data-id="p3"]').click();
          await page.locator("#modal .editor").waitFor();
          if (side) assert.deepEqual(await crumb(page), [w.group, "^" + w.tab, "Provider 3"], "the path names the provider");
          const back = page.locator("#modal .ehead .eback");
          assert.equal(await back.textContent(), "‹ " + w.tab);
          const lead = await page.locator("#modal .ehead").evaluate((h) => h.firstElementChild.matches(".eback"));
          assert(lead, "at the head's leading edge");
          await back.click();
          await modalGone(page);
          assert.equal(await page.evaluate(() => new URL(location.href).searchParams.get("edit")), null, "the list, no editor");
          if (side) assert.deepEqual(await crumb(page), [w.group, w.tab]);

          // one picked in the Add sheet leads back to the sheet
          await page.locator("#addProvider").click();
          await page.locator("#addSheet .find").fill("deepseek");
          await page.locator('#addSheet .tile[data-pick="deepseek"]').click();
          await page.locator("#modal .editor").waitFor();
          const back2 = page.locator("#modal .ehead .eback");
          assert.equal(await back2.textContent(), "‹ " + w.add);
          await back2.click();
          await modalGone(page);
          assert(!(await page.locator("#addSheet").evaluate((s) => s.hidden)), "back in the Add sheet");
          assert.deepEqual(errors, []);
          await page.context().close();
        });
      }
    }
  });
}
