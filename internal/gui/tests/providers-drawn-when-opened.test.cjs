// Run with Node's test runner and Playwright on the module path; see README.md.
// The Plugins page (and Usage, and a model picked on the Agents page) reads
// the providers' list, and each read drew the Providers page too, under the
// page in sight: with no provider the whole catalog, a tile and a logo for
// every vendor, each SVG logo a document WebKit keeps (~110 KB). It is drawn
// when Providers is opened, as under Routing (#4652): at once, from the list
// already read, with what changed since. Chromium and WebKit, in English and
// Chinese; no backend, the API is faked.
// MAGPIE_ASSETS picks another assets folder (the old code, to see it red).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const presets = ["openai", "deepseek-color", "gemini-color", "moonshot", "qwen-color"].map((icon) => {
  const id = icon.replace("-color", "");
  return { id, name: "Vendor " + id, kind: "vendor", icon, chat: `https://api.${id}.example/v1` };
});
const provider = (n, name = "Provider " + n) => ({ id: "p" + n, name, icon: "generic", chat: `https://p${n}.example/v1`, models: [], agents: [], key: { set: true, masked: "sk-…ab1" + n } });

function serve(lang, back) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data }).catch(() => {});
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") {
      back.reads++;
      if (back.hold) await back.hold;
      return json({ providers: back.providers, presets, excluded: [], gateway: { running: true, window: true } });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    return body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    const start = async (t, providers) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 1100, height: 800 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(10000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], back = { providers, reads: 0 };
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, back));
      await page.goto("http://magpie.test/");
      const go = (view) => page.locator(`#nav button[data-view="${view}"]`).click();
      // what Providers holds: its rows, the catalog's tiles and every logo
      const held = () => page.evaluate(() => ({
        rows: [...document.querySelectorAll("#view-providers .pv-row, #view-providers [data-id]")].length,
        tiles: document.querySelectorAll("#addSheet *").length,
        logos: document.querySelectorAll("#view-providers img").length,
      }));
      return { page, back, errors, go, held };
    };

    test(`${engine} ${lang}: with no provider, the catalog is drawn when Providers is opened`, async (t) => {
      const { page, back, errors, go, held } = await start(t, []);
      await go("plugins");
      await page.waitForFunction(() => typeof providers === "object" && providers);
      await page.waitForLoadState("networkidle");
      assert.ok(back.reads > 0, "Plugins reads the list");
      assert.deepEqual(await held(), { rows: 0, tiles: 0, logos: 0 }, "Providers was drawn under Plugins");
      // drawn at the click, not after its code is loaded
      assert.ok(await page.evaluate(() => {
        document.querySelector('#nav button[data-view="providers"]').click();
        return document.querySelector("#addSheet").textContent.includes("Vendor deepseek");
      }), "the catalog is there at the click");
      await page.waitForLoadState("networkidle");
      assert.ok((await held()).logos >= presets.length, "the catalog's logos");
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: a list read under another page is drawn when Providers is opened`, async (t) => {
      const { page, back, errors, go, held } = await start(t, [provider(1), provider(2)]);
      const list = page.locator("#view-providers");
      await go("providers");
      await list.getByText("Provider 2", { exact: true }).first().waitFor();
      await page.waitForLoadState("networkidle");
      await go("agents");
      const drawn = await held();

      // the list changes, and is read as a model picked on the Agents page
      // reads it: nothing of it is drawn
      back.providers = [provider(1, "Renamed one"), provider(2), provider(3)];
      await page.evaluate(() => {
        window.under = 0;
        new MutationObserver((ms) => { for (const m of ms) under += m.addedNodes.length; }).observe(document.querySelector("#view-providers"), { childList: true, subtree: true });
        return loadProviders();
      });
      assert.equal(await page.evaluate(() => under), 0, "Providers was drawn under Agents");
      assert.deepEqual(await held(), drawn);

      // opened, it has the new list before its own read is answered
      let let_go;
      back.hold = new Promise((done) => { let_go = done; });
      await go("providers");
      await list.getByText("Renamed one", { exact: true }).first().waitFor();
      await list.getByText("Provider 3", { exact: true }).first().waitFor();
      let_go();
      await page.waitForLoadState("networkidle");
      assert.equal(await list.getByText("Provider 1", { exact: true }).count(), 0, "the old name is gone");

      // on the page itself a read is drawn at once
      back.hold = null;
      back.providers = [provider(1, "Named again"), provider(2)];
      await page.evaluate(() => loadProviders());
      await list.getByText("Named again", { exact: true }).first().waitFor();
      assert.deepEqual(errors, []);
    });
  }
}
