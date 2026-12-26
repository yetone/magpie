// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Sync, how much of this computer's usage the server keeps (#8034,
// #11423): a row of its own once usage is shared, and only then. More days
// are set at a press. Fewer take files off the server, so they are asked
// first, and Cancel leaves the choice as it was. In all six languages,
// Chromium and WebKit. The API is faked; nothing is synced.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { click, openPart } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const minAgo = new Date(Date.now() - 60000).toISOString();
const said = {
  en: ["Usage kept on the server", "The last 90 days of this computer's usage", "The last 365 days of this computer's usage", "All of this computer's usage"],
  zh: ["服务器保留的用量", "本机最近 90 天的用量", "本机最近 365 天的用量", "本机的全部用量"],
};

function serve(lang, sync, posts, refuse) {
  const settings = {
    theme: "light", lang, tray: "panel", version: "test", dir: "/tmp/magpie",
    gateway: "http://127.0.0.1:3425", visionModels: [], imageGenModels: [],
    fx: { rate: 7.2, stale: false },
  };
  return async (route) => {
    const req = route.request(), pathname = new URL(req.url()).pathname;
    const json = (data) => route.fulfill({ json: data });
    if (pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (pathname === "/api/settings") return json(settings);
    if (pathname === "/api/usage/quotas") return json([]);
    if (pathname === "/api/groups") return json({ groups: [], models: [] });
    if (pathname === "/api/plugins") return json({ plugins: [] });
    if (pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [] });
    if (pathname === "/api/davsync/usage-days") {
      const { days } = req.postDataJSON();
      posts.push(days);
      if (refuse.on) return route.fulfill({ status: 400, contentType: "text/plain", body: "the disk is full" });
      sync.usageDays = days;
      return json(sync);
    }
    if (pathname === "/api/davsync") return json(sync);
    if (pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, pathname === "/" ? "index.html" : pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const setup = (more) => ({ on: true, kind: "webdav", url: "https://dav.example.invalid/dav/", user: "me", passwordSet: true, passphraseSet: true,
  keys: true, agents: true, library: true, memory: true, drive: true, auto: 3, last: minAgo, ...more });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": how much of this computer's usage the server keeps", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const open = async (st, lang, sync) => {
      const ctx = await browser.newContext({ viewport: { width: 980, height: 800 }, reducedMotion: "reduce" });
      st.after(() => ctx.close());
      const page = await ctx.newPage(), posts = [], errors = [], refuse = { on: false };
      page.setDefaultTimeout(10000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, sync, posts, refuse));
      await page.goto("http://magpie.test/");
      await page.locator("#prefs").click();
      await openPart(page, "sync");
      await page.locator("#syncList .sync-auto-row").waitFor();
      const row = page.locator("#syncList .sync-usage-days-row"), dialog = page.locator("dialog.action-confirm");
      const pick = (n) => click(page, row.locator(`.opt[data-seg="${n}"]`));
      // the choice drawn; a press marks its button at once, so what the row
      // says is waited for too, which is drawn from the answer
      const chosen = (n) => page.waitForFunction((n) => {
        const on = [...document.querySelectorAll("#syncList .sync-usage-days-row .opt")].filter((b) => b.getAttribute("aria-pressed") === "true");
        return on.length === 1 && on[0].dataset.seg === String(n);
      }, n);
      return { page, posts, errors, refuse, row, dialog, pick, chosen };
    };

    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) await t.test(lang, async (st) => {
      const p = await open(st, lang, setup({ usage: true, usageDays: 90 }));
      await p.chosen(90);
      const words = said[lang];
      const says = async (n) => {
        await p.page.waitForFunction((want) => {
          const text = document.querySelector("#syncList .sync-usage-days-row .who .sub")?.textContent || "";
          return text && (text.match(/\d+/) || ["all"])[0] === want;
        }, ["", "90", "365", "all"][n]);
        if (words) assert.equal(await p.row.locator(".who .sub").first().textContent(), words[n]);
      };
      if (words) assert.equal(await p.row.locator(".name").textContent(), words[0]);
      await says(1);

      // more: at the press
      await p.pick(-1);
      await says(3);
      await p.chosen(-1);
      assert.deepEqual(p.posts, [-1]);
      assert.equal(await p.dialog.count(), 0, "keeping more is asked about");

      // fewer: asked, and Cancel leaves it
      await p.pick(365);
      await p.dialog.waitFor();
      const asks = await p.dialog.locator("p").textContent();
      assert.match(asks, /365/, "the question doesn't say how many days stay");
      const buttons = p.dialog.locator("button");
      await click(p.page, buttons.first());
      await p.dialog.waitFor({ state: "detached" });
      await p.chosen(-1);
      assert.deepEqual(p.posts, [-1], "Cancel changed what the server keeps");

      await p.pick(365);
      await p.dialog.waitFor();
      await click(p.page, buttons.last());
      await p.dialog.waitFor({ state: "detached" });
      await says(2);
      await p.chosen(365);
      assert.deepEqual(p.posts, [-1, 365]);

      // refused: the choice that stands is drawn again, with why
      p.refuse.on = true;
      await p.pick(-1);
      await p.page.locator("#syncList", { hasText: "the disk is full" }).waitFor();
      await p.chosen(365);
      assert.deepEqual(p.posts, [-1, 365, -1]);
      assert.deepEqual(p.errors, []);
    });

    await t.test("not there with usage left out", async (st) => {
      const p = await open(st, "en", setup({ usage: false, usageDays: 90 }));
      assert.equal(await p.row.count(), 0);
      assert.deepEqual(p.errors, []);
    });
  });
}
