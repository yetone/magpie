// Run with Node's test runner and Playwright on the module path; see README.md.
// WeltAn_X on X, asked to update to v0.1.6280: the perf note's table came
// as seven bullets, each with its version, the header and "| --- |" among
// them, and a row that names Claude Code (one of the user's) moved above
// the header by the focus. The fixture is v0.1.6280's release body byte for
// byte (fixtures/notes-v0.1.6280.md), cut to its Chinese as the site sends
// it. In the merged notes a table stays whole, its rows in order, in the
// item of the paragraph it follows, so the focus moves the two together;
// in the update's ask at 420px and 340px the table stays inside the notes
// (scrolling sideways at 340px) and the dialog inside the window. The What's new dialog and the update's ask, light and dark, every
// language, Chromium and WebKit; the API is faked, and one of the user's
// plugins is named Claude Code so the focus is on. MAGPIE_ASSETS selects
// older assets to see it fail; BROWSER and LANGS narrow a run, and
// ARTIFACT_DIR keeps a screenshot of each.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const { readFileSync } = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const LANGS = (process.env.LANGS || "en,zh,zh-TW,ja,de").split(",");

// update.InLang(body, "zh"), what follows the marker, without its Install
// section (update.StripInstall)
const BODY = readFileSync(path.join(__dirname, "fixtures/notes-v0.1.6280.md"), "utf8");
const ZH = BODY.slice(BODY.indexOf("<!-- lang:zh -->") + "<!-- lang:zh -->".length).split("\n### 安装\n")[0].trim();
const RELEASES = [
  { version: "0.1.6280", notes: ZH },
  { version: "0.1.6279", notes: "## 修复\n\n- 一件事。" },
];
const SECTION = "性能：处理大请求时搜索用的 CPU 更少";
const ROWS = [
  ["指标", "优化前", "优化后", "变化"],
  ["一个 424 KB Claude Code 请求的 11 次搜索（Mac，Apple M5 Pro）", "1.27 ms", "0.78 ms", "−39%"],
  ["300 个这样的请求花在搜索上的 CPU（Mac，Apple M5 Pro）", "0.60 s", "0.36 s", "−40%"],
  ["整条网关路径每个请求的进程 CPU（Mac，Apple M5 Pro，8 轮）", "14.29 ms", "13.54 ms", "−5.2%"],
  ["2 MB 的 Responses 请求（Mac，Apple M5 Pro）", "41.8 ms", "37.1 ms", "−11%"],
];

function serve(lang, theme) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}"};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    const settings = { theme, lang, version: "0.1.6279", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425", fx: { rate: 7.2, at: new Date().toISOString() } };
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/whatsnew") return json({ show: false, current: "0.1.6279", releases: [] });
    if (url.pathname === "/api/update") return json({ state: "latest", current: "0.1.6279" });
    if (url.pathname === "/api/update/notes") return json({ latest: "0.1.6280", releases: RELEASES });
    if (url.pathname === "/api/plugins") return json({ plugins: [{ id: "cc", ownName: "Claude Code" }] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    test(`${engine} ${lang}: v0.1.6280's table, merged, stays one item`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const open = async (theme, width) => {
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) errors.push(e.message); });
        await page.route("**/*", serve(lang, theme));
        await page.goto("http://magpie.test/?view=agents");
        await page.locator("#agents").waitFor({ state: "attached" });
        await page.evaluate(() => import("./whatsnew.js"));
        return { page, errors };
      };
      const shot = async (page, name) => {
        if (!process.env.ARTIFACT_DIR) return;
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.waitForTimeout(300);
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${name}.png`) });
      };
      // the section's items: each one's text before its table, its
      // version tags, and its table's rows
      const section = (notes) => notes.evaluate((box, name) => {
        const h = [...box.querySelectorAll(".wn-h")].find((x) => x.firstChild?.textContent === name);
        if (!h) return null;
        let ul = h.nextElementSibling;
        while (ul && ul.tagName !== "UL") ul = ul.nextElementSibling;
        return {
          n: h.querySelector(".wn-n")?.textContent,
          items: [...ul.children].map((li) => ({
            lead: [...li.childNodes].filter((c) => c.nodeType === 3 || !c.matches(".wn-tbl, .wn-v")).map((c) => c.textContent).join("").trim(),
            v: [...li.querySelectorAll(".wn-v")].map((v) => v.textContent),
            rows: [...li.querySelectorAll(".wn-tbl tr")].map((tr) => [...tr.children].map((c) => c.textContent)),
          })),
        };
      }, SECTION);
      const check = async (notes) => {
        const s = await section(notes);
        assert.ok(s, "the section is there");
        assert.equal(s.items.length, 1, "the paragraph and its table are one item: " + JSON.stringify(s.items.map((i) => i.lead)));
        assert.equal(s.n, "1");
        assert.match(s.items[0].lead, /^转发请求前，网关要在请求体里找二十来个标记/);
        assert.deepEqual(s.items[0].v, ["v0.1.6280"]);
        assert.deepEqual(s.items[0].rows, ROWS, "the rows in order, the header first");
        assert.equal(await notes.locator("li", { hasText: /^\s*\|/ }).count(), 0, "no raw table line");
      };

      for (const theme of ["light", "dark"]) {
        // What's new, wide
        {
          const { page, errors } = await open(theme, 1000);
          await page.evaluate((r) => window.wnShow(r, false, { current: "0.1.6280" }), RELEASES);
          const notes = page.locator("#modal .whatsnew .wn-merged");
          await notes.waitFor();
          await check(notes);
          await shot(page, theme + "-whatsnew");
          assert.deepEqual(errors, []);
          await page.context().close();
        }
        // the update's ask, narrow: the table is no wider than the notes,
        // and scrolls inside them when its rows are wider (at 340px)
        for (const width of [420, 340]) {
          const { page, errors } = await open(theme, width);
          await page.evaluate(() => window.wnConfirm({ latest: "0.1.6280", current: "0.1.6279" }, () => {}, null));
          const ask = page.locator("#modal .update-ask");
          await ask.waitFor();
          const notes = ask.locator(".wn-merged");
          await notes.waitFor();
          await check(notes);
          const box = notes.locator(".wn-tbl");
          const m = await box.evaluate((b) => {
            const notes = b.closest(".wn-notes"), ed = b.closest(".editor").getBoundingClientRect();
            return { wide: b.scrollWidth > b.clientWidth, overflow: getComputedStyle(b).overflowX, fits: b.getBoundingClientRect().right <= notes.getBoundingClientRect().right + 1, notes: notes.scrollWidth <= notes.clientWidth + 1, ed: ed.left >= 0 && ed.right <= innerWidth, page: document.documentElement.scrollWidth <= innerWidth };
          });
          await shot(page, theme + "-ask-" + width);
          assert.deepEqual(m, { wide: width < 400, overflow: "auto", fits: true, notes: true, ed: true, page: true });
          if (m.wide) {
            // scrolled to its end, the last column is in sight
            const seen = await box.evaluate((b) => {
              b.scrollLeft = b.scrollWidth;
              const c = b.querySelector("tr:last-child > :last-child").getBoundingClientRect(), r = b.getBoundingClientRect();
              return c.right <= r.right + 1 && c.left >= r.left;
            });
            assert.ok(seen, "the last column scrolls into sight");
          }
          assert.deepEqual(errors, []);
          await page.context().close();
        }
      }
    });
  }
}
