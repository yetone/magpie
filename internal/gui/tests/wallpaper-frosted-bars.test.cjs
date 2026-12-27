// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (2026-12-23), with a background image:
// - an open routing group's title, held at the top as its rows scroll by,
//   went solid black; it is frosted glass now, as the group's Save bar and
//   the bars over picked rows (Providers', Routing groups') are. In the
//   Linux app, which blurs nothing, the card is laid over the picture
//   itself instead, so no row reads through it.
// - a provider's row under the pointer takes a routing group's row's own
//   shade, where it showed nothing.
// And on 2026-12-27:
// - an opened group's Save bar left the group's own glass bare at both of
//   its sides: its ground reaches the group's ring, as the title's does,
//   and at the group's end its foot.
// - Plugins' "Check for updates" under the pointer was a dark block beside
//   the source picker, which is glass: they take one shade.
// Under Increase contrast all stay whole, and without a picture nothing
// of any changes. Both engines, dark and light.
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
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.5.0", movable: [], plugins: ["opencode-a-auth", "@magpie-community/opencode-b-auth", "github:me/opencode-x-auth"].map((spec) => (
      { spec, package: spec.replace("github:me/", ""), providers: ["A"], version: "1.0.0", latest: spec.startsWith("github:") ? undefined : "1.0.0", moved: [] })) });
    if (url.pathname === "/api/plugins/listings") return json({ listings: [] });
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
// the box an element's ground fills: its ::before's where it draws one, else
// its own
const ground = (loc) => loc.evaluate((e) => {
  const r = e.getBoundingClientRect(), s = getComputedStyle(e, "::before");
  if (s.content === "none") return { left: r.left, right: r.right, bottom: r.bottom, pseudo: "" };
  return { left: r.left + parseFloat(s.left), right: r.right - parseFloat(s.right), bottom: r.bottom - parseFloat(s.bottom), pseudo: "::before" };
});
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
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(theme, key && WALL[key]));
      const held = key === "40" ? glass : whole;

      await page.goto("http://magpie.test/?view=groups");
      const other = page.locator(".rt-group", { hasText: "Luna" });
      await other.waitFor();
      await other.hover();
      const row = await look(other); // the shade a provider's row is to take
      await page.locator(".rt-group", { hasText: "Sol" }).locator(".main").click();
      const head = page.locator(".rt-gedit > .ehead"), bar = page.locator(".rt-gedit > .bar"), sheet = page.locator(".rt-groups > .rt-gedit");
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
      const g = await ground(bar), box = await sheet.evaluate((e) => { const r = e.getBoundingClientRect(); return { left: r.left, right: r.right }; });
      for (const [l, what] of [[await ground(head), "the held title"], [g, "the Save bar"]]) {
        const gap = [l.left - box.left, box.right - l.right];
        assert.ok(gap.every((d) => d > 0.9 && d < 2.1), `${what}'s ground stops ${gap.map((d) => d.toFixed(1)).join(" and ")}px short of the group's sides, not at its 1.5px ring`);
      }
      held(await look(bar, g.pseudo), "the Save bar");
      if (key === "40") {
        await page.evaluate(() => document.body.classList.add("linux"));
        for (const [l, what] of [[await look(head, "::before"), "the held title"], [await look(bar, g.pseudo), "the Save bar"]]) {
          assert.equal(l.blur, "none", what);
          assert.match(l.image, /gradient.*wallpaper/, `${what} in the Linux app isn't laid over the picture: ${JSON.stringify(l)}`);
          assert.equal(alpha(l.bg), 1, `${what} in the Linux app lets the rows through: ${JSON.stringify(l)}`);
        }
        await page.evaluate(() => document.body.classList.remove("linux"));
      }
      // the group's end, where the bar is back in its own place
      let end;
      for (let i = 0; i < 60; i++) {
        end = (await sheet.evaluate((e) => e.getBoundingClientRect().bottom)) - (await ground(bar)).bottom;
        if (Math.abs(end) < 12 && await sheet.evaluate((e) => e.getBoundingClientRect().bottom < innerHeight - 20)) break;
        await page.mouse.wheel(0, 90);
        await page.waitForTimeout(100);
      }
      assert.ok(end > 0.9 && end < 2.1, `the Save bar's ground ends ${end.toFixed(1)}px above the group's foot, not at its 1.5px ring`);
      if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `end-${engine}-${name.replace(/ /g, "-")}.png`) });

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

      await page.goto("http://magpie.test/?view=plugins");
      await page.locator(":is(.lib-tabs .opt, .nav-s):visible", { hasText: "Installed" }).first().click();
      const check = page.locator(".pm-check:visible"), from = page.locator(".pm-pop:visible").first();
      await check.waitFor();
      const under = async (b) => {
        await page.mouse.move(2, 2);
        const still = await look(b);
        let l;
        for (let i = 0; i < 40; i++) {
          await b.hover();
          l = await b.evaluate(async (e) => { await Promise.all(e.getAnimations().map((a) => a.finished.catch(() => {}))); const s = getComputedStyle(e); return { bg: s.backgroundColor, ring: s.boxShadow, blur: s.backdropFilter || s.webkitBackdropFilter || "none" }; });
          if (l.bg !== still.bg) break;
          await page.waitForTimeout(50);
        }
        return l;
      };
      const pick = await under(from), upd = await under(check);
      if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `check-${engine}-${name.replace(/ /g, "-")}.png`) });
      assert.deepEqual(upd, pick, "Check for updates under the pointer isn't the source picker's shade beside it");
      assert.deepEqual(errors, []);
    });
  }
}
