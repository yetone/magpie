// Run with Node's test runner and Playwright on the module path; see README.md.
// The Sessions page draws folders that share a path as a tree
// (shangyuan0818 on Discord: X/Y/1, X/Y/2 and X/Z/3 were three rows at the
// top, Y and Z as far apart as two projects). X is one row; opened, it
// lists its subfolders Y and Z above its own sessions; Y holds two
// sessions and Z one. A chain of folders with nothing of their own between
// is one row (lib/core), the home folder and the folders above it are never
// a row of their own, and a row counts every session under it. Open and
// shut is kept while the agent is shown; a session's folders open to it.
// POSIX and Windows paths (backslashes, a drive letter written in either
// case), every language, Chromium and WebKit, wide and narrow; no backend,
// the API is faked here. MAGPIE_ASSETS selects older assets to see it
// fail; BROWSER, LANGS and WIDTHS narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const at = (min) => new Date(Date.now() - min * 60e3).toISOString();
const sess = (id, cwd, title, min) => ({
  agent: "claude", id, cwd, title, start: at(min + 5), last: at(min), models: [],
  resume: `claude --resume ${id}`, path: `~/.claude/projects/x/${id}.jsonl`, size: 1024, messages: 4, files: 1, deletable: true,
});

// the reporter's folders under a home, newest first, in a system's own
// spelling: j joins a path under home
const OS = {
  posix: { home: "/home/me", j: (...p) => ["/home/me", ...p].join("/") },
  windows: { home: "C:\\Users\\me", j: (...p) => ["C:\\Users\\me", ...p].join("\\") },
};
function sessionsOf(os) {
  const { j } = OS[os];
  return [
    sess("y-1", j("X", "Y"), "one", 10),
    sess("z-3", os === "windows" ? j("X", "Z").replace(/^C:/, "c:") : j("X", "Z"), "three", 20),
    sess("y-2", j("X", "Y"), "two", 30),
    sess("x-4", j("X"), "four", 40),
    sess("c-5", j("X", "lib", "core"), "five", 50),
    sess("b-1", j("blog"), "the post", 300),
    sess("d-1", j("deep", "a", "b"), "deep down", 500),
  ];
}

function serve(lang, os) {
  const sessions = sessionsOf(os);
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/sessions/manage") {
      return json({ agents: [{ agent: "claude", count: sessions.length, deletable: true, name: "Claude Code", icon: "claude" }],
        agent: "claude", home: OS[os].home, sessions, terminal: false, trash: [], trashDir: "~/.local/share/magpie/trash/sessions" });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const list = (v) => v ? v.split(",") : null;
for (const engine of list(process.env.BROWSER) || ["chromium", "webkit"]) {
  for (const lang of list(process.env.LANGS) || ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of (list(process.env.WIDTHS) || ["1000", "420"]).map(Number)) {
      for (const os of ["posix", "windows"]) {
        test(`${engine} ${lang} ${width}px ${os}: folders that share a path are one tree`, async (t) => {
          const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
          const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
          t.after(async () => {
            if (process.env.ARTIFACT_DIR) {
              await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
              await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${os}-sessions-folder-tree.png`), fullPage: true });
            }
            await browser.close();
          });
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, os));
          await page.goto("http://magpie.test/?view=providers");
          await page.evaluate(() => show("sessions"));
          const view = page.locator("#view-sessions");
          const tr = (k, vars) => page.evaluate(([k, vars]) => t(k, vars), [k, vars]);
          const top = view.locator(".sm-folders > .sm-group");
          await top.first().waitFor();
          const sep = os === "windows" ? "\\" : "/";
          // a group's own rows: its subfolders' names, then its sessions' ids
          const inside = (g) => g.evaluate((g) => [...g.children].flatMap((c) =>
            c.matches(".sm-group") ? [c.querySelector(":scope > .row.sm-folder .fold .name").textContent]
            : c.matches(".sm-item") ? [c.querySelector(".row.sm-sess").dataset.id] : []));
          const group = (g, name) => g.locator(":scope > .sm-group").filter({ has: page.locator(":scope > .row.sm-folder .fold .name", { hasText: new RegExp("^" + name.replace(/[\\/]/g, "\\$&") + "$") }) });
          const fold = (g) => g.locator(":scope > .row.sm-folder .fold");
          const count = async (g) => (await g.locator(":scope > .row.sm-folder .sm-when .note").textContent()).trim();

          // X, then the other projects, newest first; the home folder is
          // no row, and deep/a/b is one row named b, in ~/deep/a
          assert.deepEqual(await top.locator(":scope > .row.sm-folder .fold .name").allTextContents(), ["X", "blog", "b"]);
          const x = top.nth(0);
          assert.equal(await count(x), await tr("{n} sessions", { n: 5 }), "X counts every session under it");
          assert.equal(await x.locator(":scope > .row.sm-folder .sm-latest").textContent(), "one");
          if (width > 560) {
            assert.equal(await x.locator(":scope > .row.sm-folder .sm-path").textContent(), "~");
            assert.equal(await top.nth(2).locator(":scope > .row.sm-folder .sm-path").textContent(), ["~", "deep", "a"].join(sep));
          }

          // the newest session's folders are open down to it: X's
          // subfolders first, newest first, then its own session; lib/core
          // is one row
          assert.equal(await fold(x).getAttribute("aria-expanded"), "true");
          assert.deepEqual(await inside(x), ["Y", "Z", ["lib", "core"].join(sep), "x-4"]);
          const y = group(x, "Y"), z = group(x, "Z");
          assert.equal(await fold(y).getAttribute("aria-expanded"), "true");
          assert.deepEqual(await inside(y), ["y-1", "y-2"]);
          assert.equal(await count(y), await tr("{n} sessions", { n: 2 }));
          assert.equal(await fold(z).getAttribute("aria-expanded"), "false");
          assert.deepEqual(await inside(z), []);
          assert.equal(await count(z), await tr("{n} session", { n: 1 }));
          // a subfolder's row has no "where": it is under its folder
          assert.equal(await y.locator(":scope > .row.sm-folder .sm-path").count(), 0);
          assert.equal(await y.locator(":scope > .row.sm-folder").getAttribute("title"), OS[os].j("X", "Y"));

          // a subfolder is set in under its folder, and its sessions under it
          const left = (l) => l.evaluate((e) => e.getBoundingClientRect().left + parseFloat(getComputedStyle(e).paddingLeft));
          const xRow = x.locator(":scope > .row.sm-folder"), yRow = y.locator(":scope > .row.sm-folder");
          const xSess = x.locator(':scope > .sm-item .row.sm-sess[data-id="x-4"]'), ySess = y.locator(':scope > .sm-item .row.sm-sess[data-id="y-1"]');
          assert(await left(yRow) > await left(xRow), "Y is set in under X");
          assert(await left(ySess) > await left(xSess), "Y's sessions are set in under X's");

          // a click opens Z and shuts Y; the keyboard shuts X
          await fold(z).click();
          assert.deepEqual(await inside(z), ["z-3"]);
          await fold(y).click();
          assert.equal(await fold(y).getAttribute("aria-expanded"), "false");
          assert.deepEqual(await inside(y), []);
          await fold(x).focus();
          await page.keyboard.press("Enter");
          assert.equal(await fold(x).getAttribute("aria-expanded"), "false");
          assert.deepEqual(await inside(x), []);
          // and opens it again as it was: Y shut, Z open
          await page.keyboard.press("Space");
          assert.equal(await fold(x).getAttribute("aria-expanded"), "true");
          assert.equal(await fold(y).getAttribute("aria-expanded"), "false");
          assert.deepEqual(await inside(z), ["z-3"]);

          // a filter opens every folder; cleared, they are as they were
          const filter = view.locator(".sm-filter");
          await filter.fill("t");
          await page.waitForFunction(() => document.querySelector('#view-sessions .row.sm-sess[data-id="y-2"]'));
          await filter.fill("");
          await page.waitForFunction(() => !document.querySelector('#view-sessions .row.sm-sess[data-id="y-2"]'));
          assert.deepEqual(await inside(z), ["z-3"]);

          // away and back on the same agent: still as left
          await page.evaluate(() => show("providers"));
          await page.evaluate(() => show("sessions"));
          await top.first().waitFor();
          assert.equal(await fold(y).getAttribute("aria-expanded"), "false");
          assert.deepEqual(await inside(z), ["z-3"]);

          // in Select, X's box picks every session under it
          await view.locator(".sm-select").click();
          await x.locator(":scope > .row.sm-folder .sm-folder-check").check();
          await page.waitForFunction(() => document.querySelectorAll("#view-sessions .sm-check:checked").length >= 2);
          assert.equal(await z.locator(":scope > .row.sm-folder .sm-folder-check").isChecked(), true);
          assert.equal((await view.locator(".sm-bar .sm-count").textContent()).trim(), await tr("{n} selected", { n: 5 }));
          await view.locator(".sm-select").click();

          const wide = await page.evaluate(() => document.documentElement.scrollWidth > innerWidth);
          assert.equal(wide, false, "nothing runs past the window");
          assert.deepEqual(errors, []);
        });
      }
    }
  }
}
