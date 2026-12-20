// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord: a provider's name on Routing opened its editor on
// Providers, and nothing led back. Opened from Routing, the header has its
// Back to Routing, and the editor, which covers the header, leads there
// from its top-left too. With nothing typed it goes straight back; with
// changes it asks first, as leaving the page does (Cancel keeps them,
// Discard goes). A provider opened on Providers itself leads back to
// Providers (not Routing) and has no header Back.
// Both engines, every language, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const now = new Date();
const ago = (minutes) => new Date(now.getTime() - minutes * 60e3).toISOString();
const prov = (id, name) => ({
  id, name, icon: "generic", chat: "https://" + id + ".example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6-astra", name: "", on: true }], agents: [], fallback: [], headers: {}, routing: "",
  key: { set: true, masked: "sk-…aaa" }, balanceToken: { takes: false, set: false }, proxy: "",
});
const seat = { id: "relay", provider: "relay", name: "Relay", icon: "generic", kind: "provider", model: "gpt-6-astra", routing: "" };

function serve(lang) {
  const route = {
    id: 1, seq: 1, time: ago(1), agent: "codex", model: "gpt-6-astra", provider: "relay", done: true, status: 200, ms: 900, tokens: 1200,
    order: [seat], tries: [{ id: seat.id, model: "gpt-6-astra", start: ago(1), done: true, status: 200, ms: 900 }],
  };
  const providers = { providers: [prov("relay", "Relay")], presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 1 }, routes: [route] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/") && request.request().method() === "POST") return json(providers);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await request.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

const tr = (page, k, vars = {}) => page.evaluate(([k, vars]) => t(k, vars), [k, vars]);
const shown = (page, v) => page.waitForFunction((v) => !document.querySelector("#view-" + v).hidden && view === v, v);
const literal = (s) => new RegExp(s.replace(/[.?*+^$()[\]{}|\\]/g, "\\$&"));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: a provider opened from Routing leads back there`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await browser.newPage({ viewport: { width, height: 700 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        page.on("dialog", (d) => { errors.push("native dialog"); d.dismiss(); });
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=routing");
        const req = page.locator(".rt-req").first();
        await req.waitFor();
        if (await req.getAttribute("aria-pressed") !== "true") await req.click();
        const named = page.locator(".rt-what b.rt-open"), modal = page.locator("#modal"), ask = page.getByRole("alertdialog");
        const back = modal.locator(".editor .ehead .eback"), name = modal.locator(".editor input").first(); // the provider's Name
        const routing = await tr(page, "Routing"), say = await tr(page, "Back to {page}", { page: routing });

        // nothing typed: straight back, nothing asked
        await named.click();
        await shown(page, "providers");
        await back.waitFor();
        assert.equal((await back.textContent()).trim(), "‹ " + routing);
        assert.equal(await back.getAttribute("aria-label"), say);
        // the leading edge of the sheet's head, before the provider's name
        assert.ok(await back.evaluate((b) => b === b.parentElement.firstElementChild), "Back is not first in the head");
        assert.equal(await page.locator("#navBack").evaluate((b) => b.hidden), false, "the header has no Back");
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `provider-back-${engine}-${lang}-${width}.png`) });
        await back.click();
        await shown(page, "routing");
        await modal.waitFor({ state: "hidden" });
        assert.equal(await ask.count(), 0, "asked with nothing typed");
        assert.equal(await page.locator("#navBack").evaluate((b) => b.hidden), true, "the header's Back stayed on Routing");

        // typed: it asks; Cancel keeps the edit, Discard goes back
        await named.click();
        await shown(page, "providers");
        await name.fill("Relay edited");
        await back.click();
        await ask.waitFor();
        assert.match(await ask.textContent(), literal(await tr(page, "Discard unsaved changes? Your changes will be lost.")));
        await ask.getByRole("button", { name: await tr(page, "Cancel"), exact: true }).click();
        await ask.waitFor({ state: "detached" });
        assert.equal(await page.evaluate(() => view), "providers");
        assert.equal(await name.inputValue(), "Relay edited", "Cancel dropped the edit");
        await back.click();
        await ask.waitFor();
        await ask.locator("button").last().click();
        await shown(page, "routing");
        await modal.waitFor({ state: "hidden" });

        // opened on Providers itself: leads back to Providers, not Routing
        await page.evaluate(() => show("providers"));
        await shown(page, "providers");
        await page.locator('#providers .row.provider[data-id="relay"]').click();
        await name.waitFor();
        const providers = await tr(page, "Providers");
        assert.equal(await back.count(), 1, "Providers Back on a provider opened from Providers");
        assert.equal((await back.textContent()).trim(), "‹ " + providers);
        assert.equal(await back.getAttribute("aria-label"), await tr(page, "Back to {page}", { page: providers }));
        assert.equal(await page.locator("#navBack").evaluate((b) => b.hidden), true);
        await back.click();
        await shown(page, "providers");
        await modal.waitFor({ state: "hidden" });
        assert.deepEqual(errors, []);
      });
    }
  }
}
