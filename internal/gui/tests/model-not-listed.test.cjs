// Run with Node's test runner and Playwright on the module path; see README.md.
// What a provider's list leaves out (#8107, str020320 on X): a relay lists
// gpt-6.2-astra with reasoning "none" alone and no service tier, so Codex
// offers neither levels nor Fast on it. Model settings has a fold, "Not in
// its list", closed until either is set: the levels it takes, staged as
// modelPrefs[id].override ([] the list's again), and "Serves Fast", staged
// as .fastOffered, where the provider can be offered it (offers). Restore
// default gives the list's back. Every language, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { sheetIn, sheetDone } = require("./model-sheet.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const relay = {
  id: "relay", name: "Relay", icon: "generic", chat: "", responses: "https://relay.example/v1", anthropic: "", catalog: "",
  models: [
    { id: "gpt-6.2-astra", name: "gpt-6.2-astra", on: true, context: 272000, output: 128000, efforts: ["none"], offers: true },
    { id: "gpt-6.2-sol", name: "gpt-6.2-sol", on: true, context: 272000, output: 128000, efforts: ["low", "high"], listedEfforts: ["none"], override: true, fastOffered: true, offers: true, canFast: true },
    { id: "glm-5", name: "glm-5", on: true, context: 200000, output: 128000, efforts: [], given: true, offers: true },
  ],
  chosen: ["gpt-6.2-astra", "gpt-6.2-sol", "glm-5"], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…aaa" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", ready: true,
};

function serve(lang, saves) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  const list = { providers: [relay], presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(list);
    if (url.pathname === "/api/provider/save") { saves.push(req.postDataJSON()); return json(list); }
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const say = (page, lang, s) => page.evaluate(([l, s]) => (l === "en" ? s : I18N[l][s]), [lang, s]);
const launch = (engine) => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
const LEVELS = ["none", "minimal", "low", "medium", "high", "xhigh", "max"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1200, 420]) {
      test(`${engine} ${lang} ${width}px: levels and Fast its list leaves out are set in Model settings`, async (t) => {
        const browser = await launch(engine);
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], saves = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, saves));
        await page.goto("http://magpie.test/?view=providers");
        const L = {};
        for (const k of ["Model settings", "Not in its list", "Serves Fast", "Restore default",
          "The reasoning levels {id} takes, in place of the ones its provider's list gives; none ticked: the list's",
          "Codex is offered Fast on {id}, and the Fast an agent asks for is sent; turned away, the request goes again once at the usual speed and the same effort"]) {
          L[k] = await say(page, lang, k);
          assert.ok(L[k], `${k} has its ${lang}`);
        }
        await page.locator(".row.provider", { hasText: "Relay" }).click();
        const editor = page.locator("#modal:not([hidden]) .editor");
        await editor.getByRole("button", { name: L["Model settings"], exact: true }).click();
        await sheetIn(page);
        const names = editor.locator(".mnames:not([hidden])");
        const row = (id) => names.locator(".mname", { has: page.locator("code", { hasText: new RegExp(`^${id.replace(/\./g, "\\.")}$`) }) });
        const fold = (id) => row(id).locator("details.mmore");
        const box = (id, l) => fold(id).locator(".mlevels input[type=checkbox]").nth(LEVELS.indexOf(l));
        const fast = (id) => fold(id).locator(".mfast input[type=checkbox]");
        const ticked = async (id) => { const out = []; for (const l of LEVELS) if (await box(id, l).isChecked()) out.push(l); return out; };

        // closed until set; the list's levels ticked
        await fold("gpt-6.2-astra").waitFor();
        assert.equal(await fold("gpt-6.2-astra").evaluate((d) => d.open), false, "closed while nothing is set");
        assert.equal(await fold("gpt-6.2-astra").locator("summary").textContent(), L["Not in its list"]);
        assert.equal(await fold("gpt-6.2-sol").evaluate((d) => d.open), true, "open while set");
        assert.equal(await fold("glm-5").locator(".mlevels").count(), 0, "no list's levels to put in place: none here");
        assert.equal(await fold("glm-5").locator(".mfast").count(), 1);
        await fold("gpt-6.2-astra").locator("summary").click();
        assert.deepEqual(await ticked("gpt-6.2-astra"), ["none"]);
        assert.equal(await fast("gpt-6.2-astra").isChecked(), false);
        assert.equal(await fold("gpt-6.2-astra").locator(".mlevels").getAttribute("title"), L["The reasoning levels {id} takes, in place of the ones its provider's list gives; none ticked: the list's"].replace("{id}", "gpt-6.2-astra"));
        assert.equal(await fold("gpt-6.2-astra").locator(".mfast").getAttribute("title"), L["Codex is offered Fast on {id}, and the Fast an agent asks for is sent; turned away, the request goes again once at the usual speed and the same effort"].replace("{id}", "gpt-6.2-astra"));
        assert.deepEqual(await ticked("gpt-6.2-sol"), ["low", "high"], "the user's, not the list's");
        assert.equal(await fast("gpt-6.2-sol").isChecked(), true);
        const [r, f] = [await row("gpt-6.2-astra").boundingBox(), await fold("gpt-6.2-astra").boundingBox()];
        assert.ok(f.x >= r.x - 0.5 && f.x + f.width <= r.x + r.width + 0.5, `the fold fits its row (${JSON.stringify([r, f])})`);

        const scrolled = await page.evaluate(() => [...document.querySelectorAll("*")].map((e) => e.scrollTop).join());
        // none ticked is the list's: unticking its one level alone gives it back
        await box("gpt-6.2-astra", "none").click();
        assert.deepEqual(await ticked("gpt-6.2-astra"), ["none"]);
        for (const l of ["low", "medium", "high", "none"]) await box("gpt-6.2-astra", l).click();
        await fast("gpt-6.2-astra").click();
        assert.equal(await page.evaluate(() => [...document.querySelectorAll("*")].map((e) => e.scrollTop).join()), scrolled, "a tick moves nothing");
        assert.deepEqual(await ticked("gpt-6.2-astra"), ["low", "medium", "high"]);
        assert.ok(await row("gpt-6.2-astra").locator(".munsaved").isVisible(), "the row says unsaved");
        assert.ok(await row("gpt-6.2-astra").getByRole("button", { name: L["Restore default"], exact: true }).isVisible());
        // the list's again by ticking: nothing to save for it
        await box("gpt-6.2-sol", "low").click();
        await box("gpt-6.2-sol", "low").click();
        assert.deepEqual(saves, [], "nothing is sent before the Save");
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-model-not-listed.png`) });
        }
        await sheetDone(page);
        await editor.locator(".bar button.primary").click();
        for (let i = 0; i < 100 && !saves.length; i++) await page.waitForTimeout(20);
        assert.equal(saves.length, 1);
        assert.deepEqual(saves[0].modelPrefs, { "gpt-6.2-astra": { override: ["low", "medium", "high"], fastOffered: true } });

        // Restore default: the list's levels, and no Fast
        await page.locator(".row.provider", { hasText: "Relay" }).click();
        if (!(await editor.locator(".mnames:not([hidden])").count())) await editor.getByRole("button", { name: L["Model settings"], exact: true }).click();
        await sheetIn(page);
        await row("gpt-6.2-sol").getByRole("button", { name: L["Restore default"], exact: true }).click();
        assert.deepEqual(await ticked("gpt-6.2-sol"), ["none"]);
        assert.equal(await fast("gpt-6.2-sol").isChecked(), false);
        await sheetDone(page);
        await editor.locator(".bar button.primary").click();
        for (let i = 0; i < 100 && saves.length < 2; i++) await page.waitForTimeout(20);
        assert.equal(saves.length, 2);
        const sol = saves[1].modelPrefs["gpt-6.2-sol"];
        assert.deepEqual([sol.override, sol.fastOffered], [[], false], JSON.stringify(saves[1].modelPrefs));
        assert.deepEqual(errors, []);
      });
    }
  }
}
