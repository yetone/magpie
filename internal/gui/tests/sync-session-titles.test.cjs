// Run with Node's test runner and Playwright on the module path; see README.md.
// cheez_ai on X: session titles go to the other computers only when picked.
// The tick is there with the usage ticked alone, off unless picked; what a
// title can hold is said while it is on, and that GitHub keeps its history
// only for GitHub. Saved, it goes with the usage and never without it. In
// every language, both engines, at 980 and 420px. The API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openPart } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const HINT = "A title can quote what you wrote; keys and personal data found in it are masked first. Once this is off, the titles already shared are deleted at the next sync.";
const GITHUB = "The repository's history on GitHub keeps them.";
const dav = { on: true, kind: "webdav", url: "https://dav.example.com/dav/", user: "me", passwordSet: true, passphraseSet: true, keys: true, agents: true, library: true, usage: false };
const github = { ...dav, kind: "github", url: "https://github.com/me/sync", user: "", usage: true, sessionTitles: true };

function serve(lang, sync, posts) {
  const settings = {
    theme: "light", lang, tray: "panel", version: "test", dir: "/tmp/magpie",
    gateway: "http://127.0.0.1:3425", visionModels: [], imageGenModels: [],
    fx: { rate: 7.2, stale: false },
  };
  return async (route) => {
    const request = route.request();
    const pathname = new URL(request.url()).pathname;
    const json = (data) => route.fulfill({ json: data });
    if (pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (pathname === "/api/settings") return json(settings);
    if (pathname === "/api/usage/quotas") return json([]);
    if (pathname === "/api/groups") return json({ groups: [], models: [] });
    if (pathname === "/api/plugins") return json({ plugins: [] });
    if (pathname === "/api/davsync") return json(sync);
    if (pathname === "/api/davsync/save") {
      posts.push(request.postDataJSON());
      return json({ ...sync, ...request.postDataJSON() });
    }
    if (pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, pathname === "/" ? "index.html" : pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: session titles go only when picked, and with the usage`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    // open is Settings › Sync's form with Advanced open
    const open = async (lang, sync, width) => {
      const posts = [], errors = [];
      const page = await (await browser.newContext({ viewport: { width, height: 1100 }, reducedMotion: "reduce" })).newPage();
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, sync, posts));
      page.setDefaultTimeout(10000);
      page.setDefaultNavigationTimeout(60000);
      await page.goto("http://magpie.test/");
      await page.locator("#prefs").click();
      await openPart(page, "sync");
      await page.locator("#syncList .row.pref").first().locator(".val button").last().evaluate((b) => b.click());
      const form = page.locator("#syncList .sync-form");
      await form.waitFor({ state: "visible" });
      await form.evaluate((f) => f.querySelectorAll("details").forEach((d) => { d.open = true; }));
      const words = (en) => page.evaluate((en) => window.t(en), en);
      const tickOf = async (en) => form.locator("label.tick", { hasText: await words(en) });
      const save = async () => {
        await form.locator(".bar .primary").evaluate((b) => b.click());
        for (let i = 0; !posts.length && i < 100; i++) await page.waitForTimeout(50);
        assert.equal(posts.length, 1, "Save posts once");
        return posts[0];
      };
      return { page, errors, words, save, usage: await tickOf("Usage: this computer's calls, for the Usage page on the others"), tick: await tickOf("With session titles"), say: form.locator(".sync-titles-say") };
    };
    {
      const { page, errors, usage, tick, say, save } = await open("zh", dav, 980);
      assert.equal(await tick.isVisible(), false, "with no usage shared there is no tick");
      await usage.click();
      assert.equal(await tick.isVisible(), true);
      assert.equal(await tick.locator("input").isChecked(), false, "off unless picked");
      assert.equal(await say.isVisible(), false, "nothing is said of what isn't on");
      await tick.click();
      assert.equal(await say.textContent(), "标题可能引用你写的话，其中识别到的密钥和个人信息会先脱敏。关闭后，已共享的标题会在下次同步时删除。");
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await say.scrollIntoViewIfNeeded();
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-titles.png`) });
      }
      await usage.click();
      assert.equal(await tick.isVisible(), false);
      assert.equal(await say.isVisible(), false);
      await usage.click();
      const sent = await save();
      assert.equal(sent.usage, true);
      assert.equal(sent.sessionTitles, true);
      assert.deepEqual(errors, []);
      await page.close();
    }
    {
      const { page, usage, tick, save } = await open("zh", { ...github, kind: "webdav", url: dav.url, user: "me" }, 980);
      await usage.click();
      assert.equal(await tick.isVisible(), false);
      const sent = await save();
      assert.equal(sent.usage, false);
      assert.equal(sent.sessionTitles, false, "the titles don't outlive the usage");
      await page.close();
    }
    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) for (const width of [980, 420]) {
      const { page, errors, say, words } = await open(lang, github, width);
      assert.equal(await say.isVisible(), true);
      assert.equal(await say.textContent(), `${await words(HINT)} ${await words(GITHUB)}`, "GitHub keeps its history, and it is said");
      if (lang !== "en") assert.notEqual(await words(HINT), HINT, `${lang} has the words`);
      const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      assert.ok(over <= 0, `${lang} ${width}px: no sideways scroll: ${over}`);
      assert.deepEqual(errors, []);
      await page.close();
    }
  });
}
