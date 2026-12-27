// Audio models stay apart from chat models, with their own API paths and
// local names, and a gateway key saves exactly the audio models picked
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");
const { fixture } = require("./fixtures/caller-keys.cjs");
const { I18N } = require("./strings.cjs").strings();
const { clickUnset } = require("./fixtures/key-badge.cjs");
const say = (lang, key) => lang === "en" ? key : I18N[lang][key];
const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

function server(lang, events) {
  const relay = { id: "relay", name: "Audio relay", icon: "openai", chat: "http://relay.test/v1", key: { set: true, masked: "fixture" }, agents: [], models: [{ id: "chat", name: "Chat", on: true }], transcribeIds: ["whisper-1"], speechIds: ["read-aloud"], audioNames: { "read-aloud": "My voice" }, apiModels: true };
  const base = fixture(lang, "light", events, { lan: true });
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [relay], presets: [], excluded: [], gateway: { running: true, window: true, mine: true, url: "http://127.0.0.1:3999", lan: true, lanURLs: [], calls: [], groups: [] } } });
    if (url.pathname === "/api/autobackup" || url.pathname === "/api/datafolder") return route.fulfill({ json: {} });
    if (url.pathname === "/api/provider/list") return route.fulfill({ json: { models: [{ id: "chat" }], transcribeIds: ["whisper-1"], speechIds: ["read-aloud"], apiModels: true } });
    if (url.pathname === "/api/caller-keys/models") return route.fulfill({ json: { models: [
      { id: "relay/chat", name: "Chat", provider: "relay", providerName: "Audio relay" },
      { id: "relay/whisper-1", name: "whisper-1", provider: "relay", providerName: "Audio relay" },
      { id: "relay/read-aloud", name: "My voice", provider: "relay", providerName: "Audio relay" },
    ], accounts: [], providers: [], groups: [] } });
    if (!url.pathname.startsWith("/api/") && !["/boot.js", "/wails/runtime.js", "/favicon.ico"].includes(url.pathname)) {
      const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
      try { return route.fulfill({ body: await fs.readFile(file), contentType: { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml" }[path.extname(file)] }); } catch { return route.fulfill({ status: 404, body: "" }); }
    }
    return base(route);
  };
}

for (const engine of process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"]) {
  test(engine + ": audio models are visible and can be allowed on a gateway key", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1000, 420]) {
      await t.test(`${lang} ${width}px`, async (ct) => {
        const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
        ct.after(() => page.context().close());
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const events = [], errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, events));
        await page.goto("http://magpie.test/?view=providers");
        await openAdd(page);
        await page.locator("#addSheet .row-head .custom").click();
        const add = page.locator(".editor.new");
        await add.locator(".add-models").waitFor();
        await add.locator('input[type="url"][placeholder="https://…/v1"]').first().fill("http://relay.test/v1");
        await add.locator(".add-models .fetch-models").click();
        const preview = add.locator(".add-models-list");
        await preview.locator(".rgroup").nth(1).waitFor();
        assert.deepEqual(await preview.locator(".rgroup").evaluateAll((groups) => groups.map((group) => [group.querySelector(".rkind").textContent, [...group.querySelectorAll(".mchip")].map((chip) => chip.textContent)])), [
          [say(lang, "Speech to text"), ["whisper-1"]],
          [say(lang, "Text to speech"), ["read-aloud"]],
        ]);
        if (process.env.ARTIFACT_DIR && lang === "zh" && width === 420) {
          await preview.locator(".rgroup").nth(1).scrollIntoViewIfNeeded();
          await preview.screenshot({ path: path.join(process.env.ARTIFACT_DIR, engine + "-8073-provider-420-audio.png") });
        }
        await add.locator(":scope > .bar .ed-cancel").click();
        const discard = page.locator("dialog.action-confirm[open]");
        await discard.waitFor({ state: "visible" });
        await discard.locator("button").last().click();
        await add.waitFor({ state: "detached" });
        // the discarded form goes back to the catalog it was opened from
        // (1b08870280); Back to added shows the list again
        await page.locator("#pvBack").click();
        await page.locator(".row.provider", { hasText: "Audio relay" }).first().click();
        for (const [label, name, id, api] of [["Speech to text", "whisper-1", "whisper-1", "/v1/audio/transcriptions"], ["Text to speech", "My voice", "read-aloud", "/v1/audio/speech"]]) {
          const row = page.locator(".editor label", { hasText: say(lang, label) });
          await row.waitFor();
          const content = row.locator("xpath=following-sibling::*[1]");
          assert.equal((await content.locator(".mchip").textContent()).trim(), name);
          assert.match(await content.textContent(), new RegExp(api));
          assert.match(await content.textContent(), new RegExp("relay/" + id));
          // ticked as an image model is (provider-api-model-ticks), not a chat pick
          assert.equal(await content.locator(".mchips.apimodels button.mchip").getAttribute("aria-pressed"), "true");
        }
        assert.equal(await page.locator(".editor .mchips:not(.still):not(.apimodels) .mchip", { hasText: "whisper-1" }).count(), 0);
        const overflow = await page.evaluate(() => document.documentElement.scrollWidth > innerWidth);
        assert.equal(overflow, false);
        await page.locator(".editor:not(.new) > .bar .ed-cancel").click();
        await page.locator(".editor:not(.new)").waitFor({ state: "detached" });
        await page.locator('#nav button[data-view="gateway"]').click();
        const badge = page.locator('#gatewayKeys .acc[data-key="work"] .key-models');
        await badge.waitFor({ state: "attached" });
        await clickUnset(page.locator('#gatewayKeys .acc[data-key="work"]'), badge).catch((e) => assert.fail(e.message + "\nPage errors: " + JSON.stringify(errors)));
        const menu = page.locator(".proto-menu");
        const search = menu.locator("input");
        await search.fill("read-aloud");
        const voice = menu.locator(".pm-item", { hasText: "My voice" });
        assert.match(await voice.locator(".pm-note").textContent(), /relay\/read-aloud/);
        await voice.click();
        await search.fill("whisper");
        await menu.locator(".pm-item", { hasText: "whisper-1" }).click();
        await page.keyboard.press("Escape");
        await menu.waitFor({ state: "detached" });
        assert.deepEqual(events.filter((e) => e.action === "models-key").map((e) => e.body), [{ key: "work", models: ["relay/whisper-1", "relay/read-aloud"] }]);
        await page.locator('#gatewayKeys .acc[data-key="work"] .key-models.set').waitFor();
        await badge.click();
        await menu.locator(".pm-item.on", { hasText: "My voice" }).waitFor();
        assert.equal(await menu.locator(".pm-item.on", { hasText: "My voice" }).count(), 1, "saved local id was not selected on reopen");
        assert.equal(await menu.locator(".pm-item.on", { hasText: "whisper-1" }).count(), 1);
        assert.deepEqual(errors, []);
      });
    }
  });
}
