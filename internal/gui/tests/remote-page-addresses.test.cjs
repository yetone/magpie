const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");
const { openPart } = require("./reader.cjs");

// KaCli on Discord: magpie web opened from another computer (behind NAT, a
// forwarded port, Docker's published one) showed the addresses magpie has
// for itself, 127.0.0.1:3999 or one on its own network, wherever it gives
// an address for clients: Gateway's address and list, Connect's base URL
// and snippets, the chat page, the key page, the sidebar's line, About's
// Gateway URL and its status-line curl, and Settings' MCP server. None of
// those reached magpie from that computer, while the address the browser
// opened the page at does: its port hands the gateway's routes on
// (onePort), while magpie is shared. So, shared, a page another computer
// opened offers that address first, named "Where this page was opened".
// Not shared, opened on this computer, or in the app, nothing changes.
const LOCAL = "http://127.0.0.1:3999";
const LAN = "http://192.168.1.10:3999";
const AT = "http://203.0.113.7:8080"; // a router's forward to the page's port
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const where = {
  en: "Where this page was opened", zh: "打开本页所用的地址", "zh-TW": "開啟本頁所用的位址",
  ja: "このページを開いたアドレス", de: "Wo diese Seite geöffnet wurde",
};

async function setup(t, engine, lang, width, at, options) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
  await page.addInitScript(() => { try { localStorage.setItem("magpie.gwConnectFolded", "0"); } catch {} }); // Connect opened, as a user who reads it
  page.setDefaultTimeout(6000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  // magpie web opens a link in the browser's own tab (app.js api "open")
  await page.addInitScript(() => { window.__opened = []; window.open = (u) => { window.__opened.push(u); return null; }; });
  const opened = () => page.evaluate(() => window.__opened);
  await page.route("**/*", fixture(lang, "light", [], { lanURLs: [LAN], settings: { gateway: LOCAL }, ...options }));
  await page.goto(at + "/?view=gateway");
  await page.locator("#gatewayLan .gw-url").first().waitFor();
  const shown = (sel) => page.locator(sel).first().textContent().then((s) => s.trim());
  const settingsTab = async (tab) => {
    if (!(await page.locator("#view-settings").isVisible())) await page.locator("#prefs").click();
    await openPart(page, tab);
  };
  const fits = async (what) => assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, what + " wider than the window");
  return { page, errors, opened, shown, settingsTab, fits };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}: shared, a page another computer opened gives the address it was opened at`, async (t) => {
        const { page, errors, opened, shown, settingsTab, fits } = await setup(t, engine, lang, width, AT, { lan: true, web: true, bootGateway: true });

        // Gateway: its address, named where the page was opened, then the
        // network's; never this computer's loopback
        assert.equal(await shown("#gatewayLan .gw-url code"), AT);
        assert.equal(await shown("#gatewayLan .gw-url .gw-url-label"), where[lang]);
        const list = await page.locator("#gatewayLan .gw-url code").allTextContents();
        assert.deepEqual(list.map((s) => s.trim()), [AT, LAN]);
        // Connect's base URL and its snippets, with a gateway key
        await page.locator("#connectAddress").waitFor();
        assert.equal(await shown("#connectAddress"), AT + "/v1");
        await page.waitForFunction((u) => {
          const s = document.querySelector("#connect pre.snip")?.textContent || "";
          return s.includes(u) && s.includes("fixture-laptop");
        }, AT + "/v1");
        assert.doesNotMatch(await shown("#connect pre.snip"), /127\.0\.0\.1/);
        // the key page, and the chat page it opens
        await page.waitForFunction(() => document.querySelector("#gatewayKeys .gw-key-page code"));
        assert.equal(await shown("#gatewayKeys .gw-key-page code"), AT + "/me");
        await page.locator(".gw-chat").click();
        await page.waitForFunction(() => window.__opened.length > 0);
        assert.deepEqual(await opened(), [AT + "/deepseek-chat/"]);
        // the sidebar's line, there at this width
        if (width >= 1100) assert.match(await shown("#sideGw span"), /203\.0\.113\.7:8080/);
        await fits("Gateway");

        // About's Gateway URL and the status line's curl
        await settingsTab("about");
        await page.locator("#statuslineRemoteRow").waitFor();
        assert.match(await shown("#about"), /203\.0\.113\.7:8080/);
        assert.doesNotMatch(await shown("#about"), /127\.0\.0\.1/);
        assert.equal(await shown("#statuslineRemoteRow code"),
          "curl -fsS -m 1 -H 'Authorization: Bearer <gateway key>' --data-binary @- " + AT + "/v1/magpie/statusline || true");
        await fits("About");
        // Settings' MCP server address
        await settingsTab("models");
        assert.equal(await shown("#searchMcpRow code"), AT + "/mcp/magpie/web-search");
        assert.deepEqual(errors, []);
      });

      // MAGPIE_ADDR on the network (Docker's image) with the switch off:
      // Settings' read says lan false and onNetwork true, where the
      // providers' says lan true. Settings' pages give the address too.
      test(`${engine} ${lang} ${width}: MAGPIE_ADDR on the network, a page another computer opened gives the address it was opened at`, async (t) => {
        const { page, errors, shown, settingsTab, fits } = await setup(t, engine, lang, width, AT,
          { lan: true, web: true, bootGateway: true, settings: { gateway: LOCAL, lan: false, onNetwork: true, addrEnv: "0.0.0.0:3999", lanURLs: [LAN] } });
        await settingsTab("network");
        await page.locator("#lanList .lan-url").waitFor();
        assert.equal(await shown("#lanList .lan-url"), AT + "/v1");
        assert.equal(await page.locator("#lanList .join-row").count(), 1);
        await fits("Network");
        await settingsTab("about");
        await page.locator("#statuslineRemoteRow").waitFor();
        assert.match(await shown("#about"), /203\.0\.113\.7:8080/);
        assert.doesNotMatch(await shown("#about"), /127\.0\.0\.1/);
        await settingsTab("models");
        assert.equal(await shown("#searchMcpRow code"), AT + "/mcp/magpie/web-search");
        assert.deepEqual(errors, []);
      });

      // #10974: shared (g.lan), with no network address listed (lanURLs empty,
      // e.g. MAGPIE_ADDR pinned to loopback or no IPv4 LAN interface): the
      // page's port still hands client routes to the gateway (onePort), so
      // every address display uses where the page was opened, never 127.0.0.1.
      test(`${engine} ${lang} ${width}: shared with no network address, a page another computer opened gives the address it was opened at`, async (t) => {
        const { page, errors, opened, shown, settingsTab, fits } = await setup(t, engine, lang, width, AT, { lan: true, lanURLs: [], web: true, bootGateway: true });

        assert.equal(await shown("#gatewayLan .gw-url code"), AT);
        assert.equal(await shown("#gatewayLan .gw-url .gw-url-label"), where[lang]);
        const list = await page.locator("#gatewayLan .gw-url code").allTextContents();
        assert.deepEqual(list.map((s) => s.trim()), [AT]);
        assert.equal(await page.locator("#gatewayLan .gw-url-none").count(), 0);
        await page.locator("#connectAddress").waitFor();
        assert.equal(await shown("#connectAddress"), AT + "/v1");
        await page.waitForFunction((u) => {
          const s = document.querySelector("#connect pre.snip")?.textContent || "";
          return s.includes(u) && s.includes("fixture-laptop");
        }, AT + "/v1");
        assert.doesNotMatch(await shown("#connect pre.snip"), /127\.0\.0\.1/);
        await page.waitForFunction(() => document.querySelector("#gatewayKeys .gw-key-page code"));
        assert.equal(await shown("#gatewayKeys .gw-key-page code"), AT + "/me");
        await page.locator(".gw-chat").click();
        await page.waitForFunction(() => window.__opened.length > 0);
        assert.deepEqual(await opened(), [AT + "/deepseek-chat/"]);
        if (width >= 1100) assert.match(await shown("#sideGw span"), /203\.0\.113\.7:8080/);
        await fits("Gateway");

        await settingsTab("network");
        await page.locator("#lanList .lan-address-text").waitFor();
        assert.equal(await shown("#lanList .lan-address-text"), AT + "/v1");
        await fits("Network");

        await settingsTab("about");
        await page.locator("#statuslineRemoteRow").waitFor();
        assert.match(await shown("#about"), /203\.0\.113\.7:8080/);
        assert.doesNotMatch(await shown("#about"), /127\.0\.0\.1/);
        assert.equal(await shown("#statuslineRemoteRow code"),
          "curl -fsS -m 1 -H 'Authorization: Bearer <gateway key>' --data-binary @- " + AT + "/v1/magpie/statusline || true");
        await fits("About");

        await settingsTab("models");
        assert.equal(await shown("#searchMcpRow code"), AT + "/mcp/magpie/web-search");
        assert.deepEqual(errors, []);
      });
    }
  }

  // where nothing changes: magpie not shared (the page's port answers no
  // client then), the page opened on this computer, and the app
  for (const [name, at, options] of [
    ["not shared", AT, { lan: false, web: true }],
    ["not shared, no network address", AT, { lan: false, lanURLs: [], web: true }],
    ["opened on this computer", "http://localhost:3430", { lan: true, web: true }],
    ["opened on this computer, no network address", "http://localhost:3430", { lan: true, lanURLs: [], web: true }],
    ["the app", "http://magpie.test", { lan: true, web: false }],
  ]) {
    test(`${engine}: ${name}, the addresses are magpie's own`, async (t) => {
      const { page, errors, shown, settingsTab } = await setup(t, engine, "en", 1100, at, options);
      assert.equal(await shown("#gatewayLan .gw-url code"), LOCAL);
      assert.doesNotMatch(await shown("#gatewayLan"), /203\.0\.113|localhost:3430|magpie\.test|Where this page/);
      if (options.lan && options.lanURLs?.length === 0) {
        await page.locator("#connect .val code").first().waitFor();
        assert.equal(await page.locator("#connectAddress").count(), 0);
        assert.equal(await shown("#connect .val code"), LOCAL + "/v1");
      } else if (options.lan) {
        await page.locator("#connectAddress").waitFor();
        assert.equal(await shown("#connectAddress"), LOCAL + "/v1");
      }
      await settingsTab("about");
      await page.locator("#about .row").first().waitFor();
      assert.match(await shown("#about"), /127\.0\.0\.1:3999/);
      assert.deepEqual(errors, []);
    });
  }
}
