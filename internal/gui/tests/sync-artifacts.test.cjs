// Run with Node's test runner and Playwright on the module path; see README.md.
// cheez_ai and Sn0wl3r0ker on X: the Artifacts pages in Sync. In the form
// they are a tick under Advanced, off and folded until picked; ticked, the
// line under it says what stays on each computer, and Save sends it. Opened
// again, Advanced is open with it ticked, and unticked it goes as off. Under
// the status: what didn't sync, and why, in red; a page too big and pages
// still on their way, quietly. With nothing to say, no line is there. In
// every language, Chromium and WebKit, at 980 and 420px. The API is faked;
// nothing is synced.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, openPart } = require("./reader.cjs");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const { I18N } = strings();
const hint = "Every page and all its versions. A page deleted here goes from the other computers too. Data, comments, permissions and shared links stay on each computer.";
const tr = (lang, k, vars = {}) => {
  const s = lang === "en" ? k : I18N[lang][k];
  assert.equal(typeof s, "string", `${lang} has ${JSON.stringify(k)}`);
  return s.replace(/\{(\w+)\}/g, (_, v) => vars[v]);
};

const base = { on: true, kind: "webdav", url: "https://dav.example.invalid/dav/", user: "me", passwordSet: true, passphraseSet: true, keys: true, agents: true, library: true };
const artifactsSaid = { failed: [{ title: "Trip plan", why: "timed out" }], tooBig: ["Photo wall"], left: 3 };

function serve(lang, theme, view, posts) {
  const settings = {
    theme, lang, tray: "panel", version: "test", dir: "/tmp/magpie",
    gateway: "http://127.0.0.1:3425", visionModels: [], imageGenModels: [],
    fx: { rate: 7.2, stale: false },
  };
  return async (route) => {
    const pathname = new URL(route.request().url()).pathname;
    const json = (data) => route.fulfill({ json: data });
    if (pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:false};` });
    if (pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (pathname === "/api/settings") return json(settings);
    if (pathname === "/api/usage/quotas") return json([]);
    if (pathname === "/api/groups") return json({ groups: [], models: [] });
    if (pathname === "/api/plugins") return json({ plugins: [] });
    if (pathname === "/api/providers") return json({ providers: [], presets: [], gateway: { running: true } });
    if (pathname === "/api/davsync") return json(view.now);
    if (pathname === "/api/davsync/save") {
      const b = route.request().postDataJSON();
      posts.push(b);
      view.now = { ...view.now, artifacts: !!b.artifacts };
      return json(view.now);
    }
    if (pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, pathname === "/" ? "index.html" : pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const shots = process.env.ARTIFACT_DIR;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [980, 420]) {
    for (const lang of shots ? ["en", "zh"] : ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
      for (const theme of shots ? ["light", "dark"] : ["light"]) {
        const w = (k, vars) => tr(lang, k, vars);
        test(`${engine} ${width}px ${lang} ${theme}: the Artifacts pages go only when picked, and Sync says what didn't`, async (t) => {
          const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
          t.after(() => browser.close());
          const last = new Date(Date.now() - 60000).toISOString();
          const open = async (sync, posts = []) => {
            const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce", deviceScaleFactor: 2, colorScheme: theme })).newPage();
            const errors = [];
            page.on("pageerror", (e) => errors.push(e.message));
            page.setDefaultTimeout(10000);
            page.setDefaultNavigationTimeout(60000);
            await page.route("**/*", serve(lang, theme, { now: sync }, posts));
            await page.goto("http://magpie.test/");
            await page.locator("#prefs").click();
            await openPart(page, "sync");
            await page.locator("#syncList .sync-preview-row").waitFor({ state: "visible" });
            return { page, errors };
          };
          const shot = async (page, name) => {
            if (!shots) return;
            await fs.mkdir(shots, { recursive: true });
            await page.setViewportSize({ width, height: 1700 }); // the form whole
            await page.locator("#syncList").screenshot({ path: path.join(shots, `${engine}-${width}-${lang}-${theme}-sync-artifacts-${name}.png`) });
            await page.setViewportSize({ width, height: 900 });
          };
          const fits = async (l) => {
            const fit = await l.evaluate((e) => ({ over: e.scrollWidth - e.clientWidth, right: e.getBoundingClientRect().right }));
            assert.ok(fit.over <= 1 && fit.right <= width, `inside the window, whole: ${JSON.stringify(fit)}`);
          };

          // the form
          const posts = [];
          const { page, errors } = await open({ ...base, last }, posts);
          const click = async (l) => { await reach(page, l); await l.click(); };
          const exact = (s) => new RegExp("^" + s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "$");
          const edit = page.locator("#syncList .row.pref").first().locator("button", { hasText: exact(w("Edit")) });
          const form = page.locator("#syncList .sync-form"), adv = form.locator("details.sync-advanced");
          const tick = form.locator("label.tick", { hasText: exact(w("Artifacts")) }).locator("input");
          const say = form.locator(".sync-artifacts-say");
          assert.equal(await page.locator("#syncList").locator(".sync-lib, .sync-plugins-say").count(), 0, "nothing to say");
          await click(edit);
          assert.equal(await adv.evaluate((d) => d.open), false, "Advanced open with nothing in it set");
          await click(adv.locator("summary"));
          assert.deepEqual([await tick.isChecked(), await say.isVisible()], [false, false], "on before it was picked");
          await click(form.locator("button.primary"));
          await form.waitFor({ state: "detached" });
          assert.equal(posts.at(-1).artifacts, undefined, "a save that didn't touch it names it");
          await click(edit);
          await click(adv.locator("summary"));
          await click(tick);
          await say.waitFor({ state: "visible" });
          assert.equal(await say.textContent(), w(hint));
          await fits(say);
          await shot(page, "form");
          await click(form.locator("button.primary"));
          await form.waitFor({ state: "detached" });
          assert.deepEqual([posts.at(-1).artifacts, posts.at(-1).signIns, posts.at(-1).agentFiles], [true, undefined, undefined]);
          await click(edit);
          assert.deepEqual([await adv.evaluate((d) => d.open), await tick.isChecked(), await say.isVisible()], [true, true, true], "opened again");
          await click(tick);
          assert.equal(await say.isVisible(), false);
          await click(form.locator("button.primary"));
          await form.waitFor({ state: "detached" });
          assert.equal(posts.at(-1).artifacts, false);
          assert.equal(await page.locator("#status.err").count(), 0, await page.locator("#status").textContent());
          assert.deepEqual(errors, []);
          await page.close();

          // under the status
          {
            const { page, errors } = await open({ ...base, artifacts: true, last, artifactsSaid });
            const red = page.locator("#syncList .sync-lib"), quiet = page.locator("#syncList .sync-plugins-say");
            assert.deepEqual(await red.locator(":scope > div").allTextContents(), [w("Couldn't sync the page {name}: {error}", { name: "Trip plan", error: w("timed out") })]);
            assert.deepEqual(await quiet.locator(":scope > div").allTextContents(), [
              w("Pages whose newest version is too big to sync: {names}", { names: "Photo wall" }),
              w("Pages still to sync: {n}", { n: 3 }),
            ]);
            const reds = await page.evaluate(() => {
              const probe = document.createElement("i");
              probe.style.color = "var(--red)";
              document.body.append(probe);
              const r = getComputedStyle(probe).color;
              probe.remove();
              return [".sync-lib", ".sync-plugins-say"].map((s) => getComputedStyle(document.querySelector(`#syncList ${s}`)).color === r);
            });
            assert.deepEqual(reds, [true, false], "what failed is red, what takes time or is too big isn't");
            for (const l of [red, quiet]) await fits(l);
            await shot(page, "said");
            assert.deepEqual(errors, []);
            await page.close();
          }
          for (const [sync, want] of [
            [{ ...base, artifacts: true, last, artifactsSaid: { error: "artifacts/lists: HTTP 507" } }, [w("Couldn't sync Artifacts: {error}", { error: "artifacts/lists: HTTP 507" })]],
            [{ ...base, artifacts: true, last }, []],
            [{ ...base, artifacts: true, error: "the WebDAV server refused the user name or password (HTTP 401)", artifactsSaid }, []],
          ]) {
            const { page, errors } = await open(sync);
            assert.deepEqual(await page.locator("#syncList").locator(".sync-lib > div, .sync-plugins-say > div").allTextContents(), want);
            assert.deepEqual(errors, []);
            await page.close();
          }
        });
      }
    }
  }
}
