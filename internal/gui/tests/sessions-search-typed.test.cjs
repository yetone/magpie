// Run with Node's test runner and Playwright on the module path; see README.md.
// The Sessions page's search can look only at what the user typed in each
// turn (choco9527 on Discord: a team's 12.7k gateway sessions all held a
// word their system prompt and the history sent again did). A menu beside
// the search field ticks "Only what I typed"; the page then asks
// /api/sessions/search and /api/sessions/said with only=typed, shows that
// search's hits, never the whole search's, marks the button while it is
// on, and keeps it on after a reload. The button sits beside the field,
// inside the head, at every width. In every language, Chromium and WebKit,
// wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const at = (min) => new Date(Date.now() - min * 60e3).toISOString();
const gw = (id, title, min) => ({
  agent: "pi", id, cwd: "", title, gateway: true, start: at(min + 5), last: at(min), models: [{ model: "m" }], size: 2048, deletable: true,
});
// ses_01's user asked about the parser; ses_02's system prompt names it
const said = { ses_01: "fix the parser please", ses_02: "you are a parser expert" };
const typed = { ses_01: "fix the parser please" };

function serve(lang, log) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  const sessions = [gw("ses_02", "tidy the docs", 1), gw("ses_01", "first ask", 5)];
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/sessions/manage") {
      return json({
        agents: [{ agent: "pi", count: sessions.length, deletable: true, name: "Pi", icon: "pi" }],
        agent: "pi", sessions, terminal: false, trash: [], trashDir: "~/trash", recording: true, recorded: true,
      });
    }
    if (url.pathname === "/api/sessions/said") {
      log.said.push(url.searchParams.get("only") || "");
      return json({ hits: [], indexed: 0, total: 0 });
    }
    if (url.pathname === "/api/sessions/search") {
      const q = url.searchParams.get("q"), only = url.searchParams.get("only") || "";
      log.search.push({ q, only });
      const hits = [];
      for (const [id, text] of Object.entries(only === "typed" ? typed : said)) {
        const i = text.toLowerCase().indexOf(q);
        if (i >= 0) hits.push({ id, role: "user", kind: "text", before: text.slice(0, i), match: text.slice(i, i + q.length), after: text.slice(i + q.length) });
      }
      return route.fulfill({ json: { hits, searched: 2, total: 2 } }).catch(() => {});
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

const KEYS = ["Options", "Only what I typed", "Search sessions"];
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 560, 420];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the search can look only at what the user typed`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of WIDTHS) {
      await t.test(`${lang} at ${width}`, async () => {
        const context = await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const log = { search: [], said: [] };
        await page.route("**/*", serve(lang, log));
        const open = async () => {
          await page.goto("http://magpie.test/?view=providers");
          await page.locator('#nav button[data-view="sessions"]').first().click();
          await page.locator('#view-sessions .row.sm-sess[data-id="ses_01"]').waitFor();
        };
        await open();
        const view = page.locator("#view-sessions");
        const row = (id) => view.locator(`.row.sm-sess[data-id="${id}"]`);
        const filter = view.locator(".sm-filter");
        const opts = view.locator(".sm-find-opts");
        const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);

        // the whole search: the system prompt's word finds ses_02 too
        await filter.fill("parser");
        await row("ses_02").locator(".sm-hit mark").waitFor();
        assert.deepEqual(log.search.at(-1), { q: "parser", only: "" });
        assert.equal(await opts.getAttribute("aria-label"), await tr("Options"));
        assert.equal(await opts.evaluate((b) => b.classList.contains("on")), false);

        // the button sits beside the field, inside the head, nothing over it
        const box = await page.evaluate(() => {
          const r = (s) => document.querySelector(s).getBoundingClientRect();
          const f = r("#view-sessions .sm-filter"), o = r("#view-sessions .sm-find-opts"), h = r("#view-sessions .sm-head");
          const mid = document.elementFromPoint(o.left + o.width / 2, o.top + o.height / 2);
          return { f: [f.left, f.right, f.top, f.bottom], o: [o.left, o.right, o.top, o.bottom], h: [h.left, h.right], hit: !!mid?.closest(".sm-find-opts"), over: document.documentElement.scrollWidth > innerWidth };
        });
        assert.ok(box.o[0] >= box.f[1] - 0.5, `the button is right of the field: ${JSON.stringify(box)}`);
        assert.ok(box.o[0] - box.f[1] <= 12, `and beside it: ${JSON.stringify(box)}`);
        assert.ok(Math.abs((box.o[2] + box.o[3]) / 2 - (box.f[2] + box.f[3]) / 2) <= 2, `on the field's line: ${JSON.stringify(box)}`);
        assert.ok(box.o[1] <= box.h[1] + 0.5 && box.hit && !box.over, `inside the head, reachable: ${JSON.stringify(box)}`);

        // its menu ticks Only what I typed, and the search asks again
        await opts.click();
        const item = page.locator('.proto-menu .pm-item[role="menuitemcheckbox"]');
        assert.equal(await item.count(), 1);
        assert.equal(await item.getAttribute("role"), "menuitemcheckbox");
        assert.equal(await item.getAttribute("aria-checked"), "false");
        assert.equal(await item.locator(".pm-name").textContent(), await tr("Only what I typed"));
        assert.equal(await page.locator(".proto-menu .pm-head").first().textContent(), await tr("Search sessions"));
        await item.click();
        await row("ses_01").locator(".sm-hit mark").waitFor();
        assert.deepEqual(log.search.at(-1), { q: "parser", only: "typed" });
        assert.equal(log.said.at(-1), "typed", "other agents' sessions are searched the same way");
        assert.equal(await row("ses_02").count(), 0, "a session whose system prompt said it is left out");
        assert.equal(await view.locator(".sm-find-opts.on").count(), 1);
        assert.equal(await filter.inputValue(), "parser", "the words stay");
        assert.ok(await view.locator(".sm-find-opts").evaluate((b) => b === document.activeElement), "the focus stays on the button");

        // it stays on after a reload, and is ticked in the menu
        await open();
        await filter.fill("parser");
        await row("ses_01").locator(".sm-hit mark").waitFor();
        assert.deepEqual(log.search.at(-1), { q: "parser", only: "typed" });
        assert.equal(await row("ses_02").count(), 0);
        await opts.click();
        assert.equal(await item.getAttribute("aria-checked"), "true");
        if (process.env.SCREENSHOT_DIR) {
          await fs.mkdir(process.env.SCREENSHOT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.SCREENSHOT_DIR, `${engine}-${lang}-${width}-sessions-search-typed.png`) });
        }
        // turned off, the whole search is back
        await item.click();
        await row("ses_02").locator(".sm-hit mark").waitFor();
        assert.deepEqual(log.search.at(-1), { q: "parser", only: "" });
        assert.equal(await view.locator(".sm-find-opts.on").count(), 0);

        if (lang !== "en") {
          const missing = await page.evaluate(([lang, keys]) => keys.filter((k) => !I18N[lang]?.[k]), [lang, KEYS]);
          assert.deepEqual(missing, [], `${lang} has every string`);
        }
        assert.deepEqual(errors, []);
        await context.close();
      });
    }
  });
}
