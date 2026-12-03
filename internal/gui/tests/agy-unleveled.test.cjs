// Run with Node's test runner and Playwright on the module path; see README.md.
// Neo on Discord: Antigravity's picker had efforts for the first models and
// none for later ones with the same efforts on in magpie, which read as a
// bug. Each effort is an entry of its menu's 32, so the models past the
// room are listed with none. Opened, the Antigravity row names them
// (models.unleveled, from the gateway's own fit) and says where to give
// them efforts; with none named it says nothing more. English, Simplified
// and Traditional Chinese, Japanese and German, wide and narrow, with no
// line wider than the row.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const model = "magpie/casa/gemini-4-argon";
const four = ["Gemini 4 Carbon · casa", "Gemini 4 Hydrogen · casa", "Gemini 4 Neon · casa", "Gemini 4 Neon · newcross"];

function server(lang, unleveled) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({
      agents: [{
        id: "antigravity", name: "Antigravity", path: "/test/.gemini/config/config.json", icon: "antigravity-color", wired: true, menu: true,
        fields: [{ key: "model", label: "model", value: model, options: [{ value: model, label: "Gemini 4 Argon · casa", ref: "casa/gemini-4-argon" }] }],
        models: { shown: 24, listed: 24, menu: 32, by: [{ name: "casa", n: 12 }, { name: "newcross", n: 12 }], ...(unleveled.length ? { unleveled, entries: 32 } : {}) },
      }],
      profiles: [], settings: { lang, theme: "light", guideHidden: true },
    });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// what the line says: the 32 and efforts, and where to go
const said = {
  en: { why: ["Antigravity's model menu takes 32 entries", "no effort to pick"], more: "2 more", where: "under Order" },
  zh: { why: ["Antigravity 的模型菜单只收 32 项", "没有推理强度可选"], more: "另外 2 项", where: "「排序」" },
  "zh-TW": { why: ["Antigravity 的模型選單只收 32 項", "沒有推理強度可選"], more: "另外 2 項", where: "「排序」" },
  ja: { why: ["32 項目まで", "推論レベルを選べません"], more: "ほか 2 件", where: "「並び順」" },
  de: { why: ["Das Modellmenü von Antigravity nimmt 32 Einträge", "kein Effort wählen"], more: "2 weitere", where: "„Reihenfolge“" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(said)) {
    for (const width of [1000, 560]) {
      test(`${engine} ${lang} ${width}px: the Antigravity row names the models with no effort in its menu`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        for (const unleveled of [four, four.slice(0, 2), []]) {
          const page = await browser.newPage({ viewport: { width, height: 800 } });
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, unleveled));
          await page.goto("http://magpie.test/");
          const row = page.locator('.row.agent[data-id="antigravity"]');
          await row.waitFor();
          await row.locator(".ag-link").click();
          await row.locator(".ag-exp .ag-chips").waitFor();
          const note = row.locator(".ag-exp .ag-unleveled");
          // the menu cap's own line stays away: every model fits
          assert.equal(await row.locator(".ag-exp .ag-menu-cap:not(.ag-unleveled)").count(), 0);
          if (!unleveled.length) {
            assert.equal(await note.count(), 0);
          } else {
            await note.waitFor();
            const text = await note.textContent();
            for (const s of said[lang].why) assert(text.includes(s), text);
            assert(text.includes(said[lang].where), text);
            // two named, and the rest counted, past three
            for (const n of unleveled.slice(0, 2)) assert(text.includes(n), text);
            if (unleveled.length > 3) {
              assert(text.includes(said[lang].more), text);
              for (const n of unleveled.slice(2)) assert(!text.includes(n), text);
            } else {
              assert(!text.includes(said[lang].more), text);
            }
            // under the model list, in the panel, and no wider than it
            const fit = await note.evaluate((w) => {
              const box = w.closest(".ag-exp").getBoundingClientRect(), b = w.getBoundingClientRect();
              return { inside: b.left >= box.left - 1 && b.right <= box.right + 1, list: !!w.closest(".ag-kv")?.querySelector(".ag-chips"), overflow: document.documentElement.scrollWidth - document.documentElement.clientWidth };
            });
            assert.deepEqual(fit, { inside: true, list: true, overflow: 0 });
            if (process.env.ARTIFACT_DIR && unleveled.length > 3) {
              await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
              await row.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-agy-unleveled.png`) });
            }
          }
          assert.deepEqual(errors, []);
          await page.close();
        }
      });
    }
  }
}
