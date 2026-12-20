// #10919: Settings › Privacy & Security's Masked words (and Never mask) list
// folds and expands with a count summary: long lists (>8 words) start folded
// so the rest of the page stays reachable, while short lists start open and
// can be folded on demand; the user's choice holds across redraws.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

function serve(lang, box) {
  return async (r) => {
    const req = r.request(), url = new URL(req.url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: box.settings });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") box.settings = JSON.parse(req.postData());
      return json(box.settings);
    }
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 400]) {
      test(`${engine} ${lang} ${width}px: long masked words list starts folded with count and toggles across redraws`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 1400 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const tenWords = Array.from({ length: 10 }, (_, i) => `codename-${i + 1}`);
        const box = { settings: { lang, theme: "light", redact: true, redactPersonal: false, redactWords: tenWords } };
        await page.route("**/*", serve(lang, box));
        await watchSettingsReads(page);
        await page.goto("http://magpie.test/?view=settings&tab=privacy");

        const row = page.locator('#redactList .row:has(> .word-list[data-list="words"])');
        const fold = row.locator(".word-fold");
        await fold.waitFor();
        await settingsDrawn(page);

        // Long list (10 words) starts collapsed with summary count visible, list + edit tools hidden
        assert.equal(await fold.getAttribute("aria-expanded"), "false");
        assert.equal(await row.locator('.word-list[data-list="words"]').isVisible(), false);
        assert.equal(await row.locator(".word-count").isVisible(), true);
        assert((await row.locator(".word-count").textContent()).includes("10"));
        assert.equal(await row.locator(".redact-eye").isVisible(), false);
        assert.equal(await row.locator(".word-import-open").isVisible(), false);

        // Expanding reveals the list and all tools (Import…, Export, Show)
        await fold.click();
        assert.equal(await fold.getAttribute("aria-expanded"), "true");
        assert.equal(await row.locator('.word-list[data-list="words"]').isVisible(), true);
        assert.equal(await row.locator('.word-list[data-list="words"] input[data-word]').count(), 10);
        assert.equal(await row.locator(".redact-eye").isVisible(), true);
        assert.equal(await row.locator(".word-import-open").isVisible(), true);

        // Expanded choice survives a Settings redraw (toggling Whole words only)
        await page.locator("#redactWordsWholeRow .segs .opt").nth(1).click();
        await settingsDrawn(page);
        assert.equal(await row.locator(".word-fold").getAttribute("aria-expanded"), "true");
        assert.equal(await row.locator('.word-list[data-list="words"]').isVisible(), true);

        // Collapsing folds it back cleanly with zero horizontal overflow
        await row.locator(".word-fold").click();
        assert.equal(await row.locator(".word-fold").getAttribute("aria-expanded"), "false");
        assert.equal(await row.locator('.word-list[data-list="words"]').isVisible(), false);
        const wide = await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);
        assert.equal(wide, false, "no horizontal overflow");
        assert.deepEqual(errors, []);
      });
    }
  }
}
