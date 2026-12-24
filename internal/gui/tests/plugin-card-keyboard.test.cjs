// Run with Node's test runner and Playwright on the module path; see README.md.
// Regression for #10220: pressing Enter or Space on a Plugins Discover card's
// action button must activate that button instead of opening the detail modal.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, process.env.MAGPIE_ASSETS || "../assets");
const LOGO = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="#111"/></svg>';
const MIME = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml" };
const engines = { chromium, webkit };

function launchOpts(name) {
  return name === "chromium" && process.env.PW_CHANNEL ? { channel: process.env.PW_CHANNEL } : {};
}

for (const [name, launcher] of Object.entries(engines)) {
  if (process.env.BROWSER && process.env.BROWSER !== name) continue;
  test(`Plugins Discover card action buttons activate via Enter and Space (${name})`, async () => {
    const browser = await launcher.launch(launchOpts(name));
    try {
      const page = await browser.newPage({ viewport: { width: 1100, height: 800 } });
      const added = [];
      const RIVER = "@magpie-community/opencode-river-auth";
      const listings = [{
        package: RIVER, name: "River", providers: ["river"], community: true,
        github: { stars: 70, owner: "a" }, summary: { en: "River pay-as-you-go inference." },
      }];
      const settings = { lang: "en", theme: "light", tray: "panel", currency: "usd", window: true };
      let asked = 0;
      const answer = async (route) => {
        const url = new URL(route.request().url());
        const p = url.pathname;
        if (p === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: 'window.bootPrefs = {lang:"en",theme:"light",web:false};' });
        if (p.startsWith("/api/icons/")) return route.fulfill({ contentType: "image/svg+xml", body: LOGO });
        if (p === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
        if (p === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings } });
        if (p === "/api/settings") return route.fulfill({ json: settings });
        if (p === "/api/providers") return route.fulfill({ json: { providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999", calls: [] }, plugins: [] } });
        if (p === "/api/plugins") return route.fulfill({ json: { bun: true, bunVersion: "1.3.0", plugins: [] } });
        if (p === "/api/plugins/listings") return route.fulfill({ json: { listings } });
        if (p === "/api/plugins/market") return route.fulfill({ json: { listings, state: { bun: true, bunVersion: "1.3.0", plugins: [] } } });
        if (p === "/api/plugins/counts") return route.fulfill({ json: { plugins: {}, liked: [] } });
        // npm answers after the cards are drawn, as it does for a reader:
        // till then the button only waits, and takes no focus and no press
        if (p === "/api/plugins/npm") await new Promise((r) => setTimeout(r, 400));
        if (p === "/api/plugins/npm") return route.fulfill({ json: { npm: {} } });
        if (p === "/api/plugins/page") return route.fulfill({ json: { readme: "# River" } });
        if (p === "/api/plugins/add") {
          added.push(JSON.parse(route.request().postData() || "{}"));
          return route.fulfill({ json: { bun: true, bunVersion: "1.3.0", plugins: [] } });
        }
        if (p.startsWith("/api/")) return route.fulfill({ json: {} });
        if (url.hostname !== "magpie.test") return route.fulfill({ status: 404, body: "" });
        const file = path.join(assets, p === "/" ? "index.html" : p);
        try { return await route.fulfill({ body: await fs.readFile(file), contentType: MIME[path.extname(file)] }); } catch { return route.fulfill({ status: 404, body: "" }); }
      };
      await page.route("**/*", async (route) => { asked++; try { await answer(route); } finally { asked--; } });

      // until waits for what it is given to be true
      const until = async (what, is) => {
        for (const end = Date.now() + 20000; !await is(); ) {
          assert.ok(Date.now() < end, what);
          await page.evaluate(() => new Promise((r) => requestAnimationFrame(r)));
        }
      };
      // An answer draws the cards again and the focus goes with the old
      // ones, so a press waits for Install to be there with nothing more
      // asked for, three looks a frame apart.
      const install = page.locator(".pm-card button.pm-act.get:enabled").first();
      const press = async (key, on) => {
        let quiet = 0;
        await until("Install must be there to press", async () => (quiet = asked === 0 && await install.count() ? quiet + 1 : 0) > 2);
        await on.focus();
        await page.keyboard.press(key);
      };

      await page.goto("http://magpie.test/");
      await page.locator('#nav button[data-view="plugins"]').click();

      // Enter on Install button activates Install and does not open detail modal.
      await press("Enter", install);
      await until("Enter on Install button must call /api/plugins/add", () => added.length === 1);
      assert.equal(await page.evaluate(() => document.querySelector("#modal").hidden), true, "Enter on Install button must not open detail modal");

      // Space on Install button activates Install and does not open detail modal.
      await press("Space", install);
      await until("Space on Install button must call /api/plugins/add", () => added.length === 2);
      assert.equal(await page.evaluate(() => document.querySelector("#modal").hidden), true, "Space on Install button must not open detail modal");

      // Enter on the card itself still opens the detail modal.
      await press("Enter", page.locator(".pm-card").first());
      await page.waitForSelector("#modal:not([hidden])");
    } finally {
      await browser.close();
    }
  });
}
