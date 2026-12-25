// Run with Node's test runner and Playwright on the module path; see README.md.
// The page is given its own language's words alone (onelang.go): all five
// were ~30 MB of the window's memory. Here the words files answer ?l= as
// magpie's do. In every language: a page opened in it has its words and no
// other's and asks for no more; one named for another language than it reads
// in (a webview that isn't in its system's) has them before app.js runs;
// one switched to it from Settings, or by another window, reads as it did
// until the words are in and then all in it; and when they can't be read
// the page stays in the language it was in, asks once a change, and takes
// the next try. Chromium and WebKit; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const LANGS = [["zh", "简体中文"], ["zh-TW", "繁體中文"], ["ja", "日本語"], ["de", "Deutsch"], ["ko", "한국어"], ["en", "English"]];
// a word of i18n.js, and one of a built-in plugin's own file, in each
const SAYS = {
  en: ["Providers", "Routing"], zh: ["供应商", "路由"], "zh-TW": ["供應商", "路由"],
  ja: ["プロバイダ", "ルーティング"], de: ["Anbieter", "Weiterleitung"], ko: ["Provider", "라우팅"],
};

// a words file with lang's block alone (inOneLang), and what is in it (blockOf)
const HEAD = /^ {2}"?([\w-]+)"?: \{\r?$/, KNOWN = new Set(LANGS.map(([id]) => id));
function cut(src, lang) {
  const out = [], block = [];
  let at = "";
  for (const line of src.split("\n")) {
    const head = !at && HEAD.exec(line)?.[1];
    if (head && KNOWN.has(head)) { at = head; if (head === lang) out.push(line); continue; }
    if (!at) { out.push(line); continue; }
    if (at === lang) out.push(line);
    if (/^ {2}\},?\r?$/.test(line)) at = "";
    else if (at === lang) block.push(line);
  }
  return { file: out.join("\n"), block: block.join("\n") };
}
const FILES = [...fs.readFileSync(path.join(assets, "index.html"), "utf8").matchAll(/src="([^"]*i18n\.js)"/g)].map((m) => m[1]);
const memo = new Map();
const words = (name, lang) => {
  const k = name + " " + lang;
  if (!memo.has(k)) memo.set(k, cut(fs.readFileSync(path.join(assets, name), "utf8"), lang));
  return memo.get(k);
};

// server serves the page as named for the language named, its settings in set
function server(set, named) {
  const s = { settings: { lang: set, theme: "light" }, late: [], fail: false, hold: null };
  s.serve = async (route) => {
    const req = route.request(), url = new URL(req.url()), name = url.pathname.slice(1), l = url.searchParams.get("l");
    const js = (body) => route.fulfill({ contentType: "text/javascript; charset=utf-8", body });
    if (name === "") return route.fulfill({ contentType: "text/html", body: fs.readFileSync(path.join(assets, "index.html"), "utf8").replace(/src="([^"]*i18n\.js)"/g, `src="$1?v=0&l=${named}"`) });
    if (name === "words.js") {
      s.late.push(l);
      if (s.hold) await s.hold;
      if (s.fail) return route.fulfill({ status: 500, body: "" });
      return js(`takeWords("${l}", {\n${FILES.map((f) => words(f, l).block).join("\n")}});\n`);
    }
    if (l && FILES.includes(name)) return js(words(name, l).file);
    if (name === "boot.js") return js(`window.bootPrefs = ${JSON.stringify({ lang: s.settings.lang, theme: "light", web: true })};`);
    if (name === "wails/runtime.js") return js("export const Window = {};");
    if (name === "api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: s.settings } });
    if (name === "api/settings") {
      if (req.method() === "POST") s.settings = { ...s.settings, ...JSON.parse(req.postData() || "{}") };
      return route.fulfill({ json: s.settings });
    }
    if (name === "api/providers") return route.fulfill({ json: { providers: [], presets: [], excluded: [], gateway: { running: true, window: true } } });
    if (name === "api/groups") return route.fulfill({ json: { groups: [] } });
    if (name === "api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (name.startsWith("api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, name);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: fs.readFileSync(file), contentType });
  };
  return s;
}

const has = (page) => page.evaluate(() => Object.keys(I18N).filter((l) => Object.keys(I18N[l]).length).sort());
const reads = (page) => page.evaluate(() => ({ locale, tag: document.documentElement.lang, says: ["providers", "routing"].map((v) => document.querySelector(`#nav button[data-view="${v}"]`).textContent.trim()) }));
const pick = async (page, label) => {
  await page.locator("#langPick").click();
  await page.locator(".proto-menu .pm-item", { hasText: new RegExp("^" + label + "$") }).first().click();
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a page has the words of the language it reads in", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    // open gives a page set to one language, its files named for another
    const open = async (set, named, slow = 0) => {
      const s = server(set, named), errors = [];
      if (slow) s.hold = new Promise((r) => { setTimeout(r, slow); });
      const ctx = await browser.newContext({ viewport: { width: 1100, height: 700 }, locale: "en-US" });
      const page = await ctx.newPage();
      page.on("pageerror", (e) => errors.push(e.message));
      page.on("console", (m) => { if (/is said twice/.test(m.text())) errors.push(m.text()); });
      // what the page read in once every script of its own had run
      await page.addInitScript(() => document.addEventListener("DOMContentLoaded", () => { window.firstRead = locale; }));
      await page.route("**/*", s.serve);
      await page.goto("http://magpie.test/?mode=window");
      await page.waitForSelector("#nav button.on");
      return { s, page, errors, done: async () => { await ctx.close(); assert.deepEqual(errors, []); } };
    };
    const want = (id) => ({ locale: id, says: SAYS[id] });
    const same = async (page, id, at) => {
      const r = await reads(page);
      assert.deepEqual({ locale: r.locale, says: r.says }, want(id), at);
      return r;
    };
    for (const [id, label] of LANGS) {
      await t.test(id + ", opened in it", async () => {
        const { s, page, done } = await open(id, id);
        await same(page, id, "opened");
        assert.deepEqual(await has(page), id === "en" ? [] : [id]);
        assert.deepEqual(s.late, [], "words asked for again");
        await done();
      });
      await t.test(id + ", named for another language", async () => {
        const other = id === "ja" ? "de" : "ja";
        const { s, page, done } = await open(id, other, 500);
        await same(page, id, "opened");
        assert.equal(await page.evaluate(() => window.firstRead), id, "drawn in another language first");
        assert.deepEqual(s.late, id === "en" ? [] : [id]);
        await done();
      });
      await t.test(id + ", picked in Settings", async () => {
        const from = id === "zh" ? "en" : "zh";
        const { s, page, done } = await open(from, from);
        await page.click("#prefs");
        await page.waitForFunction(() => view === "settings");
        let go;
        s.hold = new Promise((r) => { go = r; });
        await pick(page, label);
        if (id !== "en") {
          await page.waitForTimeout(200);
          await same(page, from, "before its words are in");
        }
        go();
        // what says it was saved is in it already
        await page.waitForFunction((id) => locale === id && document.querySelector("#status").textContent === t("Saved"), id);
        await same(page, id, "picked");
        assert.equal(await page.getAttribute("#langPick", "aria-label"), await page.evaluate(() => t("Language")));
        // and back, with nothing more to ask for
        await pick(page, LANGS.find(([l]) => l === from)[1]);
        await page.waitForFunction((l) => locale === l, from);
        await same(page, from, "picked back");
        assert.deepEqual(s.late, id === "en" ? [] : [id]);
        await done();
      });
      if (id === "en") continue;
      await t.test(id + ", set in another window", async () => {
        const { s, page, done } = await open("en", "en");
        s.settings = { ...s.settings, lang: id };
        await page.evaluate(() => load(true));
        await page.waitForFunction((id) => locale === id, id);
        await same(page, id, "set elsewhere");
        assert.deepEqual(s.late, [id]);
        await done();
      });
      await t.test(id + ", its words unreadable", async () => {
        const { s, page, done } = await open("en", "en");
        s.fail = true;
        await page.click("#prefs");
        await page.waitForFunction(() => view === "settings");
        await pick(page, label);
        await page.waitForFunction(() => !prefsQueued);
        await page.waitForTimeout(300);
        await same(page, "en", "unreadable");
        assert(s.late.length >= 1 && s.late.length <= 2, "asked " + s.late.length + " times for one change");
        s.fail = false;
        await page.evaluate(() => load(true));
        await page.waitForFunction((id) => locale === id, id);
        await same(page, id, "readable again");
        await done();
      });
    }
  });
}
