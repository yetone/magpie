// Run with Node's test runner and Playwright on the module path; see README.md.
// normalcoder_ on X: whether anything is running, from the menu bar. While
// the gateway has requests in flight the Mac's bird beats its wing in a
// loop (traybusy.go), and Settings › General › Tray icon shows requests in
// progress turns it off. In both engines, every language, at 980 and
// 420px wide, with the API faked:
// - on a Mac the row shows under Click the tray icon to, On by default;
// - Off saves trayNoActivity, another setting's save keeps it, On clears it;
// - a file with it off reads Off;
// - off the Mac the row is hidden.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const words = {
  en: ["Tray icon shows requests in progress", "Off", "On"],
  zh: ["托盘图标显示进行中的请求", "关闭", "开启"],
  "zh-TW": ["托盤圖示顯示進行中的請求", "關閉", "開啟"],
  ja: ["処理中のリクエストをトレイに表示", "オフ", "オン"],
  de: ["Laufende Anfragen am Tray-Symbol zeigen", "Aus", "An"],
  ko: ["진행 중인 요청을 트레이 아이콘에 표시", "끔", "켬"],
};

function serve(lang, posted, st) {
  const settings = () => ({ lang, theme: "light", searchVendors: [], searchAPIs: [], ...st });
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, status = 200) => r.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: settings() });
    if (url.pathname === "/api/settings") {
      if (r.request().method() === "POST") {
        const b = JSON.parse(r.request().postData());
        posted.push(b);
        Object.assign(st, b);
      }
      return json(settings());
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    test(`${engine} ${lang}: Tray icon shows requests in progress`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const open = async (st, { width = 980, platform = "MacIntel" } = {}) => {
        const page = await (await browser.newContext({ viewport: { width, height: 760 } })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.addInitScript((p) => Object.defineProperty(navigator, "platform", { get: () => p }), platform);
        const posted = [];
        await page.route("**/*", serve(lang, posted, st));
        await watchSettingsReads(page);
        await page.goto("http://magpie.test/?view=settings&tab=general");
        await settingsDrawn(page);
        await page.locator("#traySegs .opt").first().waitFor();
        return { page, posted, errors };
      };
      const segs = (page) => page.locator("#trayActivitySegs .opt");
      const on = (page) => segs(page).evaluateAll((os) => os.findIndex((o) => o.classList.contains("on")));
      const waitOn = async (page, want) => {
        await segs(page).first().waitFor();
        for (let n = 0; n < 50 && (await on(page)) !== want; n++) await page.waitForTimeout(50);
        return on(page);
      };

      for (const width of [980, 420]) {
        const { page, posted, errors } = await open({}, { width });
        const row = page.locator("#trayActivityRow");
        // drawn by generalmore.js, a module loaded after the page
        await segs(page).first().waitFor({ state: "attached" });
        assert.equal(await row.isHidden(), false, `${width}px: the row is hidden on a Mac`);
        assert.equal(await row.locator(".name").textContent(), words[lang][0]);
        assert.equal(await row.locator(".sub").count(), 0, "a plain label, no description line");
        assert.deepEqual(await segs(page).evaluateAll((os) => os.map((o) => o.textContent.trim())), words[lang].slice(1));
        assert.equal(await waitOn(page, 1), 1, "settings that chose nothing read On");
        // under Click the tray icon to
        assert.equal(await row.evaluate((r) => r.previousElementSibling.querySelector("#traySegs") !== null), true, "not next to Click the tray icon to");
        // it fits: nothing past the window's edge, the choices in the row
        const fit = await row.evaluate((r) => {
          const b = r.getBoundingClientRect(), s = r.querySelector("#trayActivitySegs").getBoundingClientRect(), n = r.querySelector(".name");
          return { inRow: s.left >= b.left - 0.5 && s.right <= b.right + 0.5, inWindow: b.right <= innerWidth + 0.5, nameCut: n.scrollWidth > n.clientWidth + 1 };
        });
        assert.deepEqual(fit, { inRow: true, inWindow: true, nameCut: false }, `${width}px: ${JSON.stringify(fit)}`);

        // Off: saved, and shown chosen
        const pick = async (i, want) => {
          await page.waitForFunction(() => prefsBusy === 0);
          await page.evaluate(() => Promise.all(document.getAnimations().map((a) => a.finished.catch(() => {}))));
          await reach(page, segs(page).nth(i));
          await segs(page).nth(i).click();
          for (let n = 0; n < 50 && posted.at(-1)?.trayNoActivity !== want; n++) await page.waitForTimeout(50);
          assert.equal(posted.at(-1)?.trayNoActivity, want, `posted ${JSON.stringify(posted.at(-1))}`);
        };
        await pick(0, true);
        assert.equal(await waitOn(page, 0), 0, "Off isn't shown chosen");
        // another setting saved keeps it off
        await page.waitForFunction(() => prefsBusy === 0);
        const n = posted.length;
        await reach(page, page.locator("#traySegs .opt").last());
        await page.locator("#traySegs .opt").last().click();
        for (let i = 0; i < 50 && posted.length === n; i++) await page.waitForTimeout(50);
        assert.ok(posted.length > n, "Click the tray icon to saved nothing");
        assert.equal(posted.at(-1).trayNoActivity, true, "another setting's save turned it back on");
        await pick(1, false);
        assert.equal(await waitOn(page, 1), 1, "On isn't shown chosen");
        assert.deepEqual(errors, []);
        await page.context().close();
      }

      // a file with it off
      const off = await open({ trayNoActivity: true });
      assert.equal(await waitOn(off.page, 0), 0, "trayNoActivity reads On");
      assert.deepEqual(off.errors, []);
      await off.page.context().close();

      // off the Mac: hidden
      for (const platform of ["Win32", "Linux x86_64"]) {
        const o = await open({}, { platform });
        // generalmore.js has drawn its rows
        await o.page.locator("#openWindowSegs .opt").first().waitFor({ state: "attached" });
        assert.equal(await o.page.locator("#trayActivityRow").isHidden(), true, `${platform}: the row shows`);
        assert.deepEqual(o.errors, []);
        await o.page.context().close();
      }
    });
  }
}
