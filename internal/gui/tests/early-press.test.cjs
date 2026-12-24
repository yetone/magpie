// Run with Node's test runner and Playwright on the module path; see README.md.
// The header is drawn before app.js is there: over a slow link to
// `magpie web`, or on a slow computer, a page's button or Find pressed
// meanwhile had nobody to hear it, and the press was gone. The last one is
// kept (layout.js) and done once the pages are there (start.js), over the
// page the address names, which names the pressed one from then on. Not when
// anything else was pressed or typed after it, it is 5s old, or a link opened
// the window on something to confirm. The scripts are held until the press is
// made, not for a time, and the page's clock stands still until it has loaded.
// No backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const types = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" };

// held: a script's path → a promise its reply waits for
function serve(web, held) {
  return async (route) => {
    const { pathname } = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"en",theme:"light",web:${web}};` });
    if (pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang: "en", theme: "light" } });
    if (pathname === "/api/settings") return json({ lang: "en", theme: "light", version: "0.1.7352", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425", lanURLs: [], visionModels: [], imageGenModels: [], workbuddyCheckins: [] });
    if (pathname === "/api/usage/quotas") return json([]);
    if (pathname === "/api/groups") return json({ groups: [], models: [] });
    if (pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    // what the links that ask are about
    if (pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.4.2", plugins: [], movable: [] });
    if (pathname === "/api/plugins/listings") return json({ listings: [] });
    if (pathname === "/api/plugins/search") return json({ hits: [] });
    if (pathname === "/api/plugins/github") return json({ repos: [] });
    if (pathname === "/api/import/early") return json({ provider: { id: "early-relay", name: "Early Relay", chat: "https://early-relay.example/v1", key: "sk-fixture-early", models: ["gpt-6"] } });
    if (pathname === "/api/quit") return json({ agents: [{ id: "codex", name: "Codex", icon: "generic" }] });
    if (pathname.startsWith("/api/")) return json({});
    await held[pathname];
    const file = path.join(assets, pathname === "/" ? "index.html" : pathname);
    return route.fulfill({ body: await fs.readFile(file), contentType: types[path.extname(file)] }).catch(() => {});
  };
}

const NAV = (v) => `#nav button[data-view="${v}"]`;
const APP = "/app.js", START = "/start.js";
// a real press on what is drawn there. Not locator.click(): it waits for two
// frames, and WebKit may draw none in a window while app.js is held
async function press(page, button) {
  const at = await page.waitForFunction((q) => {
    const b = document.querySelector(q), r = b?.getBoundingClientRect(), x = r && r.x + r.width / 2, y = r && r.y + r.height / 2;
    return r?.width && document.elementFromPoint(x, y)?.closest("button") === b && { x, y };
  }, button, { polling: 50 });
  const { x, y } = await at.jsonValue();
  await page.mouse.click(x, y);
}
const key = (button, k) => async (page) => { await page.locator(button).focus(); await page.keyboard.press(k); };
const beside = (page) => page.mouse.click(195, 500);
const type = (page) => page.keyboard.press("a");
const later = (page) => page.evaluate(() => { window.testAge = 5000; });
// what is done while a script is held (a button's selector is pressed), with
// the page kept from last time or the address's (at), and the page it ends on;
// asks: what the address's link has to confirm. app: a link the app alone makes
const cases = [
  { name: "Settings", acts: ["#prefs"], on: "settings" },
  { name: "Settings, Enter on it", acts: [key("#prefs", "Enter")], on: "settings" },
  { name: "Providers, Space on it", acts: [key(NAV("providers"), " ")], on: "providers" },
  { name: "Providers, Usage kept", kept: "usage", acts: [NAV("providers")], on: "providers" },
  { name: "Providers then Agents, Usage kept", kept: "usage", acts: [NAV("providers"), NAV("agents")], on: "agents" },
  { name: "Find", acts: ["#find"], on: "settings", find: true },
  { name: "nothing, Usage kept", kept: "usage", acts: [], on: "usage" },
  { name: "Settings, then a press beside it", acts: ["#prefs", beside], on: "agents" },
  { name: "Settings, then a key", acts: ["#prefs", type], on: "agents" },
  { name: "Settings, 5s before the page is there", acts: ["#prefs", later], on: "agents" },
  { name: "Providers, a reload with the address naming Usage", at: "?view=usage", reload: true, acts: [NAV("providers")], on: "providers" },
  { name: "Agents, the address naming Usage", at: "?view=usage", acts: [NAV("agents")], on: "agents" },
  { name: "Settings, the address naming a provider's editor", at: "?view=providers&edit=early", acts: ["#prefs"], on: "settings" },
  { name: "Find, the address naming Usage", at: "?view=usage", acts: ["#find"], on: "settings", find: true },
  { name: "nothing, the address naming Usage", at: "?view=usage", acts: [], on: "usage" },
  { name: "Settings, then a key, the address naming Usage", at: "?view=usage", acts: ["#prefs", type], on: "usage" },
  { name: "Settings, a plugin's link", at: "?view=plugins&plugin=opencode-early", acts: ["#prefs"], on: "plugins", asks: "opencode-early" },
  { name: "Find, a plugin's link", at: "?view=plugins&plugin=opencode-early", acts: ["#find"], on: "plugins", asks: "opencode-early" },
  { name: "Settings, a provider's link", at: "?view=providers&import=early", acts: ["#prefs"], on: "providers", asks: "Early Relay" },
  { name: "Settings, Quit asked", app: true, at: "?ask=quit", acts: ["#prefs"], on: "agents", asks: "Quit magpie?" },
  { name: "Providers, Uninstall asked", app: true, at: "?view=settings&tab=about&uninstall=1", acts: [NAV("providers")], on: "settings", asks: "Uninstall magpie?" },
  { name: "Save current, which opens a field to type in", acts: ["#save"], on: "agents" },
  { name: "Settings with app.js there, Usage kept", hold: START, kept: "usage", acts: ["#prefs"], on: "settings" },
  { name: "Find with app.js there", hold: START, acts: ["#find"], on: "settings", heard: true },
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [where, width, web] of [["window", 1100, false], ["phone's browser", 390, true]]) {
    test(`${engine} ${where}: pressed before the page is ready`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const c of cases) if (!web || !c.app) await t.test(c.name, async (t) => {
        const context = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(30000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], held = {};
        recordNavigationErrors(page, engine, errors);
        const hold = c.hold || APP;
        let letGo;
        const until = new Promise((r) => { letGo = r; });
        if (!c.reload) held[hold] = until;
        t.after(async () => { letGo(); await context.close(); });
        await page.route("**/*", serve(web, held));
        await page.addInitScript((kept) => {
          if (kept) localStorage.setItem("magpie.lastView", kept);
          const now = performance.now.bind(performance), t0 = now();
          window.testAge = 0;
          performance.now = () => document.readyState === "complete" ? now() : t0 + window.testAge;
        }, c.kept);

        await page.goto("http://magpie.test/" + (c.at || ""), { waitUntil: c.reload ? "load" : "commit" });
        if (c.reload) {
          await page.waitForFunction(() => load.done && !document.querySelector("#view-usage").hidden);
          held[hold] = until;
          await page.reload({ waitUntil: "commit" });
        }
        await page.locator("#prefs").waitFor();
        if (hold === START) await page.waitForFunction(() => window.openSettings && document.querySelector("#prefs").onclick, null, { polling: 50 });
        else assert.equal(await page.evaluate(() => typeof window.openSettings), "undefined", "app.js is held");
        for (const a of c.acts) await (typeof a === "string" ? press(page, a) : a(page));
        // app.js has done it already: left again, the search isn't gone into twice
        if (c.heard) {
          await page.waitForFunction(() => document.activeElement?.id === "setQ", null, { polling: 50 });
          await page.evaluate(() => document.activeElement.blur());
        }
        letGo();
        await page.waitForLoadState("load");

        await page.waitForFunction((v) => !document.querySelector("#view-" + v).hidden, c.on);
        // past what the start does after it: the page still there, one shown
        await page.waitForFunction(() => load.done);
        const asking = page.locator("#modal, dialog").filter({ hasText: c.asks || "" });
        if (c.asks) await asking.waitFor();
        const now = await page.evaluate(async () => (await import("/profilesave.js"), {
          shown: [...document.querySelectorAll("[id^=view-]")].filter((v) => !v.hidden).map((v) => v.id.slice(5)),
          view: new URLSearchParams(location.search).get("view"), edit: new URLSearchParams(location.search).get("edit"),
          find: document.activeElement?.id === "setQ",
          saving: !!document.querySelector(".profiles > .chip-input"),
        }));
        assert.deepEqual(now, { shown: [c.on], view: c.on === "agents" ? null : c.on, edit: null, find: !!c.find, saving: false });
        // and the page the next window opens on
        if (c.on !== "agents" || c.kept) assert.equal(await page.evaluate(() => localStorage.getItem("magpie.lastView")), c.on);
        // the address agrees: a reload comes back to it
        if (c.asks) assert(await asking.isVisible(), "still asking");
        else if (c.at) {
          await page.reload();
          await page.waitForFunction((v) => load.done && !document.querySelector("#view-" + v).hidden, c.on);
        }
        assert.deepEqual(errors, []);
      });
    });
  }
}
