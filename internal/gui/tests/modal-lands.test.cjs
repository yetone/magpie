// Run with Node's test runner and Playwright on the module path; see README.md.
// A dialog's thin lines don't blink as it lands (chen on Discord, B004: every
// dashed model in a provider's editor went dark and came back as the window
// reached its size). It opened on a spring that went 1.5% past its size and
// crept back over the last 200ms, and a 1px dash drawn between two pixels
// loses more than half its light: 156 at rest, 67 to 102 for a dozen frames.
// The opening is stepped at 60 frames a second and the first dashed model's
// top edge read in each: near its place it is never slower than half a pixel
// a frame for more than two frames, and never goes past it. Opened from its
// row and from nothing, Chromium and WebKit; no backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { provPrefsProviders } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const providers = provPrefsProviders(["deepseek"], { deepseek: "DeepSeek" });
providers.providers[0].models = Array.from({ length: 6 }, (_, i) => ({ id: `deepseek-v4-${i}` }));
providers.providers[0].served = providers.providers[0].models.map((m) => m.id);
const settings = { lang: "en", theme: "dark", guideHidden: true };

async function serve(route) {
  const url = new URL(route.request().url()), json = (data) => route.fulfill({ json: data });
  if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"en",theme:"dark",web:true};` });
  if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
  if (url.pathname === "/api/settings") return json(settings);
  if (url.pathname === "/api/providers") return json(providers);
  if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
  if (url.pathname === "/api/plugins") return json({ plugins: [] });
  if (url.pathname.startsWith("/api/")) return json({});
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
}

for (const engine of process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"]) {
  for (const from of ["its row", "nothing"]) {
    test(`${engine}: a dialog opened from ${from} lands without holding its lines between pixels`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await browser.newPage({ viewport: { width: 1100, height: 760 }, reducedMotion: "no-preference" });
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve);
      // held from the moment it starts, then stepped by hand
      await page.addInitScript(() => {
        const animate = Element.prototype.animate;
        Element.prototype.animate = function () {
          const a = animate.apply(this, arguments);
          if (this.matches("#modal, #modal > .dialog")) a.pause();
          return a;
        };
      });
      if (from === "nothing") await page.goto("http://magpie.test/?view=providers&edit=deepseek");
      else {
        await page.goto("http://magpie.test/?view=providers");
        const row = page.locator('.row.provider[data-id="deepseek"]');
        await row.waitFor();
        await row.locator(".pv-handle").click();
      }
      await page.locator(".editor .mchip.auto").first().waitFor();
      await page.waitForTimeout(500);
      const ys = await page.evaluate(() => {
        const d = document.querySelector("#modal > .dialog"), c = d.querySelector(".mchip.auto");
        const all = d.getAnimations(), end = Math.max(...all.map((a) => a.effect.getTiming().duration)), ys = [];
        for (let at = 0; at < end; at += 1000 / 60) {
          for (const a of all) a.currentTime = Math.min(at, a.effect.getTiming().duration - .01);
          ys.push(c.getBoundingClientRect().y);
        }
        for (const a of all) a.finish();
        ys.push(c.getBoundingClientRect().y);
        return ys;
      });
      const rest = ys.at(-1), off = ys.map((y) => y - rest), side = Math.sign(off[0]);
      assert(Math.abs(off[0]) > 8, `it moves: ${off[0]}`);
      const past = Math.max(...off.map((o) => -o * side));
      const held = off.filter((o, i) => i && Math.abs(o) > .05 && Math.abs(o) < 6 && Math.abs(o - off[i - 1]) < .5).length;
      const said = off.map((o) => o.toFixed(1)).join(" ");
      if (process.env.LANDS_SAY) console.log(engine, from, "past", past.toFixed(2), "held", held, said);
      assert(past < .1, `it goes ${past.toFixed(1)}px past its place and back: ${said}`);
      assert(held <= 2, `its lines are held between pixels for ${held} frames: ${said}`);
      assert.deepEqual(errors, []);
    });
  }
}
