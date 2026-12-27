// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (2026-12-24, B006 and B008): over a wallpaper, the menu a
// plugin's sidebar tab opens on a right-click, and the blocks a group of the
// Group gallery draws while it loads, were near-solid, black in the dark
// theme. Both are frosted glass now. Under Increase contrast, and with no
// wallpaper, they are as they were.
// - Alphas are read from the computed colours; that the picture shows
//   through is read from the pixels, over a picture of two colours.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const WALL = require(process.env.WALL_JSON ? path.resolve(process.env.WALL_JSON) : "./fixtures/look-wallpaper.json");
// red up to the middle of the gallery's loading rows, blue after it
const PIC = `<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="800"><rect width="780" height="800" fill="#e03020"/><rect x="780" width="420" height="800" fill="#2050e0"/></svg>`;
const FP = "@magpie-community/page-fingerprint";
const card = { id: "g1", url: "https://usemagpie.ai/g/g1", title: "Shared group", author: "ann", version: 1, members: ["a/x", "a/y", "b/z"], rules: 4, routing: "order", likes: 3, here: 1 };

function serve({ theme, wall, contrast }) {
  const css = wall ? WALL[contrast === "more" ? "more" : 40] : "";
  const settings = { lang: "zh", theme, wallpaper: wall ? 1 : 0, wallpaperShow: wall ? 40 : 0, contrast: contrast || "normal" };
  const pageOf = { title: "Fingerprint", titles: { zh: "模型指纹" }, reads: [] };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") {
      return route.fulfill({
        contentType: "text/javascript",
        body: `window.bootPrefs=${JSON.stringify({ lang: "zh", theme, web: false, look: wall ? ",1" : "" })};`
          + (css ? `(function(){var e=document.createElement("style");e.id="lookCSS";e.textContent=${JSON.stringify(css)}.replace(/url\\("api/g,'url("/api');document.head.appendChild(e)})();` : ""),
      });
    }
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/appearance/css") return json({ css, key: wall ? ",1" : "" });
    if (url.pathname === "/api/appearance/wallpaper") return route.fulfill({ contentType: "image/svg+xml", body: PIC });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ models: [], pools: [], deciders: [], found: true, groups: [], links: {}, from: {} });
    if (url.pathname === "/api/groups/community") return json({ groups: [card], more: false });
    if (url.pathname === "/api/groups/preview") return; // the plan never comes: the page stays loading
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.5.0", plugins: [{ spec: FP, version: "1.0.0", providers: [], page: pageOf }] });
    if (url.pathname === "/api/plugin-pages") return json([{ spec: FP, name: FP, key: "plugin-fingerprint", ...pageOf, url: `/_magpie/plugin/${"a".repeat(32)}/p.html` }]);
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.hostname !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// every colour of a computed value, by its alpha
const alphas = (v) => [...v.matchAll(/(?:rgba?|color|oklab|oklch|lab)\(([^)]*)\)/g)].map(([whole, inner]) => {
  if (inner.includes("/")) return Number(inner.split("/")[1]);
  const n = inner.split(",");
  return whole.startsWith("rgba") && n.length === 4 ? Number(n[3]) : 1;
});
const look = (loc) => loc.evaluate(async (el) => {
  await Promise.all(el.getAnimations().filter((a) => a.effect.getTiming().iterations !== Infinity).map((a) => a.finished.catch(() => {})));
  const s = getComputedStyle(el), r = el.getBoundingClientRect();
  return { bg: s.backgroundColor, image: s.backgroundImage, blur: s.backdropFilter || s.webkitBackdropFilter || "none", box: [r.left, r.top, r.right, r.bottom] };
});
async function pixels(page, pts) {
  const png = (await page.screenshot({ scale: "css", caret: "hide" })).toString("base64");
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

const cases = [
  { name: "dark wallpaper", theme: "dark", wall: true },
  { name: "light wallpaper", theme: "light", wall: true },
  { name: "dark wallpaper, increased contrast", theme: "dark", wall: true, contrast: "more" },
  { name: "dark, no wallpaper", theme: "dark", wall: false },
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a menu and what loads are glass over a wallpaper`, { timeout: 120000 }, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const c of cases) {
      const glass = c.wall && c.contrast !== "more";
      const open = async (t, view) => {
        const ctx = await browser.newContext({ viewport: { width: 1200, height: 800 }, reducedMotion: "reduce" });
        t.after(() => ctx.close());
        const page = await ctx.newPage();
        // as on a Mac: on Linux magpie draws no glass, wherever the test runs
        await page.addInitScript(() => Object.defineProperty(Navigator.prototype, "platform", { get: () => "MacIntel" }));
        page.setDefaultTimeout(15000);
        page.setDefaultNavigationTimeout(60000);
        page.errors = [];
        page.on("pageerror", (e) => page.errors.push(e.message));
        await page.route("**/*", serve(c));
        await page.goto("http://magpie.test/?view=" + view);
        return page;
      };
      const shot = async (page, name) => {
        if (!process.env.ARTIFACT_DIR) return;
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${c.name.replace(/\W+/g, "-")}-${name}.png`) });
      };

      await t.test(`${c.name}: the menu a plugin's tab opens`, async (t) => {
        const page = await open(t, "gallery");
        await page.locator(".rt-gal-card").first().waitFor();
        await page.locator('[data-view="plugin-fingerprint"]').click({ button: "right" });
        const menu = page.locator(".pop.row-menu");
        await menu.waitFor();
        const m = await look(menu), item = menu.locator(".rm-item").first();
        await item.hover();
        const over = await look(item);
        await shot(page, "menu");
        assert.match(m.blur, /blur\(/, JSON.stringify(m));
        const [a] = alphas(m.bg), [h] = alphas(over.bg);
        if (glass) {
          assert(a > .5 && a < .75, `the menu's ground is ${m.bg}`);
          assert(h > .05 && h < .3, `a pointed item is ${over.bg}`);
          // a menu's search field and its last row stay put while the list
          // scrolls under them: nothing reads through them, and the menu
          // round them is glass still
          for (const edge of ["sc-top", "pm-item pm-go"]) {
            const [round, inner] = await page.evaluate((edge) => {
              const pop = document.createElement("div"), e = document.createElement("div");
              pop.className = "pop proto-menu", e.className = edge;
              pop.append(e), document.body.append(pop);
              const got = [pop, e].map((x) => getComputedStyle(x).backgroundColor);
              pop.remove();
              return got;
            }, edge);
            assert.equal(alphas(inner)[0], 1, `${edge} is ${inner}`);
            assert(alphas(round)[0] > .7 && alphas(round)[0] < .92, `the menu round ${edge} is ${round}`);
          }
        } else {
          assert(a >= .94, `the menu's ground is ${m.bg}`);
          assert.equal(h, 1, `a pointed item is ${over.bg}`);
        }
        assert.deepEqual(page.errors, []);
      });

      await t.test(`${c.name}: a gallery group while it loads`, async (t) => {
        const page = await open(t, "gallery");
        await page.locator(".rt-gal-card").first().click();
        const rows = page.locator(".rt-gal-skflow-row");
        await rows.first().waitFor();
        await page.waitForTimeout(400);
        const r = await look(rows.first());
        const [x0, y0, x1, y1] = r.box, y = (y0 + y1) / 2;
        await shot(page, "loading");
        assert(x0 < 720 && x1 > 840, `the row is over both colours: ${r.box}`);
        const [left, right] = await pixels(page, [[x0 + 12, y], [x1 - 12, y]]);
        const apart = Math.abs((left[0] - left[2]) - (right[0] - right[2]));
        const stops = alphas(r.image);
        assert(stops.length >= 3, r.image);
        if (glass) {
          assert(stops.every((v) => v > .2 && v < .72), `the block is ${r.image}`);
          assert.match(r.blur, /blur\(/);
          assert(apart > 40, `the picture shows through: ${left} and ${right}`);
        } else {
          assert(stops.every((v) => v === 1), `the block is ${r.image}`);
          assert(apart < 12, `the block is whole: ${left} and ${right}`);
        }
        assert.deepEqual(page.errors, []);
      });
    }
  });
}
