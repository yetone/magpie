// Run with Node's test runner and Playwright on the module path; see README.md.
// Anotiaww on X: switching a model chip's API to System One (or back to Auto)
// updates its menu (hiding/showing Test as Codex) and sends the staged
// modelPrefs.api when clicking Test this model before Save.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const relay = (saved) => ({
  icon: "generic", catalog: "", agents: [], fallback: [], headers: {}, keyList: [],
  balanceToken: { takes: false, set: false }, proxy: "", ready: true,
  key: { set: true, masked: "sk-…one" },
  id: "google", name: "Google Gemini", preset: "google",
  chat: "https://generativelanguage.googleapis.com/v1beta/openai",
  responses: "", anthropic: "", gemini: "",
  decide: "https://generativelanguage.googleapis.com/v1beta",
  decideAPIKind: true, decideTest: true, testsAs: { codex: "" },
  models: [{ id: "ep-decide", name: "ep-decide", on: true, ...(saved ? { api: "decide" } : {}) }],
  chosen: ["ep-decide"],
  deciders: saved ? ["ep-decide"] : [],
});

function serve(lang, tests, saved) {
  const providers = { providers: [relay(saved)], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/provider/test") {
      const body = route.request().postDataJSON();
      tests.push(body);
      const proto = body.modelPrefs?.["ep-decide"]?.api || (saved ? "decide" : "chat");
      return json({ results: [{ model: "ep-decide", protocol: proto, ok: true, status: 200, ms: 12 }] });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const say = (page, lang, s, vars) => page.evaluate(([l, s, v]) => {
  let out = l === "en" ? s : I18N[l][s];
  for (const [k, x] of Object.entries(v || {})) out = out?.replace(`{${k}}`, x);
  return out;
}, [lang, s, vars]);

async function rclick(loc) {
  await loc.click({ button: "right", trial: true });
  await loc.page().evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
  await loc.click({ button: "right" });
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: Test this model sends staged modelPrefs.api before Save`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const open = async (saved) => {
        const page = await (await browser.newContext({ viewport: { width: 1200, height: 900 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], tests = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, tests, saved));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Google Gemini" }).first().click();
        return { page, errors, tests };
      };

      // Stage System One before Save -> Test as Codex disappears, Test sends api: "decide".
      let { page, errors, tests } = await open(false);
      const chip = page.locator(".editor .mchips .mchip", { hasText: "ep-decide" });
      await chip.waitFor();
      await rclick(chip);
      await page.locator(".pop.row-menu").getByRole("menuitem", { name: await say(page, lang, "Asked on: Auto…") }).click();
      await page.locator(".pop.proto-menu.model-api-menu .pm-item", { hasText: "System One" }).click();
      await chip.locator(".mapi-tag", { hasText: "System One" }).waitFor();
      await rclick(chip);
      const menu = page.locator(".pop.row-menu");
      await menu.waitFor();
      assert.equal(await menu.getByRole("menuitem", { name: await say(page, lang, "Test as Codex") }).count(), 0);
      await menu.getByRole("menuitem", { name: await say(page, lang, "Test this model") }).click();
      for (let i = 0; i < 100 && !tests.length; i++) await page.waitForTimeout(20);
      assert.deepEqual(tests[0]?.modelPrefs, { "ep-decide": { api: "decide" } });
      assert.deepEqual(tests[0]?.test, ["ep-decide"]);
      assert.deepEqual(errors, []);

      // Stage back to Auto before Save -> Test as Codex returns, Test sends api: "".
      ({ page, errors, tests } = await open(true));
      const chip2 = page.locator(".editor .mchips .mchip", { hasText: "ep-decide" });
      await chip2.waitFor();
      await rclick(chip2);
      await page.locator(".pop.row-menu").getByRole("menuitem", { name: await say(page, lang, "Asked on {api}…", { api: "System One" }) }).click();
      const apiMenu2 = page.locator(".pop.proto-menu.model-api-menu");
      await apiMenu2.waitFor();
      await apiMenu2.locator(".pm-item").first().click();
      await apiMenu2.waitFor({ state: "detached" });
      await chip2.locator(".mapi-tag").waitFor({ state: "detached" });
      await rclick(chip2);
      const menu2 = page.locator(".pop.row-menu");
      await menu2.waitFor();
      assert.equal(await menu2.getByRole("menuitem", { name: await say(page, lang, "Test as Codex") }).count(), 1);
      await menu2.getByRole("menuitem", { name: await say(page, lang, "Test this model") }).click();
      for (let i = 0; i < 100 && !tests.length; i++) await page.waitForTimeout(20);
      assert.deepEqual(tests[0]?.modelPrefs, { "ep-decide": { api: "" } });
      assert.deepEqual(errors, []);
    });
  }
}
