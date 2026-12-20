// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (2026-12-21): hovering a Plugins Discover rank row (.pm-rrow)
// or other interactive hover surface over a dark wallpaper painted an opaque
// solid dark block (var(--pill)); only the hover block should turn into frosted
// glass, keeping everything else unchanged.
// Verifies in both Chromium and WebKit:
// - With a wallpaper (dark and light), unhovered .pm-rrow stays transparent,
//   while hovering .pm-rrow, .pm-act.get, and sidebar nav buttons paints
//   translucent frosted glass with backdrop-filter blur (and .pm-act.get keeps
//   its ring box-shadow).
// - Under Increase contrast (WALL.more), hovered surfaces revert to opaque
//   --pill with backdrop-filter: none and no glass ring.
// - Without a wallpaper, hovered surfaces stay plain opaque --pill.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const WALL = require("./fixtures/look-wallpaper.json");

const WB = "@magpie-community/opencode-workbuddy-auth";
const Z = "@magpie-community/opencode-zcode-auth";
const listings = [
  { package: WB, name: "WorkBuddy", providers: ["workbuddy"], community: true, summary: { en: "WorkBuddy.", zh: "WorkBuddy 插件。" } },
  { package: Z, name: "ZCode", providers: ["zcode"], community: true, summary: { en: "ZCode.", zh: "ZCode 插件。" } },
];
const counts = { [WB]: { users: 100000, likes: 192 }, [Z]: { users: 55000, likes: 29 } };
const state = { bun: true, bunVersion: "1.3.0", plugins: [] };
const PIC = `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" fill="#3a6bc9"/><circle cx="32" cy="32" r="22" fill="#e879b9"/></svg>`;

function serve({ theme, wall, contrast }) {
  const css = wall ? (contrast === "more" ? WALL.more : WALL[32]) : "";
  const settings = { lang: "zh", theme, wallpaper: wall ? 1 : 0, wallpaperShow: wall ? 32 : 0, contrast: contrast || "normal" };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") {
      return route.fulfill({
        contentType: "text/javascript",
        body: `window.bootPrefs=${JSON.stringify({ lang: "zh", theme, web: false, look: wall ? ",1" : "" })};`
          + (css ? `(function(){var e=document.createElement("style");e.id="lookCSS";e.textContent=${JSON.stringify(css)};document.head.appendChild(e)})();` : ""),
      });
    }
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/appearance/css") return json({ css, key: wall ? ",1" : "" });
    if (url.pathname === "/api/appearance/wallpaper") return route.fulfill({ contentType: "image/svg+xml", body: PIC });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json(state);
    if (url.pathname === "/api/plugins/listings") return json({ listings });
    if (url.pathname === "/api/plugins/market") return json({ listings, state });
    if (url.pathname === "/api/plugins/counts") return json({ plugins: counts, liked: [] });
    if (url.pathname === "/api/plugins/npm") return json({ npm: {} });
    if (url.pathname === "/api/plugins/github") return json({ repos: [], topic: "magpie-plugin" });
    if (url.pathname === "/api/plugins/search") return json({ hits: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.hostname !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

function parseColor(c) {
  let m = c.match(/^rgba?\(([^)]+)\)/);
  if (m) {
    const v = m[1].split(/[\s,/]+/).filter(Boolean).map(Number);
    return [v[0], v[1], v[2], v[3] ?? 1];
  }
  m = c.match(/^color\(srgb ([^)]+)\)/);
  if (m) {
    const v = m[1].split(/[\s/]+/).filter(Boolean).map(Number);
    return [v[0] * 255, v[1] * 255, v[2] * 255, v[3] ?? 1];
  }
  m = c.match(/^oklab\([^/]+\/\s*([0-9.]+)\s*\)/);
  if (m) return [0, 0, 0, Number(m[1])];
  if (c.startsWith("oklab(")) return [0, 0, 0, 1];
  throw new Error("unparsed color: " + c);
}

const styleOf = (loc) => loc.evaluate(async (el) => {
  await Promise.all(el.getAnimations().map((a) => a.finished.catch(() => {})));
  const s = getComputedStyle(el);
  return {
    bg: s.backgroundColor,
    blur: s.backdropFilter || s.webkitBackdropFilter || "none",
    shadow: s.boxShadow,
  };
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": wallpaper hover surfaces use frosted glass and keep non-hovered & contrast states intact", { timeout: 60000 }, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());

    for (const theme of ["dark", "light"]) {
      await t.test(`wallpaper ${theme}`, async () => {
        const ctx = await browser.newContext({ viewport: { width: 1200, height: 850 }, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        t.after(() => ctx.close());
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve({ theme, wall: true, contrast: "normal" }));
        await page.goto("http://magpie.test/?view=plugins");

        const row = page.locator("#view-plugins .pm-recs .pm-rank .pm-rrow").first();
        await row.waitFor();

        // Non-hovered row keeps its transparent rest state
        const rest = await styleOf(row);
        assert.equal(parseColor(rest.bg)[3], 0, `${theme} unhovered .pm-rrow changed: ${JSON.stringify(rest)}`);
        assert.equal(rest.blur, "none");

        // Hovering .pm-rrow renders translucent frosted glass with blur + subtle glass ring
        await row.hover();
        const hov = await styleOf(row);
        const alpha = parseColor(hov.bg)[3];
        assert.ok(alpha > 0.35 && alpha < 0.72, `${theme} .pm-rrow:hover alpha=${alpha} (want frosted translucent), ${JSON.stringify(hov)}`);
        assert.ok(hov.blur.includes("blur("), `${theme} .pm-rrow:hover missing backdrop blur: ${JSON.stringify(hov)}`);
        assert.notEqual(hov.shadow, "none", `${theme} .pm-rrow:hover missing glass ring: ${JSON.stringify(hov)}`);

        // Hovering an outlined Install button (.pm-act.get) uses frosted glass AND keeps its ring box-shadow
        const btn = row.locator(".pm-act.get").first();
        if (await btn.count()) {
          await btn.hover();
          const bHov = await styleOf(btn);
          const bAlpha = parseColor(bHov.bg)[3];
          assert.ok(bAlpha > 0.35 && bAlpha < 0.72, `${theme} .pm-act.get:hover alpha=${bAlpha}, ${JSON.stringify(bHov)}`);
          assert.ok(bHov.blur.includes("blur("), `${theme} .pm-act.get:hover missing blur: ${JSON.stringify(bHov)}`);
          assert.notEqual(bHov.shadow, "none", `${theme} .pm-act.get:hover lost its ring box-shadow`);
        }

        // Hovering sidebar Settings button (#prefs:not(.on)) renders frosted glass
        const prefsBtn = page.locator("body.side-nav #prefs:not(.on)");
        if (await prefsBtn.count()) {
          await prefsBtn.hover();
          const nHov = await styleOf(prefsBtn);
          const nAlpha = parseColor(nHov.bg)[3];
          assert.ok(nAlpha > 0.35 && nAlpha < 0.72, `${theme} sidebar #prefs hover alpha=${nAlpha}, ${JSON.stringify(nHov)}`);
          assert.ok(nHov.blur.includes("blur("), `${theme} sidebar #prefs hover missing blur: ${JSON.stringify(nHov)}`);
        }

        assert.deepEqual(errors, []);
      });
    }

    await t.test("increase contrast reverts hover to opaque --pill without blur", async () => {
      const ctx = await browser.newContext({ viewport: { width: 1200, height: 850 }, reducedMotion: "reduce" });
      const page = await ctx.newPage();
      t.after(() => ctx.close());
      await page.route("**/*", serve({ theme: "dark", wall: true, contrast: "more" }));
      await page.goto("http://magpie.test/?view=plugins");
      const row = page.locator("#view-plugins .pm-recs .pm-rank .pm-rrow").first();
      await row.waitFor();
      await row.hover();
      const hov = await styleOf(row);
      assert.equal(parseColor(hov.bg)[3], 1, `increase contrast .pm-rrow:hover should be opaque: ${JSON.stringify(hov)}`);
      assert.equal(hov.blur, "none", `increase contrast .pm-rrow:hover should not blur: ${JSON.stringify(hov)}`);
      assert.equal(hov.shadow, "none", `increase contrast .pm-rrow:hover should drop glass ring: ${JSON.stringify(hov)}`);
    });

    await t.test("without wallpaper keeps plain opaque --pill hover unchanged", async () => {
      const ctx = await browser.newContext({ viewport: { width: 1200, height: 850 }, reducedMotion: "reduce" });
      const page = await ctx.newPage();
      t.after(() => ctx.close());
      await page.route("**/*", serve({ theme: "dark", wall: false, contrast: "normal" }));
      await page.goto("http://magpie.test/?view=plugins");
      const row = page.locator("#view-plugins .pm-recs .pm-rank .pm-rrow").first();
      await row.waitFor();
      await row.hover();
      const hov = await styleOf(row);
      assert.equal(parseColor(hov.bg)[3], 1, `no-wallpaper .pm-rrow:hover should stay opaque: ${JSON.stringify(hov)}`);
      assert.equal(hov.blur, "none");
    });
  });
}
