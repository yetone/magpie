// Run with Node's test runner and Playwright on the module path; see README.md.
// Skydive is a plugin to install (Optional in pluginrt's Manifest,
// assets/pluginown.js): until it is, the sidebar has no Skydive, and
// Plugins › Discover has its card. Install puts its page in the sidebar at
// once and the card's button is Open; Installed has its row, whose Remove
// asks first and takes the page out of the sidebar again, the page itself
// included when it is the one shown. It has no switch in Built-in, and a
// window without its page (a browser's tab, Windows) no card. Every
// language, a narrow window; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const { I18N } = strings();
const types = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" };

const SUB = "ChatGPT sees this Mac's screen, moves the mouse and types, as you ask it to";
const ABOUT = "Installing it adds its page to the sidebar. Nothing sees your screen until you switch Skydive on there.";
const GONE = "It leaves the sidebar and is switched off. Its settings are kept for when you install it again.";
const LANGS = ["en", "zh", "zh-TW", "ja", "de", "ko"];
const say = (lang, s) => (lang === "en" ? s : I18N[lang][s] ?? assert.fail(`${lang} doesn't say ${s}`));

// magpie's side: installed says whether plugins.yml has it, hold keeps a
// change waiting, refuse answers it with an error
function desk({ lang = "en", app = true, installed = false, mine = [] } = {}) {
  const d = { installed, posts: [], hold: null, refuse: "" };
  const list = () => [
    { id: "gateway", name: "Gateway page", sub: "The gateway's state and keys, how to connect a client, its models and recent calls", on: true, chosen: true, source: "default", state: "active", inUse: 0, page: "gateway" },
    { id: "skydive", name: "Skydive", sub: SUB, about: ABOUT, optional: true, on: d.installed, chosen: d.installed, source: d.installed ? "user" : "default", state: d.installed ? "active" : "off", inUse: 0, page: "skydive" },
  ];
  const cur = () => ({ theme: "light", lang, tray: "panel", currency: "usd", textSize: 100, redactWords: [], version: "0.1.400", gateway: "http://127.0.0.1:3425", proxyNow: "none", proxySource: "none", visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [], fx: { rate: 7.2, at: new Date().toISOString() }, builtins: list() });
  d.route = async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data }).catch(() => {});
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: false, ...(app && { skydive: true }), featuresOff: list().filter((f) => !f.on).map((f) => f.id) })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/plugins/builtin") {
      if (req.method() !== "POST") return json(list());
      const a = req.postDataJSON();
      d.posts.push(a);
      await d.hold;
      if (d.refuse) return route.fulfill({ status: 400, json: { error: d.refuse } });
      d.installed = a.on;
      return json(list());
    }
    if (url.pathname.startsWith("/api/skydive")) {
      if (url.searchParams.get("seen")) return new Promise(() => {});
      return json({ available: true, on: false, shown: false, shortcut: "Ctrl+Space", prefs: {}, seq: 1, view: { state: "idle", used: -1, grants: [1, 1, 2], displays: [] } });
    }
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: cur(), fx: cur().fx });
    if (url.pathname === "/api/settings") return json(cur());
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.4.2", plugins: mine, picker: false, movable: [] });
    if (url.pathname === "/api/plugins/listings") return json({ listings: [{ package: "@magpie-community/opencode-sample-auth", name: "Sample sign-in", community: true, summary: { en: "Signs in to a sample" }, npm: { version: "0.1.0", weekly: 900 } }, { package: "@magpie-community/opencode-sample-page", name: "A sample page", community: true, kind: "page", summary: { en: "Adds a page" }, npm: { version: "0.1.0", weekly: 5000 } }] });
    if (url.pathname === "/api/plugins/github") return json({ repos: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    try { await route.fulfill({ body: await fs.readFile(file), contentType: types[path.extname(file)] }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
  return d;
}

async function start(browser, d, width = 1180) {
  const page = await (await browser.newContext({ viewport: { width, height: 820 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(15000);
  page.setDefaultNavigationTimeout(60000);
  page.errors = [];
  page.on("pageerror", (e) => page.errors.push(e.message));
  await page.route("**/*", d.route);
  await page.goto("http://magpie.test/?view=plugins");
  await page.waitForSelector("#view-plugins .pm-card[data-pkg='@magpie-community/opencode-sample-auth']");
  return page;
}
const tab = (page, lang, name) => page.locator(".nav-sub:not(.leaving) .nav-s:visible, #view-plugins .lib-tabs .opt:visible", { hasText: say(lang, name) }).first().click();
const inNav = (page) => page.evaluate(() => { const b = document.querySelector('#nav [data-view="skydive"]'); return !!b && !b.hidden && b.offsetParent !== null; });
const navIs = (page, want) => page.waitForFunction((want) => { const b = document.querySelector('#nav [data-view="skydive"]'); return (!!b && !b.hidden && b.offsetParent !== null) === want; }, want);
const card = (page) => page.locator('#view-plugins .pm-card[data-pkg="magpie:skydive"]');
const row = (page) => page.locator('#view-plugins .pm-row[data-spec="magpie:skydive"]');

for (const engine of process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"]) {
  test(`${engine}: Skydive is a plugin to install`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());

    await t.test("not installed it is nowhere but in Discover; installed, its page is there at once", async () => {
      const d = desk(), page = await start(browser, d);
      assert.equal(await inNav(page), false, "the sidebar has no Skydive");
      await card(page).waitFor();
      assert.equal(await card(page).evaluate((c) => c.parentElement.querySelector(".pm-card") === c && c.parentElement.children.length), 2, "magpie's own is first of the pages");
      assert.equal(await card(page).locator(".pm-act").textContent(), "Install");
      let go;
      d.hold = new Promise((ok) => { go = ok; });
      await card(page).locator(".pm-act").click();
      await card(page).locator(".pm-act.busy", { hasText: "Installing…" }).waitFor();
      assert.equal(await page.locator(".pm-detail").count(), 0, "the button doesn't open the sheet");
      assert.equal(await inNav(page), false, "not before it is installed");
      go();
      await navIs(page, true);
      assert.deepEqual(d.posts, [{ id: "skydive", on: true }]);
      const open = card(page).locator(".pm-act", { hasText: "Open" });
      await open.click();
      await page.waitForFunction(() => document.querySelector("#view-skydive") && !document.querySelector("#view-skydive").hidden);
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("its row in Installed removes it, once asked", async () => {
      const d = desk({ installed: true }), page = await start(browser, d);
      assert.equal(await inNav(page), true);
      await tab(page, "en", "Installed");
      await row(page).waitFor();
      assert.equal(await page.locator("#view-plugins .pm-row").count(), 1, "nothing else is installed");
      await row(page).locator("button", { hasText: "Remove" }).click();
      const ask = page.locator("dialog.action-confirm", { hasText: "Remove Skydive?" });
      await ask.waitFor();
      assert.ok((await ask.textContent()).includes(GONE));
      await ask.locator("button", { hasText: "Cancel" }).click();
      await ask.waitFor({ state: "detached" });
      assert.deepEqual(d.posts, [], "a cancelled one stays");
      assert.equal(await inNav(page), true);
      await row(page).locator("button", { hasText: "Remove" }).click();
      await ask.locator("button", { hasText: "Remove" }).click();
      await navIs(page, false);
      await row(page).waitFor({ state: "detached" });
      assert.deepEqual(d.posts, [{ id: "skydive", on: false }]);
      await tab(page, "en", "Discover");
      await card(page).locator(".pm-act", { hasText: "Install" }).waitFor();
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("its sheet says what it does and what installing starts", async () => {
      const d = desk(), page = await start(browser, d);
      await card(page).locator(".pm-sum").click();
      const sheet = page.locator(".pm-detail");
      await sheet.waitFor();
      const text = await sheet.textContent();
      for (const s of ["Skydive", SUB, ABOUT]) assert.ok(text.includes(s), s);
      await sheet.locator(".pm-act", { hasText: "Install" }).click();
      await sheet.locator(".pm-act", { hasText: "Open" }).waitFor();
      await navIs(page, true);
      await sheet.locator(".pm-act").click();
      await page.waitForFunction(() => document.querySelector("#modal").hidden && !document.querySelector("#view-skydive").hidden);
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("one magpie couldn't install says so and stays out", async () => {
      const d = desk(), page = await start(browser, d);
      d.refuse = "plugins.yml: line 3: did not find expected key";
      await card(page).locator(".pm-act").click();
      await page.waitForFunction((s) => document.body.textContent.includes(s), d.refuse);
      await card(page).locator(".pm-act:not(.busy)", { hasText: "Install" }).waitFor();
      assert.equal(await inNav(page), false);
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("no switch in Built-in, a search finds it, and Settings' search leads to its card", async () => {
      const d = desk(), page = await start(browser, d);
      const q = page.locator('#view-plugins input[type="search"], #view-plugins input[type="text"]').first();
      await q.fill("skydive");
      await page.waitForFunction(() => document.querySelectorAll("#view-plugins .pm-card:not(.ghost)").length === 1);
      assert.equal(await card(page).count(), 1);
      await q.fill("");
      await tab(page, "en", "Built-in");
      await page.waitForSelector("#builtinList .feat-row");
      assert.deepEqual(await page.$$eval("#builtinList .feat-row", (all) => all.map((r) => r.dataset.id)), ["gateway"]);
      await page.evaluate(() => show("settings"));
      await page.locator("#setQ").fill("skydive");
      const found = page.locator('#setFeats .feat-find[data-id="skydive"]');
      await found.waitFor();
      assert.equal(await found.locator(".sub").textContent(), SUB, "it isn't one switched off");
      await found.locator("button").click();
      await card(page).waitFor();
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("a window without its page has no card", async () => {
      for (const installed of [false, true]) {
        const d = desk({ app: false, installed }), page = await start(browser, d);
        await page.waitForFunction(() => window.pmOwn && !document.querySelector("#view-plugins .spin"));
        assert.equal(await card(page).count(), 0);
        await tab(page, "en", "Installed");
        await page.waitForTimeout(200);
        assert.equal(await row(page).count(), 0);
        assert.deepEqual(page.errors, []);
        await page.context().close();
      }
    });

    for (const lang of LANGS) {
      await t.test(`${lang}: narrow, in the page's language`, async () => {
        const d = desk({ lang }), page = await start(browser, d, 460);
        const fits = async (what) => assert.deepEqual(await page.evaluate(() => {
          const out = [];
          for (const e of document.querySelectorAll('.pm-card[data-pkg="magpie:skydive"], .pm-row[data-spec="magpie:skydive"], .pm-own')) {
            const r = e.getBoundingClientRect();
            if (r.left < 0 || r.right > innerWidth + 0.5) out.push(["outside", r.left, r.right]);
            const ic = e.querySelector(".pm-logo svg")?.getBoundingClientRect();
            if (!ic?.width || !ic.height) out.push("no icon");
            for (const b of e.querySelectorAll("button")) { const q = b.getBoundingClientRect(); if (q.left < r.left - 0.5 || q.right > r.right + 0.5 || b.scrollWidth > b.clientWidth + 1) out.push([b.textContent, q.left, q.right]); }
          }
          return out;
        }), [], what);
        await card(page).waitFor();
        assert.equal(await card(page).locator(".pm-sum").textContent(), say(lang, SUB));
        assert.equal(await card(page).locator(".pm-act").textContent(), say(lang, "Install"));
        await fits("the card");
        await card(page).locator(".pm-sum").click();
        await page.locator(".pm-own").waitFor();
        assert.ok((await page.locator(".pm-own").textContent()).includes(say(lang, ABOUT)));
        await fits("the sheet");
        await page.locator(".pm-own .pm-act").click();
        await page.locator(".pm-own .pm-act", { hasText: say(lang, "Open") }).waitFor();
        await page.keyboard.press("Escape");
        await page.waitForFunction(() => document.querySelector("#modal").hidden);
        await tab(page, lang, "Installed");
        await row(page).waitFor();
        assert.equal(await row(page).locator(".sub").textContent(), say(lang, SUB));
        await fits("the row");
        await row(page).locator("button", { hasText: say(lang, "Remove") }).click();
        await page.locator("dialog.action-confirm", { hasText: say(lang, GONE) }).waitFor();
        assert.deepEqual(page.errors, []);
        await page.context().close();
      });
    }
  });
}
