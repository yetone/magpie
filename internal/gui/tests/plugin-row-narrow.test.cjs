// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin's row in Plugins › Installed keeps its words readable on a phone.
// gandli on X (12-01): at ~390px a row with three buttons ("Use for
// CodeArts", "Use for OfficeAce", "Switch off") gave its text a column one
// character wide, so the line under its name ran down the screen a
// character a line, its name vanished and the bottom bar covered the row.
// The buttons didn't shrink and the text took what was left. Now a row
// whose buttons and text don't fit side by side puts the buttons on a line
// of their own, under the text: the text keeps a sensible width, the name
// shows, no button runs past the row, and the row stays a few lines tall.
// Five languages, a phone, a narrow and a wide window, Chromium and WebKit;
// the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

const HUAWEI = "@magpie-community/opencode-huawei-auth@latest";
const CLOUD = "@magpie-community/opencode-huaweicloud-auth@latest";
const AGY = "@magpie-community/opencode-antigravity-auth@latest";
const LONG = "opencode-a-plugin-with-a-rather-long-package-name-auth@latest";
const clash = (by, me) => ["CodeArts", "OfficeAce"].map((name) => ({ id: name.toLowerCase(), by, with: [by === me ? (me === HUAWEI ? CLOUD : HUAWEI) : me], name }));
const installed = [
  { spec: AGY, providers: ["Antigravity"], version: "0.3.1" },
  // the reporter's row: two providers another plugin serves, so two "Use for"
  { spec: HUAWEI, providers: [], version: "0.1.4", clashes: clash(CLOUD, HUAWEI) },
  { spec: CLOUD, providers: ["CodeArts", "OfficeAce"], version: "0.2.0", clashes: clash(CLOUD, CLOUD) },
  { spec: LONG, providers: ["Long Provider"], version: "1.0.0", latest: "1.2.0" },
];
const subs = [
  { id: "antigravity", pid: "antigravity", name: "Antigravity", spec: AGY, signedIn: false, models: [] },
  { id: "codearts", pid: "codearts", name: "CodeArts", spec: CLOUD, signedIn: false, models: [] },
  { id: "officeace", pid: "officeace", name: "OfficeAce", spec: CLOUD, signedIn: false, models: [] },
  { id: "longprov", pid: "longprov", name: "Long Provider", spec: LONG, signedIn: false, models: [] },
];

function server(lang) {
  const state = { bun: true, bunVersion: "1.3.0", plugins: installed };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: subs, onPlugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/plugins/market" || url.pathname === "/api/plugins" || url.pathname === "/api/plugins/listings") return json(url.pathname === "/api/plugins" ? state : url.pathname === "/api/plugins/listings" ? { listings: [] } : { listings: [], state });
    if (url.pathname === "/api/plugins/search") return json({ hits: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    if (!/^\/[\w./-]*$/.test(url.pathname) || url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const INSTALLED = { en: "Installed", zh: "已安装", "zh-TW": "已安裝", ja: "インストール済み", de: "Installiert" };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a plugin row's words stay readable in a narrow window", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(INSTALLED)) {
      for (const width of [375, 420, 560, 1100]) {
        await t.test(`${lang} ${width}px`, async (st) => {
          const ctx = await browser.newContext({ viewport: { width, height: 820 }, reducedMotion: "reduce" });
          st.after(() => ctx.close());
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang));
          await page.goto("http://magpie.test/?view=plugins");
          const view = page.locator("#view-plugins");
          await view.waitFor({ state: "visible" });
          await page.locator(":is(.lib-tabs .opt, .nav-s):visible", { hasText: INSTALLED[lang] }).first().click();
          await view.locator(".pm-row .pm-clash").first().waitFor({ state: "attached" });
          await view.locator(".pm-row").nth(installed.length - 1).waitFor({ state: "attached" });

          const rows = await view.locator(".pm-row").evaluateAll((rs) => rs.map((r) => {
            const box = r.getBoundingClientRect(), who = r.querySelector(".who").getBoundingClientRect();
            const nm = r.querySelector(".name > span").getBoundingClientRect();
            const out = [...r.querySelectorAll("button")].filter((b) => { const x = b.getBoundingClientRect(); return x.width && (x.left < box.left - 0.5 || x.right > box.right + 0.5); }).map((b) => b.textContent);
            return { name: r.querySelector(".name > span").textContent, row: box.width, height: box.height, who: who.width, nameWidth: nm.width, out };
          }));
          assert.equal(rows.length, installed.length);
          const wrong = [];
          for (const r of rows) {
            // the text keeps 150px, or the whole row beside the logo where that is less
            const keep = Math.min(150, r.row - 70);
            if (r.who < keep) wrong.push(`${r.name}: its words have ${Math.round(r.who)}px of ${Math.round(r.row)}px`);
            if (r.nameWidth < Math.min(60, r.who)) wrong.push(`${r.name}: its name shows ${Math.round(r.nameWidth)}px`);
            if (r.out.length) wrong.push(`${r.name}: ${r.out.join(", ")} runs past the row`);
            if (r.height > 260) wrong.push(`${r.name}: the row is ${Math.round(r.height)}px tall`);
          }
          const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
          if (over > 0) wrong.push(`the page scrolls sideways by ${over}px`);
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await view.locator(".pm-list").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `plugin-row-narrow-${engine}-${lang}-${width}.png`) });
          }
          assert.deepEqual(wrong, []);
          // wide, the buttons stay beside the words
          if (width >= 1100) {
            const beside = await view.locator(".pm-row").evaluateAll((rs) => rs.every((r) => {
              const who = r.querySelector(".who").getBoundingClientRect(), val = r.querySelector(".val").getBoundingClientRect();
              return val.left >= who.right - 0.5 && val.top < who.bottom;
            }));
            assert.ok(beside, "at 1100px a row's buttons sit beside its words");
          }
          assert.deepEqual(errors, []);
        });
      }
    }
  });
}
