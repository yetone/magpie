// Run with Node's test runner and Playwright on the module path; see README.md.
// The Gateway page draws its models and its keys once. The settings and the
// models turned off for agents are read after the page is drawn, and each
// drew the whole list a second time, as the page opened again drew every key
// that hadn't changed: in the app that held the page back for longer than
// its first draw. Here both come late, and every row put on the page is
// counted: one each on a first visit, with the switches as the late answer
// has them; none for a switch pressed, but the switch itself; none on
// another visit, unless a key changed. And the keys are asked for as the
// way there is pressed, so the page's first draw has them, not an empty
// list. Chromium and WebKit; the API is faked. MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

const wait = (ms) => new Promise((r) => setTimeout(r, ms));
const models = ["m1", "m2", "m3", "m4", "m5", "m6"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the Gateway page draws its models and keys once`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 1100, height: 900 } })).newPage();
    page.setDefaultTimeout(10000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [], off = new Set(["relay/m2"]);
    let spent = 0, listed;
    // both answers wait until the models are on the page
    const held = new Promise((r) => { listed = r; });
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", fixture("en", "light", [], {}));
    if (process.env.MAGPIE_ASSETS) await page.route(/^http:\/\/magpie\.test\/(?!api\/|boot\.js|wails\/|favicon)/, async (route) => {
      const { pathname } = new URL(route.request().url());
      const file = path.join(path.resolve(process.env.MAGPIE_ASSETS), pathname === "/" ? "index.html" : pathname);
      await route.fulfill({ body: await fs.readFile(file), contentType: { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)] });
    });
    await page.route("**/api/providers", (route) => route.fulfill({ json: {
      providers: [{ id: "relay", name: "Relay", icon: "generic", agents: [], models: models.map((id) => ({ id, name: id, on: true })) }],
      gateway: { running: true, window: true, mine: true, url: "http://127.0.0.1:3999", calls: [], groups: [] },
    } }));
    await page.route("**/api/settings", async (route) => { await held; await route.fallback(); });
    await page.route("**/api/agents-off", async (route) => {
      const req = route.request();
      if (req.method() === "POST") for (const id of req.postDataJSON().ids) req.postDataJSON().off ? off.add(id) : off.delete(id);
      else await held;
      await route.fulfill({ json: { off: [...off].sort(), keep: { "relay/m1": "Codex" } } });
    });
    await page.route("**/api/caller-keys", async (route) => {
      const res = { keys: ["laptop", "server"].map((id) => ({ id, name: id, masked: "sk-magpie-…" + id, usage: { calls: spent, tokens: spent * 100, cost: 0 } })), accountGroups: [] };
      await route.fulfill({ json: res });
    });
    // every row put on the page, counted by its list
    await page.addInitScript(() => {
      window.drawn = { models: 0, keys: 0, switches: 0 };
      const count = (n, of) => (n.matches(of) ? 1 : 0) + n.querySelectorAll(of).length;
      new MutationObserver((ms) => {
        for (const m of ms) for (const n of m.addedNodes) if (n.nodeType === 1 && n.isConnected) {
          if (n.closest("#gwModels")) { drawn.models += count(n, ".row.model:not(.gw-sk-row)"); drawn.switches += count(n, ".gw-agents"); }
          if (n.closest("#gatewayKeys")) drawn.keys += count(n, ".acc[data-key]");
        }
      }).observe(document, { childList: true, subtree: true });
    });
    const drawn = () => page.evaluate(() => ({ ...window.drawn }));
    const clear = () => page.evaluate(() => { window.drawn = { models: 0, keys: 0, switches: 0 }; });
    const rows = () => page.locator("#gwModels .row.model").evaluateAll((rs) => rs.map((r) => {
      const sw = r.querySelector(".gw-agents");
      return [r.querySelector(".name").textContent, r.classList.contains("agents-off") ? "off" : sw?.getAttribute("aria-disabled") ? "kept" : sw ? "on" : "none",
        sw ? sw.getAttribute("aria-checked") : "", sw && sw.nextElementSibling === r.lastElementChild].join(" ");
    }));

    await page.goto("http://magpie.test/?view=gateway");
    await page.locator("#gwModels .row.model:not(.gw-sk-row)").last().waitFor({ state: "attached" });
    listed();
    await page.waitForFunction(() => prefs && document.querySelectorAll("#gwModels .gw-agents").length === 6);
    await wait(500);
    assert.deepEqual(await rows(), ["relay/m1 kept true true", "relay/m2 off false true", ...models.slice(2).map((m) => `relay/${m} on true true`)]);
    assert.equal((await drawn()).models, 6, "each model's row is drawn once on a first visit");
    assert(await page.locator("#agentsFor").isVisible(), "the menu that turns several off is there");

    // a switch pressed changes itself, not the list
    await clear();
    const third = page.locator("#gwModels .row.model").nth(2);
    await third.locator(".gw-agents").click();
    await page.waitForFunction(() => document.querySelectorAll("#gwModels .row.model.agents-off").length === 2);
    assert.deepEqual((await rows()).slice(0, 4), ["relay/m1 kept true true", "relay/m2 off false true", "relay/m3 off false true", "relay/m4 on true true"]);
    assert.deepEqual(await drawn(), { models: 0, keys: 0, switches: 1 }, "one switch is drawn for one pressed");
    await third.locator(".gw-agents").click();
    await page.waitForFunction(() => document.querySelectorAll("#gwModels .row.model.agents-off").length === 1);

    // another page and back: what is the same stays as it is drawn
    const visit = async () => {
      await page.locator('#nav button[data-view="providers"]').click();
      await page.waitForFunction(() => document.querySelector("#view-gateway").hidden);
      await clear();
      const read = page.waitForResponse("**/api/caller-keys");
      await page.locator('#nav button[data-view="gateway"]').click();
      await read;
      await wait(400);
    };
    await visit();
    assert.deepEqual(await drawn(), { models: 0, keys: 0, switches: 0 }, "nothing changed, so nothing is drawn again");
    spent = 12;
    await visit();
    assert.equal((await drawn()).keys, 2, "a key that was used is drawn again");

    // the first way here from another page, by a press: one read of the
    // keys, sent before the button is let go, and drawn with the page
    await page.goto("http://magpie.test/?view=providers");
    const row = page.locator('#nav button[data-view="gateway"]');
    await row.waitFor();
    await page.waitForFunction(() => providers && !document.querySelector("#view-providers").hidden);
    let reads = 0;
    page.on("request", (r) => { if (new URL(r.url()).pathname === "/api/caller-keys") reads++; });
    const read = page.waitForResponse("**/api/caller-keys");
    await row.hover();
    await page.mouse.down();
    await read;
    await page.locator("#gatewayKeys .acc[data-key]").nth(1).waitFor({ state: "attached" });
    assert.equal(await page.locator("#view-gateway").isHidden(), true, "the press alone goes nowhere");
    assert.equal(reads, 1, "the press asks for the keys once");
    await page.evaluate(() => {
      window.empty = 0;
      new MutationObserver(() => { if (!document.querySelector("#view-gateway").hidden && !document.querySelector("#gatewayKeys .acc[data-key]")) window.empty++; }).observe(document.querySelector("#view-gateway"), { attributes: true, childList: true, subtree: true });
    });
    await page.mouse.up();
    await page.locator("#view-gateway").waitFor();
    await wait(300);
    assert.equal(await page.evaluate(() => window.empty), 0, "the page never stands with an empty list of keys");
    assert.deepEqual(errors, []);
  });
}
