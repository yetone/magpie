// Run with Node's test runner and Playwright on the module path; see README.md.
// magpie web on a phone and a tablet (gaubeebangeel on X). More listed only
// the pages past the bar's four, so a page's own tabs (the Library's Skills,
// Settings' Network) were a page and a menu away, and an iPad held upright
// had a phone's tab bar though the sidebar fit. Now More is the whole map,
// as the sidebar is: every page in the sidebar's groups, the bar's too, and
// each page's own tabs under it, before the page was ever opened, in a list
// that scrolls past the window's height; a pick opens that page on that tab.
// A touch screen wider than a phone keeps the sidebar, upright or on its
// side, and a phone on its side keeps its tab bar. In every language, in
// Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const HOME = "/Users/me";
// an agent on this computer: the Library's every tab
const claude = { id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude/mcp.json` };
const lib = { dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME, agents: [claude], instructions: { agents: [], sets: [] }, servers: [], foundServers: [], projects: [], foundSkills: [], skills: [], problems: [], hooks: [] };

function serve(lang, cards) {
  const demo = { id: "demo", name: "Demo", host: "demo.test", icon: "generic", models: [], agents: [], key: { set: true, masked: "…" } };
  const providers = { providers: cards ? [demo] : [], presets: [], excluded: [], gateway: { running: true, window: true } };
  const listings = cards ? [{ package: "demo-auth", name: "Demo", providers: ["demo"], community: true, summary: { en: "Example" } }] : [];
  const root = "/_magpie/plugin/" + "a".repeat(32) + "/";
  const office = { spec: "/x/office", name: "office", key: "plugin-office", title: "Agent Office", reads: [], url: root + "index.html" };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light", redact: true } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/settings") return json({ lang, theme: "light", web: true });
    if (url.pathname === "/api/library") return json(lib);
    if (/^\/api\/library\/(rtk|bili)$/.test(url.pathname)) return json({ path: "", version: "", url: "", agents: [{ id: "claude", name: "Claude Code", icon: "", on: false }] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/plugins/market") return json({ listings, state: { bun: true, bunVersion: "1.3.0", plugins: [], picker: false } });
    if (url.pathname === "/api/plugins/listings") return json({ listings });
    if (url.pathname === "/api/plugin-pages") return json(cards ? [office] : []);
    if (url.pathname === office.url) return route.fulfill({ contentType: "text/html", body: '<script src="_magpie/bridge.js"></script><p>Agent Office</p>' });
    if (url.pathname === root + "_magpie/bridge.js") return route.fulfill({ contentType: "text/javascript", path: path.join(__dirname, "../pagebridge.js") });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// a touch screen of this size: a phone's, a tablet's
async function open(browser, lang, width, height, view = "agents", cards = false) {
  const context = await browser.newContext({ viewport: { width, height }, hasTouch: true, isMobile: browser.browserType().name() === "chromium", reducedMotion: "reduce" });
  const page = await context.newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  page.errors = [];
  page.on("pageerror", (e) => page.errors.push(e.message));
  await page.route("**/*", serve(lang, cards));
  await page.goto("http://magpie.test/?view=" + view);
  await page.waitForSelector("#view-" + view, { state: "visible" });
  await page.waitForFunction(() => document.querySelector("#nav .nav-more") || document.body.classList.contains("side-nav"));
  return page;
}

const STRIP = { library: "#view-library .lib-tabs", usage: "#usageTab", plugins: "#view-plugins .lib-tabs", settings: "#setTabs" };
// a page's tabs as its strip draws them, counts left off
const stripTabs = (page, v) => page.$$eval(STRIP[v] + " > button", (bs, v) => bs.filter((b) => !b.hidden).map((b) => ({ id: v === "settings" ? b.dataset.set : b.dataset.seg, name: b.textContent.trim().split(" · ")[0] })), v);
// More's rows, in order: a group's name, a page, a page's tab
const moreRows = (page) => page.$$eval(".nav-more-menu > :is(.nm-head, .pm-item)", (es) => es.map((e) => e.matches(".nm-head") ? { head: e.textContent.trim() } : { v: e.dataset.v, name: e.querySelector(".pm-name").textContent.trim(), sub: e.classList.contains("nm-sub") }));
async function openMore(page) {
  await page.locator("#nav .nav-more").tap();
  await page.locator(".nav-more-menu").waitFor({ state: "visible" });
}
async function pick(page, key) {
  await openMore(page);
  await page.locator(`.nav-more-menu .pm-item[data-v="${key}"]`).tap();
  const [v, id] = key.split(":");
  await page.waitForSelector("#view-" + v, { state: "visible" });
  const sel = `${STRIP[v]} > button[data-${v === "settings" ? "set" : "seg"}="${id}"].on`;
  await page.waitForSelector(sel, { state: "attached" });
  assert.equal(await page.locator(".nav-more-menu").count(), 0, "the menu closes");
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const launch = () => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  test(`${engine}: dismissing More reveals the latest provider refresh`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    const page = await open(browser, "en", 320, 480, "providers", true);
    const name = page.locator("#providers .name").first();
    await name.waitFor();
    await openMore(page);
    await page.evaluate(() => {
      for (const label of ["First", "Latest"]) {
        providers.providers[0].name = label;
        renderProviders();
      }
    });
    assert.ok(await page.locator(".nav-more-menu").isVisible());
    assert.equal(await name.textContent(), "Demo");
    await page.keyboard.press("Escape");
    assert.equal(await page.locator(".nav-more-menu").count(), 0);
    assert.equal(await name.textContent(), "Latest");
    assert.deepEqual(page.errors, []);
  });
  for (const [from, to, card] of [["providers", "sessions", ".row.provider"], ["plugins", "plugin-office", ".pm-card"]]) {
    for (const change of ["refresh", "scroll"]) test(`${engine}: a tap in More over ${from} survives a background ${change}`, async (t) => {
      const browser = await launch();
      t.after(() => browser.close());
      const page = await open(browser, "zh", 390, 664, from, true);
      await page.locator("#nav [data-view=plugin-office]").waitFor({ state: "attached" });
      await page.locator(card).first().waitFor();
      if (change === "refresh") await page.evaluate(() => loadProviders());
      await openMore(page);
      // Put the row over a real card. A refresh can finish between the
      // press and the browser's click, even after leaving Providers.
      const point = await page.evaluate(({ card, from, to, change }) => {
        const box = document.querySelector(".nav-more-menu"), row = box.querySelector(`[data-v="${to}"]`);
        const under = document.querySelector(card), r = under.getBoundingClientRect();
        box.scrollTop += row.getBoundingClientRect().top + row.offsetHeight / 2 - (r.top + r.height / 2);
        const b = row.getBoundingClientRect(), x = Math.round(b.left + b.width / 3);
        const y = Math.round((Math.max(b.top, r.top) + Math.min(b.bottom, r.bottom)) / 2);
        const hit = document.elementsFromPoint(x, y);
        if (!row.contains(hit[0]) || !hit.includes(under)) throw Error("the row must overlap the card");
        row.addEventListener("touchstart", () => {
          window.pressedRow = row.dataset.v;
          if (change === "refresh") {
            providers.providers[0].name = "Updated";
            renderProviders();
            // the Providers list isn't drawn under another page (d9b2bca6cd)
            window.nameDuringPress = from === "providers" ? document.querySelector("#providers .name").textContent : "";
          } else document.body.dispatchEvent(new Event("scroll"));
        }, { once: true });
        return { x, y };
      }, { card, from, to, change });
      await page.touchscreen.tap(point.x, point.y);
      assert.equal(await page.evaluate(() => window.pressedRow), to, "touch started on the intended row");
      await page.waitForSelector(`#view-${to}:visible, #modal:visible`);
      assert.equal(await page.locator("#modal").isVisible(), false, "the tap opened the card underneath More");
      assert.ok(await page.locator("#view-" + to).isVisible());
      if (to === "plugin-office") await page.frameLocator("#view-plugin-office iframe").getByText("Agent Office").waitFor();
      assert.equal(await page.locator(".nav-more-menu").count(), 0);
      if (change === "refresh") {
        // Even with More still open, replacing the visible row during
        // the press can cost Safari the click after touchend.
        assert.equal(await page.evaluate(() => window.nameDuringPress), from === "providers" ? "Demo" : "");
        // The list is as last told where it is drawn: at once under the
        // Providers page left just now, else as that page is opened, before
        // it is asked for again.
        assert.equal(await page.evaluate((from) => {
          if (from !== "providers") show("providers");
          return document.querySelector("#providers .name").textContent;
        }, from), "Updated");
      }
      assert.deepEqual(page.errors, []);
    });
  }
  for (const lang of LANGS) {
    test(`${engine} ${lang}: More lists every page and each page's tabs, scrolls, and opens a tab`, async (t) => {
      const browser = await launch();
      t.after(() => browser.close());
      const page = await open(browser, lang, 390, 844);
      // no page with tabs opened yet but Settings, whose strip is the window's
      for (const v of ["library", "usage", "plugins"]) assert.equal((await stripTabs(page, v)).length, 0, v + " isn't drawn yet");
      await openMore(page);
      const rows = await moreRows(page);
      // every page, the bar's too, in the sidebar's groups, Settings last
      const want = await page.$$eval("#nav > :is(.nav-gl, button[data-view])", (es) => {
        const out = [];
        let group = "";
        for (const e of es) {
          if (e.matches(".nav-gl")) { group = e.textContent.trim(); continue; }
          if (e.hidden || e.dataset.replaced) continue;
          if (group) { out.push({ head: group }); group = ""; }
          out.push({ v: e.dataset.view, name: e.textContent.trim() });
        }
        return out;
      });
      const pages = rows.filter((r) => !r.sub).map((r) => (r.head !== undefined ? { head: r.head } : { v: r.v, name: r.name }));
      assert.deepEqual(pages.slice(0, want.length), want, "the pages in the sidebar's groups");
      assert.equal(pages.at(-1).v, "settings", "Settings at the end: " + JSON.stringify(pages.slice(-3)));
      for (const r of rows) if (r.head === undefined) assert.ok(r.v && r.name, "a row with its page and words: " + JSON.stringify(r));
      assert.ok(want.length >= 14, "the groups and every page: " + want.length);
      for (const v of ["library", "artifacts", "groups", "usage", "plugins"]) assert.ok(pages.some((r) => r.v === v), v + " is listed");
      // a page's tabs follow it, as its strip will draw them
      const subs = {};
      for (const r of rows.filter((r) => r.sub)) (subs[r.v.split(":")[0]] ||= []).push({ id: r.v.split(":")[1], name: r.name });
      assert.deepEqual(Object.keys(subs).sort(), ["agents", "library", "plugins", "settings", "usage"]);
      for (const v of Object.keys(subs)) {
        const at = rows.findIndex((r) => r.v === v && !r.sub);
        assert.deepEqual(rows.slice(at + 1, at + 1 + subs[v].length).map((r) => r.v), subs[v].map((s) => v + ":" + s.id), v + "'s tabs under it");
      }
      assert.deepEqual(subs.agents.map((s) => s.id), ["here", "others"], "Agents' This computer and Other computers");
      assert.equal(subs.library.length, 13, "all Library tabs with an agent");
      assert.equal(subs.usage.length, 4);
      assert.equal(subs.plugins.length, 3);
      assert.ok(subs.settings.length >= 6, "Settings' tabs");
      assert.deepEqual(subs.settings, await stripTabs(page, "settings"), "Settings' tabs as its strip has them");
      // taller than the window leaves it: it scrolls, inside the window and over the bar
      const box = await page.$eval(".nav-more-menu", (m) => ({ sh: m.scrollHeight, ch: m.clientHeight, top: m.getBoundingClientRect().top, bottom: m.getBoundingClientRect().bottom, oy: getComputedStyle(m).overflowY }));
      const bar = await page.locator("#nav").boundingBox();
      assert.ok(box.sh > box.ch + 200, "a list longer than its box: " + JSON.stringify(box));
      assert.ok(box.top >= 0 && box.bottom <= bar.y + 1, "inside the window, over the bar: " + JSON.stringify(box));
      assert.equal(box.oy, "auto");
      const last = page.locator(".nav-more-menu .pm-item").last();
      await page.locator(".nav-more-menu").evaluate((m) => { m.scrollTop = m.scrollHeight; });
      const lb = await last.boundingBox();
      assert.ok(lb.y >= box.top - 1 && lb.y + lb.height <= box.bottom + 1, "scrolled, the last row shows: " + JSON.stringify(lb));
      // each row is a finger's
      for (const h of await page.$$eval(".nav-more-menu .pm-item", (es) => es.map((e) => e.getBoundingClientRect().height))) assert.ok(h >= 40, "a row " + h + "px tall");
      await page.keyboard.press("Escape");
      await page.waitForSelector(".nav-more-menu", { state: "detached" });
      // a pick opens that page on that tab, each as the page then draws it
      for (const key of ["library:skills", "usage:sessions", "plugins:discover", "settings:network", "library:hooks"]) {
        await pick(page, key);
        const [v] = key.split(":");
        assert.deepEqual(await stripTabs(page, v), subs[v], v + "'s tabs as More listed them");
      }
      // where the reader is is marked
      await openMore(page);
      assert.deepEqual(await page.$$eval(".nav-more-menu .pm-item.cur", (es) => es.map((e) => e.dataset.v)), ["library:hooks"]);
      await page.keyboard.press("Escape");
      assert.deepEqual(page.errors, []);
    });

    test(`${engine} ${lang}: a tablet's touch screen keeps the sidebar, upright or on its side; a phone on its side keeps the tab bar`, async (t) => {
      const browser = await launch();
      t.after(() => browser.close());
      for (const [w, h] of [[768, 1024], [820, 1180], [1024, 1366], [1024, 768]]) {
        const page = await open(browser, lang, w, h, "library");
        const s = await page.evaluate(() => ({ side: document.body.classList.contains("side-nav"), inSide: !!document.querySelector("#side .side-scroll #nav"), more: !!document.querySelector("#nav .nav-more"), coarse: matchMedia("(pointer: coarse)").matches }));
        assert.ok(s.coarse, "a touch screen");
        assert.deepEqual(s, { side: true, inSide: true, more: false, coarse: true }, `${w}x${h}: the sidebar`);
        const nav = await page.locator("#nav").boundingBox();
        assert.ok(nav.x < 40 && nav.y < h / 2, `${w}x${h}: the pages down the left: ` + JSON.stringify(nav));
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "nothing scrolls sideways");
        assert.deepEqual(page.errors, []);
        await page.context().close();
      }
      for (const [w, h] of [[390, 844], [844, 390]]) {
        const page = await open(browser, lang, w, h);
        assert.equal(await page.evaluate(() => document.body.classList.contains("side-nav")), false, `${w}x${h}: no sidebar`);
        await page.locator("#nav .nav-more").waitFor();
        const bar = await page.locator("#nav").boundingBox();
        assert.ok(bar.y + bar.height >= h - 1, `${w}x${h}: the tab bar at the foot: ` + JSON.stringify(bar));
        assert.deepEqual(page.errors, []);
        await page.context().close();
      }
    });
  }
}
