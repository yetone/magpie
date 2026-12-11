// The window asks /api/drift every 15 s so a config rewritten outside
// magpie shows without a reload. Only the Agents page shows drift, and each
// read builds every agent and reads their configs (~17 ms of CPU a read in a
// real magpie), so the poll runs on Agents alone: on Providers or Settings
// five minutes go by with no read, and back on Agents the reads start again
// and a drift that happened meanwhile is shown. The tray panel, which
// opens on Agents, still reads. Every language, Chromium and WebKit, with
// Playwright's clock; MAGPIE_ASSETS selects older assets to see it fail,
// BROWSER and LANGS narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { agentRow } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const languages = (process.env.LANGS || "en,zh,zh-TW,ja,de").split(",");
const ID = "codex", row = `.row.agent[data-id="${ID}"]`;
const replaced = { kind: "replaced", field: "model", now: "gpt-5", want: "fake/m1", detail: "Codex's config was changed outside magpie" };

async function openPage(t, engine, lang, mode) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width: mode ? 440 : 1100, height: 800 }, reducedMotion: "reduce" });
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], f = { drift: {}, reads: 0 };
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", async (route) => {
    const url = new URL(route.request().url()), json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:${JSON.stringify(lang)},theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ ...agentRow(ID, "Codex"), drift: f.drift[ID] }, agentRow("pi", "Pi")], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/drift") { f.reads++; return json(f.drift); }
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
  await page.clock.install();
  await page.goto("http://magpie.test/" + (mode ? "?mode=" + mode : "?view=agents"));
  await page.locator(row).waitFor();
  return { page, errors, f };
}

// the reads the page makes on its own over ms of its clock
async function readsOver(page, f, ms) {
  const before = f.reads;
  for (let left = ms; left > 0; left -= 16000) {
    await page.clock.fastForward(Math.min(left, 16000));
    await page.waitForTimeout(30);
  }
  return f.reads - before;
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of languages) {
    test(`${engine} ${lang}: drift is read on Agents only`, async (t) => {
      const { page, errors, f } = await openPage(t, engine, lang, "");
      assert(await readsOver(page, f, 32000) >= 1, "Agents reads drift");

      for (const away of ['#nav button[data-view="providers"]', "#prefs"]) {
        await page.locator(away).click();
        await page.locator(row).waitFor({ state: "hidden" });
        assert.equal(await readsOver(page, f, 5 * 60e3), 0, `no drift read away from Agents (${away})`);
      }

      // a config rewritten while Agents was away is told once it is back
      f.drift = { [ID]: replaced };
      await page.locator('#nav button[data-view="agents"]').click();
      await page.locator(row).waitFor();
      assert(await readsOver(page, f, 32000) >= 1, "Agents reads drift again");
      await page.locator(`${row}.drifted`).waitFor();
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: the tray panel reads drift`, async (t) => {
      const { page, errors, f } = await openPage(t, engine, lang, "panel");
      assert(await readsOver(page, f, 32000) >= 1, "the panel reads drift");
      f.drift = { [ID]: replaced };
      await readsOver(page, f, 16000);
      await page.locator(`${row}.drifted`).waitFor();
      assert.deepEqual(errors, []);
    });
  }
}
