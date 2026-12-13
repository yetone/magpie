// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord: Open Design's and Command Code's logos under "Several
// accounts or keys" were faint in light mode and grey in dark, while
// Providers drew them in the text colour. The pools' `span:last-child`
// (the count) reached the logo's mask too. A mono logo is now its .ic's
// colour wherever it is drawn: every mask on the Routing groups page (a
// group's card, its editor, the pools) and on Providers takes its .ic's
// colour, and a pool's logo is the text colour. Both engines, light and
// dark, English and Chinese. MAGPIE_ASSETS selects older assets to see it
// fail; ARTIFACT_DIR keeps a picture of the pools.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const odSVG = path.join(__dirname, "fixtures/opendesign-favicon.svg");

// Open Design's favicon, one near-black tone (drawn as a mask once in), and
// Command Code's mono logo
const who = [["opendesign", "Open Design", "file:od.svg"], ["commandcode-plan", "Command Code", "commandcode"]];
const models = who.map(([id, name, ic]) => ({ id: id + "/m1", name: "m1", provider: id, providerName: name, icon: ic }));
const groups = {
  models,
  groups: [{ id: "g1", name: "Mono", routing: "order", ready: true, members: models.map((m) => m.id),
    memberInfo: models.map((m) => ({ id: m.id, provider: m.provider, name: m.providerName, model: m.name, ready: true })) }],
  pools: who.map(([id, name, ic], i) => ({ provider: id, icon: ic, name, kind: i ? "key" : "account", who: ["a", "b"] })),
};
const prov = ([id, name, ic]) => ({
  id, name, icon: ic, chat: "https://" + id + ".example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "m1", name: "", on: true }], agents: [], fallback: [], headers: {}, routing: "",
  key: { set: true, masked: "sk-…aaa" }, balanceToken: { takes: false, set: false }, proxy: "",
});

function serve(lang, theme) {
  return async (route) => {
    const url = new URL(route.request().url()), json = (x) => route.fulfill({ json: x });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:"${lang}",theme:"${theme}",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme } });
    if (url.pathname === "/api/icons/od.svg") return route.fulfill({ contentType: "image/svg+xml", body: await fs.readFile(odSVG) });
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

// every mask in sight that isn't its .ic's colour, and how many were seen
const offColour = (page, within) => page.evaluate((within) => {
  const off = [];
  let seen = 0;
  for (const m of document.querySelectorAll(within + " .ic > .mask")) {
    if (!m.getClientRects().length) continue;
    seen++;
    const ic = m.parentElement, want = getComputedStyle(ic).color, got = getComputedStyle(m).backgroundColor;
    if (got !== want) off.push(`${ic.dataset.icon} in ${ic.parentElement.className}: ${got}, its .ic ${want}`);
  }
  return { off, seen };
}, within);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const theme of ["light", "dark"]) {
    for (const lang of ["en", "zh"]) {
      test(`${engine} ${theme} ${lang}: a mono logo is its .ic's colour on Routing groups and Providers`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await browser.newPage({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce", colorScheme: theme });
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, theme));
        await page.goto("http://magpie.test/?view=groups");
        const pools = page.locator(".rt-pools .rt-pool");
        await pools.nth(1).waitFor();
        // Open Design's picture swapped for its mask once it is judged one tone
        await page.waitForFunction(() => document.querySelectorAll('.rt-pools .ic > .mask').length === 2);
        if (process.env.ARTIFACT_DIR) await page.locator(".rt-pools").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `mono-pools-${engine}-${theme}-${lang}.png`) });
        // the pools' logos are the text's colour, as Providers draws them
        const fg = await page.evaluate(() => getComputedStyle(document.body).color);
        for (const id of ["opendesign", "commandcode-plan"]) {
          const got = await page.locator(`.rt-pool[data-provider="${id}"] .ic > .mask`).evaluate((m) => getComputedStyle(m).backgroundColor);
          assert.equal(got, fg, `${id}'s pool logo isn't the text colour`);
        }
        let r = await offColour(page, "#view-groups");
        assert.deepEqual(r.off, [], "groups page");
        // a group's editor, its members' logos
        await page.locator('.rt-group[data-id="g1"]').locator("button", { hasText: await page.evaluate(() => t("Edit")) }).first().click();
        await page.locator(".rt-gedit").waitFor();
        r = await offColour(page, "#view-groups");
        assert.deepEqual(r.off, [], "a group's editor");
        assert.ok(r.seen >= 2, "no logo seen on the groups page");
        // Providers, as chen compared them with
        await page.evaluate(() => window.show("providers"));
        await page.locator('#providers .row.provider[data-id="opendesign"] .ic > .mask').waitFor();
        r = await offColour(page, "#view-providers");
        assert.deepEqual(r.off, [], "Providers");
        assert.ok(r.seen >= 2, "no logo seen on Providers");
        assert.deepEqual(errors, []);
      });
    }
  }
}
