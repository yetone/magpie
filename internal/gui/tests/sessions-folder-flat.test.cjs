// Run with Node's test runner and Playwright on the module path; see README.md.
// nuzar_0 on X: the Sessions page's folders as a flat list, one row for each
// folder that holds sessions, newest first, none under another. The tree
// stays what the page starts with; the choice is in the menu beside the
// search and is kept. Two folders of one name are told apart by as much of
// their path as differs. A folder's box and delete are its own sessions
// alone. POSIX, Windows and WSL paths, every language, Chromium and WebKit,
// wide and narrow; no backend, the API is faked here. MAGPIE_ASSETS selects
// older assets to see it fail; BROWSER, LANGS and WIDTHS narrow a run.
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

// each system's folders, newest first, and what the flat list names them:
// [name, where the rest of the path is, sessions]
const OS = {
  posix: {
    home: "/home/me", temp: "/tmp/run-1",
    paths: { api: "/home/me/web/api", api2: "/home/me/app/api", app: "/home/me/app", srv: "/srv/app/api", blog: "/home/me/blog" },
    flat: [["web/api", "~", 2], ["~/app/api", "", 1], ["app", "~", 2], ["blog", "~", 1], ["No folder", "", 1], ["srv/app/api", "/", 1]],
  },
  windows: {
    home: "C:\\Users\\me", temp: "C:\\Users\\me\\AppData\\Local\\Temp\\run-1",
    // api's second session writes the drive in the other case
    paths: { api: "C:\\Users\\me\\web\\api", api2: "C:\\Users\\me\\app\\api", app: "C:\\Users\\me\\app", srv: "D:\\work\\app\\api", blog: "\\\\wsl$\\Ubuntu\\home\\me\\blog" },
    flat: [["web\\api", "~", 2], ["~\\app\\api", "", 1], ["app", "~", 2], ["blog", "\\\\wsl$\\Ubuntu\\home\\me", 1], ["No folder", "", 1], ["work\\app\\api", "D:", 1]],
  },
};
const sessionsOf = (os) => {
  const { paths: p, temp } = OS[os];
  return [
    sess("w-1", p.api, "the web's calls", 10),
    sess("a-1", p.api2, "the app's calls", 20),
    sess("p-1", p.app, "the app itself", 30),
    sess("w-2", os === "windows" ? p.api.replace(/^C:/, "c:") : p.api, "more calls", 40),
    sess("p-2", p.app, "the app again", 50),
    sess("b-1", p.blog, "the post", 300),
    sess("n-1", "", "no folder chat", 400),
    sess("s-1", p.srv, "the server's", 500),
    sess("t-1", temp, "a scratch run", 600),
  ];
};
// more folders than a page of the list holds
const many = () => Array.from({ length: 105 }, (_, i) => sess(`m-${i}`, `/home/me/group${i % 5}/p${i}`, `task ${i}`, 700 + i));

function serve(lang, os, st) {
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
      return json({ agents: [{ agent: "claude", count: st.sessions.length, deletable: true, name: "Claude Code", icon: "claude" }],
        agent: "claude", home: OS[os].home, sessions: st.sessions, terminal: false, trash: [], trashDir: "~/.local/share/magpie/trash/sessions" });
    }
    if (url.pathname === "/api/sessions/search") return json({ hits: {} });
    if (url.pathname === "/api/sessions/delete") {
      const { ids } = route.request().postDataJSON();
      st.deleted.push(ids);
      st.sessions = st.sessions.filter((s) => !ids.includes(s.id));
      return json({ deleted: ids, refused: [] });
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
    for (const width of (list(process.env.WIDTHS) || ["1280", "420"]).map(Number)) {
      for (const os of ["posix", "windows"]) {
        test(`${engine} ${lang} ${width}px ${os}: the folders as a flat list, when the reader picks it`, async (t) => {
          const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
          const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
          const shot = async (what) => {
            if (!process.env.ARTIFACT_DIR) return;
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${os}-sessions-folder-flat-${what}.png`) }).catch(() => {});
          };
          t.after(async () => { await shot("end"); await browser.close(); });
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          const st = { sessions: sessionsOf(os), deleted: [] };
          await page.route("**/*", serve(lang, os, st));
          const view = page.locator("#view-sessions");
          const open = async () => {
            // the page itself: opened from Providers, that list drawn late
            // would close this one's menu
            await page.goto("http://magpie.test/?view=sessions");
            await view.locator(".sm-folders > .sm-group").first().waitFor();
          };
          await open();
          const tr = (k, vars) => page.evaluate(([k, vars]) => t(k, vars), [k, vars]);
          // the list's rows down the page: [name, where, sessions, how deep]
          const rows = (box = ".sm-folders") => view.locator(box).evaluate((b) => [...b.querySelectorAll(".row.sm-folder")].map((r) => [
            r.querySelector(".fold .name").textContent,
            r.querySelector(".sm-path")?.textContent || "",
            Number(r.querySelector(".sm-when .note").textContent.match(/\d+/)[0]),
            r.closest(".sm-group").parentElement.closest(".sm-group") ? 1 : 0,
          ]));
          const flat = [];
          for (const [name, where, n] of OS[os].flat) flat.push([name === "No folder" ? await tr(name) : name, where, n, 0]);
          const folder = (name) => view.locator(".row.sm-folder").filter({ has: page.locator(".fold .name", { hasText: new RegExp("^" + name.replace(/[\\/~$]/g, "\\$&") + "$") }) });
          const pick = async (word) => {
            await view.locator(".sm-find-opts").click();
            const names = await page.locator(".proto-menu .pm-item .pm-name").allTextContents();
            assert.deepEqual(names, [await tr("Only what I typed"), await tr("As a tree"), await tr("As a list")]);
            await page.locator(".proto-menu .pm-item").nth(names.indexOf(await tr(word))).click();
            await page.locator(".proto-menu").waitFor({ state: "detached" });
            assert.ok(await view.locator(".sm-find-opts").evaluate((b) => b === document.activeElement), "the focus stays on the button");
          };

          // the tree, until the reader picks: app holds its own and api's
          const tree = await rows();
          assert.equal(tree.length, flat.length - 1, `the tree at first: ${JSON.stringify(tree)}`);
          assert.equal(tree.find((r) => r[0] === "app")[2], 3);
          assert.equal(await view.locator(".sm-find-opts svg").evaluate((g) => g.getBoundingClientRect().width), 13, "the button's icon is squeezed");
          await view.locator(".sm-find-opts").click();
          assert.deepEqual(await page.locator(".proto-menu .pm-head").allTextContents(), [await tr("Search sessions"), await tr("Folder")]);
          assert.deepEqual(await page.locator(".proto-menu .pm-item").evaluateAll((es) => es.map((e) => [e.getAttribute("role"), e.getAttribute("aria-checked")])),
            [["menuitemcheckbox", "false"], ["menuitemradio", "true"], ["menuitemradio", "false"]]);
          await shot("menu");
          await page.keyboard.press("Escape");

          // flat: every folder that holds sessions, newest first, its own
          // sessions counted alone, those of one name told apart
          await pick("As a list");
          assert.deepEqual(await rows(), flat);
          // the names themselves differ: a phone's width shows no path
          assert.equal(new Set((await rows()).map((r) => r[0])).size, flat.length);
          assert.equal(await view.locator(".sm-find-opts.on").count(), 0, "marked only while the search is narrowed");
          assert.equal(await page.evaluate(() => document.scrollingElement.scrollWidth - innerWidth), 0);
          assert.equal(await folder(flat[1][0]).getAttribute("title"), OS[os].paths.api2, "the whole path in its tooltip");
          await shot("list");

          // Other folders are flat too, and the choice is kept
          await open();
          assert.deepEqual(await rows(), flat, "after a reload");
          await view.locator(".sm-others-fold").click();
          assert.deepEqual((await rows(".sm-others")).map((r) => r[0]), ["run-1"]);

          // a folder opens to its own sessions. One of api's opened to its
          // details stays in sight in the tree, where api is in app, folded
          // until now; and back
          const inside = (name) => folder(name).evaluate((r) => [...r.parentElement.querySelectorAll(".row.sm-sess")].map((s) => s.dataset.id));
          const api = flat[1][0], opens = async (name) => { if (await folder(name).locator(".fold").getAttribute("aria-expanded") === "false") await folder(name).locator(".fold").click(); };
          await opens(api);
          assert.deepEqual(await inside(api), ["a-1"]);
          assert.equal(await folder("app").locator(".fold").getAttribute("aria-expanded"), "false");
          await view.locator('.row.sm-sess[data-id="a-1"]').click();
          await view.locator(".sm-item.open").waitFor();
          await pick("As a tree");
          const again = await rows();
          assert.deepEqual(again.filter((r) => !r[3]), tree);
          assert.deepEqual(again.filter((r) => r[3]).map((r) => [r[0], r[2]]), [["api", 1]]);
          await view.locator('.row.sm-sess[data-id="a-1"]').waitFor();
          assert.equal(await view.locator(".sm-item.open").count(), 1, "the session stays open");
          await pick("As a list");
          assert.deepEqual(await inside(api), ["a-1"]);
          assert.equal(await view.locator(".sm-item.open").count(), 1);
          await opens("app");
          assert.deepEqual(await inside("app"), ["p-1", "p-2"]);

          // a search keeps the folders of what it finds, flat
          await view.locator(".sm-filter").fill("calls");
          await folder("app").waitFor({ state: "detached" });
          assert.deepEqual((await rows()).map((r) => [r[2], r[3]]), [[2, 0], [1, 0]]);
          assert.deepEqual(await view.locator(".row.sm-sess").evaluateAll((es) => es.map((e) => e.dataset.id)), ["w-1", "w-2", "a-1"]);
          await view.locator(".sm-filter").fill("");
          await folder("app").waitFor();

          // app's box and delete are its own two, not api's under it
          await view.locator(".sm-select").click();
          await folder("app").locator(".sm-folder-check").click();
          assert.equal((await view.locator(".sm-bar .sm-count").textContent()).trim(), await tr("{n} selected", { n: 2 }));
          await view.locator(".sm-bar .sm-delete").click();
          const ask = page.locator("#modal .sm-ask");
          await ask.waitFor();
          assert.ok((await ask.textContent()).includes(await tr("Delete all {n} sessions in {folder}?", { n: 2, folder: "app" })), await ask.textContent());
          await ask.locator("button").last().click();
          await folder("app").waitFor({ state: "detached" });
          assert.deepEqual(st.deleted.map((ids) => [...ids].sort()), [["p-1", "p-2"]]);
          assert.ok((await rows()).some((r) => r[0].endsWith("api")), "api, under it, is left");

          // more folders than a page: the rest at a click
          if (os === "posix") {
            st.sessions = [...sessionsOf(os), ...many()];
            await open();
            const shown = await rows();
            assert.ok(shown.length === 100 && shown.every((r) => !r[3]), `a page of them: ${shown.length}`);
            await view.locator(".sm-folders .sm-more-folders").click();
            assert.deepEqual((await rows()).map((r) => r[0]), [...flat.map((r) => r[0]), ...Array.from({ length: 105 }, (_, i) => `p${i}`)]);
          }
          assert.deepEqual(errors, []);
        });
      }
    }
  }
}
