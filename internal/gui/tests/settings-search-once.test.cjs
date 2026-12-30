// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings' search reads a row's words once, not once for each time it asks
// what is found (up to four times: the words, a concept's settings, the
// related ones, then the draw) and not again for each search a letter
// makes (what it draws and each script that comes in search again): only a
// part touched since is read again. Reading them was most of the first
// letter's time on a long list. What it shows is the same as when it reads
// them every time: after every letter the search runs once as it is and
// once more keeping nothing, on the same page at the same moment, and the
// whole Settings page is the same after both, with rows renamed, added and
// taken away between letters. No backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { provPrefsProviders, recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const LANGS = ["en", "zh", "zh-TW", "ja", "ko"];
// words of the rows, in the language shown and in English; a concept's; one
// typo; none at all; two; a page's of the other pages
const ASKS = ["proxy", "claude limit", "proxxy", "qwzxv", "gateway", "代理", "监控 费用", "ダーク", "언어"];

// server fakes the app, its finder.js with a switch: with window.readsEach
// on, a search keeps nothing and every ask reads the page again
function server(lang) {
  const cur = {
    theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", textSize: 100,
    dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
    codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "", workbuddyCheckin: false, noStats: false,
    trayUsage: "", trayUsageEvery: 3, vision: "", imageGen: "",
    version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", login: false,
    visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [],
    fx: { rate: 7.2, at: "2026-12-29T00:00:00Z", stale: false },
  };
  const agents = ["codex", "claude"].map((id) => ({ id, name: id === "codex" ? "Codex" : "Claude Code", icon: "generic", path: "/x", fields: [] }));
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false,textSize:100,featuresOff:[]};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents, profiles: [], settings: { lang, theme: "light", textSize: 100 }, fx: cur.fx });
    if (url.pathname === "/api/settings") return json(cur);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(provPrefsProviders(["codex", "claude"], { codex: "ChatGPT", claude: "Claude" }));
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    let body = await fs.readFile(file);
    if (url.pathname === "/finder.js") {
      const was = String(body);
      const each = was.replace("  kept = new Map();\n", "  kept = window.readsEach ? null : new Map();\n");
      assert.notEqual(each, was, "finder.js keeps what a search asked in `kept`");
      body = each.replace("part = partRows.get(id);", "part = window.readsEach ? null : partRows.get(id);");
      assert.notEqual(body, each, "and each part's rows in `partRows`");
    }
    await route.fulfill({ body, contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Settings' search reads its rows once a letter and shows the same`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const open = async (t, lang) => {
      const context = await browser.newContext({ viewport: { width: 1100, height: 760 }, reducedMotion: "reduce" });
      t.after(() => context.close());
      const page = await context.newPage();
      page.setDefaultTimeout(15000);
      page.setDefaultNavigationTimeout(60000);
      page.errors = [];
      recordNavigationErrors(page, engine, page.errors);
      await page.route("**/*", server(lang));
      await page.goto("http://magpie.test/?view=settings&tab=general");
      await page.locator("#themeSegs .opt").first().waitFor();
      // the search's own files are there once it has run
      await page.locator("#setQ").fill("qwzxv");
      await page.locator("#setNone").filter({ visible: true }).waitFor();
      await page.locator("#setQ").fill("");
      await page.waitForFunction(() => !document.querySelector("#view-settings").classList.contains("set-searching"));
      return page;
    };
    for (const lang of LANGS) {
      await t.test(lang, async (t) => {
        const page = await open(t, lang);
        const type = (q) => page.evaluate(async (q) => {
          const e = document.querySelector("#setQ");
          e.value = q;
          e.dispatchEvent(new Event("input", { bubbles: true }));
          for (let i = 0; i < 2; i++) await new Promise((r) => requestAnimationFrame(() => setTimeout(r, 0)));
        }, q);
        const shown = new Set();
        const same = async (at) => {
          const [a, b] = await page.evaluate(() => {
            const v = document.querySelector("#view-settings");
            return [false, true].map((on) => {
              window.readsEach = on;
              window.setFind();
              window.readsEach = false;
              return v.outerHTML;
            });
          });
          if (a !== b) {
            let i = 0;
            while (a[i] === b[i]) i++;
            assert.fail(`${at}: it shows ${a.slice(Math.max(0, i - 80), i + 80)}\nread every time ${b.slice(Math.max(0, i - 80), i + 80)}`);
          }
          shown.add(a);
        };
        const found = (name) => page.locator("#view-settings [role=tabpanel] .row").filter({ hasText: name, visible: true }).count();
        for (const q of ASKS) {
          for (let i = 1; i <= q.length; i++) {
            await type(q.slice(0, i));
            await same(q.slice(0, i));
          }
        }
        // a row says something else between letters, one comes and goes
        await type("zebr");
        await same("zebr, nowhere");
        assert.equal(await found("Zebra"), 0);
        await page.evaluate(() => {
          const e = document.querySelector("#themeSegs").closest(".row").querySelector(".name");
          e.textContent = e.dataset.en = "Zebra crossing";
        });
        await type("zebra");
        await same("zebra, a row's new name");
        assert.equal(await found("Zebra crossing"), 1, "the renamed row is found");
        await page.evaluate(() => {
          const r = document.querySelector("#themeSegs").closest(".row"), more = r.cloneNode(true);
          for (const e of [more, ...more.querySelectorAll("[id]")]) e.removeAttribute("id");
          more.querySelector(".name").textContent = more.querySelector(".name").dataset.en = "Zebra stripes";
          r.after(more);
        });
        await type("zebra stri");
        await same("zebra stri, a row come");
        assert.deepEqual([await found("Zebra stripes"), await found("Zebra crossing")], [1, 0], "the row come is found, the other isn't");
        await page.evaluate(() => document.querySelector("#themeSegs").closest(".row").nextElementSibling.remove());
        await type("zebra strip");
        await same("zebra strip, the row gone");
        assert.equal(await found("Zebra stripes"), 0, "it isn't found once it is gone");
        assert(shown.size > 12, `the words show different pages: ${shown.size}`);

        // how many times one search reads a row's words: not again while its
        // part is as it was, once when something in it was touched
        const reads = await page.evaluate(() => {
          const row = document.querySelector("#themeSegs").closest(".row"), of = row.querySelectorAll;
          const count = (on) => {
            let n = 0;
            row.querySelectorAll = function (s) { if (s === "[data-en]") n++; return of.call(this, s); };
            window.readsEach = on;
            window.setFind();
            return n;
          };
          window.setFind();
          const counts = [count(false)];
          row.querySelector(".name").append(" ");
          counts.push(count(false), count(true));
          delete row.querySelectorAll;
          return counts;
        });
        assert.equal(reads[0], 0, "a search doesn't read a part again that nothing touched");
        assert.equal(reads[1], 1, "it reads a row's words once when its part was touched");
        assert(reads[2] > 1, `and more often when nothing is kept: ${reads[2]}`);
        assert.deepEqual(page.errors, []);
      });
    }
    // what one letter costs: it searched again for what it drew itself (the
    // rows of the other pages, the HTTPS rows as Network showed), read every
    // row twice at the first one, and wrote the whole page's marks and the
    // found rows anew
    await t.test("a letter runs one search and writes only what changes", async (t) => {
      const page = await open(t, "en");
      const got = await page.evaluate(async () => {
        const q = document.querySelector("#setQ"), v = document.querySelector("#view-settings");
        const frames = async (n) => { while (n--) await new Promise((r) => requestAnimationFrame(() => setTimeout(r, 0))); };
        const row = document.querySelector("#themeSegs").closest(".row"), of = row.querySelectorAll;
        let searches = 0, reads = 0;
        const find = window.setFind;
        window.setFind = () => { searches++; find(); };
        const type = async (s) => {
          searches = reads = 0;
          row.querySelectorAll = function (s) { if (s === "[data-en]") reads++; return of.call(this, s); };
          q.value = s;
          q.dispatchEvent(new Event("input", { bubbles: true }));
          await frames(4);
          delete row.querySelectorAll;
          return [searches, reads];
        };
        // each part has been shown once, so what it asks for is there
        await type("p");
        await type("");
        v.querySelector("#setPage-general .row").append(" "); // the part is to be read again
        q.blur();
        q.focus();
        await frames(6);
        const out = { first: await type("p") };
        const found = () => new Map([...v.querySelectorAll(".find-row, .feat-find")].map((r) => [r.closest(".set-page").dataset.page + " " + (r.dataset.key || r.dataset.id) + " " + r.textContent, r]));
        const was = found(), marks = [];
        const seen = new MutationObserver((rs) => { for (const r of rs) if (r.target.matches(".row, .list, .row-head")) marks.push([r.oldValue, r.target.className]); });
        seen.observe(v, { subtree: true, attributeFilter: ["class"], attributeOldValue: true });
        out.second = await type("pr");
        seen.disconnect();
        const now = found(), both = [...now.keys()].filter((k) => was.has(k));
        out.both = both.length;
        out.anew = both.filter((k) => was.get(k) !== now.get(k));
        out.marks = marks.length;
        out.idle = marks.filter(([a, b]) => a === b).length;
        out.end = await type("");
        out.missed = v.querySelectorAll(".set-miss").length;
        return out;
      });
      assert.deepEqual(got.first, [1, 0], "the first letter searches once, and the focus read the rows for it");
      assert.deepEqual(got.second, [1, 0], "and the next one too");
      assert(got.both > 1, `both letters find some of the same: ${got.both}`);
      assert.deepEqual(got.anew, [], "a row both letters find stays the one it was");
      assert(got.marks > 0, "some rows come or go");
      assert.equal(got.idle, 0, "no mark is written that was there");
      assert.deepEqual([got.end, got.missed], [[0, 0], 0], "the search's end searches no more and leaves no mark");
      assert.deepEqual(page.errors, []);
    });
  });
}
