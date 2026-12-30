// Run with Node's test runner and Playwright on the module path; see README.md.
// No two cards touch (the owner, 11-23: 「这种弱智的UI布局错误，以后要一定要
// 彻底避免。」, and again 12-07 over the Library's Memory tab). A .list has
// no margin of its own, so a card put after another one sits on it: on
// 11-23 the Skill router's card on the install card, on 12-07 what memory
// suggests on the memory list. The 11-23 guard measured the two Library
// tabs it fixed and nothing else. This one measures every card on every
// page app-pages draws, every Settings tab and every Library tab (MCP's
// and Skills' every part), each with something in it: any two cards closer than 4px, edge to edge, or
// drawn over each other, fail (card-cramp.cjs). Both engines, every
// language, a wide and a narrow window. A card next to a field or a
// button outside any card counts too, and each place is measured again
// with every Advanced fold on it open (12-20: Memory's Advanced, opened,
// sat on the search field under it; the fixtures draw it closed and the
// search field was no card, so this guard saw neither). MAGPIE_ASSETS runs
// it on older assets to see it fail; CARDS_SEEN prints how many cards each
// place has.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");
const { cardsTouching } = require("./card-cramp.cjs");
const { server, visitPages } = require("./app-pages.cjs");

const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1180, 420];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": no two cards touch", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      for (const width of WIDTHS) {
        await t.test(`${lang} ${width}px`, async (st) => {
          const ctx = await browser.newContext({ viewport: { width, height: 2400 }, reducedMotion: "reduce" });
          st.after(() => ctx.close());
          const page = await ctx.newPage();
          page.setDefaultTimeout(10000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          recordNavigationErrors(page, engine, errors);
          await page.route("**/*", server(lang, { folds: true }));
          const bad = [], seen = {}, folds = {};
          const check = async (where) => {
            await page.evaluate(() => document.fonts.ready);
            await page.waitForTimeout(50);
            const r = await page.evaluate(`(${cardsTouching.toString()})(document.body)`);
            seen[where] = r.count;
            for (const f of r.out) bad.push(`${where}: ${f}`);
            // again with every fold open, then as they were
            const shut = await page.evaluate(() => {
              const ds = [...document.querySelectorAll("details:not([open])")].filter((d) => d.getClientRects().length);
              for (const d of ds) { d.dataset.cardGapShut = ""; d.open = true; }
              return ds.length;
            });
            if (!shut) return;
            folds[where] = shut;
            await page.waitForTimeout(50);
            const o = await page.evaluate(`(${cardsTouching.toString()})(document.body)`);
            for (const f of o.out) bad.push(`${where} (folds open): ${f}`);
            await page.evaluate(() => {
              for (const d of document.querySelectorAll("details[data-card-gap-shut]")) { d.open = false; delete d.dataset.cardGapShut; }
            });
          };

          await visitPages(page, (view) => check(view));

          // Settings, tab by tab
          await page.locator("#prefs").first().click();
          await page.locator("#view-settings .row").first().waitFor();
          const tabs = await page.evaluate(() => [...document.querySelectorAll("#setTabs [data-set]")].filter((b) => !b.hidden).map((b) => b.dataset.set));
          for (const id of tabs) {
            await page.evaluate((x) => document.getElementById("setTab-" + x).click(), id);
            await check("settings › " + id);
          }

          // the Library, tab by tab, each from a fresh load
          await page.locator('#nav button[data-view="library"]').first().click();
          await page.locator("#view-library .lib-tabs").first().waitFor({ state: "attached" });
          const libTabs = (await page.locator("#view-library .lib-tabs").first().getAttribute("data-kind")).split("|");
          for (const id of libTabs) {
            await page.evaluate((x) => localStorage.setItem("magpie.libTab", x), id);
            await page.goto("http://magpie.test/");
            await page.locator('#nav button[data-view="library"]').first().click();
            await page.waitForFunction(() => document.querySelector("#view-library .lib-body") && !document.querySelector("#view-library .lib-skel"))
              .catch((e) => { throw new Error(`library › ${id} never drew: ${e.message}`); });
            if (id === "memory") await page.locator("#view-library .lib-memsugg").waitFor();
            await check("library › " + id);
            // MCP and Skills draw one part at a time: every part is measured
            const bar = { mcp: ".lib-mcpparts", skills: ".lib-skillparts" }[id];
            if (!bar) continue;
            const parts = await page.locator(`#view-library ${bar} .opt`).evaluateAll((os) => os.map((o) => o.dataset.seg));
            assert.ok(parts.length >= 3, `library › ${id}: parts ${parts}`);
            for (const seg of parts) {
              await page.locator(`#view-library ${bar} .opt[data-seg="${seg}"]`).click();
              await page.waitForFunction(([bar, seg]) => document.querySelector(`#view-library ${bar} .opt[data-seg="${seg}"]`)?.getAttribute("aria-pressed") === "true" && !document.querySelector("#view-library .lib-skel"), [bar, seg]);
              await check(`library › ${id} › ${seg}`);
            }
          }

          if (process.env.CARDS_SEEN) console.log(lang, width, JSON.stringify(seen), "folds opened:", JSON.stringify(folds));
          // Memory's Advanced (the 12-20 report) was measured open
          assert.ok(folds["library › memory"] >= 1, "library › memory: its Advanced was never opened");
          for (const where of ["library", "settings › usage", "library › memory"]) {
            assert.ok(seen[where] >= 2, `${where}: only ${seen[where]} cards were found`);
          }
          // Skills' library part is its list alone since 12-30: the install
          // card it stood under (the 11-23 pair) is Discover's search now
          assert.ok(seen["library › skills › library"] >= 1, "library › skills › library: its list was not found");
          // the page's card, a card for each of two WSL distros, the agents
          for (const where of ["library › rtk", "library › bili"]) {
            assert.ok(seen[where] >= 4, `${where}: only ${seen[where]} cards were found`);
          }
          assert.deepEqual(bad, [], `${bad.length} pairs of cards touch`);
          assert.deepEqual(errors, []);
        });
      }
    }
  });
}
