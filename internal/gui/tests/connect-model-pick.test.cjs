// Run with Node's test runner and Playwright on the module path; see README.md.
// aiandcloud on X: copying Gateway's example, its model couldn't be changed
// in the example, so the copied snippet had to be edited by hand. The
// Connect section's Model is picked right there, in the one model picker
// (the Agents page's): every model and routing group the gateway serves,
// the snippets following at once, the pick kept across a reload, the list
// below lit with it. System One's snippets pick among the decision models
// alone. With the model list folded away, as the reporter had it. Every
// language, wide and narrow, Chromium and WebKit; no click moves the page.
// MAGPIE_ASSETS points at older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const providers = {
  providers: [
    { id: "relay", name: "Relay", icon: "generic", agents: [], models: ["m1", "m2", "m3"].map((id) => ({ id, name: id, on: true, efforts: [], context: 128000 })) },
    { id: "cf", name: "Workers AI", icon: "generic", agents: [], decide: "https://api.cloudflare.com/client/v4/accounts/a/ai/run", models: [
      { id: "@cf/typesafe/jev", name: "Jev", on: true },
      { id: "@cf/cloudflare/clef", name: "Clef", on: true },
    ] },
  ],
  gateway: { running: true, window: true, mine: true, url: "http://127.0.0.1:3999", models: 6, calls: [],
    groups: [{ id: "group/pool", name: "Pool", icons: ["generic"], providers: ["Relay"], members: ["relay/m2", "relay/m3"] }] },
};

function serve(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/agents-off") return json({ off: [], keep: {} });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 420]) {
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      test(`${engine} ${width} ${lang}: Connect's model is picked in the example`, async (t) => {
        assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${lang}-connect-model-pick.png`) });
          }
          await browser.close();
        });
        // Connect opened, the model list folded away
        await page.addInitScript(() => { try { localStorage.setItem("magpie.gwConnectFolded", "0"); localStorage.setItem("magpie.gwModelsFolded", "1"); } catch {} });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        recordNavigationErrors(page, engine, errors);
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=gateway&lang=curl");
        const connect = page.locator("#connect");
        const btn = connect.locator("#connectModel");
        await btn.waitFor();
        const snippet = () => connect.locator("pre.snip").textContent();
        const shows = async (id) => {
          await page.waitForFunction((id) => document.querySelector("#connectModel code")?.textContent === id, id);
          assert.match(await snippet(), new RegExp(`"model": "${id.replace(/[./@]/g, "\\$&")}"`));
        };
        // a routing group comes first, as the agents' pickers list them
        await shows("group/pool");
        assert.equal(await btn.getAttribute("aria-label"), await page.evaluate(() => t("Model")));

        const y = await page.evaluate(() => document.scrollingElement.scrollTop);
        // in the one model picker, the Agents page's: never a menu of its own
        const choose = async (find, name) => {
          await btn.click();
          const pop = page.locator("#pop.model-picker:not([hidden])");
          await pop.waitFor();
          assert.equal(await page.locator(".proto-menu").count(), 0, "a menu of the page's own");
          await pop.locator("#q").fill(find);
          await pop.locator("#list li[data-i]").filter({ has: page.locator(".option-words > .v").getByText(name, { exact: true }) }).click();
          await pop.waitFor({ state: "hidden" });
        };
        await choose("m3", "m3");
        await shows("relay/m3");
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.model")), "relay/m3");
        await choose("Pool", "Pool");
        await shows("group/pool");
        await choose("m2", "m2");
        await shows("relay/m2");
        assert.equal(await page.evaluate(() => document.scrollingElement.scrollTop), y, "no click moved the page");

        // the list below is lit with it once unfolded
        await page.locator("#foldModels").click();
        const lit = page.locator("#gwModels .row.model.selected .name");
        await lit.waitFor();
        assert.equal(await lit.textContent(), "relay/m2");

        // System One's snippets take a decision model, picked among those alone
        await connect.locator(".segs").first().locator(".opt", { hasText: "System One" }).click();
        await shows("cf/@cf/typesafe/jev");
        await btn.click();
        const pop = page.locator("#pop.model-picker:not([hidden])");
        await pop.waitFor();
        const names = await pop.locator("#list li[data-i] .option-words > .v").allTextContents();
        assert.deepEqual([...names].sort(), ["Clef", "Jev"], "decision models only: " + names);
        await pop.locator("#list li[data-i]").filter({ has: page.locator(".option-words > .v").getByText("Clef", { exact: true }) }).click();
        await pop.waitFor({ state: "hidden" });
        await shows("cf/@cf/cloudflare/clef");
        await connect.locator(".segs").first().locator(".opt", { hasText: "OpenAI" }).click();
        await shows("relay/m2");

        // the pick is kept
        await page.reload();
        await btn.waitFor();
        await shows("relay/m2");
        // nothing is wider than the window, the Model's row neither
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
        const over = await btn.evaluate((b) => { const v = b.parentElement.getBoundingClientRect(); return b.getBoundingClientRect().right - v.right; });
        assert.ok(over <= 1, "the model runs past its box: " + over);
        assert.deepEqual(errors, []);
      });
    }
  }
}
