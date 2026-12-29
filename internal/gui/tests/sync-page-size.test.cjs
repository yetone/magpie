// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Sync, how big a version of an Artifacts page may be and still
// sync (Sn0wl3r0ker on X): a row of its own once the pages are shared, and
// only then; a size is set at a press, and a refusal leaves the choice as it
// was, with why. In all six languages, Chromium and WebKit, wide and narrow.
// The API is faked; nothing is synced.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { click, openPart } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const minAgo = new Date(Date.now() - 60000).toISOString();
const said = {
  en: ["Largest page to sync", "Up to 32 MB of new files", "Up to 1 GB of new files"],
  zh: ["单个页面的大小上限", "新文件合计不超过 32 MB", "新文件合计不超过 1 GB"],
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
    if (pathname === "/api/davsync/page-size") {
      const { mb } = req.postDataJSON();
      posts.push(mb);
      if (refuse.on) return route.fulfill({ status: 400, contentType: "text/plain", body: "the disk is full" });
      sync.artifactMB = mb;
      return json(sync);
    }
    if (pathname === "/api/davsync") return json(sync);
    if (pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, pathname === "/" ? "index.html" : pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const setup = (more)=> ({ on: true, kind: "webdav", url: "https://dav.example.invalid/dav/", user: "me", passwordSet: true, passphraseSet: true,
  keys: true, agents: true, library: true, memory: true, drive: true, auto: 3, last: minAgo, ...more });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": how big a page may be to sync", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const open = async (st, lang, sync, width = 980) => {
      const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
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
      const row = page.locator("#syncList .sync-page-size-row");
      const pick = (n) => click(page, row.locator(`.opt[data-seg="${n}"]`));
      // a press marks its button at once, so what the row says, drawn from
      // the answer, is waited for too
      const chosen = (n, says) => page.waitForFunction(([n, says]) => {
        const row = document.querySelector("#syncList .sync-page-size-row");
        const on = [...row.querySelectorAll(".opt")].filter((b) => b.getAttribute("aria-pressed") === "true");
        return on.length === 1 && on[0].dataset.seg === String(n) && row.querySelector(".who .sub").textContent.includes(says);
      }, [n, says]);
      return { page, posts, errors, refuse, row, pick, chosen };
    };

    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) await t.test(lang, async (st) => {
      const p = await open(st, lang, setup({ artifacts: true, artifactMB: 32 }));
      const words = said[lang], sub = p.row.locator(".who .sub").first();
      await p.chosen(32, "32 MB");
      if (words) assert.deepEqual([await p.row.locator(".name").textContent(), await sub.textContent()], words.slice(0, 2));
      assert.deepEqual(await p.row.locator(".opt").allTextContents(), ["32 MB", "128 MB", "512 MB", "1 GB"]);
      await p.pick(1024);
      await p.chosen(1024, "1 GB");
      if (words) assert.equal(await sub.textContent(), words[2]);
      await p.pick(128);
      await p.chosen(128, "128 MB");
      assert.deepEqual(p.posts, [1024, 128]);

      p.refuse.on = true;
      await p.pick(512);
      await p.page.locator("#syncList", { hasText: "the disk is full" }).waitFor();
      await p.chosen(128, "128 MB");
      assert.deepEqual(p.posts, [1024, 128, 512]);
      assert.deepEqual(p.errors, []);
    });

    for (const lang of ["en", "ja", "de"]) for (const width of [560, 980]) await t.test(`${lang}, inside the page at ${width}`, async (st) => {
      const p = await open(st, lang, setup({ artifacts: true, artifactMB: 512 }), width);
      await p.chosen(512, "512 MB");
      const out = await p.row.evaluate((row) => [...row.querySelectorAll(".name, .sub, .opt")].filter((e) => {
        const a = e.getBoundingClientRect(), b = row.getBoundingClientRect();
        if (a.width <= 1) return false; // the line for screen readers
        return a.left < b.left - 1 || a.right > b.right + 1 || e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).overflow !== "visible";
      }).map((e) => e.textContent));
      assert.deepEqual(out, []);
    });

    await t.test("not there with the pages left out", async (st) => {
      const p = await open(st, "en", setup({ usage: true, usageDays: 90, artifactMB: 128 }));
      await p.page.locator("#syncList .sync-usage-days-row").waitFor();
      assert.equal(await p.row.count(), 0);
      assert.deepEqual(p.errors, []);
    });
  });
}
