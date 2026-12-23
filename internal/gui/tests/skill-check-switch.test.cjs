// Run with Node's test runner and Playwright on the module path; see README.md.
// The skill check can be turned off (gandli on X). Settings › Privacy &
// Security (the page was Privacy) has, under its Advanced, "Check plugins
// and skills before use", On by default with Advanced folded; Off saves
// skillCheckOff and keeps every other setting, and a page drawn with it
// off opens Advanced of itself on it. A report the server made with the
// check off says nothing in a market skill's sheet (not "Nothing of note
// found"), and the switch has the page read every list's check again.
// Every language, Chromium and WebKit, a wide and a narrow window; no
// click moves the page. No backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openPart, reach, watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

const W = {
  en: { tab: "Privacy & Security", adv: "Advanced", name: "Check plugins and skills before use", clean: "Nothing of note found in its files" },
  zh: { tab: "隐私与安全", adv: "高级", name: "使用前检查插件和技能", clean: "它的文件里没有发现值得留意的内容" },
  "zh-TW": { tab: "隱私與安全", adv: "進階", name: "使用前檢查外掛和技能", clean: "它的檔案裡沒有發現值得留意的內容" },
  ja: { tab: "プライバシーと安全", adv: "詳細設定", name: "使う前にプラグインとスキルを検査", clean: "ファイルに気になる点は見つかりませんでした" },
  de: { tab: "Datenschutz & Sicherheit", adv: "Erweitert", name: "Erweiterungen und Skills vor der Nutzung prüfen", clean: "In seinen Dateien nichts Auffälliges gefunden" },
  ko: { tab: "개인정보 보호 및 보안", adv: "고급", name: "사용 전에 플러그인과 Skill 검사", clean: "파일에서 살펴볼 항목이 없어요" },
};

function settingsPayload(lang, over) {
  return {
    theme: "light", lang, tray: "panel", currency: "usd", proxy: "", redact: false, redactPersonal: false, redactWords: [],
    noStats: false, signInLinkOnly: true, version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", visionModels: [], imageGenModels: [], lanURLs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
    ...over,
  };
}

function server(lang, over, posts, asked) {
  let cur = settingsPayload(lang, over);
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: cur, fx: cur.fx });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") { posts.push(req.postDataJSON()); cur = { ...cur, ...req.postDataJSON() }; }
      return json(cur);
    }
    if (url.pathname === "/api/library/check/skills") { asked.push(url.pathname); return json({}); }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function open(browser, width, lang, over, posts = [], asked = []) {
  const context = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
  const page = await context.newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", server(lang, over, posts, asked));
  await watchSettingsReads(page);
  await page.goto("http://magpie.test/?view=usage");
  await page.locator("#prefs").click();
  await settingsDrawn(page);
  await openPart(page, "privacy");
  await page.locator("#skillCheckRow").waitFor({ state: "attached" });
  return { context, page, errors };
}

const look = (page) => page.evaluate(() => {
  const row = document.querySelector("#skillCheckRow"), d = row.closest("details");
  return {
    tab: document.querySelector("#setTab-privacy").textContent.trim(),
    inFold: row.parentElement.id === "privacyMoreList" && d?.id === "privacyMore",
    fold: d.querySelector(":scope > summary").textContent.trim(),
    open: d.open,
    hidden: d.hidden,
    name: row.querySelector(".name").textContent.trim(),
    on: [...row.querySelectorAll(".segs .opt")].findIndex((o) => o.classList.contains("on")),
    wide: document.documentElement.scrollWidth > document.documentElement.clientWidth,
  };
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Privacy & Security turns the skill check off and on", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(W))) {
      const w = W[lang];
      for (const width of [900, 360]) {
        await t.test(`${lang} ${width}: on by default, folded under Advanced; Off and On save`, async () => {
          const posts = [];
          const { context, page, errors } = await open(browser, width, lang, {}, posts);
          let m = await look(page);
          assert.deepEqual({ tab: m.tab, inFold: m.inFold, fold: m.fold, open: m.open, hidden: m.hidden, name: m.name, on: m.on },
            { tab: w.tab, inFold: true, fold: w.adv, open: false, hidden: false, name: w.name, on: 1 }, "On, under a folded Advanced");
          const sum = page.locator("#privacyMore > summary");
          await reach(page, sum);
          await sum.click();
          await page.waitForFunction(() => document.querySelector("#privacyMore").open);
          const off = page.locator("#skillCheckRow .segs .opt").nth(0);
          await reach(page, off);
          await page.waitForTimeout(200);
          const top = await page.locator("#view-settings").evaluate((v) => v.scrollTop);
          await off.click();
          for (let i = 0; i < 60 && !posts.length; i++) await page.waitForTimeout(50);
          assert.equal(posts.length, 1, "one save");
          assert.equal(posts[0].skillCheckOff, true, "Off saves skillCheckOff");
          assert.equal(posts[0].signInLinkOnly, true, "the page's other settings are kept");
          await page.waitForFunction(() => document.querySelectorAll("#skillCheckRow .segs .opt")[0]?.classList.contains("on"));
          await page.waitForTimeout(200);
          assert.equal(await page.locator("#view-settings").evaluate((v) => v.scrollTop), top, "the click didn't move the page");
          m = await look(page);
          assert.equal(m.open, true, "Advanced stays open");
          assert(!m.wide, "nothing wider than the window");
          await reach(page, page.locator("#skillCheckRow .segs .opt").nth(1));
          await page.locator("#skillCheckRow .segs .opt").nth(1).click();
          for (let i = 0; i < 60 && posts.length < 2; i++) await page.waitForTimeout(50);
          assert.equal(posts[1]?.skillCheckOff, false, "On saves it back");
          assert.deepEqual(errors, []);
          await context.close();
        });
      }
      await t.test(`${lang}: off, Advanced opens of itself on it`, async () => {
        const { context, page, errors } = await open(browser, 360, lang, { skillCheckOff: true });
        const m = await look(page);
        assert.equal(m.on, 0, "Off");
        assert.equal(m.open, true, "Advanced open on a value that isn't the default");
        assert(!m.wide, "nothing wider than the window");
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.locator("#setPage-privacy").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `skill-check-${engine}-${lang}.png`) });
        }
        assert.deepEqual(errors, []);
        await context.close();
      });
    }
    await t.test("a report made with the check off says nothing; the switch reads the lists again", async () => {
      const asked = [];
      const { context, page, errors } = await open(browser, 900, "en", {}, [], asked);
      const said = await page.evaluate(async () => {
        await import(new URL("plugins/library/skillcheck.js", document.baseURI).href);
        const box = (r) => { const b = document.createElement("div"); document.body.append(b); window.skillCheck.marketSection({}, b, null, r); return b.textContent; };
        return { off: box({ findings: [], off: true }), clean: box({ findings: [] }) };
      });
      assert.equal(said.off, "", "nothing for a check that was off");
      assert.equal(said.clean, W.en.clean, "a check that ran and found nothing says so");
      const lib = {};
      await page.evaluate((lib) => { window.__lib = lib; window.skillCheck.listHint(lib, document.createElement("div"), []); window.skillCheck.listHint(lib, document.createElement("div"), []); }, lib);
      await page.waitForTimeout(200);
      assert.equal(asked.length, 1, "one read for one library");
      for (const control of [page.locator("#privacyMore > summary"), page.locator("#skillCheckRow .segs .opt").nth(0)]) {
        await reach(page, control);
        await control.click();
      }
      await page.waitForFunction(() => document.querySelectorAll("#skillCheckRow .segs .opt")[0]?.classList.contains("on"));
      await page.waitForTimeout(200);
      await page.evaluate(() => window.skillCheck.listHint(window.__lib, document.createElement("div"), []));
      await page.waitForTimeout(200);
      assert.equal(asked.length, 2, "read again after the switch");
      assert.deepEqual(errors, []);
      await context.close();
    });
  });
}
