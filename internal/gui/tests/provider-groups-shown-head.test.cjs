// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (F003): with every provider that is turned off in a
// group of the user's, the Turned off header is hidden until one of them
// is dragged, and as it was shown it flew down from the page's top to its
// place. Shown by a drag, a header is at its place from the first frame:
// Turned off for a provider that is off, Ungrouped for one that is on, as
// each place is opened. What was on the page before still slides. In all
// five languages at 1100px and 420px on Chromium and WebKit; MAGPIE_ASSETS
// selects older assets to see it fail, BROWSER, LANGS and WIDTHS narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const ASSETS = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const prov = (id, name, extra = {}) => ({
  id, name, icon: "generic", host: id + ".example.com", chat: "https://" + id + ".example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: id + "-chat", name: name + " Chat", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…" + id }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", ...extra,
});
const serve = (lang) => {
  const list = {
    providers: [prov("relay-a", "Relay A"), prov("relay-b", "Relay B"), prov("openai", "OpenAI"), prov("old-off", "Old Off", { off: true })],
    presets: [], excluded: [], gateway: { running: true, window: true },
    providerGroups: [{ id: "g-relays", name: "Relays", members: ["relay-a", "relay-b", "old-off"] }, { id: "g-official", name: "Official", members: ["openai"] }],
    providerUngroupedAt: null,
  };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (/^\/api\/providers(\/(groups|arrange))?$/.test(url.pathname)) return json(list);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(ASSETS, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
};

const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];
for (const [name, engine] of Object.entries({ chromium, webkit })) {
  if (process.env.BROWSER && process.env.BROWSER !== name) continue;
  test(name + ": a header a drag shows is at its place from the first frame", { timeout: 600000 }, async (t) => {
    const browser = await engine.launch();
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of WIDTHS) for (const [id, head] of [["old-off", "#offHead"], ["relay-a", "#pvGroups > .pv-gnone"]]) {
      await t.test(`${lang} ${width}px ${id}`, async () => {
        const errors = [];
        const ctx = await browser.newContext({ viewport: { width, height: 640 }, reducedMotion: "no-preference" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator("#pvGroups > .pv-ghead").nth(1).waitFor();
        await page.evaluate(() => document.fonts.ready);
        const shown = (sel) => page.evaluate((sel) => !!document.querySelector(sel)?.getClientRects().length, sel);
        assert.equal(await shown(head), false, head + " has nobody under it, so it isn't drawn");
        const row = page.locator(`.pv-glist > .row[data-id="${id}"]`);
        await row.scrollIntoViewIfNeeded();
        await row.hover();
        const grip = await row.locator(".pv-handle").boundingBox();
        // how far from its place the header is drawn, as it is shown and
        // in each frame after
        await page.evaluate((sel) => {
          window.off = [];
          const look = () => {
            const e = document.querySelector(sel);
            if (e?.getClientRects().length) window.off.push(Math.round(new DOMMatrix(getComputedStyle(e).transform).m42));
          };
          new MutationObserver(look).observe(document.querySelector("#view-providers"), { subtree: true, childList: true, attributes: true });
          (function frame() { look(); requestAnimationFrame(frame); })();
        }, head);
        const from = { x: grip.x + grip.width / 2, y: grip.y + grip.height / 2 };
        await page.mouse.move(from.x, from.y);
        await page.mouse.down();
        await page.mouse.move(from.x, from.y + 6, { steps: 3 });
        await page.locator(".row.provider.dragging").waitFor();
        await page.waitForFunction(() => window.off.length >= 12);
        const off = await page.evaluate(() => window.off);
        assert.equal(await shown(head), true);
        assert.deepEqual(off.filter((d) => d), [], head + " flies in from " + Math.min(...off) + "px");
        await page.mouse.up();
        await page.locator(".row.provider.dragging").waitFor({ state: "detached" });
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
