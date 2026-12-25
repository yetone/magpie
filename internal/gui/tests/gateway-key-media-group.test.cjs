// Run with Node's test runner and Playwright on the module path; see README.md.
// A routing group of image models only can be picked for a gateway key
// (ati121 on GitHub, #10926; 7up6666 on X): searched for in the key's
// models menu, "illustration" shows the group under Every routing group,
// before its two members, whole in the menu; picking it sends
// group/illustration for that key, and nothing else.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");
const { clickUnset } = require("./fixtures/key-badge.cjs");

const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"];
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [980, 420];

// what /api/caller-keys/models answers for the reporter's setup: a chat
// model, two vendors' image models and the group of those two
const models = [
  { id: "group/illustration", name: "illustration", group: true },
  { id: "relay/m", name: "Model", provider: "relay", providerName: "Relay" },
  { id: "pix/gpt-image-2", name: "gpt-image-2", provider: "pix", providerName: "Pix" },
  { id: "flux/flux-2-pro", name: "flux-2-pro", provider: "flux", providerName: "Flux" },
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of langs) {
    for (const width of widths) {
      test(`${engine} ${lang} ${width}px: an image-only routing group picked for a key`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const events = [], errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", fixture(lang, "light", events, { lan: true }));
        await page.route("**/api/caller-keys/models", (route) => route.fulfill({ contentType: "application/json", body: JSON.stringify({ models, accounts: [], providers: [], groups: [] }) }));
        await page.goto("http://magpie.test/?view=gateway");
        const badge = page.locator('#gatewayKeys .acc[data-key="work"] .key-models');
        await badge.waitFor({ state: "attached" });
        await clickUnset(page.locator('#gatewayKeys .acc[data-key="work"]'), badge);
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        await menu.locator(".sc-q").fill("illustration");
        const group = menu.locator(".pm-item:visible", { hasText: "group/illustration" });
        await group.waitFor();
        assert.equal(await group.count(), 1);
        // whole inside the menu and the window, nothing over it
        const g = await group.boundingBox(), m = await menu.boundingBox();
        assert(g.x >= m.x - 0.5 && g.x + g.width <= m.x + m.width + 0.5 && g.x + g.width <= width, `the group's row ${JSON.stringify(g)} is outside the menu ${JSON.stringify(m)}`);
        const hit = await page.evaluate(({ x, y }) => !!document.elementFromPoint(x, y)?.closest(".pm-item")?.textContent.includes("group/illustration"), { x: g.x + g.width / 2, y: g.y + g.height / 2 });
        assert(hit, "something covers the group's row");
        // the menu's own order: the group before the models
        const shown = await menu.locator(".pm-item:visible").allTextContents();
        const at = shown.findIndex((s) => s.includes("group/illustration"));
        assert(at >= 0 && shown.slice(at + 1).every((s) => !s.includes("group/")), `order: ${JSON.stringify(shown)}`);

        await group.click();
        await page.keyboard.press("Escape");
        await menu.waitFor({ state: "detached" });
        await page.waitForFunction(() => document.querySelector('#gatewayKeys .acc[data-key="work"] .key-models')?.textContent.trim() === "group/illustration");
        assert.deepEqual(events.filter((e) => e.action === "models-key").map((e) => e.body), [{ key: "work", models: ["group/illustration"] }]);
        assert.deepEqual(errors, []);
      });
    }
  }
}
