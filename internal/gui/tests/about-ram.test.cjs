const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");
const { openPart } = require("./reader.cjs");

// windy on Discord: magpie held 2.5 GB in Activity Monitor and climbing,
// and which part of magpie was it? Settings › About has a Memory in use
// row: the total, magpie itself, its window's web processes, the plugin
// host and what else it started, and magpie's own heap by the part of
// magpie that holds it, those of one page together. /api/ram is read when
// About is shown and on Refresh, never before, and never on its own. A
// magpie too old to answer, or a reading of nothing, shows no row.
const words = {
  en: { name: "Memory in use", window: "App window", plugins: "Plugins", sessions: "Sessions", privacy: "Privacy", other: "Other", inside: "Inside magpie: ", refresh: "Refresh" },
  zh: { name: "内存占用", window: "应用窗口", plugins: "插件", sessions: "会话", privacy: "隐私", other: "其他", inside: "magpie 内部：", refresh: "刷新" },
  "zh-TW": { name: "記憶體用量", window: "應用程式視窗", plugins: "外掛", sessions: "會話", privacy: "隱私", other: "其他", inside: "magpie 內部：", refresh: "重新整理" },
  ja: { name: "メモリ使用量", window: "アプリのウィンドウ", plugins: "プラグイン", sessions: "セッション", privacy: "プライバシー", other: "その他", inside: "magpie の内訳：", refresh: "更新" },
  de: { name: "Speicherbelegung", window: "App-Fenster", plugins: "Erweiterungen", sessions: "Sitzungen", privacy: "Datenschutz", other: "Sonstige", inside: "In magpie: ", refresh: "Aktualisieren" },
};
const MB = 1e6;
const reading = {
  total: 1420 * MB,
  parts: [
    { kind: "app", bytes: 400 * MB },
    { kind: "window", bytes: 690 * MB, count: 3 },
    { kind: "plugins", bytes: 260 * MB, count: 2 },
    { kind: "other", name: "claude", bytes: 70 * MB },
  ],
  heap: 205 * MB,
  uses: [
    { kind: "pkg", name: "sessions", bytes: 80 * MB },
    { kind: "pkg", name: "redact", bytes: 30 * MB },
    { kind: "pkg", name: "gui", bytes: 20 * MB },
    { kind: "pkg", name: "pii", bytes: 15 * MB },
    { kind: "rest", bytes: 60 * MB },
  ],
};
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words);
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];

async function open(engine, lang, width, answer) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(6000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  const asked = [];
  const base = fixture(lang, "light", []);
  await page.route("**/*", (route, req) => {
    if (new URL(req.url()).pathname !== "/api/ram") return base(route);
    asked.push(req.method());
    return answer(route);
  });
  await page.goto("http://magpie.test/");
  return { browser, page, errors, asked };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of langs) {
    for (const width of widths) {
      test(`${engine} ${lang} ${width}: About says what magpie holds in memory, and where`, async (t) => {
        const w = words[lang];
        const { browser, page, errors, asked } = await open(engine, lang, width, (route) => route.fulfill({ json: reading }));
        t.after(() => browser.close());
        await page.locator("#prefs").click();
        await openPart(page, "general");
        assert.deepEqual(asked, [], "read before About was shown");
        await openPart(page, "about");
        const row = page.locator("#ramRow");
        await row.locator("code").waitFor();
        assert.equal((await row.locator(".who .name").textContent()).trim(), w.name);
        assert.equal(await row.locator("code").textContent(), "1.4 GB");
        assert.equal(await row.locator(".ram-parts").textContent(),
          `${w.window} 690 MB · magpie 400 MB · ${w.plugins} 260 MB · claude 70 MB`);
        // redact and pii are both Privacy; gui goes by its own name
        assert.equal(await row.locator(".ram-uses").textContent(),
          `${w.inside}${w.sessions} 80 MB · ${w.privacy} 45 MB · gui 20 MB · ${w.other} 60 MB`);
        assert.deepEqual(asked, ["GET"]);
        // Refresh reads it again, and so does coming back to About
        await row.locator("button.text", { hasText: w.refresh }).click();
        await page.waitForFunction(() => !document.querySelector("#ramRow button.text")?.disabled);
        assert.deepEqual(asked, ["GET", "GET"]);
        await openPart(page, "general");
        await openPart(page, "about");
        await page.waitForFunction(() => !document.querySelector("#ramRow button.text")?.disabled);
        assert.equal(asked.length, 3);
        const box = await row.boundingBox(), about = await page.locator("#about").boundingBox();
        assert.ok(box.x >= about.x - 1 && box.x + box.width <= about.x + about.width + 1, "the row is wider than About");
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "About wider than the window");
        assert.deepEqual(errors, []);
      });
    }
  }
  for (const [what, answer] of [
    ["a magpie too old to answer", (route) => route.fulfill({ status: 404, body: "404 page not found" })],
    ["a reading of nothing", (route) => route.fulfill({ json: {} })],
  ]) {
    test(`${engine}: ${what} shows no Memory in use row`, async (t) => {
      const { browser, page, errors, asked } = await open(engine, "en", 1100, answer);
      t.after(() => browser.close());
      await page.locator("#prefs").click();
      const answered = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/ram");
      await openPart(page, "about");
      await answered;
      await page.locator("#about .row", { has: page.locator(".who", { hasText: "Config folder" }) }).waitFor();
      // the read under way (or one more) is waited for to its end
      await page.evaluate(() => window.loadRam());
      assert.ok(asked.length >= 1);
      assert.equal(await page.locator("#ramRow").count(), 1);
      assert.equal(await page.locator("#ramRow").isHidden(), true);
      assert.equal(await page.locator("#ramRow code").count(), 0);
      assert.deepEqual(errors, []);
    });
  }
}
