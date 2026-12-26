// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Models › Advanced (#1421, LoneFireBlossom: an agent
// that retries and fails over by itself reads a failure's status, which a
// held stream it was sent the 200 of can't give it): "Start a held stream
// after" lives in Models' one Advanced, after Web search's rows and before
// Translation (devjia on Discord: it had a fold of its own under Routing),
// closed while it is magpie's 3 s.
// Opened, it offers 3 s, 10 s, 30 s and Don't start early with 3 s pressed; Don't start early saves
// keepHeldAfter -1 with the rest of the settings kept, and 3 s again saves
// null (magpie's own), never 3. One set opens the fold with its value
// pressed, a value set by hand in settings.json offered beside the others.
// No native select. Every language, 1100 and 420 wide, both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const strings = [
  "Start a held stream after",
  "A streamed request that may still go to another account. Until then a failure reaches the agent as an error status; after it, inside the stream. Don't start early: always as a status",
  "Don't start early",
];

function serve(lang, saved, set) {
  const settings = { lang, theme: "light", redact: true, ...set };
  const state = { agents: [], profiles: [], settings };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") {
      if (r.request().method() === "POST") {
        saved.push(JSON.parse(r.request().postData()));
        Object.assign(settings, saved.at(-1));
      }
      return json(settings);
    }
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1100, 420]) {
    const open = async (t, set, name) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      let page;
      t.after(async () => {
        if (process.env.ARTIFACT_DIR && page) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${name}-keep-held.png`), fullPage: true });
        }
        await browser.close();
      });
      page = await (await browser.newContext({ viewport: { width, height: 900 } })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const saved = [];
      await page.route("**/*", serve(lang, saved, set));
      await watchSettingsReads(page);
      await page.goto("http://magpie.test/?view=settings&tab=models");
      await settingsDrawn(page);
      const w = await page.evaluate((ks) => Object.fromEntries(ks.map((k) => [k, t(k)])), [...strings, "Advanced"]);
      const secs = (n) => page.evaluate((n) => t("{n} s", { n }), n);
      const fold = page.locator("#modelsMore");
      const row = page.locator("#modelsMoreList #keepHeldAfterRow");
      await row.waitFor({ state: "attached" });
      // by its whole name: "3 s" is in "30 s"
      const btn = (name) => row.locator(".segs").getByRole("button", { name, exact: true });
      const press = async (name) => {
        const n = saved.length;
        const button = btn(name);
        await reach(page, button);
        await button.click();
        for (let i = 0; i < 200 && saved.length === n; i++) await page.waitForTimeout(50);
        return saved.at(-1);
      };
      return { page, errors, saved, w, secs, fold, row, press, btn };
    };

    test(`${engine} ${lang} ${width}: a held stream starts after magpie's 3 s, and is saved to never`, async (t) => {
      const { page, errors, w, secs, fold, row, press, btn } = await open(t, {}, "unset");
      if (lang !== "en") {
        const missing = await page.evaluate(([lang, ks]) => ks.filter((k) => !(I18N[lang] || {})[k]), [lang, strings]);
        assert.deepEqual(missing, [], `every string has its ${lang}`);
      }
      assert.equal(await fold.evaluate((d) => d.open), false, "the fold stays closed while it is magpie's own");
      assert.equal(await fold.locator(":scope > summary").textContent(), w.Advanced);
      assert.equal(await page.locator("#setPage-models details.adv-fold").count(), 1, "one Advanced");
      await page.locator("#modelsMoreList #translateRow").waitFor({ state: "attached" });
      // after it, the retry rules (#10287), then Translation
      assert.equal(await row.evaluate((r) => r.nextElementSibling?.id), "retryCountRow", "before Retries");
      assert.equal(await page.locator("#modelsMoreList #passCodesRow").evaluate((r) => r.nextElementSibling?.id), "translateRow", "the retry rules before Translation");
      await reach(page, fold.locator(":scope > summary"));
      await fold.locator(":scope > summary").click();
      await row.waitFor();
      assert.equal(await row.locator(".name").textContent(), w["Start a held stream after"]);
      assert.equal(await row.locator(".sub").textContent(), w[strings[1]]);
      const opts = await row.locator(".segs button").allTextContents();
      assert.deepEqual(opts, [await secs(3), await secs(10), await secs(30), w["Don't start early"]]);
      assert.equal(await btn(await secs(3)).getAttribute("aria-pressed"), "true", "3 s at first");
      assert.equal(await page.locator("#view-settings select").count(), 0, "no native select");
      for (const part of [".name", ".segs"]) {
        const fit = await row.locator(part).first().evaluate((e) => {
          const r = e.getBoundingClientRect();
          return e.scrollWidth <= e.clientWidth + 1 && r.width > 0 && r.right <= innerWidth + 1;
        });
        assert(fit, `${part} fits at ${width}`);
      }
      const never = await press(w["Don't start early"]);
      assert.equal(never.keepHeldAfter, -1);
      assert.equal(never.redact, true, "the rest kept");
      assert.equal(never.lang, lang);
      await page.waitForFunction((n) => document.querySelector("#keepHeldAfterRow .segs button[aria-pressed=true]")?.textContent === n, w["Don't start early"], { timeout: 10000 });
      assert.equal(await fold.evaluate((d) => d.open), true, "the fold stays as the reader left it");
      const back = await press(await secs(3));
      assert.ok("keepHeldAfter" in back && back.keepHeldAfter === null, `3 s is magpie's own, sent as null: ${JSON.stringify(back)}`);
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang} ${width}: one set opens the fold with its value, a value set by hand beside the others`, async (t) => {
      const { errors, secs, fold, row, press, btn } = await open(t, { keepHeldAfter: 45 }, "set");
      assert.equal(await fold.evaluate((d) => d.open), true, "the fold opens with it set");
      await row.waitFor();
      const opts = await row.locator(".segs button").allTextContents();
      assert.ok(opts.includes(await secs(45)), `the value set by hand is offered: ${opts}`);
      assert.equal(await btn(await secs(45)).getAttribute("aria-pressed"), "true");
      const ten = await press(await secs(10));
      assert.equal(ten.keepHeldAfter, 10);
      assert.deepEqual(errors, []);
    });
  }
}
