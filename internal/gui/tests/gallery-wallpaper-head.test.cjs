// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (2026-12-21-B3): over a wallpaper in dark mode, scrolling
// down on Group gallery turned its sticky header (.rt-gal-head.stuck::before)
// solid dark because --ground/--frost carried a relative url("api/appearance/wallpaper?v=...")
// that plugins/routing/routing.css resolved under /plugins/routing/api/... (404).
// Resolving the wallpaper URL against document.baseURI in boot.js and
// appearance.js keeps --frost working in every subfolder stylesheet (routing,
// library, redact), including under subpath mounts like /magpie/.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const WALL = require("./fixtures/look-wallpaper.json");

const CELLS = ["#e03020", "#2050e0", "#20b040", "#e0c020", "#a020e0", "#20d0d0", "#f07090", "#806040"];
const PIC = `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64">${CELLS.flatMap((c, i) => [
  `<rect x="${i * 8}" width="8" height="32" fill="${c}"/>`,
  `<rect x="${i * 8}" y="32" width="8" height="32" fill="${CELLS[(i + 3) % 8]}"/>`,
]).join("")}</svg>`;

const cards = Array.from({ length: 30 }, (_, i) => ({
  id: "g" + i, url: `https://usemagpie.ai/g/g${i}`, title: `Shared group ${i}`, author: "ann",
  version: 1, members: ["a/x"], routing: "order", likes: 20 - (i % 7), here: 1,
}));

function serve(wallpaperReqs) {
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname.includes("wallpaper")) wallpaperReqs.push(url.pathname);
    if (url.pathname === "/boot.js") {
      // Mirrors internal/gui/api.go's boot.js baseURI resolution for lookCSS.
      const css = WALL[40];
      return r.fulfill({
        contentType: "text/javascript",
        body: `window.bootPrefs = ${JSON.stringify({ lang: "zh", theme: "dark", web: true, look: ",1" })};` +
          `(function(){var e=document.createElement("style");e.id="lookCSS";e.textContent=${JSON.stringify(css)};if(e.textContent.indexOf('url("api/appearance/wallpaper')>=0)e.textContent=e.textContent.replace(/url\\("api\\/appearance\\/wallpaper/g,function(){return 'url("'+new URL("api/appearance/wallpaper",document.baseURI).href});document.head.appendChild(e)})();`,
      });
    }
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang: "zh", theme: "dark", wallpaper: 1, wallpaperShow: 40 } });
    if (url.pathname === "/api/appearance/css") return json({ css: WALL[40], key: ",1" });
    if (url.pathname === "/api/appearance/wallpaper") return r.fulfill({ contentType: "image/svg+xml", body: PIC });
    if (url.pathname === "/api/groups") return json({ models: [], pools: [], deciders: [], found: true, groups: [], links: {}, from: {} });
    if (url.pathname === "/api/groups/community") return json({ groups: cards, more: false });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    if (body == null) return r.fulfill({ status: 404, body: "" });
    await r.fulfill({ body, contentType });
  };
}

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

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: gallery sticky header keeps wallpaper ground instead of 404 black band`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const ctx = await browser.newContext({ viewport: { width: 1200, height: 700 }, reducedMotion: "reduce" });
    const page = await ctx.newPage();
    page.setDefaultTimeout(8000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    const wallpaperReqs = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", serve(wallpaperReqs));
    t.after(async () => {
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-gallery-wall.png`) });
      }
      await browser.close();
    });

    await page.goto("http://magpie.test/?view=gallery");
    await page.locator(".rt-gal-card").first().waitFor();
    await page.waitForTimeout(250);

    // Scroll #view-gallery down with a real wheel gesture so .rt-gal-head becomes .stuck
    await page.mouse.move(640, 380);
    await page.mouse.wheel(0, 320);
    await page.locator("#view-gallery .rt-gal-head.stuck").waitFor();
    await page.waitForTimeout(250);

    const bgInfo = await page.evaluate(() => {
      const h = document.querySelector("#view-gallery .rt-gal-head");
      const bef = getComputedStyle(h, "::before");
      const rect = h.getBoundingClientRect();
      return {
        bgImage: bef.backgroundImage,
        opacity: bef.opacity,
        rect: { left: rect.left, right: rect.right, top: rect.top, bottom: rect.bottom },
      };
    });
    assert.equal(bgInfo.opacity, "1", `${engine}: sticky header ::before should be visible`);
    assert(bgInfo.bgImage.includes("http://magpie.test/api/appearance/wallpaper?v=1"),
      `${engine}: expected resolved root wallpaper URL, got ${bgInfo.bgImage}`);
    assert(!wallpaperReqs.some((p) => p.startsWith("/plugins/")),
      `${engine}: subfolder stylesheet requested invalid wallpaper path: ${JSON.stringify(wallpaperReqs)}`);

    // Sample empty horizontal points across the sticky header bar: with the
    // 8-color wallpaper ground loaded, the bar is NOT a uniform solid dark color
    // and matches the bare page ground at the same coordinates.
    const y = Math.round((bgInfo.rect.top + bgInfo.rect.bottom) / 2);
    const xs = [0.42, 0.5, 0.58, 0.66, 0.74].map((f) => Math.round(bgInfo.rect.left + (bgInfo.rect.right - bgInfo.rect.left) * f));
    const pts = xs.map((x) => [x, y]);
    const barPixels = await pixels(page, pts);
    // Not uniform solid dark #1a1a1e: multiple distinct hues from the wallpaper show through
    const distinct = new Set(barPixels.map((p) => p.join(",")));
    assert(distinct.size >= 3, `${engine}: sticky gallery header looks solid/flat instead of showing wallpaper: ${JSON.stringify(barPixels)}`);

    assert.deepEqual(errors, []);
  });
}
