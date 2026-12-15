// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › General and About in groups (Guanran928 on X): General was one
// long card, About one longer still. General now has the look in one card
// (Appearance, Increase contrast, Accent color, Background image,
// Colorblind mode, Reduce motion, Loading bird, Routing savings, Text size
// and the fonts) and the rest in the next, Language first. About has the
// version and every update setting in one card, Version to Update source,
// and the rest (Config folder, Log, Command line, …) in the next. Rows keep
// their order within each, and nothing is added or taken away. In every
// language, both engines, a wide window and narrow ones:
// - each named row is in its own group, and no row of the other is;
// - the two cards stand apart, the first row of each with no line at the
//   card's top;
// - Settings' search still finds a row in either group, Command line and
//   Language included, the group with nothing found set aside.
// No backend; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 560, 390];

function server(lang) {
  const cur = {
    theme: "light", lang, tray: "panel", currency: "usd", textSize: 100,
    proxy: "direct", proxyNow: "", proxySource: "off", trayUsageEvery: 3,
    version: "0.1.400", dir: "~/.config/magpie", log: "~/Library/Logs/magpie/app.log", gateway: "http://127.0.0.1:3425",
    lanURLs: [], visionModels: [], imageGenModels: [], searchVendors: [], searchAPIs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
  };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: false })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: cur, fx: cur.fx });
    if (url.pathname === "/api/settings") return json(cur);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: cur.gateway } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [], pools: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// each group's rows, found by what they hold
const GENERAL = {
  look: ["#themeSegs", "#contrastSegs", "#accentPick", "#wallpaperPick", "#colorblindSegs", "#reduceMotionSegs", "#birdSegs", "#textSizeSegs"],
  rest: ["#langPick", "#traySegs", "#plainNamesSegs", "#loginSegs", "#quitAskSegs", "#keepAwakeSegs"],
};
const ABOUT = {
  look: [".whatsnew-row", ".whatsnew-auto-row", ".update-pill-row", ".update-auto-row", ".update-every-row", ".update-channel-row", ".update-download-row", ".update-restart-row", ".update-mirror-row", "#updateSourceRow"],
  rest: ["#logRow", ".cli-row", "#uninstallRow"],
};

// where each row sits: its card, that card's place on the page, and the
// cards' edges; a row's line on the card's top edge is a doubled line
const groups = (page, part, sets) => page.evaluate(([part, sets]) => {
  const pg = document.querySelector("#setPage-" + part);
  const lists = [...pg.querySelectorAll(".list")].filter((l) => !l.closest("details") && l.getClientRects().length);
  const at = (sel) => {
    const n = pg.querySelector(sel), r = n?.closest(".row");
    if (!r) return [sel, "missing"];
    if (!r.getClientRects().length) return [sel, "hidden"];
    return [sel, lists.indexOf(r.closest(".list"))];
  };
  const tops = lists.map((l) => {
    const first = [...l.querySelectorAll(":scope > .row, :scope > div > .row")].find((r) => r.getClientRects().length);
    return first ? parseFloat(getComputedStyle(first).borderTopWidth) : 0;
  });
  const boxes = lists.map((l) => { const b = l.getBoundingClientRect(); return [b.top, b.bottom]; });
  // the first card's first row
  const head = lists[0]?.querySelector(".row .name")?.textContent;
  return { look: sets.look.map(at), rest: sets.rest.map(at), tops, boxes, head };
}, [part, sets]);

function oneEach(g, what) {
  const look = new Set(g.look.map(([, i]) => i)), rest = new Set(g.rest.map(([, i]) => i));
  assert.equal(look.size, 1, `${what}: the first group's rows in one card: ${JSON.stringify(g.look)}`);
  assert.equal(rest.size, 1, `${what}: the other rows in one card: ${JSON.stringify(g.rest)}`);
  const [a] = look, [b] = rest;
  assert.ok(typeof a === "number" && typeof b === "number", `${what}: every row shown: ${JSON.stringify(g)}`);
  assert.ok(a < b, `${what}: two cards, the first group above the rest (cards ${a} and ${b})`);
  // apart, as cards are (card-gap.test.cjs), and no doubled line at a top
  for (let i = 1; i < g.boxes.length; i++) assert.ok(g.boxes[i][0] - g.boxes[i - 1][1] >= 4, `${what}: card ${i} touches the one above: ${JSON.stringify(g.boxes)}`);
  assert.deepEqual(g.tops.filter((w) => w > 0), [], `${what}: a card's first row has a line at its top: ${JSON.stringify(g.tops)}`);
}

// Settings' search: the rows found, the group with nothing found set aside
async function search(page, q) {
  await page.locator("#setQ").fill(q);
  await page.waitForFunction(() => document.querySelector("#view-settings").classList.contains("set-searching"));
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
}
const seen = (page, sel) => page.evaluate((sel) => { const n = document.querySelector(sel)?.closest(".row"); return !!n && n.getClientRects().length > 0; }, sel);
const cardsShown = (page, part) => page.evaluate((part) => [...document.querySelectorAll(`#setPage-${part} .list`)].filter((l) => !l.closest("details") && l.getClientRects().length).length, part);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) for (const width of WIDTHS) {
    test(`${engine} ${lang} ${width}px: Settings › General and About each in two groups`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      // a read a navigation cuts off is let off in WebKit (reader.cjs)
      recordNavigationErrors(page, engine, errors);
      await page.addInitScript(() => Object.defineProperty(navigator, "platform", { get: () => "MacIntel" }));
      await page.route("**/*", server(lang));

      await page.goto("http://magpie.test/?view=settings&tab=general");
      await page.locator("#langPick span").waitFor();
      await page.locator("#accentPick .swatch").first().waitFor();
      oneEach(await groups(page, "general", GENERAL), `${lang} ${width} General`);

      await page.goto("http://magpie.test/?view=settings&tab=about");
      await page.locator("#updateSourcePick > span").waitFor();
      await page.locator("#about .cli-row").waitFor();
      const about = await groups(page, "about", ABOUT);
      oneEach(about, `${lang} ${width} About`);
      assert.equal(about.head, await page.evaluate(() => t("Version")), "About starts with Version");

      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-about.png`), fullPage: true });
      }

      // the search reaches both groups: About's rows, drawn by app.js, by
      // the words shown; General's by English words in every language too
      // (finder.js reads data-en)
      const tr = (s) => page.evaluate((s) => t(s), s);
      await search(page, await tr("Command line"));
      assert.ok(await seen(page, "#about .cli-row"), "Command line is found");
      assert.equal(await seen(page, "#about .update-channel-row"), false, "an update row isn't");
      assert.equal(await cardsShown(page, "about"), 1, "About's group with nothing found is set aside");
      await search(page, await tr("Update channel"));
      assert.ok(await seen(page, "#about .update-channel-row"), "Update channel is found");
      assert.equal(await seen(page, "#about .cli-row"), false);
      await search(page, "language");
      assert.ok(await seen(page, "#langPick"), "Language is found");
      assert.equal(await seen(page, "#themeSegs"), false);
      await search(page, "reduce motion");
      assert.ok(await seen(page, "#reduceMotionSegs"), "Reduce motion is found");
      assert.equal(await seen(page, "#langPick"), false);
      assert.equal(await cardsShown(page, "general"), 1, "General's group with nothing found is set aside");
      assert.deepEqual(errors, []);
    });
  }
}
