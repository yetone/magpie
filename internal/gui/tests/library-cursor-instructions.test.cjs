// Run with Node's test runner and Playwright on the module path; see README.md.
// WaiooT on X: Library › Instructions had no Cursor row. Its part now goes
// into ~/.cursor/rules/magpie.mdc, which Cursor reads only in projects in
// the home folder, and the row's detail says so. Chromium and WebKit, every
// language, wide and narrow; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/foobra";
const library = {
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [{ id: "cursor", name: "Cursor", icon: "cursor", instructions: `${HOME}/.cursor/rules/magpie.mdc` }],
  instructions: {
    shared: "Be brief.",
    sets: [{ id: "default", name: "", active: true, text: "Be brief." }],
    agents: [{ agent: "cursor", name: "Cursor", icon: "cursor", path: `${HOME}/.cursor/rules/magpie.mdc`, on: true, extra: "" }],
  },
  foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
};

function server(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: library });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const view = "#view-library";
const note = {
  en: "Cursor reads this file only in projects inside your home folder.",
  zh: "Cursor 只在主文件夹里的项目中读取这个文件。",
  "zh-TW": "Cursor 只在主資料夾裡的專案中讀取這個檔案。",
  ja: "Cursor がこのファイルを読むのは、ホームフォルダ内のプロジェクトだけです。",
  de: "Cursor liest diese Datei nur in Projekten in deinem Home-Ordner.",
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Cursor's instructions row says it is read in the home folder's projects only", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of Object.keys(note)) for (const width of [980, 440]) {
      await t.test(lang + " " + width, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 860 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "instructions"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const row = page.locator(`${view} .lib-row`, { hasText: "Cursor" });
        await row.first().click();
        const aside = page.locator(`${view} p.lib-aside`, { hasText: note[lang] });
        await aside.waitFor();
        // it wraps inside the row's detail, never past its edge
        const fits = await aside.evaluate((p) => {
          const r = p.getBoundingClientRect(), d = p.closest(".lib-detail").getBoundingClientRect();
          return p.scrollWidth <= p.clientWidth + 1 && r.right <= d.right + 1 && r.left >= d.left - 1;
        });
        assert(fits, "the aside runs past the row's detail");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
