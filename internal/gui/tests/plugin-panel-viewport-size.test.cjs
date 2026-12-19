// Run with Node's test runner and Playwright on the module path; see README.md.
// A panel that measures itself by its document's scrollHeight (Gray's
// Settings panel, @gray-ai/magpie 0.1.7, which goes on to its own service
// and posts its own size) is never told less than its frame's height. A
// frame laid out while its slot was hidden had no width, so every
// character of its text was a line of its own, and the panel stayed that
// tall once Settings › Plugins was opened: one card over the whole page,
// its few lines at the top. A panel's frame loads once it is laid out
// with a width, so it is first measured at its real width. Both engines,
// every language, two widths, the panel loaded with Settings hidden and
// with it shown, and shown again after another page. The API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const bridge = path.resolve(__dirname, "../pagebridge.js");
const TOK = "7".repeat(32);
const panels = [{ spec: "/x/gray", name: "@gray-ai/magpie", key: "plugin-gray-0", slot: "settings", title: "Gray Privacy Model", reads: [], url: `/_magpie/plugin/${TOK}/panel.html` }];

// Gray's own measure: documentElement.scrollHeight, watched on body
const PANEL = `<!doctype html><meta charset="utf-8"><style>*{box-sizing:border-box}body{margin:0;padding:4px 2px 6px;font:13px/1.5 sans-serif}.row{display:flex;justify-content:space-between;gap:12px;flex-wrap:wrap}</style>
<div class="row"><b>Gray Graphite</b><button>安装</button></div>
<p id="desc">下载 Gray Graphite（约 136 MB，已有 Gray 客户端权重则直接复用）并注册到「设置 → 隐私」下拉框。</p>
<script>
function postSize() { parent.postMessage({ magpie: 1, method: "size", params: { height: Math.ceil(document.documentElement.scrollHeight || document.body.scrollHeight) } }, "*"); }
new ResizeObserver(postSize).observe(document.body);
parent.postMessage({ magpie: 1, id: "h", method: "hello", params: {} }, "*");
</script>`;

function server(lang) {
  return async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugin-pages") return json([]);
    if (url.pathname === "/api/plugin-panels") return json(panels);
    if (url.pathname.startsWith("/api/")) return json({});
    const m = url.pathname.match(/^\/_magpie\/plugin\/([0-9a-f]{32})\/(.+)$/);
    if (m) {
      const body = m[2] === "_magpie/bridge.js" ? await fs.readFile(bridge) : m[2] === "panel.html" ? PANEL : null;
      if (body == null) return route.fulfill({ status: 404, body: "" });
      return route.fulfill({ status: 200, headers: { "Content-Security-Policy": "sandbox allow-scripts; connect-src 'none'", "Content-Type": m[2].endsWith(".js") ? "text/javascript" : "text/html" }, body });
    }
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const frameH = (page) => page.evaluate(() => {
  const f = document.querySelector('.plugin-panel[data-panel="plugin-gray-0"] iframe');
  return f && f.getClientRects().length ? Math.round(f.getBoundingClientRect().height) : 0;
});
// Settings drawn, then its Plugins tab
async function toPlugins(page) {
  await page.waitForFunction(() => view === "settings" && !document.querySelector("#setTab-plugins").hidden && !document.querySelector("#view-settings.set-wait"));
  await page.evaluate(() => setSetTab("plugins", true));
  await page.waitForFunction(() => document.querySelector("#setPage-plugins").getClientRects().length > 0);
}
// the panel's own content: two lines of text and a row, well under 200px
async function settles(page, where) {
  let h = 0;
  for (let i = 0; i < 40; i++) {
    h = await frameH(page);
    if (h > 30 && h < 200) break;
    await page.waitForTimeout(50);
  }
  await page.waitForTimeout(300);
  h = await frameH(page);
  assert.ok(h > 30 && h < 200, `${where}: the panel is ${h}px tall`);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a panel measured by scrollHeight is as tall as what it draws`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1280, 700]) {
      for (const start of ["agents", "settings"]) {
        const where = `${engine} ${lang} ${width} from ${start}`;
        const context = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang));
        await page.goto("http://magpie.test/?view=" + start);
        await page.locator('.plugin-panel[data-panel="plugin-gray-0"]').waitFor({ state: "attached" });
        // the panel has had its time in a hidden slot
        await page.waitForTimeout(500);
        await page.evaluate(() => { if (view !== "settings") show("settings"); });
        await toPlugins(page);
        await settles(page, where);
        // away and back
        await page.evaluate(() => show("agents"));
        await page.waitForTimeout(300);
        await page.evaluate(() => show("settings"));
        await toPlugins(page);
        await settles(page, `${where}, again`);
        assert.deepEqual(errors, [], where);
        await context.close();
      }
    }
  });
}
