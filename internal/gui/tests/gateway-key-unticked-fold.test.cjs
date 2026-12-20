// Run with Node's test runner and Playwright on the module path; see README.md.
// A key's models menu folds away the models unticked in their provider's
// editor (ati121 on GitHub, #10932; 7up6666 on X: two vendors' 15 image
// models in the list while 2 were ticked). Each provider with such models
// ends in one Show all row with their count, which shows them in place; a
// search finds them with the menu folded, and a model the key has already
// stays in sight. A limit's Models menu folds them the same way.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

const src = fs.readFileSync(path.resolve(__dirname, "../assets/i18n.js"), "utf8");
const I18N = new Function(src.slice(0, src.indexOf("\n};") + 3) + "; return I18N;")();
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"];
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [980, 420];

// what /api/caller-keys/models answers: Pix with a chat model, a ticked
// image model and two unticked ones (one the key has), Flux with two
// unticked image models only
const models = [
  { id: "relay/m", name: "Model", provider: "relay", providerName: "Relay" },
  { id: "pix/gpt-5.5", name: "gpt-5.5", provider: "pix", providerName: "Pix" },
  { id: "pix/gpt-image-2", name: "gpt-image-2", provider: "pix", providerName: "Pix" },
  { id: "pix/gpt-image-1", name: "gpt-image-1", provider: "pix", providerName: "Pix", unticked: true },
  { id: "pix/dall-e-3", name: "dall-e-3", provider: "pix", providerName: "Pix", unticked: true },
  { id: "flux/flux-2-pro", name: "flux-2-pro", provider: "flux", providerName: "Flux", unticked: true },
  { id: "flux/flux-1", name: "flux-1", provider: "flux", providerName: "Flux", unticked: true },
];
const day = 864e5;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of langs) {
    for (const width of widths) {
      test(`${engine} ${lang} ${width}px: unticked models fold away in a key's models menu`, async (t) => {
        const tr = (k, vars = {}) => {
          const s = lang === "en" ? k : I18N[lang][k];
          assert.equal(typeof s, "string", `${lang} has ${k}`);
          return s.replace(/\{(\w+)\}/g, (_, v) => String(vars[v]));
        };
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const events = [], errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const keys = [
          { id: "laptop", name: "Laptop", masked: "sk-magpie-key-…111111",
            limit: { period: "month", cost: 20, models: ["pix/dall-e-3"] },
            used: { period: "month", start: new Date(Date.now() - 3 * day).toISOString(), reset: new Date(Date.now() + 20 * day).toISOString(), calls: 1,
              tokens: 10, cost: 1, costLimit: 20, tokensLeft: 0, costLeft: 19, spent: false, models: ["pix/dall-e-3"] } },
          { id: "work", name: "Work", masked: "sk-magpie-key-…333333", models: ["relay/m", "pix/dall-e-3"] },
        ];
        await page.route("**/*", fixture(lang, "light", events, { lan: true, keys }));
        await page.route("**/api/caller-keys/models", (route) => route.fulfill({ contentType: "application/json", body: JSON.stringify({ models, accounts: [], providers: [], groups: [] }) }));
        await page.goto("http://magpie.test/?view=gateway");
        const badge = page.locator('#gatewayKeys .acc[data-key="work"] .key-models');
        await badge.waitFor();
        await badge.click();
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        const shown = async () => (await menu.locator(".pm-item:not([hidden])").evaluateAll((bs) => bs.map((b) => b.querySelector(".pm-name").textContent.trim() + " | " + b.querySelector(".pm-note").textContent.trim())));
        const names = async () => (await shown()).map((s) => s.split(" | ")[0]);
        const every = (p) => tr("Every {provider} model", { provider: p });
        const fold1 = tr("Show all") + " | " + tr("{n} model", { n: 1 }), fold2 = tr("Show all") + " | " + tr("{n} models", { n: 2 });

        // folded: Pix's ticked models and the one the key has, then Pix's
        // Show all; Flux's whole provider and its Show all
        let list = await shown();
        const after = (what) => list.slice(list.findIndex((s) => s.startsWith(what)));
        assert.deepEqual((await names()).filter((n) => /gpt|dall|flux|Show|Pix|Flux/.test(n) || n === tr("Show all")),
          [every("Pix"), "gpt-5.5", "gpt-image-2", "dall-e-3", tr("Show all"), every("Flux"), tr("Show all")], JSON.stringify(list));
        assert.equal(after(every("Pix"))[4], fold1, JSON.stringify(list));
        assert.equal(after(every("Flux"))[1], fold2, JSON.stringify(list));
        assert.equal(await menu.locator(".pm-item:not([hidden])", { hasText: "dall-e-3" }).getAttribute("aria-checked"), "true");

        // the Show all row is whole in the menu and the window, nothing over it
        const pixFold = menu.locator(".pm-item:not([hidden])", { hasText: tr("{n} model", { n: 1 }) }).filter({ hasText: tr("Show all") });
        assert.equal(await pixFold.count(), 1);
        await pixFold.scrollIntoViewIfNeeded();
        const r = await pixFold.boundingBox(), m = await menu.boundingBox();
        assert(r.x >= m.x - 0.5 && r.x + r.width <= m.x + m.width + 0.5 && r.x + r.width <= width, `Show all ${JSON.stringify(r)} is outside the menu ${JSON.stringify(m)}`);
        const hit = await page.evaluate(({ x, y }) => document.elementFromPoint(x, y)?.closest(".pm-item")?.getAttribute("aria-expanded"), { x: r.x + r.width / 2, y: r.y + r.height / 2 });
        assert.equal(hit, "false", "something covers Show all");
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth), false, "the page scrolls sideways");

        // a search finds a folded model, and no Show all row is in its way
        const q = menu.locator(".sc-q");
        await q.fill("flux-2");
        assert.deepEqual(await names(), ["flux-2-pro"]);
        await q.fill("image");
        assert.deepEqual(await names(), ["gpt-image-2", "gpt-image-1"]);
        await q.fill("");
        assert.deepEqual(await shown(), list, "cleared, the menu folds again");

        // Show all under Pix shows its unticked model in place, the focus
        // on it; Flux's stay folded
        await pixFold.click();
        list = await shown();
        assert.deepEqual(after(every("Pix")).slice(0, 6).map((s) => s.split(" | ")[0]), [every("Pix"), "gpt-5.5", "gpt-image-2", "gpt-image-1", "dall-e-3", every("Flux")], JSON.stringify(list));
        assert.equal(after(every("Flux"))[1], fold2);
        assert.equal(await page.evaluate(() => document.activeElement?.textContent.includes("gpt-image-1")), true);
        const gi1 = menu.locator(".pm-item:not([hidden])", { hasText: "pix/gpt-image-1" });
        await gi1.click();
        await page.keyboard.press("Escape");
        await menu.waitFor({ state: "detached" });
        for (let i = 0; i < 100 && !events.some((e) => e.action === "models-key"); i++) await page.waitForTimeout(50);
        assert.deepEqual(events.filter((e) => e.action === "models-key").map((e) => ({ ...e.body, models: [...e.body.models].sort() })),
          [{ key: "work", models: ["pix/dall-e-3", "pix/gpt-image-1", "relay/m"] }]);

        // a limit's Models menu folds them the same way, the model it
        // counts in sight
        const lim = page.locator('#gatewayKeys .acc[data-key="laptop"] .amodels.limit');
        await lim.click();
        const ed = page.locator('#gatewayKeys .acc[data-key="laptop"] .key-limit-ed');
        await ed.waitFor();
        await ed.getByRole("button", { name: tr("Models this limit counts"), exact: true }).click();
        await menu.waitFor();
        assert.deepEqual((await names()).filter((n) => /gpt|dall|flux/.test(n) || n === tr("Show all")), ["gpt-5.5", "gpt-image-2", "dall-e-3", tr("Show all"), tr("Show all")]);
        await menu.locator(".sc-q").fill("flux-1");
        assert.deepEqual(await names(), ["flux-1"]);
        assert.deepEqual(errors, []);
      });
    }
  }
}
