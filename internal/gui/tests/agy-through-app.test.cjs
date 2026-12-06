// Run with Node's test runner and Playwright on the module path; see README.md.
// agy (Antigravity CLI) reads the Antigravity app's gateway and has no
// setting of its own to stay off it, so with the app connected an agy not
// connected on its own row is on magpie too (KorwinTeo on X, 0.1.5139: the
// row said "未接入 · 接入后要用 magpie 给的命令启动" while `agy models`
// listed magpie's). api.go sends `through: "Antigravity"` then
// (agent.ThroughApp), and the row says it is on magpie through the app and
// goes off only with it, lit. With the app off
// magpie the row reads not connected as before. Every language, wide and
// narrow, both engines. No backend: faked here, as api.go answers.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = [{ value: "magpie/deepseek/pro", label: "magpie/deepseek/pro", ref: "deepseek/pro" }, { value: "gemini-3-pro", label: "gemini-3-pro" }];

function fixture(lang, appOn) {
  const state = () => ({
    agents: [{
      id: "antigravity", name: "Antigravity", path: "/test/.gemini/config/config.json", icon: "antigravity-color", wired: appOn,
      fields: [{ key: "model", label: "model", value: appOn ? "magpie/deepseek/pro" : "", options: models }],
      models: { shown: 2, listed: 2, by: [{ name: "DeepSeek", icon: "deepseek", n: 2 }], names: ["pro", "flash"] },
    }, {
      id: "agy", name: "Antigravity CLI", path: "/test/.gemini/antigravity-cli/settings.json", icon: "antigravity-color", wired: false,
      fields: [{ key: "model", label: "model", value: "gemini-3-pro", options: models }],
      ...(appOn ? { through: "Antigravity" } : {}),
    }],
    profiles: [], settings: { lang, theme: "light" },
  });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state());
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const W = {
  en: { off: "Not connected · once connected, start it with magpie's command", on: "On magpie through the Antigravity app · goes off only with it" },
  zh: { off: "未接入 · 接入后要用 magpie 给的命令启动", on: "经 Antigravity 应用接入 magpie · 只能随它一起断开" },
  "zh-TW": { on: "經 Antigravity 應用接入 magpie · 只能隨它一起斷開" },
  ja: { on: "Antigravity アプリ経由で magpie に接続 · 単独では切断できません" },
  de: { on: "Über die Antigravity-App auf magpie · nur mit ihr trennbar" },
};
const agy = '.row.agent[data-id="agy"]';

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(W)) {
    for (const width of [1100, 640]) {
      test(`${engine} ${lang} ${width}px: agy on magpie through the Antigravity app says so, not "not connected"`, async (t) => {
        const w = W[lang];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        for (const appOn of [true, false]) {
          const page = await browser.newPage({ viewport: { width, height: 800 } });
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", fixture(lang, appOn));
          await page.goto("http://magpie.test/");
          await page.locator(agy).waitFor({ state: "attached" });
          if (await page.locator(`.agent-fold ${agy}`).count()) {
            await page.locator(".agent-more").click();
            await page.waitForFunction(() => !document.querySelector(".agent-fold-inner")?.inert);
          }
          await page.locator(agy).scrollIntoViewIfNeeded();
          const line = page.locator(`${agy} .ag-st`);
          const words = line.locator(".ag-st-t");
          if (appOn) {
            assert.equal((await words.textContent()).trim(), w.on);
            assert.equal(await line.evaluate((n) => n.classList.contains("on")), true, "its line isn't lit");
            const box = await line.boundingBox(), row = await page.locator(agy).boundingBox();
            assert.ok(box.x + box.width <= row.x + row.width + 1 && box.x + box.width <= width, `past the row: ${JSON.stringify([box, row])}`);
          } else {
            if (w.off) assert.equal((await words.textContent()).trim(), w.off);
            assert.equal(await line.evaluate((n) => n.classList.contains("on")), false, "lit with the app off magpie");
          }
          assert.equal(await page.locator("select").count(), 0, "a native select");
          assert.deepEqual(errors, []);
          await page.close();
        }
      });
    }
  }
}
