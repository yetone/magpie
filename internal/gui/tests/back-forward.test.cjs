// Run with Node's test runner and Playwright on the module path; see README.md.
// The mouse's side buttons go Back and Forward through the sub-pages, as a
// browser's do (xMopf7RF on X: Usage › Requests › a request, and the Back
// button didn't take its "‹ Requests"). Back is the page's own back control
// run with the reader's event (backforward.js), so the list comes back where
// it was left, and a page with unsaved work asks first; Forward opens again
// what Back closed. Command-[ / Command-] on the Mac and Alt+Left / Alt+Right
// elsewhere do the same, not in a text field. Nothing to go back to moves
// nothing. Chromium gets real side buttons (CDP); WebKit gets the events
// as each engine sends them: button 3 and 4 as the Mac's WebKit does, and
// WebKitGTK's button 0 with the window's word for which (titlebar_gtk3.go).
// Every language; no backend, the API is faked. MAGPIE_ASSETS runs it on
// another tree's assets (the code before the change, to see it fail).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const reader = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const now = Date.now();
const at = (n) => new Date(now - (n + 1) * 60e3).toISOString();
const gw = { agent: "codex", agentName: "Codex", icon: "codex-color", provider: "relay", providerName: "Relay", host: "team", req: "sol", model: "gpt-6-sol", served: "gpt-6-sol", in: 300, out: 40, ms: 900, status: 200, cost: 0.01, priced: true, client_ip: "10.0.0.9" };
const ROWS = Array.from({ length: 40 }, (_, i) => ({ ...gw, t: at(i), model: "m-" + i, served: "m-" + i }));
const FAR = 30; // below the fold

const models = [
  { id: "a/m", name: "m", providerName: "A", icon: "generic" },
  { id: "b/m", name: "m", providerName: "B", icon: "generic" },
  { id: "a/n", name: "n", providerName: "A", icon: "generic" },
];
const info = (ids) => ids.map((id) => ({ id, ready: true }));
const groups = [{ id: "mine", name: "Mine", members: ["a/n", "b/m"], ready: true, memberInfo: info(["a/n", "b/m"]) }];
const routes = Array.from({ length: 5 }, (_, i) => ({
  id: "r" + i, seq: i + 1, at: new Date(now - i * 60000).toISOString(), agent: "claude", asked: "group/mine",
  model: "a/n", provider: "a", status: 200, ms: 900, ttft: 300, in: 100, out: 20, done: true, group: { id: "mine", name: "Mine" },
}));

function server(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" }, fx: { rate: 7.2, at: new Date().toISOString() } });
    if (url.pathname === "/api/settings") return json({ theme: "light", lang, version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425", visionModels: [], imageGenModels: [], lanURLs: [], fx: { rate: 7.2, at: new Date().toISOString(), stale: false } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/requests") return json({ period: url.searchParams.get("period"), rows: ROWS, offset: 0, total: ROWS.length, calls: ROWS.length, errors: 0, input: 0, output: 0, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0.4, unpriced: 0, agents: [{ id: "codex", name: "Codex", icon: "codex-color" }] });
    if (url.pathname === "/api/usage/quotas") return json([{ provider: "codex", name: "Codex", icon: "openai", plan: "Plus", user: "dev.one@example.com", windows: [{ name: "5 hours", used: 20 }] }]);
    if (url.pathname === "/api/usage") return json({ calls: ROWS.length, errors: 0, input: 0, output: 0, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 0, cost: 0.4, bucket: "day", series: [], agents: [], models: [], path: "~/.config/magpie/usage.jsonl" });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: routes.length, totals: { requests: routes.length, rerouted: 0, errors: 0 }, routes });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// a press of a side button, as the engine hands it to the page: Chromium a
// real one; WebKit the events the Mac's WebKit sends (button 3, 4), or
// WebKitGTK's (button 0 for both, the window saying which as it's pressed)
async function side(p, engine, dir, gtk = false) {
  const vp = p.viewportSize(), x = Math.round(vp.width / 2), y = Math.round(vp.height / 2);
  if (engine === "chromium" && !gtk) {
    const cdp = await p.context().newCDPSession(p);
    const button = dir < 0 ? "back" : "forward", buttons = dir < 0 ? 8 : 16;
    await cdp.send("Input.dispatchMouseEvent", { type: "mouseMoved", x, y });
    await cdp.send("Input.dispatchMouseEvent", { type: "mousePressed", x, y, button, buttons, clickCount: 1 });
    await cdp.send("Input.dispatchMouseEvent", { type: "mouseReleased", x, y, button, buttons: 0, clickCount: 1 });
    await cdp.detach();
    return;
  }
  await p.evaluate(({ x, y, dir, gtk }) => {
    const at = document.elementFromPoint(x, y) || document.body, b = dir < 0 ? 3 : 4;
    if (gtk) window.magpieSide = { b, at: performance.now() };
    const o = { bubbles: true, cancelable: true, composed: true, clientX: x, clientY: y, button: gtk ? 0 : b };
    at.dispatchEvent(new MouseEvent("mousedown", o));
    at.dispatchEvent(new MouseEvent("mouseup", o));
    at.dispatchEvent(new MouseEvent("auxclick", o));
  }, { x, y, dir, gtk });
}
const keys = async (p, dir) => {
  const mac = await p.evaluate(() => MAC);
  await p.keyboard.press(mac ? (dir < 0 ? "Meta+BracketLeft" : "Meta+BracketRight") : (dir < 0 ? "Alt+ArrowLeft" : "Alt+ArrowRight"));
};
// the module is imported as the window starts
const ready = (p) => p.waitForFunction(() => typeof document.querySelector("#navBack")?.forward == "function", null, { timeout: 15000 });

async function open(browser, lang, url) {
  const ctx = await browser.newContext({ viewport: { width: 1180, height: 640 }, reducedMotion: "reduce" });
  const p = await ctx.newPage();
  p.setDefaultTimeout(5000);
  p.setDefaultNavigationTimeout(60000);
  const errors = [];
  p.on("pageerror", (e) => errors.push(e.message));
  await p.route("**/*", server(lang));
  await p.goto(url);
  return { p, ctx, errors };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a request's page: the mouse's Back and Forward, and their keys", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      await t.test(lang, async () => {
        const { p, ctx, errors } = await open(browser, lang, "http://magpie.test/?view=usage");
        await p.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
        const rows = p.locator("#ledWrap .led tbody tr.led-row"), pane = p.locator("#ledReqPane"), list = p.locator("#ledgerPane");
        await rows.first().waitFor();
        await ready(p);
        const view = p.locator("#view-usage");
        const top = () => view.evaluate((v) => v.scrollTop);
        const title = () => p.locator(".led-req-title").textContent().then((s) => s.trim());
        const near = (left) => p.waitForFunction((left) => Math.abs(document.querySelector("#view-usage").scrollTop - left) <= 1, left);

        // the list, nothing to go back to: the button moves nothing
        await reader.inView(p, rows.nth(FAR));
        const left = await top();
        assert(left > 0, "the row is below the fold");
        await side(p, engine, -1);
        await side(p, engine, 1);
        assert.equal(await top(), left, "no scroll from a Back with nowhere to go");
        assert(await list.isVisible());

        // the keys, trusted in both engines: Back is the list where it was
        // left, Forward the request again
        await reader.openRequest(p, rows.nth(FAR));
        assert.equal(await title(), "m-" + FAR);
        await keys(p, -1);
        await pane.waitFor({ state: "hidden" });
        await near(left);
        await keys(p, 1);
        await pane.locator(".led-detail").waitFor();
        assert.equal(await title(), "m-" + FAR, "Forward opens the same request");

        // the buttons the same; a real press is the reader's in Chromium, so
        // the list's place comes back there too (WebKit's are made up here)
        await side(p, engine, -1);
        await pane.waitFor({ state: "hidden" });
        await list.waitFor();
        if (engine === "chromium") await near(left);
        await side(p, engine, 1);
        await pane.locator(".led-detail").waitFor();
        assert.equal(await title(), "m-" + FAR, "Forward opens the same request");
        await reader.closeRequest(p);

        // WebKitGTK: both buttons arrive as button 0
        await reader.inView(p, rows.nth(FAR));
        await reader.openRequest(p, rows.nth(FAR));
        await side(p, engine, -1, true);
        await pane.waitFor({ state: "hidden" });
        await side(p, engine, 1, true);
        await pane.locator(".led-detail").waitFor();
        assert.equal(await title(), "m-" + FAR);

        // another request opened after a Back: Forward has nothing left
        await side(p, engine, -1);
        await pane.waitFor({ state: "hidden" });
        await reader.inView(p, rows.nth(2));
        await reader.openRequest(p, rows.nth(2));
        await side(p, engine, 1);
        assert.equal(await title(), "m-2", "Forward doesn't jump to the request closed before");
        await side(p, engine, -1);
        await pane.waitFor({ state: "hidden" });
        await side(p, engine, 1);
        await pane.locator(".led-detail").waitFor();
        assert.equal(await title(), "m-2");

        // a key typed into a field is the field's
        await reader.closeRequest(p);
        await p.evaluate(() => { const i = document.createElement("input"); i.id = "bfField"; document.querySelector("#ledgerPane").prepend(i); });
        await p.locator("#bfField").focus();
        await keys(p, 1);
        assert(await pane.isHidden(), "Forward from a field does nothing");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });

  test(engine + ": Routing groups: Back asks before unsaved work goes, Forward comes back", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      await t.test(lang, async () => {
        const { p, ctx, errors } = await open(browser, lang, "http://magpie.test/?view=routing");
        const routingView = p.locator("#view-routing"), groupsView = p.locator("#view-groups"), back = groupsView.locator(".rt-gback");
        const chip = routingView.locator('.rt-go[data-go="group:mine"]').first();
        await chip.waitFor({ timeout: 15000 });
        await ready(p);
        await chip.click();
        await back.waitFor({ state: "visible" });

        // an editor with a change: Back asks; kept, the page stays as it was
        await groupsView.locator(".rt-gnew").click();
        await p.locator(".row-menu .rm-item").nth(1).click(); // its menu's Standard
        const name = groupsView.locator(".rt-gedit input").first();
        await name.fill("Typed");
        assert.equal(await p.evaluate(() => !!magpie.call("routing", "dirty")), true, "the editor holds a change");
        await side(p, engine, -1);
        const ask = p.getByRole("alertdialog");
        await ask.waitFor();
        await side(p, engine, -1); // a second press while it asks takes nothing
        await p.keyboard.press("Escape");
        await ask.waitFor({ state: "detached" });
        assert.equal(await groupsView.isVisible(), true, "kept: still on the groups");
        assert.equal(await name.inputValue(), "Typed", "the change is kept");
        await side(p, engine, 1);
        assert.equal(await groupsView.isVisible(), true, "nothing to go forward to");

        // Discard: back on Routing; Forward: the groups again, the way back with them
        await side(p, engine, -1);
        await ask.waitFor();
        await ask.locator("button").last().click();
        await routingView.waitFor({ state: "visible" });
        assert.equal(await groupsView.isHidden(), true);
        await side(p, engine, 1);
        await back.waitFor({ state: "visible" });
        await side(p, engine, -1);
        await routingView.waitFor({ state: "visible" });
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });

  test(engine + ": the header's Back after a link into a setting, by the mouse", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      await t.test(lang, async () => {
        const { p, ctx, errors } = await open(browser, lang, "http://magpie.test/?view=usage");
        const navBack = p.locator("#navBack"), go = p.locator("#quotaHead #usageToSet");
        await go.waitFor();
        await ready(p);
        await go.click();
        await p.locator("#view-settings #setPage-usage #quotaLeftRow.flash").waitFor();
        await navBack.waitFor();
        await side(p, engine, -1);
        await p.locator("#view-usage").waitFor({ state: "visible" });
        assert.equal(await navBack.isVisible(), false, "gone once back");
        await side(p, engine, 1);
        await p.locator("#view-settings").waitFor({ state: "visible" });
        await navBack.waitFor();
        assert.equal(await p.evaluate(() => setShown), "usage", "the part it came from");
        await navBack.click(); // the header's own click still goes back
        await p.locator("#view-usage").waitFor({ state: "visible" });
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
