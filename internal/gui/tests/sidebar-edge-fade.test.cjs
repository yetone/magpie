// Run with Node's test runner and Playwright on the module path; see README.md.
// The sidebar's list cut at Settings' tabs (LeptonBit on X): with Settings
// open its tabs take the sidebar's foot, the pages' list above scrolls, and
// a group's name cut in half at the foot's line read as lying under
// Settings' group. The edge with more past it now fades out, as the views'
// lists do, so a row cut there shows the list going on: the last few pixels
// over the line carry no ink. The list's ends and a list that fits have no
// fade, and the foot, too short for its tabs, fades at its top and keeps
// its line. In all five languages at the reporter's size and two more, on
// Chromium and WebKit; MAGPIE_ASSETS selects older assets to see it fail,
// ARTIFACT_DIR keeps a screenshot of each.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const artifacts = process.env.ARTIFACT_DIR;

function serve(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:false,sideGateway:{url:"http://127.0.0.1:3425",running:true,boot:true}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { url: "http://127.0.0.1:3425", running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const frames = (page) => page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))));

// the most ink in the list's last pixels over its bottom edge, against the
// list's own ground at its left padding, in summed RGB steps
async function inkAtEdge(page) {
  const box = await page.locator("#side .side-scroll").boundingBox();
  const bottom = box.y + box.height;
  const clip = { x: box.x, y: bottom - 3, width: box.width - 16, height: 2 };
  const png = (await page.screenshot({ clip })).toString("base64");
  return page.evaluate(async ({ png, clip }) => {
    const img = new Image();
    img.src = "data:image/png;base64," + png;
    await img.decode();
    const c = document.createElement("canvas");
    c.width = img.width; c.height = img.height;
    const x = c.getContext("2d");
    x.drawImage(img, 0, 0);
    const k = img.width / clip.width, d = x.getImageData(0, 0, c.width, c.height).data;
    const at = (px, py) => { const i = (py * c.width + px) * 4; return [d[i], d[i + 1], d[i + 2]]; };
    const ground = at(Math.floor(2 * k), 0);
    let most = 0;
    for (let py = 0; py < c.height; py++) for (let px = Math.floor(10 * k); px < c.width; px++) {
      const p = at(px, py);
      most = Math.max(most, Math.abs(p[0] - ground[0]) + Math.abs(p[1] - ground[1]) + Math.abs(p[2] - ground[2]));
    }
    return most;
  }, { png, clip });
}

const sizes = [
  // the reporter's: Insights' rows over the foot's line, Extend's name cut
  { name: "reporter", width: 1100, height: 774 },
  { name: "short", width: 1200, height: 600 },
  { name: "narrow", width: 900, height: 640, side: true },
];
const langs = (process.env.LANGS || "zh,en,zh-TW,ja,de").split(",");

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the sidebar's list fades where it is cut`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) {
      for (const size of sizes) await t.test(`${size.name} ${lang}`, async () => {
        const context = await browser.newContext({ viewport: { width: size.width, height: size.height } });
        if (size.side) await context.addInitScript(() => { try { localStorage.setItem("magpie.navLayout", "side"); } catch {} });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/");
        await page.waitForSelector("#nav button.on");
        assert.ok(await page.evaluate(() => document.body.classList.contains("side-nav")), "the sidebar shows");
        await page.locator("#side .side-foot #prefs").click();
        await page.locator("#side .nav-sub:not(.leaving) .nav-s").first().waitFor();
        await page.waitForFunction(() => !document.querySelector("#side .nav-sub.moving"));
        await frames(page);

        // the list ends where the foot begins: nothing lies over another
        const [listEnd, footTop] = await page.evaluate(() => [document.querySelector(".side-scroll").getBoundingClientRect().bottom, document.querySelector(".side-foot").getBoundingClientRect().top]);
        assert.ok(listEnd <= footTop + 0.5, `the list ends over the foot: ${listEnd} ${footTop}`);

        // the last group's name cut through its middle by the foot's line
        const cut = await page.evaluate(() => {
          const s = document.querySelector(".side-scroll");
          const gl = [...s.querySelectorAll(".nav-gl")].filter((g) => g.offsetParent).pop();
          const r = document.createRange();
          r.selectNodeContents(gl);
          const tr = r.getBoundingClientRect();
          s.scrollTop += (tr.top + tr.bottom) / 2 - s.getBoundingClientRect().bottom;
          const now = r.getBoundingClientRect(), edge = s.getBoundingClientRect().bottom;
          return { name: gl.textContent.trim(), top: now.top, bottom: now.bottom, edge, more: s.scrollHeight - s.clientHeight - s.scrollTop };
        });
        assert.ok(cut.top < cut.edge && cut.bottom > cut.edge && cut.more > 1, `${cut.name} is cut by the edge: ${JSON.stringify(cut)}`);
        await frames(page);
        await page.waitForTimeout(1300); // the overlay bar fades away first
        if (artifacts) await page.screenshot({ path: path.join(artifacts, `edge-fade-${engine}-${size.name}-${lang}.png`), clip: { x: 0, y: 0, width: 240, height: size.height } });
        const ink = await inkAtEdge(page);
        assert.ok(ink < 80, `${cut.name} is drawn at full ink over the foot's line (${ink})`);
        const mask = (sel) => page.locator(sel).evaluate((b) => { const s = getComputedStyle(b); return s.maskImage || s.webkitMaskImage || "none"; });
        assert.match(await mask(".side-scroll"), /gradient/, "the cut edge fades");

        // at the list's end its bottom no longer fades, its top does
        await page.evaluate(() => { const s = document.querySelector(".side-scroll"); s.scrollTop = s.scrollHeight; });
        await frames(page);
        assert.deepEqual(await page.locator(".side-scroll").evaluate((s) => [s.classList.contains("more-above"), s.classList.contains("more-below")]), [true, false]);

        // Settings closed in a window the list fits: no fade at all
        await page.locator('#nav button[data-view="agents"]').click();
        // Settings' own list: the Agents page has tabs of its own there (#8318)
        await page.waitForFunction(() => !document.querySelector('.nav-sub[data-view="settings"]'));
        await page.setViewportSize({ width: size.width, height: 1000 });
        await page.waitForFunction(() => { const s = document.querySelector(".side-scroll"); return s.scrollHeight <= s.clientHeight + 1; });
        await frames(page);
        assert.equal(await mask(".side-scroll"), "none", "a list that fits doesn't fade");

        // a window too short for Settings' tabs: the foot scrolls from its
        // end and fades at its top, its line kept
        await page.setViewportSize({ width: size.width, height: 340 });
        await page.locator("#side .side-foot #prefs").click();
        await page.locator("#side .nav-sub:not(.leaving) .nav-s").first().waitFor();
        await page.waitForFunction(() => !document.querySelector("#side .nav-sub.moving"));
        await frames(page);
        assert.ok(await page.locator(".side-foot").evaluate((f) => f.scrollHeight > f.clientHeight + 1), "the foot overflows");
        if (artifacts) await page.screenshot({ path: path.join(artifacts, `edge-fade-${engine}-${size.name}-${lang}-foot.png`), clip: { x: 0, y: 0, width: 240, height: 340 } });
        assert.deepEqual(await page.locator(".side-foot").evaluate((f) => [f.classList.contains("more-above"), f.classList.contains("more-below")]), [true, false]);
        assert.match(await mask(".side-foot"), /#000 1px|rgb\(0, 0, 0\) 1px/, "the foot's line stays whole");

        assert.deepEqual(errors, []);
        await context.close();
      });
    }
  });
}
