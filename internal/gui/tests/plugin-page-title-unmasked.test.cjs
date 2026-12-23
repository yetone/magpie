// Run with Node's test runner and Playwright on the module path; see README.md.
// Hide accounts hides accounts, not what the window's pages are called
// (#10475: light-cheng's account is named Light, and a plugin page's title,
// "Light Decision 决策配置", read as stand-in letters in the sidebar and the
// top bar). A page is named by its plugin or by magpie: its tab, the
// header, the screen reader's heading, its frame's tooltip, Settings'
// Sidebar pages, More features and Finder all say it, while the same word
// is hidden where it is the account's, the provider named in the header
// among them. From ggbdpq's test. Chromium and WebKit, English and Chinese.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const TITLE = "Light Decision 决策配置", ACCOUNT = "Light", PAGE = "light-decision";
const USAGE = { en: "Usage", zh: "用量" };

function serve(lang, off) {
  const settings = {
    lang, theme: "light", version: "0.1.400", gateway: "http://127.0.0.1:3425", visionModels: [], imageGenModels: [], lanURLs: [],
    useFor: ["own"], useForChosen: true, useForShown: [], useForHidden: off, useForBack: [],
  };
  // a second account called what a built-in page is
  const logins = [{ user: ACCOUNT, active: true, on: true }, { user: USAGE[lang], on: true }];
  const providers = {
    providers: [
      { id: "codex", name: "Codex", icon: "openai", models: [], agents: [], key: {}, account: { agent: "codex", agentName: "Codex", agentIcon: "openai", user: ACCOUNT, logins } },
      { id: "light", name: "Light", icon: "generic", custom: true, hideWords: ["Light"], baseURL: "https://relay.example/v1", models: [], agents: [], key: { set: true } },
    ],
    presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [],
  };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true,useForHidden:${JSON.stringify(off)},useForBack:[]};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/plugin-panels") return json([]);
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugin-pages") return json([{ spec: "/x/light", key: PAGE, name: "Light Decision", title: TITLE, titles: {}, reads: [], url: "/_magpie/plugin/light/page.html" }]);
    if (url.pathname.startsWith("/_magpie/")) return route.fulfill({ contentType: "text/html", body: "<!doctype html><p>page</p>" });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: Hide accounts leaves what a page is called in sight`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const open = async (view, off = []) => {
        const context = await browser.newContext({ viewport: { width: 1100, height: 760 }, reducedMotion: "reduce" });
        await context.addInitScript(() => { try { localStorage.setItem("magpie.maskEmails", "1"); localStorage.setItem("magpie.navLayout", "side"); } catch {} });
        const page = await context.newPage();
        page.setDefaultTimeout(15000);
        page.setDefaultNavigationTimeout(60000);
        page.errors = [];
        page.on("pageerror", (e) => page.errors.push(e.message));
        await page.route("**/*", serve(lang, off));
        await page.goto("http://magpie.test/?view=" + view);
        await page.locator(`#nav button[data-view="${PAGE}"]`).waitFor();
        // the names to hide are read: the same word elsewhere on this page is hidden
        await page.evaluate((word) => {
          const d = document.createElement("div");
          d.id = "sample";
          d.textContent = word;
          document.querySelector("main, body").append(d);
        }, ACCOUNT);
        await page.waitForFunction((a) => document.querySelector("#sample .pii")?.dataset.raw === a, ACCOUNT);
        return page;
      };
      // what a place says, and what of it is hidden
      const said = (page, sel) => page.locator(sel).first().evaluate((e) => ({ text: e.textContent.trim(), hidden: [...e.querySelectorAll(".pii")].map((x) => x.dataset.raw) }));
      const whole = async (page, sel, text) => assert.deepEqual(await said(page, sel), { text, hidden: [] }, sel);

      let page = await open(PAGE, ["usage"]);
      const tab = `#nav button[data-view="${PAGE}"]`;
      await whole(page, tab, TITLE);
      await whole(page, "#crumb b", TITLE);
      await whole(page, "#pageTitle", TITLE);
      await page.locator("iframe.plugin-frame").waitFor({ state: "attached" });
      assert.equal(await page.locator("iframe.plugin-frame").getAttribute("title"), TITLE);

      // More features names the pages left out, one of them as an account is
      await page.locator(".uf-more-h").click();
      await whole(page, '.uf-more-row[data-view="usage"] .uf-more-n', USAGE[lang]);

      // the account and the provider are still hidden, in the header too
      await page.locator('#nav button[data-view="providers"]').click();
      await page.waitForFunction((a) => document.querySelector(`#view-providers .pii[data-raw="${a}"]`), ACCOUNT);
      assert.equal(await page.evaluate((a) => document.querySelector("#view-providers").innerText.includes(a), ACCOUNT), false, "hidden on its provider's row");
      await page.locator('#providers .row[data-id="light"]').click();
      await page.locator("#crumb .crumb-up").waitFor();
      assert.deepEqual((await said(page, "#crumb b")).hidden, [ACCOUNT], "the provider's name in the header is hidden");
      await whole(page, tab, TITLE);
      assert.deepEqual(page.errors, []);
      await page.context().close();

      page = await open("settings");
      const pick = page.locator(".nav-pages-pick");
      await pick.waitFor();
      await reach(page, pick);
      await pick.click();
      await whole(page, `.pm-item[data-v="${PAGE}"] .pm-name`, TITLE);
      await page.keyboard.press("Escape");
      await page.locator("#setQ").fill(USAGE[lang]);
      await whole(page, '#setElse .find-row[data-key="usage"] .name', USAGE[lang]);
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });
  }
}
