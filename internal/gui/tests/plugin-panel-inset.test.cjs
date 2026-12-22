// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin's panel on a page sits inset in its card, as a built-in card's
// rows do. Gray's Settings panel (@gray-ai/magpie 0.1.7, testdata/
// gray-panel.html, its published style) and ShyPie's Agents panel pad
// their own body 2px a side, and the card had no padding: Gray Graphite's
// title sat on the card's left edge and 安装 on its top right corner (the
// owner, 12-22). Each edge of what a panel draws is now at least 8px inside
// its card's border. A provider editor's panel is a field of its row and
// stays flush. Both engines, every language, two widths. The API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const bridge = path.resolve(__dirname, "../pagebridge.js");
const grayHtml = path.resolve(__dirname, "../testdata/gray-panel.html");
const GRAY = "7".repeat(32), SHY = "8".repeat(32);
const panels = [
  { spec: "/x/gray", name: "@gray-ai/magpie", key: "plugin-gray-0", slot: "settings", title: "Gray Privacy Model", titles: { zh: "Gray 隐私模型" }, reads: [], url: `/_magpie/plugin/${GRAY}/panel.html` },
  { spec: "/x/shy", name: "@magpie-community/privacy-gate", key: "plugin-shy-0", slot: "agents", title: "ShyPie protection", reads: [], url: `/_magpie/plugin/${SHY}/panel.html` },
];

// ShyPie's agents panel: its shell padded 4px 2px 2px, a heading and a
// count on one line, Save at the end
const SHY_HTML = `<!doctype html><meta charset="utf-8"><style>html,body{margin:0;padding:0;background:transparent}body{font:14px/1.45 sans-serif}.panel-shell{width:100%;padding:4px 2px 2px}.panel-head{display:flex;justify-content:space-between;gap:12px}h1{margin:0;font-size:16px}footer{display:flex;justify-content:flex-end}</style>
<script src="_magpie/bridge.js"></script>
<main class="panel-shell"><header class="panel-head"><h1 id="t">Agent protection</h1><span id="n">3 on</span></header><footer><button id="b" type="button">Save</button></footer></main>`;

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
      const [, tok, rel] = m;
      let body = null;
      if (rel === "_magpie/bridge.js") body = await fs.readFile(bridge);
      else if (rel === "panel.html") body = tok === GRAY ? await fs.readFile(grayHtml) : SHY_HTML;
      if (body == null) return route.fulfill({ status: 404, body: "" });
      return route.fulfill({ status: 200, headers: { "Content-Security-Policy": "sandbox allow-scripts; connect-src 'none'", "Content-Type": rel.endsWith(".js") ? "text/javascript" : "text/html" }, body });
    }
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// the frame the panel is in, once it has drawn sel
async function frameOf(page, key, sel) {
  const h = await page.locator(`.plugin-panel[data-panel="${key}"] iframe`).elementHandle();
  for (let i = 0; i < 40; i++) {
    const f = await h.contentFrame();
    if (f && await f.locator(sel).count().catch(() => 0)) return f;
    await page.waitForTimeout(50);
  }
  throw new Error(`${key}: ${sel} never drawn`);
}

// how far each of the items' edges is inside its panel's card border, in
// the window's pixels
async function insets(page, key, sels) {
  const f = await frameOf(page, key, sels[0]);
  await page.waitForFunction((key) => {
    const fr = document.querySelector(`.plugin-panel[data-panel="${key}"] iframe`);
    return fr && fr.getBoundingClientRect().height > 30;
  }, key);
  await page.waitForTimeout(150); // its size posted and drawn
  const card = await page.evaluate((key) => {
    const b = document.querySelector(`.plugin-panel[data-panel="${key}"] .plugin-panel-body`);
    const fr = b.querySelector("iframe").getBoundingClientRect(), r = b.getBoundingClientRect(), s = getComputedStyle(b);
    const bw = (n) => parseFloat(s[`border${n}Width`]);
    return { left: r.left + bw("Left"), top: r.top + bw("Top"), right: r.right - bw("Right"), bottom: r.bottom - bw("Bottom"), fx: fr.left, fy: fr.top };
  }, key);
  const boxes = await f.evaluate((sels) => sels.map((s) => { const r = document.querySelector(s).getBoundingClientRect(); return { left: r.left, top: r.top, right: r.right, bottom: r.bottom }; }), sels);
  const left = Math.min(...boxes.map((b) => b.left)) + card.fx - card.left;
  const top = Math.min(...boxes.map((b) => b.top)) + card.fy - card.top;
  const right = card.right - (Math.max(...boxes.map((b) => b.right)) + card.fx);
  const bottom = card.bottom - (Math.max(...boxes.map((b) => b.bottom)) + card.fy);
  return { left, top, right, bottom };
}

function inside(where, got, min) {
  for (const side of ["left", "top", "right", "bottom"]) {
    assert.ok(got[side] >= min, `${where}: ${side} edge ${got[side].toFixed(1)}px inside the card, under ${min}px`);
  }
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a panel on a page is inset in its card`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1280, 420]) {
      const where = `${engine} ${lang} ${width}`;
      const context = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang));
      await page.goto("http://magpie.test/");

      // Agents: ShyPie's panel
      await page.locator('#view-agents .plugin-panel[data-panel="plugin-shy-0"]').waitFor();
      inside(`${where} ShyPie`, await insets(page, "plugin-shy-0", ["#t", "#n", "#b"]), 8);
      assert.ok(await page.evaluate(() => { const v = document.querySelector("#view-agents"); return v.scrollWidth <= v.clientWidth + 1; }), `${where}: Agents fits`);

      // Settings › Plugins: Gray's panel, its title, badge, 安装 and text
      await page.evaluate(() => show("settings"));
      await page.waitForFunction(() => view === "settings" && !document.querySelector("#setTab-plugins").hidden && !document.querySelector("#view-settings.set-wait"));
      await page.evaluate(() => setSetTab("plugins", true));
      await page.waitForFunction(() => document.querySelector("#setPage-plugins").getClientRects().length > 0);
      inside(`${where} Gray`, await insets(page, "plugin-gray-0", [".title", "#badge", "#actionBtn", "#desc"]), 8);
      assert.ok(await page.evaluate(() => { const v = document.querySelector("#view-settings"); return v.scrollWidth <= v.clientWidth + 1; }), `${where}: Settings fits`);

      // a provider editor's panel stays flush: a field of its row
      const pad = await page.evaluate(() => {
        const ed = document.createElement("div");
        ed.className = "editor";
        ed.innerHTML = '<div class="plugin-slot" data-slot="provider"><section class="plugin-panel"><div class="plugin-panel-body"></div></section></div>';
        document.body.append(ed);
        const s = getComputedStyle(ed.querySelector(".plugin-panel-body"));
        const p = [s.paddingTop, s.paddingRight, s.paddingBottom, s.paddingLeft];
        ed.remove();
        return p;
      });
      assert.deepEqual(pad, ["0px", "0px", "0px", "0px"], `${where}: provider panel flush`);

      assert.deepEqual(errors, [], where);
      await context.close();
    }
  });
}
