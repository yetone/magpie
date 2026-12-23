// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (2026-12-24), with a background image: the boxes of the
// masking demo (what you say to the agent, the notebook, the browser, the
// model service) stood on the veiled card as near-black blocks. They are
// frosted glass now. What the browser says once it is signed in has no
// ground of its own over glass, so the form it signed in with is faded out
// under it. Under Increase contrast the boxes stay whole, and without a
// picture nothing changes but the form. Both engines, dark and light.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const WALL = require(process.env.MAGPIE_WALL || "./fixtures/look-wallpaper.json");
const PIC = `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" fill="#3a6bc9"/><circle cx="32" cy="32" r="22" fill="#e879b9"/></svg>`;

function serve(theme, css) {
  const settings = { lang: "en", theme, redact: true, wallpaper: css ? 1 : 0, wallpaperShow: css ? 40 : 0 };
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
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/masking/summary") return json({ days: [], requests: 0, n: 0, distinct: 0, blocked: 0, hours: [], kinds: [], by: {}, agents: [] });
    if (url.pathname === "/api/masking/records") return json({ records: [], more: false });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png", ".jpg": "image/jpeg", ".webm": "video/webm" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

// how much of what is behind it a colour lets through: its alpha
function alpha(c) {
  if (c === "transparent") return 0;
  const m = c.match(/\/\s*([0-9.]+)\s*\)$/) || c.match(/^rgba\([^,]+,[^,]+,[^,]+,\s*([0-9.]+)\)/);
  return m ? Number(m[1]) : 1;
}
const looks = (page) => page.evaluate(() => {
  const of = (e) => { const s = getComputedStyle(e); return { what: e.dataset.k || e.className || e.localName, bg: s.backgroundColor, blur: s.backdropFilter || s.webkitBackdropFilter || "none", opacity: s.opacity }; };
  const all = (q) => [...document.querySelectorAll(".xq-stage " + q)].map(of);
  return { boxes: all(".xq-box"), label: all(".xq-divider span"), ok: all(".xq-bok")[0], form: all(".xq-bform")[0] };
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [name, theme, key] of [["dark", "dark", "40"], ["light", "light", "40"], ["more contrast", "dark", "more"], ["no picture", "dark", ""]]) {
    test(`${engine} ${name}: the masking demo's boxes over a picture`, { timeout: 120000 }, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 1100, height: 1000 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(20000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(theme, key && WALL[key]));
      await page.goto("http://magpie.test/?view=masking");
      await page.locator("#mdRow").click();
      // reduced motion: it opens on its last step, the browser signed in
      await page.waitForFunction(() => getComputedStyle(document.querySelector(".xq-stage .xq-bok") || document.body).opacity === "1" && document.querySelector(".xq-bok"));
      const s = await looks(page), said = JSON.stringify(s);
      if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `demo-${engine}-${name.replace(/ /g, "-")}.png`) });
      assert.equal(s.boxes.length, 4, said);
      assert.equal(s.label.length, 1, said);
      for (const b of [...s.boxes, ...s.label]) {
        if (key === "40") {
          assert.ok(alpha(b.bg) > 0.4 && alpha(b.bg) < 0.75, `${b.what} is no glass: ${JSON.stringify(b)}`);
          assert.match(b.blur, /blur\(/, `${b.what} blurs nothing`);
        } else {
          assert.equal(alpha(b.bg), 1, `${b.what} isn't whole: ${JSON.stringify(b)}`);
          assert.equal(b.blur, "none", b.what);
        }
      }
      // signed in, the form under it is gone, so glass shows nothing of it
      assert.equal(s.form.opacity, "0", said);
      assert.equal(alpha(s.ok.bg), key ? 0 : 1, said);
      if (key === "40") {
        await page.evaluate(() => document.body.classList.add("linux"));
        const l = await looks(page);
        for (const b of [...l.boxes, ...l.label]) assert.equal(b.blur, "none", b.what);
        assert.equal(alpha(l.label[0].bg), 1, "the dashes strike through the label in the Linux app");
      }
      assert.deepEqual(errors, []);
    });
  }
}
