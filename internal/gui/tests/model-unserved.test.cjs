// Run with Node's test runner and Playwright on the module path; see README.md.
// "Droid's custom model custom:…(settings.json) is gone, so it no longer
// reaches magpie" stood in English in a Chinese window (VIDDsys39's report
// on X), beside a Reconnect that put the same model back. A model magpie can't serve any
// more (unticked, turned off, its provider gone) is said on the agent's row
// by name, with what to do, and without a Reconnect: another model is
// picked right there. The tray's pill says the same line. An entry gone
// from the agent's file still has its Reconnect, and the refusal of a model
// picked meanwhile is in the window's language too. Every language, a wide
// window, a narrow one and the tray, Chromium and WebKit. SHOTS=<folder>
// keeps pictures. No backend: the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { agentRow } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const languages = (process.env.LANGS || "en,zh,zh-TW,ja,de,ko").split(",");
const MODEL = "relay/m1", KEY = "custom:magpie/relay/m1";
const UNSERVED = "magpie can't serve {model} any more. Pick another model for {agent}.";
const GONE = "{agent}'s model {model} ({file}) is gone, so it no longer reaches magpie.";
const fill = (en, vars) => en.replace(/\{(\w+)\}/g, (_, k) => vars[k]);
const unserved = { model: MODEL, agent: "Droid" }, gone = { agent: "Droid", model: KEY, file: "settings.json" };
const drifts = {
  unserved: { kind: "unwired", field: "model", now: MODEL, want: MODEL, unserved: true, detail: fill(UNSERVED, unserved) },
  gone: { kind: "unwired", field: "model", now: MODEL, want: MODEL, detail: fill(GONE, gone) },
};
const row = `.row.agent[data-id="droid"]`;

async function openPage(browser, lang, width, drift, query, calls, errors) {
  const page = await (await browser.newContext({ viewport: { width, height: 760 }, deviceScaleFactor: 2, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => errors.push(e.message));
  const agent = { ...agentRow("droid", "Droid"), path: "/d", drift };
  const state = { agents: [agent, agentRow("codex", "Codex")], profiles: [], settings: { lang, theme: "light" } };
  await page.route("**/*", async (route) => {
    const url = new URL(route.request().url()), json = (data) => route.fulfill({ json: data });
    if (route.request().method() !== "GET" && /^\/api\/(set|agents\/)/.test(url.pathname)) calls.push(url.pathname);
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:${JSON.stringify(lang)},theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/drift") return json({ droid: drift });
    if (url.pathname === "/api/settings") return json({ lang, theme: "light", tray: "panel", compactAt: 200000, visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [], titleModels: [], redactWords: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); }
    catch { await route.fulfill({ status: 404, body: "" }); }
  });
  await page.goto("http://magpie.test/?" + query);
  await page.locator(row).waitFor();
  return page;
}

const shot = async (page, name) => { if (process.env.SHOTS) await page.screenshot({ path: path.join(process.env.SHOTS, name + ".png") }); };
// every word of it is in its box, on as many lines as it takes
const whole = (e) => e.scrollWidth <= e.clientWidth && e.scrollHeight <= e.clientHeight + 1;
const noSideScroll = (page) => page.evaluate(() => document.scrollingElement.scrollWidth <= innerWidth);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of languages) {
    test(`${engine} ${lang}: a model magpie can't serve is said on the agent's row, with what to do`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [980, 420]) {
        const errors = [], calls = [];
        let page = await openPage(browser, lang, width, drifts.unserved, "view=agents", calls, errors);
        const said = await page.evaluate(([en, vars]) => t(en, vars), [UNSERVED, unserved]);
        if (lang !== "en") assert.notEqual(said, drifts.unserved.detail, "untranslated");
        assert.ok(said.includes(MODEL) && said.includes("Droid"), said);
        const line = page.locator(`${row} .ag-st.bad`);
        await line.waitFor();
        assert.equal(await line.locator(".ag-st-t").textContent(), said);
        assert.ok(await line.locator(".ag-st-t").evaluate(whole), "cut short before what to do");
        assert.equal(await page.locator(`${row} .ag-fix`).count(), 0, "a Reconnect that can't help");
        assert.ok(await noSideScroll(page), "scrolls sideways");
        await shot(page, `unserved-${engine}-${lang}-${width}`);

        // the model picked is refused meanwhile: in the window's language
        await page.evaluate((m) => statusErr(new Error(m)), drifts.unserved.detail);
        assert.equal(await page.locator("#status").textContent(), said);
        await page.context().close();

        // gone from Droid's file only: Reconnect puts it back
        page = await openPage(browser, lang, width, drifts.gone, "view=agents", calls, errors);
        const why = await page.evaluate(([en, vars]) => t(en, vars), [GONE, gone]);
        if (lang !== "en") assert.notEqual(why, drifts.gone.detail, "untranslated");
        assert.ok(why.includes(KEY) && why.includes("settings.json"), why);
        assert.equal(await page.locator(`${row} .ag-st-t`).getAttribute("title"), why);
        await page.locator(`${row} .ag-fix`).click();
        for (let i = 0; i < 100 && !calls.length; i++) await page.waitForTimeout(20);
        assert.deepEqual(calls, ["/api/agents/reapply/droid"]);
        await page.context().close();
        assert.deepEqual(errors, []);
      }

      // the tray: the pill explains, and sets nothing
      const errors = [], calls = [];
      const page = await openPage(browser, lang, 440, drifts.unserved, "mode=panel", calls, errors);
      const said = await page.evaluate(([en, vars]) => t(en, vars), [UNSERVED, unserved]);
      const pill = page.locator(`${row} .ag-fix`);
      assert.equal(await pill.getAttribute("aria-label"), await page.evaluate(() => t("How to fix")));
      await pill.click();
      const box = page.locator("#modal .editor");
      await box.waitFor();
      await page.waitForFunction(() => !document.querySelector("#modal").getAnimations({ subtree: true }).some((x) => x.playState === "running"));
      assert.equal(await box.locator(".ehead b").textContent(), "Droid");
      assert.equal(await box.locator(".drift-why").textContent(), said);
      assert.ok(await box.locator(".drift-why").evaluate(whole), "cut short");
      assert.ok(await noSideScroll(page), "scrolls sideways");
      await shot(page, `unserved-${engine}-${lang}-tray`);
      assert.deepEqual(calls, []);
      assert.deepEqual(errors, []);
    });
  }
}
