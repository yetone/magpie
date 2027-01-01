// Run with Node's test runner and Playwright on the module path; see README.md.
// A Mac whose macOS newer versions don't run on stays on the last one that
// does. Settings › About › Version says up to which macOS this is, which
// version was passed over and what it needs, found either by the feed's word
// (latest) or by the app itself once downloaded (blocked). Nothing is offered
// to download, as it wouldn't start here; Check stays. In every language, at
// a phone's width too; no backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openPart } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

const words = {
  en: { held: "Up to date for macOS 12.7.6 · 0.1.8200 needs macOS 13 or newer", plain: "Up to date", check: "Check", download: "Download" },
  zh: { held: "已是 macOS 12.7.6 能用的最新版本 · 0.1.8200 需要 macOS 13 或更高", plain: "已是最新", check: "检查", download: "下载" },
  "zh-TW": { held: "已是 macOS 12.7.6 能用的最新版本 · 0.1.8200 需要 macOS 13 或以上", plain: "已是最新", check: "檢查", download: "下載" },
  ja: { held: "macOS 12.7.6 で使える最新版です · 0.1.8200 には macOS 13 以降が必要です", plain: "最新です", check: "確認", download: "ダウンロード" },
  de: { held: "Aktuell für macOS 12.7.6 · 0.1.8200 benötigt macOS 13 oder neuer", plain: "Aktuell", check: "Prüfen", download: "Herunterladen" },
  ko: { held: "macOS 12.7.6에서 쓸 수 있는 최신 버전 · 0.1.8200에는 macOS 13 이상 필요", plain: "최신 버전", check: "확인", download: "다운로드" },
};
const held = { version: "0.1.8200", needs: "13", have: "12.7.6" };
const url = "https://github.com/yetone/magpie-releases/releases/tag/v0.1.8200";
const states = {
  latest: { state: "latest", current: "0.1.8049", latest: "0.1.8049", url, held },
  blocked: { state: "blocked", current: "0.1.8049", latest: "0.1.8200", url, held, blocked: { version: "0.1.8200", held, error: "magpie 0.1.8200 needs macOS 13 or newer, and this Mac has 12.7.6" } },
};

function server(lang, ctl) {
  return async (route) => {
    const req = route.request(), at = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (at.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (at.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (at.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { theme: "light", lang, version: "0.1.8049", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425", lanURLs: [], fx: { rate: 7.2 } } });
    if (at.pathname === "/api/update/check") { ctl.checks++; return json(ctl.update); }
    if (at.pathname === "/api/update") return json(ctl.update);
    if (at.pathname === "/api/plugins") return json({ plugins: [] });
    if (at.pathname === "/api/usage/quotas") return json([]);
    if (at.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (at.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, at.pathname === "/" ? "index.html" : at.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function open(t, browser, lang, ctl, errors, width = 900) {
  const context = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
  t.after(() => context.close());
  const page = await context.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) errors.push(e.message); });
  await page.route("**/*", server(lang, ctl));
  await page.goto("http://magpie.test/?view=settings");
  await openPart(page, "about");
  await page.locator("#setPage-about").waitFor({ state: "visible" });
  return page;
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a version this Mac's macOS is too old for", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const [lang, w] of Object.entries(words)) {
      for (const [state, update] of Object.entries(states)) {
        await t.test(`${lang}: ${state}`, async (t) => {
          const ctl = { checks: 0, update }, errors = [];
          const page = await open(t, browser, lang, ctl, errors, state === "latest" ? 900 : 420);
          const row = page.locator("#about .row.pref", { has: page.locator(".sub", { hasText: w.held }) });
          const sub = row.locator(".sub");
          await sub.waitFor();
          assert.equal((await sub.innerText()).trim(), w.held, "that alone");
          const buttons = await row.locator("button").allInnerTexts();
          assert.equal(buttons.at(-1), w.check, "Check is there, at the row's end: " + buttons);
          assert.ok(!buttons.includes(w.download), "nothing to download: " + buttons);
          // in the row, whole, and nothing wider than the window
          const fits = await row.evaluate((e) => {
            const s = e.querySelector(".sub"), r = e.getBoundingClientRect(), q = s.getBoundingClientRect();
            return { inside: q.left >= r.left - 1 && q.right <= r.right + 1, whole: s.scrollWidth <= s.clientWidth + 1, page: document.scrollingElement.scrollWidth <= innerWidth };
          });
          assert.deepEqual(fits, { inside: true, whole: true, page: true });
          const before = await page.evaluate(() => [...document.querySelectorAll(".view")].map((v) => v.scrollTop).join());
          await row.locator("button", { hasText: w.check }).click();
          await page.waitForTimeout(150);
          assert.equal(ctl.checks, 1, "Check asks again");
          assert.equal((await sub.innerText()).trim(), w.held, "and the answer is the same");
          assert.equal(await page.evaluate(() => [...document.querySelectorAll(".view")].map((v) => v.scrollTop).join()), before, "the click must not scroll the page");
          assert.deepEqual(errors, []);
        });
      }
    }
    await t.test("nothing passed over: up to date, as ever", async (t) => {
      const errors = [];
      const page = await open(t, browser, "en", { checks: 0, update: { state: "latest", current: "0.1.8200", latest: "0.1.8200", url } }, errors);
      const sub = page.locator("#about .row.pref .sub", { hasText: words.en.plain });
      await sub.waitFor();
      assert.equal((await sub.innerText()).trim(), words.en.plain);
      assert.deepEqual(errors, []);
    });
  });
}
