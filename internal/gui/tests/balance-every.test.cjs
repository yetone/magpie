// Run with Node's test runner and Playwright on the module path; see README.md.
// A custom provider's balance is read at most every so many minutes when
// the user picks it under Advanced (provider.BalanceEvery, cxzlw on
// Discord: a relay that limits its balance query): a provider saved with
// 30 opens on 30, Save carries the pick, magpie's own pace saves 0, a
// value set by hand is shown, and the row is named in every language and
// fits at a narrow width.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const { I18N } = strings();
const tr = (lang, s) => (lang === "en" ? s : I18N[lang]?.[s]);
const assets = path.resolve(__dirname, "../assets");
const relay = {
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "model-a", name: "Model A", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, keyList: [],
  balanceURL: "https://relay.example.com/api/check-balance", balancePath: "$usd_balance",
};

function server(posted, lang, provider) {
  const all = { providers: [provider], presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(all);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/provider/")) {
      const body = route.request().postDataJSON();
      posted.push({ action: url.pathname.slice("/api/provider/".length), body });
      if (url.pathname === "/api/provider/balance") return json({ ok: true, amount: "$0.94" });
      return json(all);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the balance is read at the interval picked under Advanced", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const width of [1100, 420]) {
      for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
        for (const [saved, to, want] of [[0, "30", 30], [30, "", 0], [45, "5", 5]]) {
          await t.test(`${width}px ${lang} saved ${saved}`, async () => {
            const context = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
            const page = await context.newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [], posted = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", server(posted, lang, saved ? { ...relay, balanceEvery: saved } : relay));
            await page.goto("http://magpie.test/?view=providers");
            await page.locator(".row.provider", { hasText: "Relay" }).click();
            assert(await page.locator(".editor details.advanced").evaluate((d) => d.open), "Advanced is open");

            const label = tr(lang, "Read balance every");
            const hint = tr(lang, "After the site answers a 429, at least every 10 min for a day. Asking a card again reads it at once.");
            assert(label && hint, `${lang} has both new strings`);
            const segs = page.locator(".editor .balance-every");
            await segs.waitFor();
            assert.equal(await page.locator(".editor label", { hasText: label }).count(), 1, "the row is named");
            const min = (n) => tr(lang, "{n} min").replace("{n}", n);
            const pressed = async () => segs.locator(".opt[aria-pressed=true]").textContent();
            assert.equal(await pressed(), min(saved || 1), "it opens on the saved interval, a value set by hand included");
            const fits = await segs.evaluate((s) => {
              const r = s.getBoundingClientRect(), f = s.closest(".fld").getBoundingClientRect();
              return r.right <= f.right + 1 && document.documentElement.scrollWidth <= innerWidth;
            });
            assert(fits, "the choices fit");

            await segs.getByRole("button", { name: min(to || 1), exact: true }).click();
            assert.equal(await pressed(), min(to || 1));
            assert.equal(posted.length, 0, "picking changes only the draft");
            const response = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/provider/save");
            await page.locator(".editor .bar").getByRole("button", { name: tr(lang, "Save"), exact: true }).click();
            await response;
            assert.equal(posted.find((p) => p.action === "save").body.balanceEvery, want, "Save carries the interval");
            assert.deepEqual(errors, []);
            await context.close();
          });
        }
      }
    }
  });
}
