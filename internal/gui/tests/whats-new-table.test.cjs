// Run with Node's test runner and Playwright on the module path; see README.md.
// Tables in the release notes (Dark_Modest on Discord: the performance
// releases put their before/after numbers in a GitHub table, and What's new
// showed the raw "| a | b |" lines). A header row, a delimiter row and the
// rows under it are drawn as a table: each cell through the notes' inline
// markdown, aligned as the delimiter's colons say, "\|" kept as a pipe, a
// short row filled and a long one cut to the header. Lines with no
// delimiter row that fits stay text. One release's notes, many releases'
// merged notes, and the update's ask; a table wider than the dialog
// scrolls inside it, the dialog no wider. Light and dark, wide and narrow,
// English and Chinese, Chromium and WebKit; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

const NOTES = [
  "## Performance",
  "",
  "Measured on mote, per call:",
  "",
  "| Operation | Before | After | Change |",
  "| --- | ---: | :---: | :-- |",
  "| Is there an image? (Chat) | 50.5 MB | 3.5 KB | **−99.99% memory** |",
  "| A `a\\|b` pipe | 1 | 2 |",
  "| Cut | 1 | 2 | 3 | 4 |",
  "",
  "Estimate: about 8.9 GB.",
  "",
  "| Not | a table |",
  "| --- |",
  "",
  "| no delimiter | here |",
  "| just text | too |",
  "",
  "Metric | Old | New",
  "--- | --: | --:",
  "Time | 1.7 ms | 0.4 ms",
  "## Install",
  "",
  "- Download it.",
].join("\n");

// v0.1.6063's notes as the site serves them, in English
const REAL = [
  "## Performance",
  "",
  "### Performance: requests with images in their history no longer copy the conversation to look at it",
  "",
  "Measured on mote (Apple M5 Pro), a conversation with 8 screenshots (~20 MB), per call:",
  "",
  "| Operation | Before | After | Change |",
  "| --- | --- | --- | --- |",
  "| Is there an image? (Chat) | 50.5 MB, 10.1 ms | 3.5 KB, 7.4 ms | **−99.99% memory, −27% time** |",
  "| Is there an image? (Anthropic) | 53.0 MB, 10.5 ms | 3.5 KB, 8.1 ms | **−99.99% memory, −23% time** |",
  "| Is there an image? (Responses) | 50.5 MB, 10.9 ms | 3.5 KB, 8.1 ms | **−99.99% memory, −26% time** |",
  "| Images → text (Chat) | 121.2 MB, 37.0 ms | 37 KB, 22.4 ms | **−99.97% memory, −39% time** |",
  "| Images → text (Anthropic) | 141.4 MB, 36.3 ms | 40 KB, 28.4 ms | **−99.97% memory, −22% time** |",
  "| Images → text (Responses) | 121.2 MB, 36.2 ms | 45 KB, 24.8 ms | **−99.96% memory, −31% time** |",
  "| Read every image (DeepSeek files, vision) | 121–141 MB | 20–40 MB | **−71% to −83% memory** |",
  "",
  "Estimate for the live process above: about 8.9 of its 9.87 GB go away, about 7.5% of everything it allocated.",
].join("\n");

function serve(lang, theme, ctl) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}"};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    const settings = { theme, lang, version: "0.1.700", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425", fx: { rate: 7.2, at: new Date().toISOString() } };
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/whatsnew") return json({ show: false, current: "0.1.700", releases: [] });
    if (url.pathname === "/api/update") return json({ state: "latest", current: "0.1.700" });
    if (url.pathname === "/api/update/notes") return json({ latest: "0.1.701", releases: ctl.ask });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// a table as [cells, alignment] per row, the header first
const read = (table) => table.evaluate((t) => [...t.querySelectorAll("tr")].map((tr) => [...tr.children].map((c) => [c.tagName.toLowerCase(), c.textContent, getComputedStyle(c).textAlign])));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: tables in the release notes`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const open = async (theme, width, ask = []) => {
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        // WebKit's notice when a layout outruns its observers, not a fault
        page.on("pageerror", (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) errors.push(e.message); });
        await page.route("**/*", serve(lang, theme, { ask }));
        await page.goto("http://magpie.test/?view=agents");
        await page.locator("#agents").waitFor({ state: "attached" });
        await page.evaluate(() => import("./whatsnew.js"));
        return { page, errors };
      };
      const show = (page, releases) => page.evaluate((r) => window.wnShow(r, false, { current: "0.1.700" }), releases);
      const shot = async (page, name) => {
        if (!process.env.ARTIFACT_DIR) return;
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.waitForTimeout(300);
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${name}.png`) });
      };

      // one release: the table drawn, aligned as written; the rest text
      {
        const { page, errors } = await open("light", 1000);
        await show(page, [{ version: "0.1.700", notes: NOTES }]);
        const notes = page.locator("#modal .whatsnew .wn-notes").first();
        await notes.waitFor();
        const tables = notes.locator(":scope > .wn-tbl > table");
        assert.equal(await tables.count(), 2, "two tables, the malformed ones left out");
        assert.deepEqual(await read(tables.first()), [
          [["th", "Operation", "left"], ["th", "Before", "right"], ["th", "After", "center"], ["th", "Change", "left"]],
          [["td", "Is there an image? (Chat)", "left"], ["td", "50.5 MB", "right"], ["td", "3.5 KB", "center"], ["td", "−99.99% memory", "left"]],
          [["td", "A a|b pipe", "left"], ["td", "1", "right"], ["td", "2", "center"], ["td", "", "left"]],
          [["td", "Cut", "left"], ["td", "1", "right"], ["td", "2", "center"], ["td", "3", "left"]],
        ]);
        // cells go through the inline markdown
        assert.equal(await tables.first().locator("td b").textContent(), "−99.99% memory");
        assert.equal(await tables.first().locator("td code").textContent(), "a|b");
        // a table without outer pipes, ended by a heading
        assert.deepEqual(await read(tables.nth(1)), [
          [["th", "Metric", "left"], ["th", "Old", "right"], ["th", "New", "right"]],
          [["td", "Time", "left"], ["td", "1.7 ms", "right"], ["td", "0.4 ms", "right"]],
        ]);
        // a delimiter of the wrong width, or none, leaves the lines as text
        assert.deepEqual(await notes.locator(":scope > p").allTextContents(), [
          "Measured on mote, per call:",
          "Estimate: about 8.9 GB.",
          "| Not | a table |",
          "| --- |",
          "| no delimiter | here |",
          "| just text | too |",
        ]);
        assert.deepEqual(await notes.locator(":scope > .wn-h").allTextContents(), lang === "zh" ? ["性能改进", "Install"] : ["Performance Improvements", "Install"], "headings around it");
        assert.deepEqual(await notes.locator(":scope > ul > li").allTextContents(), ["Download it."]);
        assert.equal(await notes.locator(":scope > p", { hasText: "---" }).count(), 1);
        // hairlines between rows, in the theme's own line colour
        const lines = await tables.first().evaluate((tb) => {
          const css = getComputedStyle(document.documentElement);
          return [getComputedStyle(tb.querySelector("td")).borderBottomWidth, getComputedStyle(tb.querySelector("td")).borderBottomStyle, getComputedStyle(tb.querySelector("td")).borderLeftStyle, css.getPropertyValue("--line-2").trim() !== ""];
        });
        assert.deepEqual(lines, ["1px", "solid", "none", true]);
        assert.deepEqual(errors, []);
        await page.context().close();
      }

      // many releases merged: the table is kept whole, in the item of the
      // paragraph it follows, with that item's one version (WeltAn_X)
      for (const theme of ["light", "dark"]) {
        const { page, errors } = await open(theme, 1000);
        await show(page, [{ version: "0.1.701", notes: REAL }, { version: "0.1.700", notes: "## Bug Fixes\n\n- A fix." }]);
        const notes = page.locator("#modal .whatsnew .wn-merged");
        await notes.waitFor();
        const table = notes.locator("li > .wn-tbl > table");
        assert.equal(await table.count(), 1);
        const item = table.locator("xpath=../..");
        assert.match(await item.textContent(), /^Measured on mote \(Apple M5 Pro\), a conversation with 8 screenshots/);
        const rows = await read(table);
        assert.equal(rows.length, 8);
        assert.deepEqual(rows[0].map((c) => c[1]), ["Operation", "Before", "After", "Change"]);
        assert.deepEqual(rows[7].map((c) => c[1]), ["Read every image (DeepSeek files, vision)", "121–141 MB", "20–40 MB", "−71% to −83% memory"]);
        assert.deepEqual(await item.locator(".wn-v").allTextContents(), ["v0.1.701"]);
        assert.equal(await notes.locator("li", { hasText: "| ---" }).count(), 0, "no raw table lines");
        await shot(page, theme + "-merged");
        assert.deepEqual(errors, []);
        await page.context().close();
      }

      // narrow, the update's ask with the real notes: the table scrolls
      // inside the dialog, which stays inside the window
      for (const theme of ["light", "dark"]) {
        const { page, errors } = await open(theme, 420, [{ version: "0.1.701", notes: REAL }]);
        await page.evaluate(() => window.wnConfirm({ latest: "0.1.701", current: "0.1.700" }, () => {}, null));
        const ask = page.locator("#modal .update-ask");
        await ask.waitFor();
        const box = ask.locator(".wn-notes > .wn-tbl");
        await box.waitFor();
        const m = await box.evaluate((b) => {
          const notes = b.closest(".wn-notes"), ed = b.closest(".editor").getBoundingClientRect();
          return { scrolls: b.scrollWidth > b.clientWidth, fits: b.clientWidth <= notes.clientWidth, notes: notes.scrollWidth <= notes.clientWidth + 1, ed: ed.left >= 0 && ed.right <= innerWidth, overflow: getComputedStyle(b).overflowX };
        });
        assert.deepEqual(m, { scrolls: true, fits: true, notes: true, ed: true, overflow: "auto" });
        await shot(page, theme + "-narrow-ask");
        assert.deepEqual(errors, []);
        await page.context().close();
      }

      // a single release wide, for a look in both themes
      if (process.env.ARTIFACT_DIR) for (const theme of ["light", "dark"]) {
        const { page } = await open(theme, 1000);
        await show(page, [{ version: "0.1.6063", notes: REAL }]);
        await page.locator("#modal .whatsnew .wn-tbl").waitFor();
        await shot(page, theme + "-single");
        await page.context().close();
      }
    });
  }
}
