// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord: a picture behind the pages, Discover's Agent kind (long)
// changed for Privacy (two cards), and the strip round the "Have one in
// mind?" box showed another piece of the picture. The strip hides the cards
// passing under a held box, and is a piece of the picture fixed to the
// window; in its place the box lies over nothing, so there the strip paints
// nothing. In both engines, at 1x and 2x, wide and narrow, with a picture
// and without: at rest (a kind of two cards, the list's end) the pixels
// round the box are the page's own; held, no card shows through, and the box
// made again as an install starts is as the last one was. The API is faked.
// MAGPIE_ASSETS selects older assets to see it fail; BROWSER narrows a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const WALL = require("./fixtures/look-wallpaper.json");
const PIC = `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64">${Array.from({ length: 64 }, (_, i) => `<rect x="${(i % 8) * 8}" y="${(i >> 3) * 8}" width="8" height="8" fill="hsl(${(i * 47) % 360} 70% 50%)"/>`).join("")}</svg>`;
// a long All, 34 agents, two for privacy
const subs = Array.from({ length: 40 }, (_, i) => "Sub" + i);
const agents = Array.from({ length: 34 }, (_, i) => "Agent" + i);
const listings = [
  ...subs.map((n) => ({ package: "@x/" + n.toLowerCase(), name: n, providers: [n.toLowerCase()], community: true, summary: { en: n + ", a summary long enough to take two lines of a card at its narrowest width." } })),
  ...agents.map((n) => ({ package: "@x/" + n.toLowerCase(), name: n, kind: "agent", community: true, summary: { en: n + " agent plugin for magpie: pick a model for it on the Agents page." } })),
  { package: "@x/veil", name: "Veil", kind: "privacy", community: true, summary: { en: "Veil." } },
  { package: "@x/cloak", name: "Cloak", kind: "privacy", community: true, summary: { en: "Cloak." } },
];
const npm = Object.fromEntries(listings.map((l, i) => [l.package, { version: "0.1.0", weekly: 10000 - i }]));
const state = { bun: true, bunVersion: "1.3.0", plugins: [] };

function server(lang, theme, wall) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme, web: true, ...(wall ? { look: ",1" } : {}) })};` + (wall ? `(function(){var e=document.createElement("style");e.id="look";e.textContent=${JSON.stringify(WALL[32])};document.documentElement.appendChild(e)})();` : "") });
    if (url.pathname === "/api/appearance/css") return json(wall ? { css: WALL[32], key: ",1" } : { css: "", key: "" });
    if (url.pathname === "/api/appearance/wallpaper") return route.fulfill({ contentType: "image/svg+xml", body: PIC });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme, ...(wall ? { wallpaper: 1, wallpaperShow: 32 } : {}) } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json(state);
    if (url.pathname === "/api/plugins/add") return new Promise(() => {}); // an install still going
    if (url.pathname === "/api/plugins/listings") return json({ listings });
    if (url.pathname === "/api/plugins/market") return json({ listings, state });
    if (url.pathname === "/api/plugins/counts") return json({ plugins: {}, liked: [] });
    if (url.pathname === "/api/plugins/npm") {
      const out = {};
      for (const n of (url.searchParams.get("names") || "").split(",")) if (npm[n]) out[n] = npm[n];
      return json({ npm: url.searchParams.get("names") ? out : npm });
    }
    if (url.pathname === "/api/plugins/github") return json({ repos: [], topic: "magpie-plugin" });
    if (url.pathname === "/api/plugins/search") return json({ hits: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.hostname !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// the pixels round the box: beside it (the strip reaches 12px left of it),
// and in the gaps above and under it. The strip begins 10px over the box,
// which on a phone stands at half a pixel
async function round(page, scratch, hide) {
  if (hide) await page.evaluate((sel) => { for (const e of document.querySelectorAll(sel)) e.style.visibility = "hidden"; }, hide);
  const r = await page.locator("#view-plugins .pm-manual").evaluate((e) => { const b = e.getBoundingClientRect(); return { x: b.x, y: b.y, w: b.width, h: b.height }; });
  const clip = { x: Math.floor(r.x) - 10, y: Math.ceil(r.y) - 9, width: Math.ceil(r.w) + 10, height: Math.ceil(r.h) + 20 };
  const shot = await page.screenshot({ clip });
  if (hide) await page.evaluate((sel) => { for (const e of document.querySelectorAll(sel)) e.style.visibility = ""; }, hide);
  return scratch.evaluate(async ({ png, w, h }) => {
    const i = new Image();
    i.src = "data:image/png;base64," + png;
    await i.decode();
    const c = document.createElement("canvas");
    c.width = i.width; c.height = i.height;
    const g = c.getContext("2d");
    g.drawImage(i, 0, 0);
    const z = i.width / w, d = g.getImageData(0, 0, i.width, i.height).data, out = [];
    for (let y = 0; y < i.height; y++) for (let x = 0; x < i.width; x += 3) {
      if (x / z > 7 && y / z > 7 && y / z < h - 7) continue; // the box itself
      const o = (y * i.width + x) * 4;
      out.push([d[o], d[o + 1], d[o + 2]]);
    }
    return out;
  }, { png: shot.toString("base64"), w: clip.width, h: clip.height });
}
const apart = (a, b) => a.reduce((n, p, i) => n + (p.some((v, j) => Math.abs(v - b[i][j]) > 3) ? 1 : 0), 0);
const strip = (page) => page.locator("#view-plugins .pm-manual").evaluate((e) => { const s = getComputedStyle(e, "::before"); return s.backgroundImage !== "none" || !/, 0\)$|^transparent$/.test(s.backgroundColor); });
const engines = { chromium, webkit };
for (const name of (process.env.BROWSER || "chromium,webkit").split(",")) {
  for (const [wall, theme] of [[true, "dark"], [true, "light"], [false, "dark"]]) test(`${name}: ${wall ? "a picture, " + theme : "no picture"}`, { timeout: 180000 }, async (t) => {
    const browser = await engines[name].launch({ headless: true });
    t.after(() => browser.close());
    const scratch = await browser.newPage();
    for (const [width, dpr] of [[1400, 1], [1400, 2], [900, 2], [420, 2]]) await t.test(`${width}px at ${dpr}x`, async () => {
      const context = await browser.newContext({ viewport: { width, height: 860 }, deviceScaleFactor: dpr, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(20000);
      page.setDefaultNavigationTimeout(60000);
      await page.route("**/*", server("en", theme, wall));
      await page.goto("http://magpie.test/?view=plugins");
      const box = page.locator("#view-plugins .pm-manual");
      await box.waitFor();
      await page.locator("#view-plugins .pm-card").first().waitFor();
      const paints = (on, what) => page.waitForFunction((on) => {
        const s = getComputedStyle(document.querySelector("#view-plugins .pm-manual"), "::before");
        return (s.backgroundImage !== "none" || !/, 0\)$|^transparent$/.test(s.backgroundColor)) === on;
      }, on, { timeout: 5000 }).catch(() => assert.fail(`${what}: the strip ${on ? "paints nothing over the cards" : "still paints with nothing under it"}`));
      const kind = async (k) => {
        await page.locator("#view-plugins .pm-kinds .opt").filter({ hasText: k }).first().click();
        await page.mouse.move(2, 2);
      };

      await kind("Agents");
      await paints(true, "Agents, held");
      const held = await round(page, scratch), bare = await round(page, scratch, "#view-plugins .pm-manual, #view-plugins .pm-card");
      const through = apart(held, bare);
      assert.ok(through < held.length * 0.03, `cards show round the held box: ${through} of ${held.length} points`);

      // made again as an install starts, it is held still
      await box.locator(".pm-minput").fill("some-package");
      await box.locator(".pm-act").click();
      await page.waitForFunction(() => document.querySelector("#view-plugins .pm-manual .pm-minput").disabled);
      assert.equal(await strip(page), true, "made again while held, the strip paints");

      await kind("Privacy");
      await paints(false, "Privacy, two cards");
      const at = await round(page, scratch), none = await round(page, scratch, "#view-plugins .pm-manual");
      assert.equal(apart(at, none), 0, "in its place, the points round the box that aren't the page's own");

      // and at a long kind's end, with the wheel
      await kind("Agents");
      await paints(true, "Agents again");
      await page.mouse.move(width / 2, 400);
      for (let i = 0; i < 40; i++) await page.mouse.wheel(0, 600);
      await paints(false, "the list's end");
      await page.mouse.wheel(0, -700);
      await paints(true, "back up from the end");
      await context.close();
    });
  });
}
