// Run with Node's test runner and Playwright on the module path; see README.md.
// cheez_ai on X: Sync carries the plugins added from a folder or a file.
// Settings › Sync says under its status, in red, the ones that didn't go or
// come and why, and quietly the ones too big, the files that stay on this
// computer and the ones switched off for having the name of another; a copy changed here
// with a newer version waiting has a row whose Update takes it. With
// nothing to say, no line is there. In every language, Chromium and WebKit,
// at 980 and 420px. The API is faked; nothing is synced.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openPart } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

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
    if (pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (pathname === "/api/davsync") return json(view.now);
    if (pathname === "/api/davsync/update-plugin") {
      posts.push(route.request().postDataJSON());
      view.now = { ...view.now, plugins: undefined };
      return json(view.now);
    }
    if (pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, pathname === "/" ? "index.html" : pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const plugins = {
  tooBig: ["my-models"],
  failed: [{ name: "work-tools", why: "GET https://registry.npmjs.org/no-such-package - 404" }, { name: "team-notes", why: "timed out" }],
  stays: [{ name: "opencode-greeter", files: [".env"] }],
  off: ["opencode-notes"],
  edited: [{ id: "0123456789abcdef", name: "opencode-prompts" }],
};
const base = { on: true, kind: "webdav", url: "https://dav.jianguoyun.com/dav/", user: "me", passwordSet: true, passphraseSet: true, keys: true, agents: true, library: true, usage: true };

// every sentence, in English and Chinese as they read; the others are only
// checked for being whole and in their own words
const words = {
  en: {
    red: ["Couldn't sync plugin work-tools: GET https://registry.npmjs.org/no-such-package - 404", "Couldn't sync plugin team-notes: timed out"],
    quiet: ["Plugins too big to sync, on this computer only: my-models", "Files of plugin opencode-greeter that stay on this computer: .env", "Plugins switched off here, as this computer has another of the same name: opencode-notes"],
    row: "Newer version of plugin opencode-prompts",
  },
  zh: {
    red: ["插件 work-tools 未能同步：GET https://registry.npmjs.org/no-such-package - 404", "插件 team-notes 未能同步：超时"],
    quiet: ["太大无法同步、只留在这台电脑上的插件：my-models", "插件 opencode-greeter 里只留在这台电脑上的文件：.env", "这台电脑上有同名的另一个插件，所以没有启用：opencode-notes"],
    row: "插件 opencode-prompts 有新版本",
  },
};
const shots = process.env.ARTIFACT_DIR;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [980, 420]) {
    for (const lang of shots ? ["en", "zh"] : ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
      for (const theme of shots ? ["light", "dark"] : ["light"]) {
        test(`${engine} ${width}px ${lang} ${theme}: what Sync says of the plugins added from a folder`, async (t) => {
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
          const posts = [];
          const { page, errors } = await open({ ...base, last, plugins }, posts);
          const red = page.locator("#syncList .sync-lib"), quiet = page.locator("#syncList .sync-plugins-say"), row = page.locator("#syncList .sync-plugin-row");
          const said = { red: await red.locator(":scope > div").allTextContents(), quiet: await quiet.locator(":scope > div").allTextContents(), row: await row.locator(".name").textContent() };
          if (words[lang]) assert.deepEqual(said, words[lang]);
          else {
            assert.deepEqual([said.red.length, said.quiet.length], [2, 3]);
            assert.ok(!said.red[1].includes("timed out"), said.red[1]);
            for (const s of [...said.red, ...said.quiet, said.row]) assert.ok(!words.en.red.concat(words.en.quiet, words.en.row).includes(s), `in English: ${s}`);
          }
          const colors = await page.evaluate(() => {
            const probe = document.createElement("i");
            probe.style.color = "var(--red)";
            document.body.append(probe);
            const r = getComputedStyle(probe).color;
            probe.remove();
            return [".sync-lib", ".sync-plugins-say"].map((s) => getComputedStyle(document.querySelector(`#syncList ${s}`)).color === r);
          });
          assert.deepEqual(colors, [true, false], "what failed is red, what stays by design isn't");
          for (const l of [red, quiet, row]) {
            const fit = await l.evaluate((e) => ({ over: e.scrollWidth - e.clientWidth, right: e.getBoundingClientRect().right }));
            assert.ok(fit.over <= 1 && fit.right <= width, `inside the window, whole: ${JSON.stringify(fit)}`);
          }
          if (shots) {
            await fs.mkdir(shots, { recursive: true });
            await page.locator("#syncList").screenshot({ path: path.join(shots, `${engine}-${width}-${lang}-${theme}-sync-plugins.png`) });
          }
          await row.locator("button").click();
          await row.waitFor({ state: "detached" });
          assert.deepEqual(posts, [{ id: "0123456789abcdef" }]);
          assert.deepEqual(errors, []);
          await page.close();

          for (const sync of [{ ...base, last }, { ...base, error: "the WebDAV server refused the user name or password (HTTP 401)", plugins }]) {
            const { page, errors } = await open(sync);
            assert.equal(await page.locator("#syncList").locator(".sync-lib, .sync-plugins-say, .sync-plugin-row").count(), 0, sync.error ? "a failed sync says only that" : "nothing to say");
            assert.deepEqual(errors, []);
            await page.close();
          }
        });
      }
    }
  }
}
