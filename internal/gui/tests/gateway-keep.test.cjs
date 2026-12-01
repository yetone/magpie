// Run with Node's test runner and Playwright on the module path; see README.md.
// How long, and how much of the disk, the gateway conversations magpie
// records are kept (wangdepan on X): two rows under Settings › Privacy's
// Advanced, folded while both are the defaults (7 days, 256 MiB). Each is
// one of magpie's menus, days with Forever and size with No limit; a pick
// saves only its own key, a value set some other way (magpie settings
// set) is in its menu too and opens the fold, and the Sessions page's
// recording card and trash note say what was chosen. Every language,
// Chromium and WebKit, at 1100 and 420 wide, nothing past the window's edge.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const at = (min) => new Date(Date.now() - min * 60e3).toISOString();

function serve(lang, settings, saved) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false,textSize:100};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") {
        const b = req.postDataJSON();
        saved.push(b);
        Object.assign(settings, b);
      }
      return json(settings);
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [] });
    if (url.pathname === "/api/sessions/reads") return json({ asked: true, all: true, found: [], gateway: false });
    if (url.pathname === "/api/sessions/manage") {
      const rows = [{ agent: "claude", id: "s1", title: "rename foo to bar", start: at(10), last: at(5), models: [], size: 10, messages: 2, read_only: true, transcript: true, gateway: true }];
      const trash = [{ agent: "claude", id: "s2", title: "an old one", deleted: at(3), size: 10, gateway: true }];
      return json({ agents: [{ agent: "claude", count: 1, deletable: true, name: "Claude Code", icon: "claude" }], agent: "claude", sessions: rows, terminal: false, trash, trashDir: "/trash", recording: true, recorded: true, keepDays: settings.gatewayKeepDays || 0, keepMB: settings.gatewayKeepMB || 0, reads: { asked: true, all: true, found: [] } });
    }
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const NEW = ["Keep recorded gateway conversations", "Disk space for recorded gateway conversations", "Forever",
  "for up to {days} ({size})", "for up to {days}, with no size limit", "with no time limit, up to {size}", "with no time or size limit",
  "On: what agents send through the gateway, and the replies, are kept on this computer only, {keep}, to read under each gateway session",
  "Off: gateway sessions show only what they used. Turned on, their text is kept on this computer only, {keep}",
  "Prompts, replies and tool results may contain private code and files. Store them on this server {keep}? Recognized secrets are masked, but this is not a privacy guarantee.",
  "Conversations magpie recorded through the gateway still expire after {days} here, and Delete saved conversations… erases them too.",
  "Conversations magpie recorded through the gateway are kept here too until you erase them, and Delete saved conversations… erases them too."];

const fits = (page) => page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth + 1);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}: how long and how much recorded gateway conversations are kept`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const open = async (settings, saved, view) => {
          const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(6000);
          page.setDefaultNavigationTimeout(60000);
          page.errors = [];
          page.on("pageerror", (e) => { if (engine === "webkit" && /due to access control checks/.test(e.message)) return; page.errors.push(e.message); });
          await page.route("**/*", serve(lang, settings, saved));
          await watchSettingsReads(page);
          await page.goto("http://magpie.test/?view=" + view);
          return page;
        };
        const tr = (page, s, v) => page.evaluate(([s, v]) => t(s, v), [s, v]);
        // scrolled to with the wheel, as a reader does: the page puts back a
        // scroll no reader asked for (click-scroll.test.cjs)
        const reveal = async (page, loc) => {
          await page.mouse.move(width / 2, 300);
          await loc.waitFor();
          for (let i = 0; i < 40; i++) {
            const y = (await loc.boundingBox())?.y ?? 9999;
            if (y > 60 && y < 600) break;
            await page.mouse.wheel(0, y > 600 ? 200 : -200);
            await page.waitForFunction(() => new Promise(requestAnimationFrame).then(() => true));
          }
          await loc.click();
        };
        const base = () => ({ lang, theme: "light", gatewayOn: false, sessionReads: { asked: true, all: true }, lanURLs: [], fx: { rate: 7.2, at: new Date().toISOString() } });

        // the defaults: folded, 7 days and 256 MiB
        let settings = base(), saved = [];
        let page = await open(settings, saved, "settings&tab=privacy");
        await settingsDrawn(page);
        if (lang !== "en") {
          const missing = await page.evaluate(([lang, keys]) => keys.filter((k) => !I18N[lang]?.[k]), [lang, NEW]);
          assert.deepEqual(missing, [], `every new string has its ${lang}`);
        }
        const fold = page.locator("#privacyMore");
        assert.equal(await fold.evaluate((d) => d.open), false, "folded while both are the defaults");
        await reveal(page, fold.locator("summary"));
        const days = page.locator("#gatewayKeepDaysRow .pref-pick"), size = page.locator("#gatewayKeepMBRow .pref-pick");
        await days.waitFor();
        assert.equal((await page.locator("#gatewayKeepDaysRow .name").textContent()).trim(), await tr(page, "Keep recorded gateway conversations"));
        assert.equal((await days.textContent()).trim(), await tr(page, "{n} days", { n: 7 }));
        assert.equal((await size.textContent()).trim(), "256 MiB");
        assert(await fits(page), "Settings fits");
        for (const b of [days, size]) {
          const bb = await b.boundingBox();
          assert(bb.x >= 0 && bb.x + bb.width <= width + 1, "the menu button inside the window");
        }

        // days: Forever, saved alone
        await reveal(page, days);
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        const names = await menu.locator(".pm-name").allTextContents();
        assert.deepEqual(names, [await tr(page, "1 day"), ...await Promise.all([3, 7, 14, 30, 90, 365].map((n) => tr(page, "{n} days", { n }))), await tr(page, "Forever")]);
        const mb = await menu.boundingBox();
        assert(mb.x >= 0 && mb.x + mb.width <= width + 1, "the menu inside the window");
        await menu.locator(".pm-item").filter({ has: page.locator(".pm-name", { hasText: await tr(page, "Forever") }) }).click();
        for (let i = 0; i < 50 && !saved.length; i++) await page.waitForTimeout(50);
        assert.equal(saved.length, 1, "one save");
        assert.equal(saved[0].gatewayKeepDays, -1);
        assert(!("gatewayKeepMB" in saved[0]), "the size isn't sent with the days");
        await page.locator("#gatewayKeepDaysRow .pref-pick").filter({ hasText: await tr(page, "Forever") }).waitFor();

        // size: No limit
        await reveal(page, page.locator("#gatewayKeepMBRow .pref-pick"));
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".pm-name").allTextContents(), ["64 MiB", "256 MiB", "1 GiB", "4 GiB", "16 GiB", await tr(page, "No limit")]);
        await menu.locator(".pm-item").filter({ has: page.locator(".pm-name", { hasText: await tr(page, "No limit") }) }).click();
        for (let i = 0; i < 50 && saved.length < 2; i++) await page.waitForTimeout(50);
        assert.equal(saved.length, 2, "a second save");
        assert.equal(saved[1].gatewayKeepMB, -1);
        await page.locator("#gatewayKeepMBRow .pref-pick").filter({ hasText: await tr(page, "No limit") }).waitFor();
        assert.equal(await page.locator("#privacyMore").evaluate((d) => d.open), true, "still open");
        assert.deepEqual(page.errors, []);

        // the Sessions page says it: no time or size limit, and the trash
        // keeps them until erased
        page = await open(settings, [], "sessions");
        await page.locator(".sm-record-sub").waitFor();
        const keep = await tr(page, "with no time or size limit");
        assert.equal((await page.locator(".sm-record-sub").textContent()).trim(),
          await tr(page, "On: what agents send through the gateway, and the replies, are kept on this computer only, {keep}, to read under each gateway session", { keep }));
        await page.locator(".sm-head .sm-trash-btn").click();
        assert.equal((await page.locator(".sm-gw-trash-note").textContent()).trim(),
          await tr(page, "Conversations magpie recorded through the gateway are kept here too until you erase them, and Delete saved conversations… erases them too."));
        assert(await fits(page), "the Sessions page fits");
        assert.deepEqual(page.errors, []);

        // a value set from the command line: the fold opens on it, and its
        // menu has it in order
        settings = { ...base(), gatewayKeepDays: 45, gatewayKeepMB: 2048 };
        page = await open(settings, [], "settings&tab=privacy");
        await settingsDrawn(page);
        await page.locator("#gatewayKeepDaysRow .pref-pick").waitFor();
        assert.equal(await page.locator("#privacyMore").evaluate((d) => d.open), true, "open on a value that isn't the default");
        assert.equal((await page.locator("#gatewayKeepDaysRow .pref-pick").textContent()).trim(), await tr(page, "{n} days", { n: 45 }));
        assert.equal((await page.locator("#gatewayKeepMBRow .pref-pick").textContent()).trim(), "2 GiB");
        await reveal(page, page.locator("#gatewayKeepDaysRow .pref-pick"));
        await page.locator(".proto-menu").waitFor();
        const got = await page.locator(".proto-menu .pm-name").allTextContents();
        assert.equal(got.indexOf(await tr(page, "{n} days", { n: 45 })), got.indexOf(await tr(page, "{n} days", { n: 30 })) + 1, got.join(" | "));
        await page.keyboard.press("Escape");
        page = await open(settings, [], "sessions");
        await page.locator(".sm-record-sub").waitFor();
        const words = await tr(page, "for up to {days} ({size})", { days: await tr(page, "{n} days", { n: 45 }), size: "2 GiB" });
        assert((await page.locator(".sm-record-sub").textContent()).includes(words), "the card names 45 days and 2 GiB");
        await page.locator(".sm-head .sm-trash-btn").click();
        assert.equal((await page.locator(".sm-gw-trash-note").textContent()).trim(),
          await tr(page, "Conversations magpie recorded through the gateway still expire after {days} here, and Delete saved conversations… erases them too.", { days: await tr(page, "{n} days", { n: 45 }) }));
        assert.deepEqual(page.errors, []);
      });
    }
  }
}
