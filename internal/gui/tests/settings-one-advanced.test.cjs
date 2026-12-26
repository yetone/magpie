// Run with Node's test runner and Playwright on the module path; see README.md.
// Every Settings page has one Advanced at most, its last line (devjia on
// Discord: in gateway mode Settings › Models had one under Routing and
// another after Disabled models; Web search had a third, Allowances' Alerts
// and Privacy's How it's found each one beside the page's own). Each
// section's seldom-changed rows go into the page's one fold, in the page's
// order: on Models, Web search's, Routing's, then Translation, Group
// drafting and, in gateway mode, Codex's auto-review, with Disabled models
// above the fold; on Allowances, the usage rows then Telegram's server; on
// Privacy, the local model's, PP-OCR's, the images' own, then the
// gateway's recorded conversations, which leave with Sessions turned off.
// The app and gateway mode, every language, wide and narrow, Chromium and
// WebKit; the API is faked here and nothing reaches the network.
// `MAGPIE_ASSETS` selects older assets to see it fail, `BROWSER` and
// `LANGS` narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const adv = { en: "Advanced", zh: "高级", "zh-TW": "進階", ja: "詳細設定", de: "Erweitert", ko: "고급" };
const pm = { model: "astrlink-guard", name: "AstrLink Guard", supported: true, installed: true, on: true, running: true, size: 39e6, defaultScore: 0.8, minScore: 0.8, managedWeights: true, folder: "/root/.cache/magpie/pii" };
const ocr = { model: "pp-ocr", name: "PP-OCRv6", managedWeights: true, supported: true, installed: true, on: true, size: 31190469, reader: "PP-OCRv6", system: "" };
ocr.models = [{ ...ocr }];

function serve(lang, gateway, sessionsOff) {
  const settings = {
    lang, theme: "light", currency: "usd", fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
    // a part of each page's fold set, so each draws its rows
    redact: true, redactPersonal: true, imageReader: "",
    searcher: "off", searchVendors: [{ id: "tavily", name: "Tavily" }, { id: "brave", name: "Brave Search" }],
    searchAPIs: [{ vendor: "tavily", name: "Tavily", key: "tvly…abcd", ready: true }, { vendor: "brave", name: "Brave Search", key: "BSA…abcd", ready: true }],
    keepHeldAfter: 10, gatewayKeepDays: 30, telegramAPI: "https://tg.example.com", telegramSet: true, telegramChat: "42",
    titleModels: [{ id: "group/cheap", name: "cheap", provider: "", providerName: "Routing groups" }],
    builtins: sessionsOff ? [{ id: "sessions", name: "Sessions", on: false }] : [],
    ...(gateway ? { web: true, gatewayOn: true } : {}),
  };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${gateway}${gateway ? ",gateway:true" : ""}};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" }, fx: settings.fx });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/privacy-model") return json({ ...pm, models: [pm] });
    if (url.pathname === "/api/image-reader") return json(ocr);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

// the page's Advanced folds that show, and whether the one is its last line
const folds = (page, tab) => page.evaluate((tab) => {
  const pg = document.getElementById("setPage-" + tab);
  const shown = [...pg.children].filter((n) => n.getClientRects().length);
  return [...pg.querySelectorAll("details.adv-fold")].filter((d) => d.getClientRects().length).map((d) => ({
    id: d.id || d.className,
    label: d.querySelector(":scope > summary").textContent.trim(),
    last: shown.at(-1) === d,
    rows: [...d.querySelectorAll(".row")].filter((r) => r.getClientRects().length).map((r) => r.id || r.className),
  }));
}, tab);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(adv))) {
    for (const gateway of [false, true]) {
      for (const width of [1100, 420]) {
        test(`${engine} ${lang} ${gateway ? "gateway" : "app"} ${width}px: each Settings page has one Advanced, its last line`, async (t) => {
          const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
          t.after(() => browser.close());
          const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(8000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, gateway, false));
          await watchSettingsReads(page);
          await page.goto("http://magpie.test/?view=settings&tab=models");
          await settingsDrawn(page);
          // every part of every fold drawn
          const want = ["searchMixRow", "searchFetchRow", "keepHeldAfterRow", "retryCountRow", "retryCodesRow", "passCodesRow", "translateRow", "groupDraftRow", ...gateway ? ["codexAutoReviewRow"] : []];
          for (const id of want) await page.locator(`#setPage-models #${id}`).waitFor({ state: "attached" });
          for (const sel of [".pm-folder", "#imageReaderRow", "#redactImagesStrictRow", "#gatewayKeepMBRow"]) await page.locator(sel).waitFor({ state: "attached" });

          // each tab the page offers (a wide window lists them in the
          // sidebar, so the tab buttons are clicked as card-gap does)
          const tabs = await page.evaluate(() => [...document.querySelectorAll("#setTabs [data-set]")].filter((b) => !b.hidden).map((b) => b.dataset.set));
          for (const tab of ["usage", "models", "privacy"]) assert(tabs.includes(tab), `${tab} offered: ${tabs}`);
          const bad = [];
          for (const tab of tabs) {
            await page.evaluate((x) => document.getElementById("setTab-" + x).click(), tab);
            await page.locator("#setPage-" + tab).waitFor();
            const f = await folds(page, tab);
            if (f.length > 1) bad.push(`${tab}: ${f.length} Advanced, ${JSON.stringify(f)}`);
            else if (f.length && f[0].label !== adv[lang]) bad.push(`${tab}: labelled ${f[0].label}`);
            else if (f.length && tab !== "about" && !f[0].last) bad.push(`${tab}: Advanced is not the page's last line`);
          }
          assert.deepEqual(bad, [], "each page's one Advanced");

          // Models: Web search's rows, Routing's (the held stream, then the
          // retry rules, #10287), then the page's own
          // (Codex's auto-review in gateway mode), under Disabled models
          const models = await page.evaluate(() => [...document.querySelectorAll("#modelsMoreList > .row")].map((r) => r.id));
          assert.deepEqual(models, want, "Models' Advanced in the page's order");
          assert(await page.evaluate(() => document.querySelector("#disabledModelsList").compareDocumentPosition(document.querySelector("#modelsMore")) & Node.DOCUMENT_POSITION_FOLLOWING), "Disabled models above Advanced");
          // Allowances: the usage rows, then Telegram's server and ntfy's,
          // which gateway mode leaves out with the Alerts
          const usage = await page.evaluate(() => [...document.querySelectorAll("#usageMore .row")].filter((r) => !r.hidden).map((r) => r.id));
          assert.deepEqual(usage.filter((id) => /^(telegram|ntfy)/.test(id)), gateway ? [] : ["telegramApiRow", "ntfyServerRow"], `the alerts' servers in the app only: ${usage}`);
          if (!gateway) assert.equal(usage.at(-1), "ntfyServerRow", `the alerts' servers last: ${usage}`);
          // Privacy & Security: the local model's, PP-OCR's, the images', how
          // a new routing group starts (bxgz233 on X), the gateway's, then
          // the skill check's switch (gandli on X)
          await page.locator("#privacyMoreList > #skillCheckRow").waitFor({ state: "attached" });
          const parts = await page.evaluate(() => [...document.querySelectorAll("#privacyMoreList > .row")].map((r) => r.dataset.part));
          assert.deepEqual([...new Set(parts)], ["pm", "ocr", "img", "groups", "keep", "check"], parts.join(" "));
          assert(!(await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth)), "nothing wider than the window");
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.evaluate(() => document.getElementById("setTab-models").click());
            await page.locator("#modelsMore > summary").click();
            await page.locator("#setPage-models").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `one-advanced-${engine}-${lang}-${gateway ? "gateway" : "app"}-${width}.png`) });
          }
          assert.deepEqual(errors, []);
        });
      }
    }
    test(`${engine} ${lang}: with Sessions off, Privacy's Advanced holds masking's rows only`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, false, true));
      await watchSettingsReads(page);
      await page.goto("http://magpie.test/?view=settings&tab=privacy");
      await settingsDrawn(page);
      await page.locator("#privacyMoreList > #redactImagesStrictRow").waitFor({ state: "attached" });
      await page.locator("#privacyMoreList > .pm-folder").waitFor({ state: "attached" });
      const f = await folds(page, "privacy");
      assert.equal(f.length, 1, JSON.stringify(f));
      assert(f[0].last, "the page's last line");
      assert.equal(await page.locator("#gatewayKeepDaysRow, #gatewayKeepMBRow").count(), 0, "no recorded conversations' rows with Sessions off");
      assert.deepEqual(errors, []);
    });
  }
}
