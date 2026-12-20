// Run with Node's test runner and Playwright on the module path; see README.md.
// Every button on the Plugins page that is drawn (filled or ringed) has one
// shape: the plugin pill. gandli on X (12-01, magpie web on a phone): an
// Installed row's blue Sign in was a square .text.primary, which a phone's
// 44px text-button height made a heavy block beside Update's pill and the
// row's flat buttons, and Discover's install box had the same square Install
// beside the cards' pills. The row's Sign in and Move, its asked-in-the-row
// Switch off, an options editor's Save, the install box's Install and the npm
// registry's Save are now the pill too, filled for the primary one.
// Discover (cards, the install box, the registry being changed) and
// Installed (a row to sign in with an update out, a row asking before it
// is switched off, an open options editor), at a phone's 390px as magpie web and a
// 1100px window, in every language, Chromium and WebKit. Each drawn button is
// a pill no taller than 28px, each of those places has a filled one, on the
// phone a finger 6px above a pill still reaches it, and the registry's Save
// stays on its field's line in zh. The API is faked here; MAGPIE_ASSETS
// selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

const DOUBAO = "@magpie-community/opencode-doubao-auth@latest";
const GW = "opencode-some-gateway@latest";
const KIRO = "@magpie-community/opencode-kiro-auth@latest";
const installed = [
  // signed in to nothing, with an update out: Update and the blue Sign in
  { spec: DOUBAO, providers: ["Doubao"], version: "0.1.0", latest: "0.1.2" },
  // options of its own: Options opens the editor in the row
  { spec: GW, providers: [], version: "1.0.0", isGateway: true, gatewayOnly: true, optionsExample: { a: 1 } },
  // a moved subscription runs on it: Switch off asks in the row (Remove
  // asks in the dialog, plugin-page-remove.test.cjs)
  { spec: KIRO, providers: ["Kiro"], version: "0.1.0", moved: ["kiro"] },
];
const subs = [{ id: "doubao", pid: "doubao", name: "Doubao", spec: DOUBAO, signedIn: false, models: [] }];
const listings = [
  { package: "@magpie-community/opencode-doubao-auth", name: "Doubao", community: true, providers: ["doubao"], summary: { en: "Doubao" }, npm: { version: "0.1.2", weekly: 1200 } },
  { package: "@x/get-me", name: "Get me", community: true, summary: { en: "Not installed yet" }, npm: { version: "1.0.0", weekly: 900 } },
];

function server(lang, web) {
  const state = { bun: true, bunVersion: "1.3.0", plugins: installed, registry: { url: "https://registry.npmjs.org", from: "npmrc", path: "~/.npmrc" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: subs, onPlugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/plugins/market" || url.pathname === "/api/plugins" || url.pathname === "/api/plugins/listings") return json(url.pathname === "/api/plugins" ? state : url.pathname === "/api/plugins/listings" ? { listings } : { listings, state });
    if (url.pathname === "/api/plugins/search") return json({ hits: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    if (!/^\/[\w./-]*$/.test(url.pathname) || url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// each visible button of these, drawn or flat, with its shape
const ACTIONS = ".pm-card button, .pm-manual button:not(.pm-browse), .pm-registry button, .pm-row .val button, .pm-opts button";
function shapes(sel) {
  return [...document.querySelectorAll(sel)].filter((b) => b.getBoundingClientRect().width).map((b) => {
    b.scrollIntoView({ block: "center", inline: "nearest" });
    const s = getComputedStyle(b), r = b.getBoundingClientRect();
    const filled = s.backgroundColor !== "rgba(0, 0, 0, 0)" && s.backgroundColor !== "transparent";
    const ringed = s.boxShadow !== "none" || parseFloat(s.borderTopWidth) > 0;
    // a finger 6px above it: the button itself, or something else
    const hit = document.elementFromPoint(r.left + r.width / 2, r.top - 6);
    return { where: ["pm-card", "pm-manual", "pm-registry", "pm-row"].find((c) => b.closest("." + c)), text: b.textContent.trim(), h: r.height, radius: parseFloat(s.borderTopLeftRadius), filled, ringed, above: !!hit && b.contains(hit) };
  });
}

const INSTALLED = { en: "Installed", zh: "已安装", "zh-TW": "已安裝", ja: "インストール済み", de: "Installiert" };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the Plugins page's drawn buttons are one pill", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(INSTALLED)) {
      for (const [width, web] of [[390, true], [1100, false]]) {
        await t.test(`${lang} ${width}px${web ? " web" : ""}`, async (st) => {
          const ctx = await browser.newContext({ viewport: { width, height: 844 }, reducedMotion: "reduce" });
          st.after(() => ctx.close());
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, web));
          await page.goto("http://magpie.test/?view=plugins");
          const view = page.locator("#view-plugins");
          await view.waitFor({ state: "visible" });
          await view.locator(".pm-card button.pm-act:not(.busy)").first().waitFor();
          // the registry being changed: its field and Save
          await view.locator(".pm-registry button.text").first().click();
          await view.locator(".pm-registry input").waitFor();
          await page.mouse.move(0, 0);
          const discover = await page.evaluate(shapes, ACTIONS);
          const reg = await view.locator(".pm-registry").evaluate((r) => {
            const f = r.querySelector("input").getBoundingClientRect(), s = r.querySelector("button.primary").getBoundingClientRect();
            return { field: (f.top + f.bottom) / 2, save: (s.top + s.bottom) / 2, sameLine: s.top < f.bottom && s.bottom > f.top };
          });

          await page.locator(":is(.lib-tabs .opt, .nav-s):visible", { hasText: INSTALLED[lang] }).first().click();
          await view.locator(".pm-row").nth(installed.length - 1).waitFor();
          const row = (pkg) => view.locator(".pm-row").filter({ has: page.locator(`.name`, { hasText: pkg }) });
          await row("opencode-some-gateway").locator(".val button.text:not(.quiet)").first().click();
          await view.locator(".pm-opts").waitFor();
          await row("opencode-kiro-auth").locator(".val button.text:not(.quiet)").last().click();
          await row("opencode-kiro-auth").locator(".val button.primary").waitFor();
          await page.mouse.move(0, 0);
          const rows = await page.evaluate(shapes, ACTIONS);

          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await view.locator(".pm-list").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `plugin-button-shape-${engine}-${lang}-${width}.png`) });
          }

          const all = [...discover, ...rows];
          const drawn = all.filter((b) => b.filled || b.ringed);
          const wrong = [];
          for (const b of drawn) {
            const name = `${b.where} "${b.text}"`;
            if (b.radius < b.h / 2 - 0.5) wrong.push(`${name}: corners ${b.radius}px on a ${b.h}px button, not a pill`);
            if (b.h > 28.5) wrong.push(`${name}: ${b.h}px tall`);
            if (web && !b.above) wrong.push(`${name}: a finger 6px above it misses it`);
          }
          // a filled one in each place that has a primary
          for (const where of ["pm-manual", "pm-registry", "pm-row"]) {
            if (!drawn.some((b) => b.filled && b.where === where)) wrong.push(`${where}: no filled button`);
          }
          // the asking row's Switch off, the editor's Save and the row's Sign in are among them
          if (drawn.filter((b) => b.filled && b.where === "pm-row").length < 3) wrong.push(`Installed: ${drawn.filter((b) => b.filled && b.where === "pm-row").length} filled buttons, not Sign in, Save and Switch off`);
          // Save keeps its field's line where it had it: zh at 390 (en's longer
          // label put it on a line of its own before the pill too)
          if (lang === "zh" && !reg.sameLine) wrong.push(`the registry's Save is off its field's line (${reg.save} vs ${reg.field})`);
          assert.deepEqual(wrong, []);
          assert.deepEqual(errors, []);
        });
      }
    }
  });
}
