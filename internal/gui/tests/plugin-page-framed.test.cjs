// Run with Node's test runner and Playwright on the module path; see README.md.
// A page that goes on to its local service, in the desktop window, whose
// service keeps the window out of its frame (window-warmup 0.1.10's
// `frame-ancestors *`, which doesn't take wails://): the frame stayed
// blank in the Mac app, with nothing to say why (maohy915 on X: 窗口预热
// opened empty). Once the page says hello the window asks
// /api/plugin-pages/framed (pageframed.go, TestPluginPageFramedRefusal),
// and a refusal breaks the page with the reason and Try again, in the
// window's language. A page the server says nothing about is drawn as
// before, and a browser's page, whose service the server proxies, isn't
// asked about. Every language, both engines, a narrow window.
// MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const bridge = path.resolve(__dirname, "../pagebridge.js");

const WARMUP = "a".repeat(32), FINE = "b".repeat(32), WEB = "c".repeat(32);
const entry = (tok, name, title) => ({ spec: "/x/" + name, name, key: "plugin-" + name, title, reads: [], url: `/_magpie/plugin/${tok}/index.html` });
const TITLES = { zh: "窗口预热", "zh-TW": "窗口預熱", ja: "ウィンドウ予熱" };
const pages = [
  { ...entry(WARMUP, "warmup", "Window Warmup"), titles: TITLES },
  entry(FINE, "fine", "Fine"),
  // as /api/plugin-pages lists a page with a service to a browser
  { ...entry(WEB, "web", "Web"), service: "_magpie/service/" },
];
const POLICY = "frame-ancestors *";
const PAGE = `<!doctype html><meta charset="utf-8"><script src="_magpie/bridge.js"></script><script src="app.js"></script><p id="ok">drawn</p>`;

function server(lang, seen) {
  return async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugin-pages") return json(pages);
    if (url.pathname === "/api/plugin-pages/framed") {
      const { spec } = req.postDataJSON();
      seen.framed.push(spec);
      return json(spec === "/x/warmup" && !seen.fixed ? { refused: POLICY } : {});
    }
    if (url.pathname === "/api/plugin-pages/options") return json({});
    if (url.pathname.startsWith("/api/")) return json({});
    const m = url.pathname.match(/^\/_magpie\/plugin\/([0-9a-f]{32})\/(.+)$/);
    if (m) {
      const rel = m[2];
      const headers = { "X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer", "Cache-Control": "no-cache" };
      let body = null, type = "text/html";
      if (rel === "_magpie/bridge.js") { body = await fs.readFile(bridge); type = "text/javascript"; }
      else if (rel === "index.html") body = PAGE;
      else if (rel === "app.js") { body = "1"; type = "text/javascript"; }
      if (body == null) return route.fulfill({ status: 404, body: "" });
      return route.fulfill({ status: 200, headers: { ...headers, "Content-Type": type }, body });
    }
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const frameOf = (page, tok) => page.frames().find((f) => f.url().includes(tok));
async function frameReady(page, tok) {
  await page.waitForFunction((tok) => [...document.querySelectorAll("iframe.plugin-frame")].some((f) => f.src.includes(tok)), tok);
  for (let i = 0; i < 100 && !frameOf(page, tok); i++) await page.waitForTimeout(50);
  return frameOf(page, tok);
}

const WHY = "{name}'s page can't be shown in magpie's window: its local service allows only other windows to frame it ({policy}). Update the plugin; if it is up to date, tell its author.";

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a page its service keeps out of the window says why`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"])) {
      for (const width of [1100, 420]) {
        const where = `${engine} ${lang} ${width}`;
        const context = await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const seen = { framed: [] };
        await page.route("**/*", server(lang, seen));
        await page.goto("http://magpie.test/");
        await page.locator("#nav button[data-plugin-page]").first().waitFor({ state: "attached" });

        // the service keeps the window out: the page says so, with Try again
        await page.evaluate(() => show("plugin-warmup"));
        const card = page.locator("#view-plugin-warmup .slot-error");
        await card.waitFor();
        assert.deepEqual(seen.framed, ["/x/warmup"], `${where}: asked once it said hello`);
        assert.equal(await card.locator(".name").textContent(), await page.evaluate(() => t("This page stopped working")), where);
        const want = await page.evaluate(([k, name, policy]) => t(k, { name, policy }), [WHY, TITLES[lang] || "Window Warmup", POLICY]);
        assert.equal(await card.locator(".sub").textContent(), want, `${where}: why`);
        assert.ok(want.includes(POLICY) && want.includes(TITLES[lang] || "Window Warmup"), `${where}: names the page and the policy`);
        if (lang !== "en") assert.notEqual(want, WHY.replace("{name}", "Window Warmup").replace("{policy}", POLICY), `${where}: translated`);
        assert.equal(await page.locator("#view-plugin-warmup iframe").count(), 0, `${where}: the blank frame gone`);
        assert.ok(await page.evaluate(() => { const v = document.querySelector("#view-plugin-warmup"); return v.scrollWidth <= v.clientWidth + 1; }), `${where}: fits`);

        // the plugin updated: Try again draws it
        seen.fixed = true;
        await card.locator(".slot-again").click();
        const fixed = await frameReady(page, WARMUP);
        await fixed.locator("#ok").waitFor();
        for (let i = 0; i < 40 && seen.framed.length < 2; i++) await page.waitForTimeout(50);
        assert.deepEqual(seen.framed, ["/x/warmup", "/x/warmup"], `${where}: asked again`);
        await page.waitForTimeout(200);
        assert.equal(await card.count(), 0, `${where}: the card gone`);

        // a page the server says nothing about is drawn as before
        await page.evaluate(() => show("plugin-fine"));
        const fine = await frameReady(page, FINE);
        await fine.locator("#ok").waitFor();
        for (let i = 0; i < 40 && seen.framed.length < 3; i++) await page.waitForTimeout(50);
        await page.waitForTimeout(200);
        assert.equal(await page.locator("#view-plugin-fine .slot-error").count(), 0, `${where}: fine stays drawn`);

        // a browser's page reaches its service through the server: not asked
        await page.evaluate(() => show("plugin-web"));
        const web = await frameReady(page, WEB);
        await web.locator("#ok").waitFor();
        await page.waitForTimeout(300);
        assert.deepEqual(seen.framed, ["/x/warmup", "/x/warmup", "/x/fine"], `${where}: what was asked`);
        assert.deepEqual(errors, [], where);
        await context.close();
      }
    }
  });
}
