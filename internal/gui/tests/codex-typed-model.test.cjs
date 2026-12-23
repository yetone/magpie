// Run with Node's test runner and Playwright on the module path; see README.md.
// sleepy_bin_cat on X: gpt-5.6-sol left ChatGPT's list while its backend
// still answered it, and magpie wouldn't take it on the Codex subscription.
// A model typed in the editor's add box is saved as one typed by hand
// (byHand), whether Add model was pressed or it was still in the box at
// Save, for the server to offer though the list lacks it. The picks the
// editor opened with aren't said to be: one the list has dropped since is
// not offered (#4772) nor shown, and typed again it is said to be. In every
// language, Chromium and WebKit, at a wide and a narrow window.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const codex = () => ({
  id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6-sol", name: "", on: true }, { id: "gpt-6-luna", name: "", on: true }], chosen: ["gpt-6-sol", "gpt-6-luna", "gpt-5.2"],
  agents: [], fallback: [], headers: {}, keyList: [], proxy: "", fetched: new Date().toISOString(),
  account: { agent: "codex", agentName: "Codex", user: "me@example.com", plan: "PLUS", logins: [{ user: "me@example.com", plan: "PLUS", active: true, on: true }] },
});

function serve(lang, posts) {
  const providers = { providers: [codex()], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (req.method() === "POST" && url.pathname === "/api/provider/save") posts.push(req.postDataJSON());
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers" || url.pathname === "/api/provider/save") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    test(`${engine} ${lang}: a model typed for Codex is saved as typed by hand`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [900, 420]) {
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=providers");
        const w = await page.evaluate(() => ({ add: t("Add model"), save: t("Save"), own: t("Added by hand") }));

        const editor = page.locator("#modal:not([hidden]) .editor");
        const open = async () => {
          await page.locator(".row.provider", { hasText: "Codex" }).click();
          await editor.locator(".mchips .mchip").first().waitFor();
        };
        const add = editor.locator(".mfoot input");
        const save = async () => {
          const n = posts.length;
          await editor.getByRole("button", { name: w.save, exact: true }).click();
          for (let i = 0; i < 300 && posts.length === n; i++) await page.waitForTimeout(30);
          assert.equal(posts.length, n + 1, "one save");
          await page.locator("#modal").waitFor({ state: "hidden" });
          return posts[n];
        };

        // one by the button, two by Enter, one still in the box at Save
        await open();
        await add.fill("gpt-5.6-sol");
        await editor.locator(".mfoot").getByRole("button", { name: w.add, exact: true }).click();
        const mine = editor.locator(".mchips .mchip.on.own", { hasText: "gpt-5.6-sol" });
        await mine.waitFor();
        assert.equal((await mine.getAttribute("title")).split("\n")[0], w.own);
        await add.fill("gpt-5.5, gpt-5.4");
        await add.press("Enter");
        await add.fill("gpt-5.3");
        let body = await save();
        assert.deepEqual(body.byHand, ["gpt-5.6-sol", "gpt-5.5", "gpt-5.4", "gpt-5.3"]);
        assert.deepEqual(body.models, ["gpt-6-sol", "gpt-6-luna", "gpt-5.6-sol", "gpt-5.5", "gpt-5.4", "gpt-5.3"]);

        // the editor opened again: what it opened with isn't typed
        await open();
        await editor.locator(".mchips .mchip", { hasText: "gpt-6-luna" }).click();
        body = await save();
        assert.deepEqual(body.byHand, []);
        assert.deepEqual(body.models, ["gpt-6-sol"]);

        // an old pick the list dropped isn't shown; typed again, it is new
        await open();
        const old = editor.locator(".mchips .mchip", { hasText: "gpt-5.2" });
        assert.equal(await old.count(), 0);
        await add.fill("gpt-5.2");
        await add.press("Enter");
        await old.waitFor();
        assert.equal(await page.evaluate(() => providerDirty()), true);
        body = await save();
        assert.deepEqual(body.byHand, ["gpt-5.2"]);
        assert.deepEqual(body.models, ["gpt-6-sol", "gpt-6-luna", "gpt-5.2"]);
        assert.deepEqual(errors, []);
        await page.close();
      }
    });
  }
}
