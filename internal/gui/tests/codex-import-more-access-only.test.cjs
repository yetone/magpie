// Run with Node's test runner and Playwright on the module path; see README.md.
// Regression for #10219: clicking "Import more…" after a Codex batch import must
// preserve the "Access token only" preference on the next batch.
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
  test(`Codex Import more preserves Access token only across batches (${name})`, async () => {
    const browser = await launcher.launch(launchOpts(name));
    try {
      const page = await browser.newPage({ viewport: { width: 1100, height: 800 } });
      const posted = [];
      const settings = { lang: "en", theme: "light", tray: "panel", currency: "usd", window: true };
      const provs = {
        providers: [{
          id: "codex", name: "Codex", icon: "codex-color", agents: [],
          account: {
            agent: "codex", name: "ChatGPT", signedIn: true, multi: true, importable: true,
            logins: [{ user: "alice@example.com", plan: "Plus", active: true, on: true }],
          },
          models: [{ id: "gpt-5", name: "GPT-5" }],
        }],
        presets: [], excluded: [],
        gateway: { running: true, window: true, lan: false, url: "http://127.0.0.1:3999", calls: [] },
        plugins: [],
      };
      await page.route("**/*", async (route) => {
        const url = new URL(route.request().url());
        const p = url.pathname;
        if (p === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: 'window.bootPrefs = {lang:"en",theme:"light",web:false};' });
        if (p.startsWith("/api/icons/")) return route.fulfill({ contentType: "image/svg+xml", body: LOGO });
        if (p === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
        if (p === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings } });
        if (p === "/api/settings") return route.fulfill({ json: settings });
        if (p === "/api/providers") return route.fulfill({ json: provs });
        if (p === "/api/signin/import") {
          posted.push(JSON.parse(route.request().postData() || "{}"));
          return route.fulfill({ json: { providers: provs, results: [{ status: "added", user: `b${posted.length}@example.com`, file: "The pasted text" }] } });
        }
        if (p.startsWith("/api/")) return route.fulfill({ json: {} });
        if (url.hostname !== "magpie.test") return route.fulfill({ status: 404, body: "" });
        const file = path.join(assets, p === "/" ? "index.html" : p);
        try { return await route.fulfill({ body: await fs.readFile(file), contentType: MIME[path.extname(file)] }); } catch { return route.fulfill({ status: 404, body: "" }); }
      });

      await page.goto("http://magpie.test/");
      await page.locator('#nav button[data-view="providers"]').click();
      await page.locator("#providers .row").first().click();
      await page.locator("button", { hasText: "Import accounts" }).first().click();
      await page.locator(".signing.import input[type='checkbox']").first().check();
      await page.locator(".signing.import textarea").fill('{"tokens":{"access_token":"batch-1"}}');
      await page.locator(".signing.import button.primary").click();
      await page.locator(".signing.import button", { hasText: "Import more" }).click();

      const cb = page.locator(".signing.import input[type='checkbox']").first();
      assert.equal(await cb.isChecked(), true, "Access token only must remain checked after Import more…");
      await page.locator(".signing.import textarea").fill('{"tokens":{"access_token":"batch-2"}}');
      await page.locator(".signing.import button.primary").click();
      await page.waitForSelector(".signing.import button:has-text('Import more')");

      assert.equal(posted.length, 2);
      assert.equal(posted[0].accessOnly, true);
      assert.equal(posted[1].accessOnly, true, "second batch must still post accessOnly: true");
    } finally {
      await browser.close();
    }
  });
}
