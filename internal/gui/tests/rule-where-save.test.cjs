// Run with Node's test runner and Playwright on the module path; see README.md.
// Regression for #10217: failed routing-rule validation must not mutate r.where
// in place and detach visible condition inputs before subsequent edits are saved.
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

async function setup(page) {
  const saved = [];
  const models = [
    { id: "openai/gpt-5", name: "GPT-5", provider: "openai", providerName: "OpenAI", ready: true },
    { id: "anthropic/claude-sonnet-4", name: "Claude Sonnet 4", provider: "anthropic", providerName: "Anthropic", ready: true },
  ];
  const groupsData = {
    groups: [{ id: "g1", name: "Smart Work", strategy: "order", members: ["openai/gpt-5", "anthropic/claude-sonnet-4"], rules: [] }],
    pools: [],
    models,
  };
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
    if (p === "/api/groups") return route.fulfill({ json: groupsData });
    if (p === "/api/groups/save") {
      saved.push(JSON.parse(route.request().postData() || "{}"));
      return route.fulfill({ json: groupsData });
    }
    if (p.startsWith("/api/")) return route.fulfill({ json: {} });
    if (url.hostname !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, p === "/" ? "index.html" : p);
    try { return await route.fulfill({ body: await fs.readFile(file), contentType: MIME[path.extname(file)] }); } catch { return route.fulfill({ status: 404, body: "" }); }
  });
  return saved;
}

for (const [name, launcher] of Object.entries(engines)) {
  if (process.env.BROWSER && process.env.BROWSER !== name) continue;
  test(`routing rule where conditions survive failed Save validation (${name})`, async () => {
    const browser = await launcher.launch(launchOpts(name));
    try {
      const page = await browser.newPage({ viewport: { width: 1100, height: 800 } });
      const saved = await setup(page);
      await page.goto("http://magpie.test/");
      await page.locator('#nav button[data-view="groups"]').click();
      await page.locator('.rt-group[data-id="g1"]').click();
      await page.locator(".rt-gedit").getByRole("button", { name: "Add a rule" }).click();
      await page.locator(".rt-rule .rt-cx").first().click();
      await page.locator(".rt-rule .rt-addc").click();
      await page.locator(".proto-menu button", { hasText: "Message text" }).first().click();
      await page.locator(".rt-rule .rt-addc").click();
      await page.getByRole("menuitemradio", { name: "in folder", exact: true }).click();
      // Leave Message text empty and enter invalid relative folder -> Save fails validation.
      await page.locator(".rt-rule input").nth(1).fill("work");
      await page.locator('.rt-gedit button.primary', { hasText: "Save" }).click();
      assert.equal(saved.length, 0, "invalid folder must block Save");
      // Fix folder and populate the still-visible Message text input, then Save.
      await page.locator(".rt-rule input").nth(1).fill("~/work");
      await page.locator(".rt-rule input").nth(0).fill("run tests");
      await page.locator('.rt-gedit button.primary', { hasText: "Save" }).click();
      await page.waitForTimeout(150);
      assert.equal(saved.length, 1, "Save should succeed after fixing folder");
      const where = saved[0].rules?.[0]?.where || [];
      assert.ok(where.some((c) => c.field === "message" && c.value === "run tests"),
        `expected message condition "run tests" in saved where, got ${JSON.stringify(where)}`);
    } finally {
      await browser.close();
    }
  });
}
