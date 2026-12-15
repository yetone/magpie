// Run with Node's test runner and Playwright on the module path; see README.md.
// Korean, as gui-de.test.cjs has German: every string the GUI has in
// Chinese it has in Korean, with the same {placeholders} and tags. Picked
// in Settings, or the system's language when that is Korean, the window
// reads in Korean, its <html lang> is ko-KR, and Settings offers 한국어.
// The gateway's key page (/me, /join) reads in Korean on a Korean browser.
// Both break Korean between its words, and a long word still fits.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { strings } = require("./strings.cjs");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const keyPage = path.resolve(__dirname, "../../gateway/keypage.html");

test("ko has every zh string, with its placeholders and tags", async () => {
  const { I18N } = strings(); // i18n.js's and the plugins'
  const zh = Object.keys(I18N.zh), ko = I18N.ko;
  assert.ok(ko, "i18n.js has no ko");
  assert.deepEqual(zh.filter((k) => !(k in ko)), [], "missing in ko");
  assert.deepEqual(Object.keys(ko).filter((k) => !(k in I18N.zh)), [], "ko only");
  const marks = (s) => [...s.matchAll(/\{\w+\}|<\/?\w+[^>]*>/g)].map((m) => m[0]).sort();
  for (const k of zh) {
    assert.equal(typeof ko[k], "string", k);
    assert.deepEqual(marks(ko[k]), marks(k), `ko for ${JSON.stringify(k)}`);
  }
});

function serve(lang) {
  const settings = { lang, theme: "light" };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/gateway/trace") return url.searchParams.get("wait") ? new Promise(() => {}) : json({ mine: true, now: new Date().toISOString(), seq: 0, totals: {}, routes: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

// A browser breaks Hangul between any two syllables; Korean breaks
// between its words (:lang(ko) in app.css and keypage.html). A path glued
// to its particle, one unbreakable word then, still wraps inside its box,
// and so does a Chinese session title, which has no spaces, in a row.
async function wrapsKorean(page) {
  const got = await page.evaluate(() => {
    const box = (text) => {
      const d = document.createElement("div");
      d.style.cssText = "position:absolute;left:0;top:0;width:150px";
      d.textContent = text;
      document.body.append(d);
      return d;
    };
    const words = box("라우팅 그룹은 각 request를 알맞은 모델로 보내고, 모델이 실패하면 다음 모델로 보내요");
    const node = words.firstChild, at = (i) => { const r = document.createRange(); r.setStart(node, i); r.setEnd(node, i + 1); return Math.round(r.getBoundingClientRect().top); };
    const split = [];
    let lines = 1;
    for (let i = 1; i < node.length; i++) {
      if (at(i) === at(i - 1)) continue;
      if (/\S/.test(node.data[i])) lines++;
      if (/[가-힣]/.test(node.data[i - 1]) && /[가-힣]/.test(node.data[i])) split.push(node.data.slice(Math.max(0, i - 3), i + 3));
    }
    const path = box("~/.claude/settings.json에 추가한 다음 claude를 실행하세요");
    const row = box("");
    row.style.display = "flex";
    row.append(Object.assign(document.createElement("span"), { textContent: "帮我把这个项目的所有测试都跑一遍然后修复失败的用例" }));
    const got = { split, lines, over: path.scrollWidth - path.clientWidth, row: row.scrollWidth - row.clientWidth };
    for (const d of [words, path, row]) d.remove();
    return got;
  });
  assert.ok(got.lines > 2, `the sentence wraps: ${JSON.stringify(got)}`);
  assert.deepEqual(got.split, [], "a line broke inside a word");
  assert.ok(got.over <= 0, `the path runs ${got.over}px past its box`);
  assert.ok(got.row <= 0, `the Chinese title runs ${got.row}px past its row`);
}

for (const [name, engine] of [["webkit", webkit], ["chromium", chromium]]) {
  test(`${name}: the window reads in Korean when picked or the system's`, async () => {
    const browser = await engine.launch();
    const navs = [];
    try {
      for (const [lang, sys, want] of [["ko", "en-US", "ko"], ["system", "ko-KR", "ko"], ["system", "ko", "ko"], ["system", "en-US", "en"]]) {
        const page = await (await browser.newContext({ locale: sys, viewport: { width: 1000, height: 760 } })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/");
        await page.waitForFunction(() => typeof locale === "string" && document.documentElement.lang);
        const got = await page.evaluate(() => ({
          locale, lang: document.documentElement.lang,
          nav: [...document.querySelectorAll("button[data-view]")].map((b) => b.textContent.trim()).slice(0, 5),
          offered: LOCALES.map(([v, l]) => v + ":" + l),
        }));
        assert.equal(got.locale, want, `${lang} on ${sys}`);
        assert.ok(got.offered.includes("ko:한국어"));
        if (want === "ko") {
          assert.equal(got.lang, "ko-KR");
          navs.push(got.nav);
        }
        await page.close();
      }
    } finally { await browser.close(); }
    for (const nav of navs) assert.deepEqual(nav, ["에이전트", "세션", "라이브러리", "아티팩트", "Provider"]);
  });

  test(`${name}: Korean breaks between words, and a long path or a Chinese title still fits`, async () => {
    const browser = await engine.launch();
    try {
      const page = await (await browser.newContext({ locale: "ko-KR", viewport: { width: 360, height: 760 } })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      await page.route("**/*", serve("ko"));
      await page.goto("http://magpie.test/");
      await page.waitForFunction(() => typeof locale === "string" && document.documentElement.lang === "ko-KR");
      await wrapsKorean(page);
    } finally { await browser.close(); }
  });

  // The key page is the gateway's own file, picked by the browser's
  // language: its sign-in, its join page and every word it has in English.
  test(`${name}: the key page reads in Korean on a Korean browser`, async () => {
    const html = await fs.readFile(keyPage, "utf8");
    const browser = await engine.launch();
    try {
      for (const [where, title] of [["/me", "내 게이트웨이 키"], ["/join", "이 magpie에 참여"]]) {
        const page = await (await browser.newContext({ locale: "ko-KR", viewport: { width: 390, height: 844 } })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        await page.route("**/*", (r) => new URL(r.request().url()).pathname === where
          ? r.fulfill({ contentType: "text/html; charset=utf-8", body: html })
          : r.fulfill({ status: 404, json: {} }));
        await page.goto("http://gw.test:3999" + where);
        const got = await page.evaluate(() => {
          const marks = (s) => [...s.matchAll(/\{\w+\}/g)].map((m) => m[0]).sort().join();
          return {
            lang: document.documentElement.lang, title: document.title,
            missing: Object.keys(STR.en).filter((k) => typeof STR.ko[k] !== "string" || marks(STR.ko[k]) !== marks(STR.en[k])),
          };
        });
        assert.equal(got.lang, "ko");
        assert.equal(got.title, title + " · magpie");
        assert.deepEqual(got.missing, []);
        if (where === "/me") await wrapsKorean(page);
        await page.close();
      }
    } finally { await browser.close(); }
  });
}
