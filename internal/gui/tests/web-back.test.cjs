// Run with Node's test runner and Playwright on the module path; see README.md.
// A browser's own Back in magpie web (jimlee0824v2 on X: on Android the back
// gesture closed the installed web app at once, whatever was open). It
// closes what is open on top (a menu, a dialog, a session's conversation, a
// request's page, a routing group's editor), then goes to the page before,
// and only on the first page leaves; a dialog with changes asks, as on
// Escape. Forward opens nothing and breaks nothing, a reload keeps the page
// and the way back, an address asked for (?view=, a #place) still opens as
// it did, and no Back scrolls a page. A browser that passes over entries
// added without a touch (Chrome, Safari, Firefox) gets one step a press.
// The app's own windows keep no history. On a phone (390px, touch) and at
// 1180px, Chromium and WebKit; no backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const reader = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const ago = (min) => new Date(now - min * 60e3).toISOString();
const providers = Array.from({ length: 24 }, (_, i) => ({
  id: "p" + i, name: "Provider " + i, icon: "openai", preset: "", host: "api.example.com", chat: "https://api.example.com/v1",
  models: [{ id: "m", name: "", on: true }], agents: [], fallback: [], headers: {}, keyList: [], key: { set: true, masked: "sk-…ab12" },
}));
const ROWS = Array.from({ length: 30 }, (_, i) => ({ agent: "codex", agentName: "Codex", icon: "codex-color", provider: "relay", providerName: "Relay", host: "team", req: "sol", in: 300, out: 40, ms: 900, status: 200, cost: 0.01, priced: true, t: ago(i + 1), model: "m-" + i, served: "m-" + i }));
const models = [{ id: "a/n", name: "n", providerName: "A", icon: "generic" }, { id: "b/m", name: "m", providerName: "B", icon: "generic" }];
const group = (id, name) => ({ id, name, members: ["a/n", "b/m"], ready: true, memberInfo: [{ id: "a/n", ready: true }, { id: "b/m", ready: true }] });
const session = { agent: "pi", id: "p-1", cwd: "/work/pi", title: "Long one", start: ago(10), last: ago(5), models: [], size: 4096, messages: 8, deletable: true, transcript: true };

function server(web, seen) {
  const reads = { asked: true, all: true, found: [], gateway: false };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    seen.push(url.pathname);
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"en",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang: "en", theme: "light" } });
    if (url.pathname === "/api/settings") return json({ theme: "light", lang: "en", version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425", visionModels: [], imageGenModels: [], lanURLs: [] });
    if (url.pathname === "/api/providers") return json({ providers, presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups: [group("mine", "Mine"), group("other", "Other")] });
    if (url.pathname === "/api/gateway/trace") return url.searchParams.get("wait") ? new Promise(() => {}) : json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/usage/requests") return json({ period: url.searchParams.get("period"), rows: ROWS, offset: 0, total: ROWS.length, calls: ROWS.length, errors: 0, input: 0, output: 0, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0.4, unpriced: 0, agents: [{ id: "codex", name: "Codex", icon: "codex-color" }] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: ROWS.length, errors: 0, input: 0, output: 0, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 0, cost: 0.4, bucket: "day", series: [], agents: [], models: [], path: "~/.config/magpie/usage.jsonl" });
    if (url.pathname === "/api/sessions/reads") return json(reads);
    if (url.pathname === "/api/sessions/manage") return json({ agents: [{ agent: "pi", count: 1, deletable: true, name: "Pi", icon: "pi" }], agent: "pi", sessions: [session], terminal: false, trash: [], trashDir: "~/trash", reads });
    if (url.pathname === "/api/sessions/transcript") return json({ parts: [{ role: "user", text: "hello" }, { role: "assistant", text: "hi" }], turns: 1 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const SIZES = {
  phone: { viewport: { width: 390, height: 844 }, hasTouch: true },
  desktop: { viewport: { width: 1180, height: 760 } },
};

// a tab of a browser, a blank page before magpie: what Back leaves to
async function open(browser, size, query = "", web = true) {
  const mobile = size === "phone" && browser.browserType().name() === "chromium";
  const context = await browser.newContext({ ...SIZES[size], isMobile: mobile, reducedMotion: "reduce" });
  const p = await context.newPage();
  p.setDefaultTimeout(8000);
  p.setDefaultNavigationTimeout(60000);
  p.errors = [];
  p.seen = [];
  p.on("pageerror", (e) => p.errors.push(e.message));
  await p.route("**/*", server(web, p.seen));
  await p.goto("http://magpie.test/" + query);
  await p.locator("#nav").waitFor();
  await p.waitForFunction(() => typeof document.querySelector("#navBack")?.forward == "function");
  if (web) await rests(p, 0);
  return p;
}

const on = (p, v) => p.waitForFunction((v) => view === v && !document.querySelector("#view-" + v).hidden, v);
// how many entries Back has before it leaves: none (0), or some (1)
const rests = (p, some) => p.waitForFunction((some) => { const n = history.state?.mp; return typeof n == "number" && (some ? n > 0 : n === 0); }, some)
  .catch(async () => assert.fail(`${some ? "an entry" : "no entry"} is left for Back; the state is ${JSON.stringify(await p.evaluate(() => history.state))}`));
const back = (p) => p.goBack();
const leaves = async (p) => {
  await rests(p, 0);
  await back(p);
  // goBack returns at the first address told, the page's own replace too
  await p.waitForURL("about:blank").catch(() => assert.fail("Back on the first page leaves magpie, not " + p.url()));
};
// a page by its tab, on a phone from More when the bar hasn't the room
async function go(p, v) {
  if (v === "settings") await p.locator("#prefs").click();
  else {
    const tab = p.locator(`#nav > button[data-view="${v}"]`);
    if (await tab.evaluate((b) => b.getClientRects().length > 0)) await tab.click();
    else {
      const name = (await tab.locator("span").first().textContent()).trim();
      await p.locator("#nav .nav-more").click();
      await p.locator(".proto-menu").getByText(name, { exact: true }).first().click();
    }
  }
  await on(p, v);
  await p.evaluate(() => new Promise((r) => requestAnimationFrame(() => r()))); // the page before is noted in the next frame
  await rests(p, 1);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const size of Object.keys(SIZES)) {
    const run = (name, fn) => test(`${engine} ${size}: ${name}`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      await fn((query, web) => open(browser, size, query, web));
    });

    run("Back goes to the page before, and leaves on the first", async (start) => {
      const p = await start();
      await go(p, "providers");
      await go(p, "sessions");
      await go(p, "settings");
      await back(p);
      await on(p, "sessions");
      assert.equal(new URL(p.url()).searchParams.get("view"), "sessions", "the address is the open page's");
      await back(p);
      await on(p, "providers");
      // Forward opens nothing, and Back still has its step
      await p.goForward();
      await p.waitForTimeout(300);
      await on(p, "providers");
      // a page opened from there is a step more
      await go(p, "usage");
      await back(p);
      await on(p, "providers");
      await back(p);
      await on(p, "agents");
      await leaves(p);
      assert.deepEqual(p.errors, []);
    });

    // a busy magpie draws no frame between two presses: each entry says where
    // it is all the same, and Forward isn't taken for a Back
    run("two Backs and a Forward within a frame", async (start) => {
      const p = await start();
      for (const v of ["providers", "sessions", "settings"]) await go(p, v);
      await p.evaluate(() => { window.testFrames = []; window.testDraws = requestAnimationFrame; window.requestAnimationFrame = (f) => testFrames.push(f); });
      await back(p);
      await on(p, "sessions");
      await back(p);
      await on(p, "providers");
      await p.goForward();
      await p.waitForTimeout(300);
      await on(p, "providers");
      await p.evaluate(() => { window.requestAnimationFrame = testDraws; testFrames.forEach((f) => testDraws(f)); });
      await rests(p, 1);
      await back(p);
      await on(p, "agents");
      await leaves(p);
      assert.deepEqual(p.errors, []);
    });

    run("a menu, a session and a request close first", async (start) => {
      const p = await start("?view=providers");
      await go(p, "sessions");
      const v = p.locator("#view-sessions");
      await v.locator('.row.sm-sess[data-id="p-1"] .who').click();
      await v.locator(".sess-detail .sess-talk-btn").click();
      await p.locator(".sess-sheet .sess-ask").first().waitFor();
      await back(p);
      await p.locator(".sess-sheet").waitFor({ state: "detached" });
      await on(p, "sessions");
      // a menu over the page
      if (size === "phone") await p.locator("#nav .nav-more").click();
      else await v.locator(".row.sm-folder").first().click({ button: "right" });
      const menu = p.locator(".proto-menu, .row-menu");
      await menu.waitFor();
      await rests(p, 1);
      await back(p);
      await menu.waitFor({ state: "detached" });
      await on(p, "sessions");
      // a request's page, under the Usage page's Requests
      await go(p, "usage");
      await p.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
      const rows = p.locator("#ledWrap .led tbody tr.led-row");
      await rows.first().waitFor();
      await reader.reach(p, rows.nth(20));
      const top = () => p.locator("#view-usage").evaluate((e) => e.scrollTop);
      const left = await top();
      assert(left > 0, "the row is below the fold");
      await reader.openRequest(p, rows.nth(20));
      await back(p);
      await p.locator("#ledReqPane").waitFor({ state: "hidden" });
      await p.waitForFunction((left) => Math.abs(document.querySelector("#view-usage").scrollTop - left) <= 1, left);
      await on(p, "usage");
      await back(p);
      await on(p, "sessions");
      await back(p);
      await on(p, "providers");
      await leaves(p);
      assert.deepEqual(p.errors, []);
    });

    run("a provider's unsaved changes are asked about, as on Escape", async (start) => {
      const p = await start();
      await go(p, "providers");
      const modal = p.locator("#modal .editor"), ask = p.locator("dialog.action-confirm[open]");
      await p.locator("#providers .row").nth(2).click();
      await modal.waitFor();
      await back(p); // nothing typed: closed
      await p.locator("#modal").waitFor({ state: "hidden" });
      await on(p, "providers");
      await p.locator("#providers .row").nth(2).click();
      await modal.waitFor();
      const name = modal.locator("input[type=text], input:not([type])").first();
      await name.fill("Typed by hand");
      await back(p);
      await ask.waitFor();
      await back(p); // the question, as Escape on it: the changes stay
      await ask.waitFor({ state: "detached" });
      assert.equal(await name.inputValue(), "Typed by hand");
      await back(p);
      await ask.waitFor();
      await ask.locator("button").last().click();
      await p.locator("#modal").waitFor({ state: "hidden" });
      await on(p, "providers");
      await back(p);
      await on(p, "agents");
      await leaves(p);
      assert.deepEqual(p.errors, []);
    });

    run("a routing group's editor, and picking several, close first", async (start) => {
      const p = await start("?view=providers");
      await go(p, "routing");
      await p.evaluate(() => show("groups"));
      await on(p, "groups");
      const v = p.locator("#view-groups, #view-routing").locator("visible=true").first();
      const closes = async (open, shown, item) => {
        await v.locator(open).first().click();
        if (item != null) await p.locator(".row-menu .rm-item").nth(item).click(); // a menu opened
        await v.locator(shown).first().waitFor();
        await rests(p, 1);
        await back(p);
        await v.locator(shown).waitFor({ state: "detached" });
        await on(p, "groups");
      };
      await closes(".rt-gselect", ".rt-gsel");
      await closes(".rt-gimportbtn", ".rt-gimport");
      await closes(".rt-gnew", ".rt-gedit", 1); // New group's menu: Standard
      await back(p);
      await on(p, "routing");
      await back(p);
      await on(p, "providers");
      await leaves(p);
      assert.deepEqual(p.errors, []);
    });

    run("a reload keeps the page and the way back", async (start) => {
      const p = await start();
      await go(p, "providers");
      await go(p, "sessions");
      await p.reload();
      await on(p, "sessions");
      await p.waitForFunction(() => typeof document.querySelector("#navBack")?.forward == "function");
      await rests(p, 1);
      await back(p);
      await on(p, "providers");
      await back(p);
      await on(p, "agents");
      await leaves(p);
      assert.deepEqual(p.errors, []);
    });

    run("an address asked for opens as before, a place in the page too", async (start) => {
      const p = await start("?view=settings&tab=network");
      await on(p, "settings");
      assert.equal(new URL(p.url()).searchParams.get("tab"), "network");
      await go(p, "providers");
      await p.evaluate(() => { location.hash = "place"; });
      await p.waitForTimeout(200);
      await on(p, "providers");
      assert.equal(new URL(p.url()).hash, "#place");
      await back(p);
      await on(p, "settings");
      await p.waitForFunction(() => new URLSearchParams(location.search).get("tab") === "network");
      await leaves(p);
      assert.deepEqual(p.errors, []);
    });

    run("one step a press where the browser passes over entries, and no page scrolls", async (start) => {
      const p = await start();
      await go(p, "providers");
      const top = () => p.locator("#view-providers").evaluate((e) => e.scrollTop);
      await reader.reach(p, p.locator("#providers .row").nth(20));
      const left = await top();
      assert(left > 0, "the list is scrolled");
      await go(p, "sessions");
      await p.locator('#view-sessions .row.sm-sess[data-id="p-1"] .who').click();
      await p.locator("#view-sessions .sess-detail .sess-talk-btn").click();
      await p.locator(".sess-sheet .sess-ask").first().waitFor();
      await p.waitForFunction(() => history.state.mp >= 3);
      // all of them passed over but the first: the sheet closes, no more
      await p.evaluate(() => history.go(-history.state.mp));
      await p.locator(".sess-sheet").waitFor({ state: "detached" });
      await on(p, "sessions");
      await rests(p, 1);
      await p.evaluate(() => history.go(-history.state.mp));
      await on(p, "providers");
      await p.waitForFunction((left) => Math.abs(document.querySelector("#view-providers").scrollTop - left) <= 1, left);
      await rests(p, 1);
      await back(p);
      await on(p, "agents");
      await leaves(p);
      assert.deepEqual(p.errors, []);
    });
  }

  test(engine + ": the app's window keeps no history", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const p = await open(browser, "desktop", "", false);
    const n = await p.evaluate(() => history.length);
    await p.locator('#nav > button[data-view="providers"]').click();
    await on(p, "providers");
    await p.waitForTimeout(500);
    assert.equal(await p.evaluate(() => history.length), n);
    assert.equal(await p.evaluate(() => history.state), null);
    assert(!p.seen.includes("/webback.js"), "webback.js is a browser's only");
    assert.deepEqual(p.errors, []);
  });
}
