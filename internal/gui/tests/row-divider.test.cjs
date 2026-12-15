// Run with Node's test runner and Playwright on the module path; see README.md.
// Every row of a list is parted from the row above it by a line
// (Guanran928 on X: on Library › context-mode the "Codex, Codex · WSL
// NixOS and 1 more" row, the agents folded under Not set up, sat on ZCode's
// row with no line, while every other row had one). The folded row is a
// button, which clears its border, the line with it. This measures every
// list on every page app-pages draws, every Settings tab and every Library
// tab (row-line.cjs), the folded rows of RTK's, billion-context's and
// context-mode's agents among them. Both engines, every language, a wide
// and a narrow window. MAGPIE_ASSETS runs it on older assets to see it fail.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { rowsUndivided } = require("./row-line.cjs");
const app = require("./app-pages.cjs");
const { visitPages } = app;

const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1180, 420];

// Claude Code set up on the Agents page, three more with nothing set: the
// Library lists Claude Code's row and folds the three off ones under one
// row (library-chosen-agents)
const NAMES = { claude: "Claude Code", gemini: "Gemini CLI", opencode: "OpenCode", qwen: "Qwen Code" };
const field = (value) => ({ key: "model", label: "model", value, options: value ? [{ value, label: value, icon: "generic" }] : [] });
const STATE = Object.keys(NAMES).map((id, i) => ({ id, name: NAMES[id], path: `/u/.${id}/settings.json`, icon: "generic", wired: !i, fields: [field(i ? "" : "m-claude")] }));
const off = Object.keys(NAMES).slice(1).map((id) => ({ id, name: NAMES[id], icon: "", on: false }));
const withOff = (x) => ({ ...x, agents: [...x.agents, ...off] });
function server(lang) {
  const base = app.server(lang, { folds: true });
  const own = { "/api/library/rtk": withOff(app.RTK), "/api/library/bili": withOff(app.BILI), "/api/library/ctxmode": withOff(app.CTXMODE) };
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: STATE, profiles: [], settings: { lang, theme: "light", tray: "panel", currency: "usd" } } });
    if (own[url.pathname]) return route.fulfill({ json: own[url.pathname] });
    return base(route);
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": every row of a list has a line over it", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      for (const width of WIDTHS) {
        await t.test(`${lang} ${width}px`, async (st) => {
          const ctx = await browser.newContext({ viewport: { width, height: 2400 }, reducedMotion: "reduce" });
          st.after(() => ctx.close());
          const page = await ctx.newPage();
          page.setDefaultTimeout(15000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          // WebKit reports a fixture's /api read that the next goto cut off as
          // an access-control page error (#1350): let those off, in WebKit only
          page.on("pageerror", (e) => { if (engine === "webkit" && /due to access control checks/.test(`${e.message}\n${e.stack || ""}`)) return; errors.push(e.message); });
          await page.route("**/*", server(lang));
          const bad = [], folded = {};
          const check = async (where) => {
            await page.waitForTimeout(50);
            for (const f of await page.evaluate(`(${rowsUndivided.toString()})(document.body)`)) bad.push(`${where}: ${f}`);
            folded[where] = await page.locator(".lib-hubfolded:visible").count();
          };

          await visitPages(page, (view) => check(view));

          await page.locator("#prefs").first().click();
          await page.locator("#view-settings .row").first().waitFor();
          const tabs = await page.evaluate(() => [...document.querySelectorAll("#setTabs [data-set]")].filter((b) => !b.hidden).map((b) => b.dataset.set));
          for (const id of tabs) {
            await page.evaluate((x) => document.getElementById("setTab-" + x).click(), id);
            await check("settings › " + id);
          }

          await page.locator('#nav button[data-view="library"]').first().click();
          await page.locator("#view-library .lib-tabs").first().waitFor({ state: "attached" });
          const libTabs = (await page.locator("#view-library .lib-tabs").first().getAttribute("data-kind")).split("|");
          for (const id of libTabs) {
            await page.evaluate((x) => localStorage.setItem("magpie.libTab", x), id);
            await page.goto("http://magpie.test/");
            await page.locator('#nav button[data-view="library"]').first().click();
            await page.waitForFunction(() => document.querySelector("#view-library .lib-body") && !document.querySelector("#view-library .lib-skel"))
              .catch((e) => { throw new Error(`library › ${id} never drew: ${e.message}`); });
            await check("library › " + id);
          }

          // the folded row the report is about is drawn under other rows
          for (const where of ["library › rtk", "library › bili", "library › ctxmode"]) {
            assert.ok(folded[where] >= 1, `${where}: no folded row of agents was drawn`);
          }
          assert.deepEqual(bad, [], `${bad.length} rows have no line over them`);
          assert.deepEqual(errors, []);
        });
      }
    }
  });
}
