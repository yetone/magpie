// Run with Node's test runner and Playwright on the module path; see README.md.
// The Gateway page's Connect folds away under its heading, the base URL and,
// on this computer, the key left beside it to copy (canlee886 on X looked
// for the key behind the fold); the fold is remembered, and a click on it
// with the page scrolled leaves the heading where it is.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = Date.now();
const calls = Array.from({ length: 20 }, (_, i) => ({
  time: new Date(now - (i + 1) * 60e3).toISOString(), agent: "fixture", model: "fixture/model-a", status: 200, ms: 900,
}));
const providers = {
  providers: [{ id: "fixture", name: "Fixture", icon: "generic", models: [{ id: "model-a", name: "Model A", on: true }], agents: [] }],
  gateway: { running: true, window: true, mine: true, url: "http://127.0.0.1:3999", calls, groups: [] },
};
const state = { agents: [], profiles: [], settings: { lang: "en", theme: "light" } };
let lang = "en", web = true;

async function serve(route) {
  const url = new URL(route.request().url());
  const json = (data) => route.fulfill({ json: data });
  if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:${web}};` });
  if (url.pathname === "/api/state") return json({ ...state, settings: { ...state.settings, lang } });
  if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.pathname === "/api/providers") return json(providers);
  if (url.pathname === "/api/groups") return json({ groups: [] });
  if (url.pathname === "/api/gateway/trace") {
    if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
    return json({ mine: true, now: new Date(now).toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
  }
  if (url.pathname.startsWith("/api/")) return json({});
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  await route.fulfill({ body: await fs.readFile(file), contentType });
}

const view = "#view-gateway";
const top = (page, sel) => page.locator(sel).evaluate((e) => e.getBoundingClientRect().top);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Connect starts folded, and opened or folded it stays so", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const context = await browser.newContext({ viewport: { width: 900, height: 560 }, reducedMotion: "reduce" });
    const page = await context.newPage();
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", serve);
    t.after(async () => {
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, engine + "-gateway-fold.png") });
      }
      await browser.close();
    });

    // folded until it is opened: set up once, seldom read again (the owner)
    await page.goto("http://magpie.test/?view=gateway");
    await page.locator("#connectNote code").first().waitFor();
    const fold = page.locator("#foldConnect");
    assert.equal(await fold.getAttribute("aria-expanded"), "false", "Connect starts folded");
    assert(await page.locator("#connect").evaluate((c) => c.hidden), "folded, Connect's fields are hidden");
    assert.deepEqual(await page.locator("#connectNote code").allTextContents(), ["http://127.0.0.1:3999/v1", "magpie"], "folded, the head shows the base URL and the key");
    assert.equal((await page.locator("#connectNote .cn-key-label").textContent()).trim(), "API key");
    assert.equal(await page.locator("#connectNote .copy").count(), 2, "each with a copy button");

    // scrolled so the Connect head is well down the view, opening leaves it there
    await page.locator(view).evaluate((v) => { v.scrollTop = 40; });
    await page.waitForTimeout(300);
    const was = await top(page, "#foldConnect");
    await fold.click();
    await page.waitForTimeout(600);
    assert.equal(await fold.getAttribute("aria-expanded"), "true");
    assert(await page.locator("#connect").evaluate((c) => !c.hidden), "opened, Connect's fields show");
    assert.equal(await page.locator("#connectNote code").count(), 0, "open, the head has no URL of its own");
    const is = await top(page, "#foldConnect");
    assert(Math.abs(is - was) <= 1, `opening moved the head ${Math.round(is - was)}px`);

    // opened, it stays open across a reload
    await page.reload();
    await page.locator("#connect .val code").first().waitFor();
    // Reduced-motion animations can still be on their first frame when
    // fast fixtures return. Compare the settled heading position.
    await page.locator(view).evaluate(async (v) => {
      await Promise.all(v.getAnimations().map((a) => a.finished.catch(() => {})));
    });
    assert.equal(await page.locator("#foldConnect").getAttribute("aria-expanded"), "true", "the open fold is remembered");

    // and folds again, the head where it was, and stays folded
    const before = await top(page, "#foldConnect");
    await page.locator("#foldConnect").click();
    await page.waitForTimeout(600);
    assert.equal(await page.locator("#foldConnect").getAttribute("aria-expanded"), "false");
    assert(await page.locator("#connect").evaluate((c) => c.hidden));
    const after = await top(page, "#foldConnect");
    assert(Math.abs(after - before) <= 1, `folding moved the head ${Math.round(after - before)}px`);
    await page.reload();
    await page.locator("#connectNote code").first().waitFor();
    assert.equal(await page.locator("#foldConnect").getAttribute("aria-expanded"), "false", "the fold is remembered");
    assert.deepEqual(errors, []);
  });

  // in each language, narrow too (the app's panel, and a phone's browser,
  // whose head wraps): the key is whole and the head fits, the URL
  // shortened first; another computer's address shows no key
  for (const language of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${language}: folded Connect's head holds the URL and key at every width`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const [width, onWeb] of [[900, true], [420, false], [420, true]]) {
        lang = language;
        web = onWeb;
        const page = await (await browser.newContext({ viewport: { width, height: 560 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve);
        await page.goto("http://magpie.test/?view=gateway");
        await page.locator("#connectNote .cn-key").waitFor();
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.locator("#foldConnect").evaluate((e) => e.scrollIntoView({ block: "center" }));
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${language}-${width}${onWeb ? "-web" : ""}-gateway-fold-head.png`) });
        }
        const box = await page.evaluate(() => {
          const r = (e) => e.getBoundingClientRect();
          const head = document.querySelector("#foldConnect").parentElement, key = document.querySelector("#connectNote .cn-key");
          const label = document.querySelector("#foldConnect .label"), url = document.querySelector("#connectNote code");
          return { head: r(head).right, note: r(document.querySelector("#connectNote")).right, keyWhole: key.scrollWidth <= key.clientWidth + 1,
            label: r(label).toJSON(), url: r(url).toJSON(), keyLabel: document.querySelector("#connectNote .cn-key-label").textContent };
        });
        assert(box.keyWhole, `${width}: the key is shown whole`);
        assert(box.note <= box.head + 1, `${width}: the head's note stays inside it (${box.note} > ${box.head})`);
        assert(box.url.left >= box.label.right || box.url.top >= box.label.bottom, `${width}: the URL doesn't run under Connect's label`);
        assert.equal(box.keyLabel.trim() === "API key", language === "en", `the key's label is in ${language}: ${box.keyLabel}`);
        assert.deepEqual(errors, []);
        await page.context().close();
      }

      // the gateway on the network: the head has the address only
      lang = language;
      const page = await (await browser.newContext({ viewport: { width: 900, height: 560 }, reducedMotion: "reduce" })).newPage();
      await page.route("**/*", (route) => new URL(route.request().url()).pathname === "/api/providers"
        ? route.fulfill({ json: { ...providers, gateway: { ...providers.gateway, onNetwork: true } } }) : serve(route));
      await page.goto("http://magpie.test/?view=gateway");
      await page.locator("#connectNote code").first().waitFor();
      assert.deepEqual(await page.locator("#connectNote code").allTextContents(), ["http://127.0.0.1:3999/v1"], "on the network, the head shows no key");
      assert.equal(await page.locator("#connectNote .copy").count(), 1);
      lang = "en";
      web = true;
    });
  }
}
