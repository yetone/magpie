// Run with Node's test runner and Playwright on the module path; see README.md.
// Antony Starr on Discord: with a picture behind the pages and the cards
// letting it through, the Providers page's "+ Add provider" bar was a
// dark band over it, and a plugin's page (the daily usage card) a black
// sheet. The bar painted the theme's --bg to hide the rows scrolling
// under it; what hides them now, the head that stays at the top of a
// narrow window with Add provider in it, paints the page's ground
// (--frost, which is --ground, the picture under its veil, fixed to the
// window as the page's is). A plugin's page is
// told a picture is behind it (theme.wall), and the bridge leaves its
// html and body clear, whatever ground the page gave itself.
//
// In both engines, every language, 900 and 420px, with the API faked and
// the look drawn as appearance.go draws it (look-wallpaper.json), over a
// picture of many cells (so a ground drawn to the bar's own box, not the
// window, shows too): the pixels of the head, with rows under it, are the
// pixels of the page with nothing on it; so are pixels of the plugin's
// frame where the page draws nothing. With the picture taken away the
// frame's page has its own ground again. At the page's top the head paints
// nothing at all, and a field the bridge styles on a plugin's page is
// see-through over the picture (theme.tokens.pane), the card without one.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const bridge = path.resolve(__dirname, "../pagebridge.js");
const example = path.resolve(__dirname, "../testdata/page-plugin/page");
const WALL = require("./fixtures/look-wallpaper.json");
const langs = ["en", "zh", "zh-TW", "ja", "de"];
const TOK = "a".repeat(32);

// eight columns over two rows, each cell its own colour
const CELLS = ["#e03020", "#2050e0", "#20b040", "#e0c020", "#a020e0", "#20d0d0", "#f07090", "#806040"];
const PIC = `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64">${CELLS.flatMap((c, i) => [
  `<rect x="${i * 8}" width="8" height="32" fill="${c}"/>`, `<rect x="${i * 8}" y="32" width="8" height="32" fill="${CELLS[(i + 3) % 8]}"/>`]).join("")}</svg>`;
const providers = Array.from({ length: 22 }, (_, i) => ({
  id: "p" + i, name: "Provider " + i, icon: ["openai", "deepseek", "claude"][i % 3], preset: "", host: "api.example.com",
  models: [], agents: [], key: { set: true, masked: "sk-…ab12" },
}));
const pages = [{
  spec: "/x/glance", name: "glance", key: "plugin-glance", title: "Usage glance", reads: ["usage:summary"],
  url: `/_magpie/plugin/${TOK}/index.html`, icon: "",
}];

function serve(lang, wall) {
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") {
      const css = wall ? WALL[32] : "";
      return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "dark", web: false, look: "," + (wall ? 1 : "") })};` + (css ? `(function(){var e=document.createElement("style");e.id="lookCSS";e.textContent=${JSON.stringify(css)};document.head.appendChild(e)})();` : "") });
    }
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "dark", wallpaper: wall ? 1 : 0, wallpaperShow: 32 } });
    if (url.pathname === "/api/appearance/css") return json({ css: wall ? WALL[32] : "", key: "," + (wall ? 1 : "") });
    if (url.pathname === "/api/appearance/wallpaper") return r.fulfill({ contentType: "image/svg+xml", body: PIC });
    if (url.pathname === "/api/providers") return json({ providers, presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugin-pages") return json(pages);
    if (url.pathname === "/api/plugin-pages/read") return json({ period: "today", calls: 12, errors: 0, input: 1000, output: 234, cost: 0.5, models: [] });
    if (url.pathname === "/api/plugin-pages/options") return json({});
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const m = url.pathname.match(/^\/_magpie\/plugin\/([0-9a-f]{32})\/(.+)$/);
    if (m) {
      const rel = m[2];
      const body = rel === "_magpie/bridge.js" ? await fs.readFile(bridge) : await fs.readFile(path.join(example, rel)).catch(() => null);
      if (body == null) return r.fulfill({ status: 404, body: "" });
      const type = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml" }[path.extname(rel)];
      return r.fulfill({ status: 200, headers: { "Content-Type": type, "Cache-Control": "no-cache" }, body });
    }
    if (url.host !== "magpie.test") return r.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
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
    return pts.map(([x, y]) => [...g.getImageData(x, y, 1, 1).data.slice(0, 3)]);
  }, { png, pts });
}
const near = (a, b) => a.every((p, i) => p.every((v, j) => Math.abs(v - b[i][j]) <= 3));
// what the page shows at the points with everything on it hidden: its ground
async function bare(page, pts, hide) {
  await page.addStyleTag({ content: `${hide} { visibility: hidden !important; }` });
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
  return pixels(page, pts);
}

const shot = async (page, name) => {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, name + ".png") });
};

async function open(browser, lang, width, wall, view) {
  const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
  const page = await ctx.newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, wall));
  await page.goto("http://magpie.test/" + (view ? "?view=" + view : ""));
  return { ctx, page, errors };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const launch = () => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));

  test(`${engine}: the providers head and a plugin's page are the page's ground over a picture`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    for (const lang of langs) {
      for (const width of [900, 420]) {
        for (const wall of [true, false]) {
          const where = `${lang} ${width}px ${wall ? "picture" : "no picture"}`;
          {
            const { ctx, page, errors } = await open(browser, lang, width, wall, "providers");
            await page.locator("#providers .row").first().waitFor();
            await page.waitForFunction(() => !document.querySelector("#view-providers").classList.contains("loading"));
            await page.waitForTimeout(300);
            if (wall) assert.ok((await page.evaluate(() => getComputedStyle(document.body).backgroundImage)).includes("/api/appearance/wallpaper"), `${where}: the picture is drawn`);
            // scrolled by the reader's wheel, the head stays at the top over the rows (chen on
            // Discord: the toolbar went away under the list), frosted
            const vr = await page.locator("#view-providers").boundingBox();
            await page.mouse.move(vr.x + vr.width / 2, vr.y + vr.height / 3);
            await page.mouse.wheel(0, 400);
            await page.waitForFunction(() => document.querySelector("#pvHead").classList.contains("stuck"));
            await page.waitForTimeout(250);
            // points of the head left of its tools, at their middle and
            // just under them, each with a row under it
            const at = await page.evaluate(() => {
              const v = document.querySelector("#view-providers"), h = v.querySelector("#pvHead").getBoundingClientRect();
              const b = v.querySelector("#addProvider").getBoundingClientRect();
              const tools = [...v.querySelectorAll("#pvActs > *")].map((e) => e.getBoundingClientRect()).filter((r) => r.width && Math.abs(r.top - b.top) < 4);
              const from = h.left + 8, to = Math.min(...tools.map((r) => r.left)) - 16;
              // (a language whose tools fill a narrow head leaves no room
              // there: its search is on a line of its own under them)
              const pts = [];
              if (to - from >= 40) for (let i = 0; i < 6; i++) for (const y of [b.top + b.height / 2, b.bottom + 3]) pts.push([Math.round(from + ((to - from) * i) / 5), Math.round(y)]);
              // and across its whole width just under its foot, in the
              // frost's overhang, over many of the picture's cells
              for (let i = 0; i < 8; i++) pts.push([Math.round(h.left + 8 + ((h.width - 16) * i) / 7), Math.round(h.bottom + 3)]);
              return { pts, over: pts.every(([x, y]) => document.elementsFromPoint(x, y).some((e) => e.closest("#providers .row"))), room: to - from };
            });
            assert.ok(at.over && (at.room > 60 || (width === 420 && ["ja", "de"].includes(lang))), `${where}: rows under the head at ${JSON.stringify(at.pts)} (room ${at.room})`);
            if (width === 900 && lang === "en") await shot(page, `${engine}-providers-${wall ? "picture" : "plain"}`);
            const bar = await pixels(page, at.pts);
            const ground = await bare(page, at.pts, "#view-providers *");
            // over a picture the frost is the ground itself; with none it is
            // the theme's own at 92%, as Routing's groups' head is, so a
            // row's words under it show faintly through (8% of them), never
            // a band of another colour
            if (wall) assert.ok(near(bar, ground), `${where}: the head is the page's ground (${JSON.stringify(bar)} against ${JSON.stringify(ground)})`);
            else {
              const off = bar.map((p, i) => Math.max(...p.map((v, j) => Math.abs(v - ground[i][j]))));
              assert.ok(Math.max(...off) <= 21 && off.filter((d) => d <= 3).length >= off.length * 0.75, `${where}: the head is the page's ground, frosted (${JSON.stringify(bar)} against ${JSON.stringify(ground)})`);
            }
            // over the picture the points are not all one colour: a ground
            // drawn to the head's own box would show
            if (wall) assert.ok(new Set(ground.map(String)).size > 2, `${where}: the picture's cells under the head: ${JSON.stringify(ground)}`);
            await page.addStyleTag({ content: "#view-providers * { visibility: inherit !important; }" });
            // back at the top nothing is under the head, and it paints
            // nothing: its tools alone, never a band of their own (Antony
            // Starr after v0.1.5753: his window drew the fixed picture to
            // the bar's own box)
            const surface = () => page.evaluate(() => {
              const e = document.querySelector("#pvHead");
              return { stuck: e.classList.contains("stuck"), opacity: getComputedStyle(e, "::before").opacity };
            });
            await page.mouse.move(vr.x + vr.width / 2, vr.y + vr.height / 3);
            for (let i = 0; i < 6; i++) await page.mouse.wheel(0, -600);
            await page.waitForFunction(() => !document.querySelector("#pvHead").classList.contains("stuck"));
            assert.deepEqual(await surface(), { stuck: false, opacity: "0" }, `${where}: the head at the page's top is its tools alone`);
            assert.deepEqual(errors, [], where);
            await ctx.close();
          }
          {
            const { ctx, page, errors } = await open(browser, lang, width, wall);
            await page.waitForFunction(() => typeof show === "function" && document.querySelector("#nav button[data-plugin-page]"));
            await page.evaluate(() => show("plugin-glance"));
            await page.waitForFunction((tok) => [...document.querySelectorAll("iframe.plugin-frame")].some((f) => f.src.includes(tok)), TOK);
            let frame;
            for (let i = 0; i < 100 && !(frame = page.frames().find((f) => f.url().includes(TOK))); i++) await page.waitForTimeout(50);
            await frame.waitForFunction(() => document.getElementById("cost")?.textContent === "$0.50");
            await frame.waitForFunction((wall) => document.documentElement.hasAttribute("data-magpie-wall") === wall, wall);
            // low in the frame, under all the page draws
            const pts = await page.evaluate(() => {
              const f = [...document.querySelectorAll("iframe.plugin-frame")].find((e) => e.offsetParent).getBoundingClientRect();
              return [0.2, 0.5, 0.8].map((k) => [Math.round(f.left + f.width * k), Math.round(f.top + f.height * 0.75)]);
            });
            if (width === 900 && lang === "en") await shot(page, `${engine}-plugin-page-${wall ? "picture" : "plain"}`);
            const drawn = await pixels(page, pts);
            const ground = await bare(page, pts, "iframe.plugin-frame");
            // what the bridge styles in the page's flow (a field, a pre)
            // is a pane: see-through over the picture as a built-in
            // page's cards are, the card itself without one
            const alpha = () => frame.evaluate(() => {
              const i = document.body.appendChild(document.createElement("input")), c = getComputedStyle(i).backgroundColor;
              i.remove();
              // rgba(r, g, b, a), or color(srgb r g b / a) from a color-mix
              const m = c.match(/\/\s*([\d.]+)\s*\)$/) || c.match(/^rgba\([^,]+,[^,]+,[^,]+,\s*([\d.]+)\)$/);
              return m ? Number(m[1]) : 1;
            });
            if (wall) assert.ok(await alpha() < 0.9, `${where}: a field on the plugin's page lets the picture through`);
            else assert.equal(await alpha(), 1, `${where}: a field on the plugin's page is the card`);
            if (wall) {
              assert.ok(near(drawn, ground), `${where}: the plugin's page is clear over the picture (${JSON.stringify(drawn)} against ${JSON.stringify(ground)})`);
              // the picture taken away: the page has its own ground again
              await page.evaluate(() => { document.getElementById("lookCSS").textContent = ""; });
              await frame.waitForFunction(() => !document.documentElement.hasAttribute("data-magpie-wall"));
              assert.equal(await frame.evaluate(() => getComputedStyle(document.body).backgroundColor !== "rgba(0, 0, 0, 0)"), true, `${where}: its own ground back`);
              assert.equal(await alpha(), 1, `${where}: a field is the card again`);
            } else {
              assert.equal(await frame.evaluate(() => getComputedStyle(document.body).backgroundColor !== "rgba(0, 0, 0, 0)"), true, `${where}: its own ground with no picture`);
            }
            assert.deepEqual(errors, [], where);
            await ctx.close();
          }
        }
      }
    }
  });
}
