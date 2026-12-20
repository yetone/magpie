// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (2026-12-21, B14): on Routing, with a wallpaper and the
// dark theme, the idle wires between the stage's columns were black and
// hard to see. They took --line, a dark grey drawn for an opaque card, and
// over a wallpaper the cards let the picture through, so the grey read as
// black. With a wallpaper the dark theme draws them in light ink
// (appearance.go wallCSS, --rt-wire); a wire in flight (.live, .lit) keeps
// its agent's colour, and the light theme, and the dark one without a
// wallpaper, keep --line. English, at 1100px; no backend, the API is faked
// here. MAGPIE_ASSETS points the page at an older asset tree; BROWSER
// narrows a run to one engine.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const WALL = require("./fixtures/look-wallpaper.json");
const iso = (ms) => new Date(ms).toISOString();
const now = Date.now();
const M = "deepseek-v4.1-flash";
const ark = { id: "volcengine", provider: "volcengine", name: "Volcengine Ark", kind: "provider", model: M, routing: "" };
const qwen = { id: "qwen-cn", provider: "qwen-cn", name: "Qwen (China)", kind: "provider", model: "vanchin/" + M, routing: "" };
const group = { id: M, ref: "auto/" + M, name: "DeepSeek-V4.1-Flash", routing: "order", auto: true, members: ["volcengine/" + M, "qwen-cn/vanchin/" + M] };
// a dark picture, as chen's: the cards over it let it through
const PIC = `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" fill="#0b0d14"/><circle cx="32" cy="32" r="22" fill="#1d2540"/></svg>`;

function serve(theme, wall) {
  const css = wall ? WALL[32] : "";
  const settings = { lang: "en", theme, wallpaper: wall ? 1 : 0, wallpaperShow: wall ? 32 : 0, contrast: "normal" };
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data }).catch(() => {});
    if (url.pathname === "/boot.js") {
      return request.fulfill({
        contentType: "text/javascript",
        body: `window.bootPrefs=${JSON.stringify({ lang: "en", theme, web: true, look: wall ? ",1" : "" })};`
          + (css ? `(function(){var e=document.createElement("style");e.id="lookCSS";e.textContent=${JSON.stringify(css)};document.head.appendChild(e)})();` : ""),
      });
    }
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "dsh", name: "DeepSeek Harness", path: "/test/dsh.json", fields: [] }], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/appearance/css") return json({ css, key: wall ? ",1" : "" });
    if (url.pathname === "/api/appearance/wallpaper") return request.fulfill({ contentType: "image/svg+xml", body: PIC });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      // one request, answered: every wire on the stage is idle
      return json({ mine: true, now: iso(Date.now()), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [{
        id: 1, seq: 1, time: iso(now - 60000), agent: "dsh", model: "auto/" + M, provider: "volcengine", order: [ark, qwen], group,
        tries: [{ id: ark.id, model: ark.model, start: iso(now - 60000), done: true, status: 200, ms: 400 }], done: true, status: 200, ms: 420, tokens: 300,
      }] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage") return json({ calls: 0, input: 0, output: 0, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0, series: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/window/fit") return request.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return request.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await request.fulfill({ body: await fs.readFile(file), contentType }); } catch { await request.fulfill({ status: 404, body: "" }); }
  };
}

// a computed colour as [r, g, b, a], channels 0-255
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
  throw new Error("unparsed color: " + c);
}
const lum = ([r, g, b]) => {
  const ch = (v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); };
  return 0.2126 * ch(r) + 0.7152 * ch(g) + 0.0722 * ch(b);
};
// the wire as painted over the dark theme's page (#1a1a1e), and its
// contrast with it
const over = ([r, g, b, a], bg = [0x1a, 0x1a, 0x1e]) => [r * a + bg[0] * (1 - a), g * a + bg[1] * (1 - a), b * a + bg[2] * (1 - a)];
const contrast = (x, y) => { const [a, b] = [lum(x), lum(y)].sort((p, q) => q - p); return (a + 0.05) / (b + 0.05); };

// the stage's idle wires' strokes, and the stroke one takes when lit
const strokes = () => {
  const ps = [...document.querySelectorAll("#view-routing .rt-wires path")].filter((p) => p.getAttribute("d") && !p.matches(".live, .lit, .flown"));
  const idle = ps.map((p) => getComputedStyle(p).stroke);
  const p = ps[0];
  p.classList.add("lit");
  const lit = getComputedStyle(p).stroke;
  p.classList.remove("lit");
  return { idle, lit };
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Routing's idle wires are light over a wallpaper in the dark theme`, { timeout: 90000 }, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    const look = async (theme, wall) => {
      const ctx = await browser.newContext({ viewport: { width: 1100, height: 900 }, colorScheme: theme, reducedMotion: "reduce" });
      const page = await ctx.newPage();
      page.setDefaultTimeout(15000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(theme, wall));
      await page.goto("http://magpie.test/?view=routing");
      await page.waitForFunction(() => [...document.querySelectorAll("#view-routing .rt-wires path")].some((p) => p.getAttribute("d") && !p.matches(".live, .lit, .flown")));
      const got = await page.evaluate(strokes);
      await ctx.close();
      assert.deepEqual(errors, [], `${theme}${wall ? " + wallpaper" : ""}: page errors`);
      return got;
    };

    const dark = await look("dark", false), darkWall = await look("dark", true), light = await look("light", false), lightWall = await look("light", true);
    t.diagnostic(JSON.stringify({ dark, darkWall, light, lightWall }));

    // dark + wallpaper: every idle wire is light ink and reads on the page
    assert(darkWall.idle.length > 0, "no idle wire drawn");
    for (const s of darkWall.idle) {
      const c = parseColor(s);
      const painted = over(c);
      assert(lum(c) > 0.6, `idle wire over a wallpaper in the dark theme is not light: ${s}`);
      assert(contrast(painted, [0x1a, 0x1a, 0x1e]) >= 3, `idle wire over a wallpaper in the dark theme hardly shows: ${s} (contrast ${contrast(painted, [0x1a, 0x1a, 0x1e]).toFixed(2)})`);
    }
    // a lit wire keeps its own colour, as without the wallpaper
    assert.equal(darkWall.lit, dark.lit, "a lit wire's colour changed over the wallpaper");
    assert.notEqual(darkWall.lit, darkWall.idle[0], "a lit wire took the idle ink");

    // unchanged: dark without a wallpaper, and light with or without one
    // (app.css --line: #333339 dark, #e3e3e8 light)
    for (const s of dark.idle) assert.deepEqual(parseColor(s).map(Math.round), [51, 51, 57, 1], `dark idle wire changed: ${s}`);
    for (const s of [...light.idle, ...lightWall.idle]) assert.deepEqual(parseColor(s).map(Math.round), [227, 227, 232, 1], `light idle wire changed: ${s}`);
    assert.equal(lightWall.lit, light.lit, "a lit wire's colour changed over the wallpaper in the light theme");
  });
}
