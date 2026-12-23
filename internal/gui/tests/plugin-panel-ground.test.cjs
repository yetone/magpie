// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin's panel sits in a card, and the card is its ground. The bridge
// gave every page the window's ground (--magpie-bg), a panel's too, so
// Gray's Settings panel (@gray-ai/magpie 0.1.7, testdata/
// gray-connecting.html as published) was a grey block inside its white
// card, its "Connecting to Gray plugin…" on the block's very edge (the
// owner, 12-23). Read as pixels: what a panel draws nothing on is the
// card's colour, on a page and in a provider's editor. A panel that sets a
// ground of its own keeps it, and a plugin's page still has the window's.
// Both engines, every language, light and dark, two widths. The API is
// faked. MAGPIE_ASSETS and MAGPIE_BRIDGE select an older window and bridge
// to see it fail; ARTIFACT_DIR keeps screenshots.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const bridge = path.resolve(process.env.MAGPIE_BRIDGE || path.join(__dirname, "../pagebridge.js"));
const gray = path.resolve(__dirname, "../testdata/gray-connecting.html");
const TOK = { gray: "1".repeat(32), own: "2".repeat(32), note: "3".repeat(32), page: "4".repeat(32) };
const url = (k) => `/_magpie/plugin/${TOK[k]}/panel.html`;
const panels = [
  { spec: "/x/gray", name: "@gray-ai/magpie", key: "plugin-gray-0", slot: "settings", title: "Gray Privacy Model", titles: { zh: "Gray 隐私模型" }, reads: [], url: url("gray") },
  { spec: "/x/own", name: "own-ground", key: "plugin-own-0", slot: "settings", title: "Own ground", reads: [], url: url("own") },
  { spec: "/x/note", name: "note", key: "plugin-note-0", slot: "provider", title: "Note", reads: [], url: url("note") },
];
const pages = [{ spec: "/x/page", name: "page", key: "plugin-page", title: "A page", reads: [], url: url("page"), icon: "" }];
const doc = (css) => `<!doctype html><meta charset="utf-8"><style>${css}</style><p id="status">x</p><script src="_magpie/bridge.js"></script>`;
const html = {
  own: doc("html { background: rgb(10, 120, 200); } body { margin: 0; padding: 12px 0; }"),
  note: doc("body { margin: 0; padding: 12px 0; }"),
  page: doc(""),
};
const providers = [{ id: "openai", name: "OpenAI", icon: "generic", host: "api.openai.com", chat: "https://api.openai.com/v1", models: [], responses: "", anthropic: "", agents: [], fallback: [], headers: {}, key: { set: false }, keyList: [], ready: true }];

function server(lang, theme) {
  return async (route) => {
    const u = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (u.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme, web: false })}; document.documentElement.dataset.theme = ${JSON.stringify(theme)};` });
    if (u.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (u.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme } });
    if (u.pathname === "/api/providers") return json({ providers, presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (u.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (u.pathname === "/api/plugin-pages") return json(pages);
    if (u.pathname === "/api/plugin-panels") return json(panels);
    if (u.pathname.startsWith("/api/")) return json({});
    const m = u.pathname.match(/^\/_magpie\/plugin\/([0-9a-f]{32})\/(.+)$/);
    if (m) {
      const which = Object.keys(TOK).find((k) => TOK[k] === m[1]);
      const js = m[2].endsWith(".js");
      // Gray's go.js, which goes on to its service, is left out: the panel
      // stays as it is while that service isn't up
      const body = m[2] === "_magpie/bridge.js" ? await fs.readFile(bridge) : js ? "" : which === "gray" ? await fs.readFile(gray) : html[which];
      return route.fulfill({ status: 200, headers: { "Content-Security-Policy": "sandbox allow-scripts; connect-src 'none'", "Content-Type": js ? "text/javascript" : "text/html" }, body });
    }
    if (u.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, u.pathname === "/" ? "index.html" : u.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// the colours on screen at points, as [r, g, b]
async function pixels(page, pts) {
  const png = (await page.screenshot({ scale: "css", animations: "disabled", caret: "hide" })).toString("base64");
  return page.evaluate(async ({ png, pts }) => {
    const img = new Image();
    img.src = "data:image/png;base64," + png;
    await img.decode();
    const c = document.createElement("canvas");
    c.width = img.width; c.height = img.height;
    const g = c.getContext("2d");
    g.drawImage(img, 0, 0);
    return pts.map(([x, y]) => [...g.getImageData(Math.round(x), Math.round(y), 1, 1).data.slice(0, 3)]);
  }, { png, pts });
}
const near = (a, b) => a.every((v, i) => Math.abs(v - b[i]) <= 2);

// a CSS variable of the page's, as [r, g, b]
const token = (page, sel, name) => page.evaluate(([sel, name]) => {
  const d = document.createElement("div");
  d.style.cssText = `position:fixed;background:var(${name})`;
  document.querySelector(sel).append(d);
  const v = getComputedStyle(d).backgroundColor.match(/[\d.]+/g).slice(0, 3).map(Number);
  d.remove();
  return v;
}, [sel, name]);

// the frame, once its page has the window's theme and has told its height
async function drawn(page, sel) {
  const loc = page.locator(sel);
  await loc.waitFor();
  const h = await loc.elementHandle();
  let ok = false;
  for (let i = 0; i < 100 && !ok; i++) {
    const f = await h.contentFrame();
    ok = await f?.evaluate(() => document.documentElement.style.getPropertyValue("--magpie-bg") !== "" && !!document.querySelector("#status")).catch(() => false);
    if (!ok) await page.waitForTimeout(50);
  }
  assert.ok(ok, `${sel}: its page never had the theme`);
  await loc.scrollIntoViewIfNeeded();
  await page.waitForTimeout(150);
  return loc.boundingBox();
}
// points of a frame its page draws nothing on: its right half, by its edges
// but clear of the card's round corners (an editor's panel fills its card)
const bare = (b) => [[b.x + b.width - 16, b.y + 4], [b.x + b.width - 16, b.y + b.height - 4], [b.x + b.width / 2, b.y + 4]];

async function shot(page, name) {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, name + ".png") });
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a panel's ground is its card's`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const theme of ["light", "dark"]) for (const width of [1280, 420]) {
      const where = `${engine} ${lang} ${theme} ${width}`;
      // the system's look is the other one, so nothing passes by following it
      const context = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce", colorScheme: theme === "dark" ? "light" : "dark" });
      const page = await context.newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, theme));
      await page.goto("http://magpie.test/");

      // Settings › Plugins
      await page.evaluate(() => show("settings"));
      await page.waitForFunction(() => view === "settings" && !document.querySelector("#setTab-plugins").hidden && !document.querySelector("#view-settings.set-wait"));
      await page.evaluate(() => setSetTab("plugins", true));
      const g = await drawn(page, '.plugin-panel[data-panel="plugin-gray-0"] iframe');
      const card = await token(page, "#view-settings", "--card"), bg = await token(page, "#view-settings", "--bg");
      assert.ok(!near(card, bg), `${where}: the card and the window's ground differ, or this shows nothing`);
      await shot(page, `${engine}-${lang}-${theme}-${width}`);
      // the card's own padding, beside the frame, and the frame
      const [beside, ...inside] = await pixels(page, [[g.x - 6, g.y + 3], ...bare(g)]);
      assert.ok(near(beside, card), `${where}: the card is ${beside}, not ${card}`);
      for (const p of inside) assert.ok(near(p, beside), `${where}: the panel's ground is ${p} in a card of ${beside}`);

      // a ground the panel sets itself is kept
      const o = await drawn(page, '.plugin-panel[data-panel="plugin-own-0"] iframe');
      for (const p of await pixels(page, bare(o))) assert.ok(near(p, [10, 120, 200]), `${where}: the panel's own ground is ${p}`);

      // a provider's editor
      await page.evaluate(() => show("providers"));
      await page.locator('.row.provider[data-id="openai"]').click();
      await page.mouse.move(0, 0);
      await page.locator("#modal .ebody").waitFor();
      const n = await drawn(page, '#modal .plugin-panel[data-panel="plugin-note-0"] iframe');
      const field = await token(page, "#modal .plugin-panel-body", "--card");
      await shot(page, `${engine}-${lang}-${theme}-${width}-editor`);
      for (const p of await pixels(page, bare(n))) assert.ok(near(p, field), `${where}: the editor panel's ground is ${p} in a card of ${field}`);
      await page.evaluate(() => closeModal());

      // a plugin's page fills the window's page, and has its ground
      await page.evaluate(() => show("plugin-page"));
      const v = await drawn(page, "#view-plugin-page iframe");
      for (const p of await pixels(page, [[v.x + v.width - 8, v.y + v.height / 2], [v.x + v.width / 2, v.y + v.height / 2]])) assert.ok(near(p, bg), `${where}: the page's ground is ${p}, not ${bg}`);

      assert.deepEqual(errors, [], where);
      await context.close();
    }
  });
}
