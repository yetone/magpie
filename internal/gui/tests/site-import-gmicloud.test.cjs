// GMI Cloud (#8118) is selectable in the site's import builder, and the
// link opens the landing page under its proper name and icon, with the
// same preset, key and models handed to magpie. No app protocol is opened.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const publicDir = path.resolve(__dirname, "../../../site/public");

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the GMI Cloud builder link reaches its import preview`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "ja"]) for (const width of [1100, 420]) {
      await t.test(`${lang} at ${width}`, async (t) => {
        const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        t.after(() => context.close());
        const errors = [], requests = [];
        context.on("page", (page) => page.on("pageerror", (e) => errors.push(e.message)));
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        // The landing page normally hands off after 350 ms. Suppress only
        // that external-app side effect while retaining its real preview.
        await context.addInitScript(() => {
          const later = window.setTimeout;
          window.setTimeout = (fn, ms, ...args) => ms === 350 ? 0 : later(fn, ms, ...args);
        });
        await context.route("**/*", async (route) => {
          const url = new URL(route.request().url());
          requests.push(url.origin);
          if (url.origin !== "https://usemagpie.test") return route.fulfill({ status: 404, body: "" });
          const file = path.join(publicDir, path.extname(url.pathname) ? url.pathname : url.pathname + ".html");
          const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png", ".webp": "image/webp" }[path.extname(file)];
          try { return await route.fulfill({ body: await fs.readFile(file), contentType }); }
          catch { return route.fulfill({ status: 404, body: "" }); }
        });
        await page.goto(`https://usemagpie.test/docs/${lang === "en" ? "" : lang + "/"}import`);
        await page.locator('.seg button[data-mode="preset"]').click();
        const preset = page.locator('#b [name="preset"]');
        assert.equal(await preset.locator('option[value="gmicloud"]').count(), 1, "GMI Cloud must be selectable in the link builder");
        await preset.selectOption("gmicloud");
        await page.locator('#b [name="key"]').fill("gmi-fixture-key");
        await page.locator('#b [name="models"]').fill("deepseek-ai/DeepSeek-V3, moonshotai/Kimi-K2");
        const expected = "preset=gmicloud&key=gmi-fixture-key&models=deepseek-ai/DeepSeek-V3,moonshotai/Kimi-K2";
        assert.equal(await page.locator("#o-app").textContent(), "magpie://import?" + expected);
        assert.equal(await page.locator("#o-web").textContent(), "https://usemagpie.ai/import#" + expected);
        const opening = page.waitForEvent("popup");
        await page.locator("#o-try").click();
        const landing = await opening;
        landing.setDefaultTimeout(5000);
        landing.setDefaultNavigationTimeout(60000);
        await landing.locator("#tile img").waitFor();
        assert.equal(await landing.locator("#title").textContent(), "Add GMI Cloud to magpie");
        assert.equal(await landing.locator("#tile img").getAttribute("src"), "/icons/gmicloud.svg");
        await landing.waitForFunction(() => document.querySelector("#tile img").complete);
        assert.equal(await landing.locator("#tile img").evaluate((img) => img.naturalWidth > 0), true, "the GMI icon loads");
        assert.equal(await landing.locator("#open").getAttribute("href"), "magpie://import?" + expected);
        assert.equal((await landing.locator("#facts").textContent()).includes("gmi-fixture-key"), false, "the key is not displayed");
        assert.equal(await landing.locator("#facts dd").nth(1).textContent(), "Included");
        assert.deepEqual(errors, []);
        assert.ok(requests.every((origin) => origin === "https://usemagpie.test"), "all resources stay in the local fixture");
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await landing.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-gmicloud-import.png`) });
          await fs.writeFile(path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-gmicloud-import.txt`), await landing.locator("#open").getAttribute("href"));
        }
      });
    }
  });
}
