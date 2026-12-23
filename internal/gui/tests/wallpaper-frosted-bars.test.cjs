// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (2026-12-23), with a background image:
// - an open routing group's title, held at the top as its rows scroll by,
//   went solid black; it is frosted glass now, as the group's Save bar and
//   the bars over picked rows (Providers', Routing groups') are. In the
//   Linux app, which blurs nothing, the card is laid over the picture
//   itself instead, so no row reads through it.
// - a provider's row under the pointer takes a routing group's row's own
//   shade, where it showed nothing.
// Under Increase contrast both stay whole, and without a picture nothing
// of either changes. Both engines, dark and light.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const WALL = require(process.env.MAGPIE_WALL || "./fixtures/look-wallpaper.json");
const PIC = `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" fill="#3a6bc9"/><circle cx="32" cy="32" r="22" fill="#e879b9"/></svg>`;

const ids = Array.from({ length: 14 }, (_, i) => `rl/model-${i}`);
const models = ids.map((id, i) => ({ id, name: `model-${i}`, providerName: "Relay", icon: "generic" }));
const groups = { models, pools: [], groups: ["Sol", "Luna"].map((name) => ({
  id: name.toLowerCase(), name, members: ids, routing: "order", ready: true, memberInfo: ids.map((id) => ({ id, ready: true })) })) };
const providers = Array.from({ length: 30 }, (_, i) => ({
  id: "relay-" + i, name: "Relay " + i, icon: "openai", preset: "", host: `api.relay-${i}.example.com`,
  models: [], agents: [], key: { set: true, masked: "sk-…" + String(1000 + i) },
}));

function serve(theme, css) {
  const settings = { lang: "en", theme, wallpaper: css ? 1 : 0, wallpaperShow: css ? 40 : 0 };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") {
      return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs=${JSON.stringify({ lang: "en", theme, web: false, look: css ? ",1" : "" })};`
        + (css ? `(function(){var e=document.createElement("style");e.id="lookCSS";e.textContent=${JSON.stringify(css)};document.head.appendChild(e)})();` : "") });
    }
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/appearance/css") return json({ css, key: css ? ",1" : "" });
    if (url.pathname === "/api/appearance/wallpaper") return r.fulfill({ contentType: "image/svg+xml", body: PIC });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json(groups);
    if (url.pathname === "/api/providers") return json({ providers, presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

// how much of what is behind it a colour lets through: its alpha
function alpha(c) {
  if (c === "transparent") return 0;
  const m = c.match(/\/\s*([0-9.]+)\s*\)$/) || c.match(/^rgba\([^,]+,[^,]+,[^,]+,\s*([0-9.]+)\)/);
  return m ? Number(m[1]) : 1;
}
// a list drawn again meanwhile takes the element away, and its style reads
// empty: the new one is asked then
async function look(loc, pseudo) {
  for (;;) {
    const l = await loc.evaluate(async (e, pseudo) => {
      await Promise.all(e.getAnimations().map((a) => a.finished.catch(() => {})));
      const s = getComputedStyle(e, pseudo || undefined);
      return e.isConnected && { bg: s.backgroundColor, image: s.backgroundImage, blur: s.backdropFilter || s.webkitBackdropFilter || "none" };
    }, pseudo);
    if (l) return l;
  }
}
const glass = (l, what) => {
  assert.ok(alpha(l.bg) > 0.4 && alpha(l.bg) < 0.75, `${what} is no glass: ${JSON.stringify(l)}`);
  assert.match(l.blur, /blur\(/, `${what} blurs nothing: ${JSON.stringify(l)}`);
};
const whole = (l, what) => {
  assert.equal(alpha(l.bg), 1, `${what} lets the rows through: ${JSON.stringify(l)}`);
  assert.equal(l.blur, "none", what);
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [name, theme, key] of [["dark", "dark", "40"], ["light", "light", "40"], ["more contrast", "dark", "more"], ["no picture", "dark", ""]]) {
    test(`${engine} ${name}: held bars and a provider's row under the pointer`, { timeout: 120000 }, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 1100, height: 520 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(20000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => { if (!/due to access control checks/.test(e.message)) errors.push(e.message); }); // a goto in WebKit can cut off a fetch (#1350)
      await page.route("**/*", serve(theme, key && WALL[key]));
      const held = key === "40" ? glass : whole;

      await page.goto("http://magpie.test/?view=groups");
      const other = page.locator(".rt-group", { hasText: "Luna" });
      await other.waitFor();
      await other.hover();
      const row = await look(other); // the shade a provider's row is to take
      await page.locator(".rt-group", { hasText: "Sol" }).locator(".main").click();
      const head = page.locator(".rt-gedit > .ehead"), bar = page.locator(".rt-gedit > .bar");
      await head.waitFor();
      // the group opening puts the page back where it was, so scroll until the
      // title is held
      await page.mouse.move(600, 300);
      for (let i = 0; i < 40 && !(await page.locator(".rt-gedit > .ehead.stuck").count()); i++) {
        await page.mouse.wheel(0, 90);
        await page.waitForTimeout(100);
      }
      await page.locator(".rt-gedit > .ehead.stuck").waitFor();
      if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `bars-${engine}-${name.replace(/ /g, "-")}.png`) });
      held(await look(head, "::before"), "the held title");
      if (key) held(await look(bar), "the Save bar");
      if (key === "40") {
        await page.evaluate(() => document.body.classList.add("linux"));
        for (const [l, what] of [[await look(head, "::before"), "the held title"], [await look(bar), "the Save bar"]]) {
          assert.equal(l.blur, "none", what);
          assert.match(l.image, /gradient.*wallpaper/, `${what} in the Linux app isn't laid over the picture: ${JSON.stringify(l)}`);
          assert.equal(alpha(l.bg), 1, `${what} in the Linux app lets the rows through: ${JSON.stringify(l)}`);
        }
      }

      await page.goto("http://magpie.test/?view=providers");
      const first = page.locator("#providers > .row.provider").first();
      await first.waitFor();
      await page.mouse.move(2, 2);
      const rest = await look(first);
      if (key) assert.equal(alpha(rest.bg), 0, "a provider's row is its card's own ground at rest");
      // a row drawn again under the pointer is at rest until it next moves
      let hov;
      for (let i = 0; i < 40; i++) {
        await first.hover();
        hov = await look(first);
        if (!key || hov.bg === row.bg) break;
        await page.waitForTimeout(50);
      }
      if (key) assert.equal(hov.bg, row.bg, "a provider's row under the pointer has a routing group's shade");
      else assert.equal(hov.bg, rest.bg, "without a picture the row is as it was");
      await page.locator("#pvSelect").click();
      await page.locator("#pvSel").waitFor();
      held(await look(page.locator("#pvSel")), "the bar over picked providers");
      assert.deepEqual(errors, []);
    });
  }
}
