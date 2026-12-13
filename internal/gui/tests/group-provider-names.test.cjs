// Run with Node's test runner and Playwright on the module path; see README.md.
// connor_yang on Discord: a provider's name on Routing opens the provider,
// and the same name in a routing group's card didn't. On a group's card a
// member's provider is now an .rt-open name: a click (or Enter) opens its
// editor on Providers, with the way back to Routing groups, and never the
// group's own editor; a click on the rest of the card still opens the
// group. Both engines, every language, wide and narrow. MAGPIE_ASSETS
// selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const who = [["relay", "Relay"], ["moon", "Moon Cloud"]];
const models = who.map(([id, name]) => ({ id: id + "/gpt-6-astra", name: "gpt-6-astra", provider: id, providerName: name, icon: "generic" }));
const groups = {
  models,
  groups: [{ id: "g1", name: "Astra", routing: "order", ready: true, members: models.map((m) => m.id),
    memberInfo: models.map((m) => ({ id: m.id, provider: m.provider, name: m.providerName, model: m.name, ready: true })) }],
  pools: [],
};
const prov = ([id, name]) => ({
  id, name, icon: "generic", chat: "https://" + id + ".example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6-astra", name: "", on: true }], agents: [], fallback: [], headers: {}, routing: "",
  key: { set: true, masked: "sk-…aaa" }, balanceToken: { takes: false, set: false }, proxy: "",
});

function serve(lang) {
  return async (route) => {
    const url = new URL(route.request().url()), json = (x) => route.fulfill({ json: x });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/groups") return json(groups);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.has("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: {}, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/providers") return json({ providers: who.map(prov), presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

const shown = (page, v) => page.waitForFunction((v) => !document.querySelector("#view-" + v).hidden && view === v, v);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: a provider named on a group's card opens the provider`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await browser.newPage({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=groups");
        const card = page.locator('.rt-group[data-id="g1"]');
        await card.waitFor();
        const names = card.locator(".mem .pv");
        assert.equal(await names.count(), 2);
        const moon = names.nth(1);
        assert.equal((await moon.textContent()).trim(), "Moon Cloud");
        assert.equal(await moon.evaluate((e) => e.matches(".rt-open[data-to]") && e.tabIndex === 0 && e.getAttribute("role") === "button"), true, "the provider's name isn't a way to it");
        assert.equal(await moon.getAttribute("title"), await page.evaluate(() => t("Open {name} in Providers", { name: "Moon Cloud" })));
        const back = page.locator("#modal .editor .ehead .eback");
        const groupsName = await page.evaluate(() => t(pageName("groups")));

        // a click: the provider's editor, not the group's, and back again
        await moon.click();
        await shown(page, "providers");
        await page.waitForFunction(() => editing === "moon" && document.querySelector("#modal:not(.out) .editor"));
        assert.equal(await page.locator(".rt-gedit").count(), 0, "the group's editor opened too");
        assert.equal((await back.textContent()).trim(), "‹ " + groupsName);
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-provider-${engine}-${lang}-${width}.png`) });
        await back.click();
        await shown(page, "groups");
        await page.locator("#modal").waitFor({ state: "hidden" });

        // Enter on it does the same
        await names.first().focus();
        await page.keyboard.press("Enter");
        await shown(page, "providers");
        await page.waitForFunction(() => editing === "relay");
        await back.click();
        await shown(page, "groups");

        // the rest of the card still opens the group
        await card.locator(".mem .mn").first().click();
        await page.locator(".rt-gedit").waitFor();
        assert.equal(await page.evaluate(() => view), "groups");
        assert.deepEqual(errors, []);
      });
    }
  }
}
