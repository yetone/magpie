// Run with Node's test runner and Playwright on the module path; see README.md.
// Import names the file's plugins that aren't on this computer yet before
// it installs them:
// - the first Import looks in the file (/api/backup/look) and stops with
//   them listed under a ticked tick, a Git one by its address; the second
//   puts the file in and sends the list that was shown, none unticked.
// - a file with none new is put in by one Import, with none.
// - another passphrase or file, or the file saved over since, takes the
//   list away: it is looked at again, never put in with the list before.
// - with 60 plugins and an address as long as they come, Import is still
//   within reach.
// - the lines after say which were added, which weren't installed and
//   which the file leaves out; Export says the last too. They are in
//   sight, clear of the tabs held at the top, in a low window too.
// In every language, at 980 and 420px, Chromium and WebKit, nothing wider
// than the window. The API is faked; nothing is installed or written.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const os = require("node:os");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, openPart } = require("./reader.cjs");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const { I18N } = strings();
const tr = (lang, k, vars = {}) => {
  const s = lang === "en" ? k : I18N[lang][k];
  assert.equal(typeof s, "string", `${lang} has ${JSON.stringify(k)}`);
  return s.replace(/\{(\w+)\}/g, (_, v) => vars[v]);
};

const TICK = "Install these, not on this computer yet";
const SKIPPED = "Plugins not installed: {names}";
const LEFT_HERE = "Plugins added from a folder or file aren't in the backup: {names}. To use them on another computer, copy them there and add them in Plugins.";
const LEFT_THERE = "Plugins added from a folder or file aren't in the backup: {names}. To use them here, copy them from the other computer and add them in Plugins.";
const NEW = ["@acme/opencode-notes@1.4.2", "github:acme/a-plugin-with-quite-a-long-name-of-its-own#v2.0.1", "opencode-wakatime"];

function serve(lang, theme, posts, look) {
  const settings = {
    theme, lang, tray: "panel", version: "test", dir: "/tmp/magpie",
    gateway: "http://127.0.0.1:3425", visionModels: [], imageGenModels: [],
    fx: { rate: 7.2, stale: false },
  };
  return async (route) => {
    const request = route.request();
    const pathname = new URL(request.url()).pathname;
    const json = (data) => route.fulfill({ json: data });
    const post = () => { const body = request.postDataJSON(); posts.push({ path: pathname, body }); return body; };
    if (pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:false};` });
    if (pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (pathname === "/api/settings") return json(settings);
    if (pathname === "/api/usage/quotas") return json([]);
    if (pathname === "/api/groups") return json({ groups: [], models: [] });
    if (pathname === "/api/plugins") return json({ plugins: [] });
    if (pathname === "/api/davsync") return json({ on: false });
    if (pathname === "/api/autobackup") return json({ on: false, hours: 24, keep: 7, dir: "/home/me/auto-backups", backups: [] });
    if (pathname === "/api/backup/export") { post(); return json({ path: "~/magpie.magpie-backup", providers: 3, profiles: 0, agents: 2, pluginsLeft: ["my-plugin", "tools.ts"] }); }
    if (pathname === "/api/backup/look") { post(); return json({ plugins: look.plugins }); }
    if (pathname === "/api/backup/import") {
      const b = post();
      return json({ Added: 1, Replaced: 0, Profiles: 0, Agents: 0, ...(b.plugins?.length ? { Plugins: b.plugins } : { PluginsSkipped: look.plugins }), PluginsLeft: ["my-plugin"] });
    }
    if (pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, pathname === "/" ? "index.html" : pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const sealed = (name = "magpie.magpie-backup", bytes = "sealed") => ({ name, mimeType: "application/octet-stream", buffer: Buffer.from(bytes) });

// settingsAt opens Settings › Sync in a browser of its own, with the page's
// Import and Export at hand.
async function settingsAt(t, engine, width, lang, theme) {
  const w = (k, vars) => tr(lang, k, vars);
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce", deviceScaleFactor: 2, colorScheme: theme })).newPage();
  const errors = [], posts = [], look = { plugins: NEW };
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, theme, posts, look));
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const shot = async (what) => {
    if (!process.env.ARTIFACT_DIR) return;
    await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
    await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${lang}-${theme}-${what}.png`) });
  };
  const all = (p) => posts.filter((x) => x.path === p);
  const waitPosts = async (p, n) => {
    for (let i = 0; i < 250 && all(p).length < n; i++) await page.waitForTimeout(20);
    assert.equal(all(p).length, n, `${p} posted ${n} times`);
    return all(p).at(-1).body;
  };
  const click = async (loc) => { await reach(page, loc); await loc.click(); };

  await page.goto("http://magpie.test/");
  await page.locator("#prefs").click();
  await openPart(page, "sync");
  const list = page.locator("#syncList"), form = list.locator(".sync-form");
  const exact = (s) => new RegExp("^" + s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "$");
  const button = (name) => list.locator(".row.pref").filter({ has: page.locator(".name", { hasText: exact(w(name)) }) }).locator("button");
  const go = form.locator("button.primary"), pass = form.locator("input[type=password]");
  const tick = form.locator("label.tick", { hasText: exact(w(TICK)) }), named = form.locator(".sync-plugins > div");
  const choose = async (file) => {
    await form.locator("input[type=file]").setInputFiles(file);
    await form.locator(".fname", { hasText: file.name || path.basename(file) }).waitFor();
  };
  const open = async (as, file = sealed()) => {
    await click(button("Import"));
    await choose(file);
    await pass.fill(as);
  };
  const wide = async () => assert.deepEqual(await page.evaluate(() => [...document.querySelectorAll("#syncList .sync-form, #syncList .sync-form .sync-plugins, #syncList .sync-form .sync-plugins > div, #syncList .sync-form .done")]
    .filter((e) => e.getBoundingClientRect().right > innerWidth + 0.5 || e.scrollWidth > e.clientWidth + 1).map((e) => e.className + " " + e.textContent.slice(0, 40))), [], "wider than its place");
  // what came of it, each line clear of the tabs held at the top
  // where the page shows from: under the tabs held at the top
  const from = () => page.evaluate(() => {
    const view = document.querySelector("#view-settings"), v = view.getBoundingClientRect();
    return Math.max(v.top, ...[...view.querySelectorAll("*")].filter((n) => {
      const r = n.getBoundingClientRect();
      return getComputedStyle(n).position === "sticky" && r.top <= v.top + 1 && r.bottom > v.top;
    }).map((n) => n.getBoundingClientRect().bottom));
  });
  // the button as high as it goes, the form above it out of sight
  const goHigh = async () => {
    const top = await from(), under = async () => (await go.boundingBox()).y - top;
    await go.hover();
    await page.mouse.wheel(0, Math.round(await under() - 12));
    for (let i = 0; i < 40 && await under() >= 24; i++) await page.waitForTimeout(50);
    const y = await under();
    assert.ok(y >= 0 && y < 24, `the button is ${y}px under the tabs`);
    await go.click();
  };
  const lines = async () => {
    await form.locator(".done").first().waitFor();
    await page.waitForTimeout(300);
    assert.deepEqual(await page.evaluate((top) => {
      const v = document.querySelector("#view-settings").getBoundingClientRect();
      return [...document.querySelectorAll("#syncList .sync-form .done")].filter((e) => { const b = e.getBoundingClientRect(); return b.top < top || b.bottom > v.bottom; }).map((e) => e.textContent);
    }, await from()), [], "a line of the result is out of sight");
    return form.locator(".done").allTextContents();
  };
  const names = (list) => ({ names: list.join(lang === "en" ? ", " : w(", ")) });
  return { page, errors, posts, look, shot, all, waitPosts, click, goHigh, list, form, button, go, pass, tick, named, choose, open, wide, lines, names, w };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [980, 420]) {
    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
      for (const theme of (process.env.ARTIFACT_DIR ? ["light", "dark"] : ["light"])) {
        test(`${engine} ${width}px ${lang} ${theme}: Import names the plugins before it installs them`, async (t) => {
          const { errors, look, shot, all, waitPosts, click, button, go, pass, tick, named, open, wide, lines, names, w, page } = await settingsAt(t, engine, width, lang, theme);

          // the first Import names them and stops
          await open("wrong one");
          assert.equal(await tick.isVisible(), false, "plugins asked about before the file is opened");
          await click(go);
          await waitPosts("/api/backup/look", 1);
          await tick.waitFor();
          // another passphrase: looked at again
          await pass.fill("correct horse");
          assert.equal(await tick.isVisible(), false, "the list stays over another passphrase");
          await click(go);
          assert.equal((await waitPosts("/api/backup/look", 2)).pass, "correct horse");
          await tick.waitFor();
          assert.deepEqual(await named.allTextContents(), NEW);
          assert.equal(await tick.locator("input").isChecked(), true);
          assert.equal(all("/api/backup/import").length, 0, "put in before the plugins were seen");
          await wide();
          await reach(page, go);
          await shot("1-asked");
          // the second puts it in, the plugins as ticked
          await click(go);
          assert.deepEqual((await waitPosts("/api/backup/import", 1)).plugins, NEW);
          let said = await lines();
          assert.ok(said.includes(w("Plugins added: {names}", names(NEW))), said.join("\n"));
          assert.ok(said.includes(w(LEFT_THERE, names(["my-plugin"]))), said.join("\n"));
          await wide();
          await shot("2-installed");
          await click(button("Import"));

          // unticked: none
          await open("correct horse");
          await click(go);
          await tick.waitFor();
          await click(tick.locator("input"));
          await click(go);
          assert.deepEqual((await waitPosts("/api/backup/import", 2)).plugins, []);
          said = await lines();
          assert.ok(said.includes(w(SKIPPED, names(NEW))), said.join("\n"));
          await shot("3-left");
          await click(button("Import"));

          // none new: one Import
          look.plugins = null;
          await open("correct horse");
          await click(go);
          assert.deepEqual((await waitPosts("/api/backup/import", 3)).plugins, []);
          await lines();
          await click(button("Import"));

          // Export names the ones it leaves out
          await click(button("Export"));
          await pass.nth(0).fill("correct horse");
          await pass.nth(1).fill("correct horse");
          await click(go);
          said = await lines();
          assert.ok(said.includes(w(LEFT_HERE, names(["my-plugin", "tools.ts"]))), said.join("\n"));
          await wide();
          await shot("4-export");
          assert.deepEqual(errors, []);
        });
      }
    }

    test(`${engine} ${width}px: the list is always the file's that Import would put in`, async (t) => {
      const { errors, look, shot, all, waitPosts, click, go, tick, named, choose, open, wide, page, w } = await settingsAt(t, engine, width, "zh", "light");
      const none = () => assert.equal(all("/api/backup/import").length, 0, "put in with the list before");
      const b64 = (x) => Buffer.from(x).toString("base64");

      // another file chosen
      await open("correct horse");
      await click(go);
      await tick.waitFor();
      await choose(sealed("other.magpie-backup", "another"));
      assert.equal(await tick.isVisible(), false, "the list stays over another file");
      look.plugins = ["another-plugin"];
      await click(go);
      assert.equal((await waitPosts("/api/backup/look", 2)).data, b64("another"));
      await tick.waitFor();
      assert.deepEqual(await named.allTextContents(), ["another-plugin"]);
      none();

      // the file saved over after it was looked at, its length and time as
      // they were: looked at again
      const dir = await fs.mkdtemp(path.join(os.tmpdir(), "import-plugins-"));
      t.after(() => fs.rm(dir, { recursive: true, force: true }));
      const file = path.join(dir, "saved.magpie-backup");
      const save = async (what, at) => { await fs.writeFile(file, what); await fs.utimes(file, at, at); };
      await save("one", 1700000000);
      await choose(file);
      await click(go);
      assert.equal((await waitPosts("/api/backup/look", 3)).data, b64("one"));
      await tick.waitFor();
      await save("two", 1700000000);
      look.plugins = ["a-third-plugin"];
      await click(go);
      assert.equal((await waitPosts("/api/backup/look", 4)).data, b64("two"));
      await tick.waitFor();
      assert.deepEqual(await named.allTextContents(), ["a-third-plugin"]);
      none();

      // saved over later: looked at again, or, where the browser won't read
      // it any more, to be chosen again
      await save("and three", 1700000060);
      look.plugins = [...Array(60)].map((_, i) => `github:acme/plugin-${i}`).concat("git+https://git.example/" + "a-very-long-address/".repeat(20) + "plugin.git");
      await click(go);
      const again = page.locator("#syncList .sync-form", { hasText: w("Choose a file first") });
      for (let i = 0; i < 250 && all("/api/backup/look").length < 5 && !await again.isVisible(); i++) await page.waitForTimeout(20);
      if (all("/api/backup/look").length < 5) {
        assert.equal(await tick.isVisible(), false, "the list stays over a file that can't be read");
        none();
        await choose(file);
        await click(go);
      }
      assert.equal((await waitPosts("/api/backup/look", 5)).data, b64("and three"));
      await tick.waitFor();
      none();

      // the longest list: Import within reach, and what is sent is it
      assert.deepEqual(await named.allTextContents(), look.plugins);
      await wide();
      await shot("5-long");
      await click(go);
      assert.deepEqual((await waitPosts("/api/backup/import", 1)).plugins, look.plugins);
      assert.deepEqual(errors, []);
    });

    // a low window, and the page long below the form: only the page itself
    // brings the lines up from under the tabs
    test(`${engine} ${width}px: what came of it comes into sight`, async (t) => {
      const { errors, page, list, click, goHigh, button, open, go, tick, pass, lines } = await settingsAt(t, engine, width, "zh", "light");
      await page.setViewportSize({ width, height: 640 });
      await list.evaluate((e) => { const more = document.createElement("div"); more.style.height = "2000px"; e.after(more); });
      await open("correct horse");
      await click(go);
      await tick.waitFor();
      await goHigh();
      await lines();
      await click(button("Import"));
      await click(button("Export"));
      await pass.nth(0).fill("correct horse");
      await pass.nth(1).fill("correct horse");
      await goHigh();
      await lines();
      assert.deepEqual(errors, []);
    });
  }
}
