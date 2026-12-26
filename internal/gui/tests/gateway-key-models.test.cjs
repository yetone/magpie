// The models a gateway key may use (#882): picked in the app's own menu
// on the key's row, sent when the menu closes, "All models" taking the
// restriction off.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: a gateway key is held to the models picked for it`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 1000, height: 420 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(6000);
      page.setDefaultNavigationTimeout(60000);
      const events = [], errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", fixture(lang, "light", events, { lan: true, emptyProvider: true, limits: { server: { models: ["openai/*", "relay/m"] } } }));
      const zh = lang === "zh";
      const w = zh
        ? { label: "此密钥可用的模型", all: "全部模型", two: "2 个模型", relay: "Relay 的全部模型", only: /仅限这些模型/ }
        : { label: "Models this key may use", all: "All models", two: "2 models", relay: "Every Relay model", only: /Only these models/ };
      await page.goto("http://magpie.test/?view=gateway");
      await page.locator("#gatewayKeys .acc[data-key]").last().waitFor();
      const row = (id) => page.locator(`#gatewayKeys .acc[data-key="${id}"]`);
      const badge = (id) => row(id).getByRole("button", { name: w.label, exact: true });
      // a held key says how many it may use, always; a free one "All models"
      assert.equal((await badge("server").textContent()).trim(), w.two);
      assert.match(await badge("server").getAttribute("title"), w.only);
      assert.equal(await badge("server").evaluate((b) => b.classList.contains("set")), true);
      assert.equal((await badge("work").textContent()).trim(), w.all);
      // nothing drawn with a coloured left border
      const lefts = await page.locator("#gatewayKeys .key-models").evaluateAll((els) => els.map((e) => getComputedStyle(e).borderLeftStyle));
      assert(lefts.every((s) => s === "none"), "a badge has a left border");
      const view = page.locator("#view-gateway");
      const scrolled = async () => [await view.evaluate((v) => v.scrollTop), await page.evaluate(() => window.scrollY)];
      await page.mouse.move(500, 300);
      await page.mouse.wheel(0, 120);
      await page.waitForTimeout(100);
      const at = await scrolled();
      // the app's menu, not a native select
      await row("work").hover();
      await badge("work").click();
      const menu = page.locator(".proto-menu");
      await menu.waitFor();
      assert.equal(await page.locator("select").count(), 0, "no native select");
      assert.equal((await menu.locator(".pm-head").textContent()).trim(), w.label);
      assert.deepEqual(await scrolled(), at, "opening the menu moved the page");
      assert.equal(await menu.locator(".pm-item.on").count(), 1, "All models is ticked for a free key");
      // a provider that serves no model now can be allowed whole, for later
      const later = menu.locator(".pm-item", { hasText: zh ? "Later 的全部模型" : "Every Later model" });
      assert.equal(await later.count(), 1, "no every-model entry for a provider with no model yet");
      // a short window: the menu stays in it, scrolling, rather than running off it
      // (reduced motion still runs a .01ms transition, so it is waited for)
      await page.waitForFunction(() => {
        const r = document.querySelector(".proto-menu").getBoundingClientRect();
        return r.top >= 0 && r.bottom <= innerHeight;
      }, null, { timeout: 2000 }).catch(async () => assert.fail(`the menu runs off the window: ${JSON.stringify(await menu.boundingBox())}`));
      // picks stay in the menu, sent only when it closes
      await menu.locator(".pm-item", { hasText: w.relay }).click();
      await menu.locator(".pm-item", { hasText: "GPT-5" }).click();
      assert.equal(events.filter((e) => e.action === "models-key").length, 0, "a pick was sent before the menu closed");
      assert.equal(await menu.isVisible(), true, "a pick closed the menu");
      await page.keyboard.press("Escape");
      await menu.waitFor({ state: "detached" });
      assert.deepEqual(events.filter((e) => e.action === "models-key").map((e) => e.body), [{ key: "work", models: ["relay/*", "openai/gpt-5"] }]);
      await page.waitForFunction(() => document.querySelector('#gatewayKeys .acc[data-key="work"] .key-models.set'));
      assert.equal((await badge("work").textContent()).trim(), w.two);
      assert.deepEqual(await scrolled(), at, "a pick moved the page");
      // All models takes it off
      await badge("server").click();
      await menu.waitFor();
      assert.equal(await menu.locator(".pm-item.on").count(), 2);
      await menu.locator(".pm-item", { hasText: w.all }).first().click();
      await menu.waitFor({ state: "detached" });
      assert.deepEqual(events.filter((e) => e.action === "models-key").at(-1).body, { key: "server", models: [] });
      await page.waitForFunction(() => !document.querySelector('#gatewayKeys .acc[data-key="server"] .key-models.set'));
      assert.deepEqual(await scrolled(), at, "no click moved the page");
      // narrow: the row fits
      await page.setViewportSize({ width: 560, height: 740 });
      // the nav fits once the resize is handled: wait for it, and a real
      // overflow still fails at the timeout
      await page.waitForFunction(() => document.documentElement.scrollWidth <= window.innerWidth);
      assert.deepEqual(errors, []);
    });
  }
}

// A list drawn again between a press and its lift takes the click with it:
// the button lifted on isn't the one pressed. What a key has spent, the
// providers' poll and the window coming back all draw it, so now and then
// a key's models menu didn't open (isaac on Discord). The draw waits for
// the lift and comes right after the click.
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a click on a key's models counts though the page is drawn again under it`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 1000, height: 640 }, reducedMotion: "reduce" })).newPage();
    page.setDefaultTimeout(6000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const answer = fixture("en", "light", [], { lan: true, emptyProvider: true, limits: { server: { models: ["openai/*", "relay/m"] } } });
    // name: what the list's next read calls the key. held: the models'
    // reads on their way, each let go by its own function, once hold is set.
    let name = "", hold = false;
    const held = [];
    await page.route("**/*", async (route) => {
      const path = new URL(route.request().url()).pathname;
      if (path === "/api/caller-keys/models" && hold) await new Promise((go) => held.push(go));
      if (path !== "/api/caller-keys" || !name) return answer(route);
      return answer({ request: () => route.request(), fulfill: (o) => {
        const out = o.json || JSON.parse(o.body);
        const { json, body, ...rest } = o;
        return route.fulfill({ ...rest, contentType: "application/json", body: JSON.stringify({ ...out, keys: out.keys.map((k) => k.id === "server" ? { ...k, name } : k) }) });
      } });
    });
    await page.goto("http://magpie.test/?view=gateway");
    await page.locator("#gatewayKeys .acc[data-key]").last().waitFor();
    const badge = page.locator('#gatewayKeys .acc[data-key="server"] .key-models');
    const menu = page.locator(".proto-menu");
    const press = async () => {
      await badge.hover();
      await page.mouse.down();
    };
    const shows = (n) => page.waitForFunction((n) => document.querySelector('#gatewayKeys .acc[data-key="server"]')?.textContent.includes(n), n);
    const lift = async (what) => {
      await page.mouse.up();
      await menu.waitFor().catch(() => assert.fail(`${what}: the click was lost, no menu`));
    };
    const shut = async () => {
      await page.keyboard.press("Escape");
      await menu.waitFor({ state: "detached" });
    };
    // the keys read anew, one of them changed
    await press();
    name = "Renamed once";
    await page.evaluate(() => refreshGatewayKeys());
    await lift("the keys read anew");
    await shows("Renamed once");
    assert.equal(await menu.count(), 1, "the draw after the click shut the menu");
    await shut();
    // the whole page
    await press();
    await page.evaluate(() => { document.querySelector("#gatewayKeys .acc").dataset.old = "1"; renderGatewayView(); });
    await lift("the page drawn again");
    await page.waitForFunction(() => !document.querySelector("#gatewayKeys .acc[data-old]"));
    await shut();
    // not pressed, it is drawn at once
    name = "Renamed twice";
    await page.evaluate(() => refreshGatewayKeys());
    assert.match(await page.locator('#gatewayKeys .acc[data-key="server"]').textContent(), /Renamed twice/);
    // clicked again while the list is on its way: the first answer opens it,
    // and the second changes nothing
    hold = true;
    const reads = async (n) => { for (let i = 0; held.length < n && i < 200; i++) await page.waitForTimeout(25); assert.equal(held.length, n); };
    await badge.click();
    await reads(1);
    await badge.click();
    await reads(2);
    held[0]();
    await menu.waitFor().catch(() => assert.fail("clicked twice: the first answer opened no menu"));
    held[1]();
    await page.waitForTimeout(200);
    assert.equal(await menu.count(), 1);
    assert.deepEqual(errors, []);
  });
}
