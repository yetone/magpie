// Run with Node's test runner and Playwright on the module path; see README.md.
// Regression for #10218: toggling another routing group must not close an open
// group editor or wipe unsaved draft edits (including uncommitted pattern text).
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
  test(`toggling another routing group preserves open editor draft and pending pattern (${name})`, async () => {
    const browser = await launcher.launch(launchOpts(name));
    try {
      const page = await browser.newPage({ viewport: { width: 1100, height: 1200 } });
      const models = [{ id: "openai/gpt-5", name: "GPT-5", provider: "openai", providerName: "OpenAI", ready: true }];
      const gList = [
        { id: "g2", name: "Group Beta", strategy: "order", members: ["openai/gpt-5"], rules: [] },
        { id: "g1", name: "Group Alpha", strategy: "order", members: ["openai/gpt-5"], rules: [] },
      ];
      const saved = [];
      const settings = { lang: "en", theme: "light", tray: "panel", currency: "usd", window: true };
      await page.route("**/*", async (route) => {
        const url = new URL(route.request().url());
        const p = url.pathname;
        if (p === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: 'window.bootPrefs = {lang:"en",theme:"light",web:false};' });
        if (p.startsWith("/api/icons/")) return route.fulfill({ contentType: "image/svg+xml", body: LOGO });
        if (p === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
        if (p === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings } });
        if (p === "/api/settings") return route.fulfill({ json: settings });
        if (p === "/api/providers") return route.fulfill({ json: { providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999", calls: [] }, plugins: [] } });
        if (p === "/api/groups") return route.fulfill({ json: { groups: gList, pools: [], models } });
        if (p === "/api/groups/switch") {
          const body = JSON.parse(route.request().postData() || "{}");
          for (const g of gList) if (g.id === body.id) g.disabled = !body.on;
          return route.fulfill({ json: { groups: gList, pools: [], models } });
        }
        if (p === "/api/groups/save") {
          saved.push(JSON.parse(route.request().postData() || "{}"));
          return route.fulfill({ json: { groups: gList, pools: [], models } });
        }
        if (p.startsWith("/api/")) return route.fulfill({ json: {} });
        if (url.hostname !== "magpie.test") return route.fulfill({ status: 404, body: "" });
        const file = path.join(assets, p === "/" ? "index.html" : p);
        try { return await route.fulfill({ body: await fs.readFile(file), contentType: MIME[path.extname(file)] }); } catch { return route.fulfill({ status: 404, body: "" }); }
      });

      await page.goto("http://magpie.test/");
      await page.locator('#nav button[data-view="groups"]').click();
      await page.locator('.rt-group[data-id="g1"]').click();
      await page.locator(".rt-gedit input").first().fill("Group Alpha Draft");
      // Also type an uncommitted pattern under Advanced before toggling Group Beta.
      await page.locator(".rt-gedit details summary").first().click();
      const patIn = page.locator(".rt-gedit .rt-patadd input");
      await patIn.fill("openai/*");
      await page.locator('.rt-group[data-id="g2"] [role="switch"]').click();
      await page.waitForTimeout(150);

      assert.equal(await page.locator(".rt-gedit").count(), 1, "open group editor must remain open");
      assert.equal(await page.locator(".rt-gedit input").first().inputValue(), "Group Alpha Draft");
      const det = page.locator(".rt-gedit details").first();
      if (!(await det.evaluate((d) => d.open))) await det.locator("summary").click();
      assert.equal(await page.locator(".rt-gedit .rt-patadd input").inputValue(), "openai/*",
        "uncommitted pattern text must survive redraw");
      await page.locator(".rt-gedit .rt-patadd button").click();
      await page.locator(".rt-gedit button.primary", { hasText: "Save" }).click();
      await page.waitForTimeout(150);
      assert.equal(saved.length, 1);
      assert.equal(saved[0].name, "Group Alpha Draft");
      assert.deepEqual(saved[0].match, ["openai/*"]);
    } finally {
      await browser.close();
    }
  });
}
