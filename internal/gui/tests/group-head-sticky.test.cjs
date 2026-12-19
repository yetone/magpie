// Run with Node's test runner and Playwright on the module path; see README.md.
// An open routing group's heading stays in the window while its rows scroll
// by, and folds the group from there (chen on Discord): scrolled down a
// long editor, the heading is held at the top of the window, under the
// held toolbar where there is one, with nothing over it and no rows
// showing above it; Save and Cancel stay at the window's foot; at the
// group's end the heading goes up with it. Clicked where it is held, the
// heading folds the group, and the group's row comes to where the heading
// was, with and without motion; with a change the group stays open and
// says so, as it does unscrolled. In its place the heading is laid out as
// before (group-fold.test.cjs), and the editor's ring has the list's
// rounded corners in the middle of the list too. Both engines, desktop and
// web, at 1100 and 420, in every language; `MAGPIE_ASSETS` selects older
// assets to see it fail, `BROWSER`, `LANGS` and `WIDTHS` narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const ids = ["an/opus", "an/sonnet", "oa/gpt-5", "oa/gpt-5-mini", "gg/gemini-3-pro", "gg/gemini-3-flash", "ds/deepseek-v4", "kk/kimi-k3", "zh/glm-5", "qw/qwen-4"];
const models = ids.map((id) => ({ id, name: id.split("/")[1], providerName: id.split("/")[0].toUpperCase(), icon: "generic" }));
const grp = (id, name, members) => ({ id, name, members, match: [], fast: [], off: [], routing: "order", ready: true, memberInfo: members.map((m) => ({ id: m, ready: true })) });
// the group under test is the third: rows above it and many below, so the
// page has room to scroll once it folds
const groups = () => ({ models, pools: [], groups: [grp("fast", "Fast", ids.slice(0, 3)), grp("cheap", "Cheap", ids.slice(3, 6)), grp("coding", "Coding", ids),
  ...Array.from({ length: 22 }, (_, i) => grp("more" + i, "More " + i, ids.slice(i % 8, i % 8 + 2)))] });

const unsaved = {
  en: "Save or Cancel your changes first", zh: "有未保存的修改，请先保存或取消", "zh-TW": "有未儲存的修改，請先儲存或取消",
  ja: "未保存の変更があります。先に保存かキャンセルをしてください", de: "Klicken Sie zuerst auf „Speichern“ oder „Abbrechen“",
};

function serve(lang, web) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// where the heading is, and what holds the top of the window: the view's
// top beside the sidebar, the held toolbar's foot above the page
function look() {
  const ed = document.querySelector(".rt-gedit"), h = ed?.querySelector(":scope > .ehead");
  if (!h) return null;
  const v = ed.closest(".view"), vr = v.getBoundingClientRect();
  const rh = v.querySelector(".rt-gsec > .row-head:first-child");
  const held = rh && getComputedStyle(rh).position === "sticky";
  const base = held ? rh.getBoundingClientRect().bottom : vr.top;
  const er = ed.getBoundingClientRect(), hr = h.getBoundingClientRect(), es = getComputedStyle(ed);
  const name = h.querySelector("b") || h;
  const nr = name.getBoundingClientRect();
  const at = (x, y) => { const e = document.elementFromPoint(x, y); return !!e && (e === h || h.contains(e)); };
  const save = ed.querySelector(":scope > .bar > .primary"), sr = save.getBoundingClientRect();
  const sh = document.elementFromPoint(sr.left + sr.width / 2, sr.top + sr.height / 2);
  return {
    base, vtop: vr.top, edTop: er.top, edBottom: er.bottom, top: hr.top, bottom: hr.bottom,
    pt: parseFloat(es.paddingTop), pl: parseFloat(es.paddingLeft), bt: ed.clientTop, bl: ed.clientLeft,
    lift: hr.top - er.top - ed.clientTop - parseFloat(es.paddingTop), dx: hr.left - er.left - ed.clientLeft - parseFloat(es.paddingLeft),
    stuck: h.classList.contains("stuck"),
    radius: [es.borderTopLeftRadius, es.borderTopRightRadius, es.borderBottomRightRadius, es.borderBottomLeftRadius].map(parseFloat),
    nameSeen: at(nr.left + Math.min(8, nr.width / 2), nr.top + nr.height / 2),
    // its ground above it, where rows scroll under
    groundSeen: at(hr.left + 6, hr.top - 3),
    save: { top: sr.top, bottom: sr.bottom, seen: !!sh && (sh === save || save.contains(sh)) },
    head: { pt: getComputedStyle(h).paddingTop, pl: getComputedStyle(h).paddingLeft, bg: getComputedStyle(h).backgroundColor },
  };
}

async function wheelTo(page, want) {
  // the reader's own scroll (the app puts back one that isn't theirs)
  for (let i = 0; i < 8; i++) {
    const g = await page.evaluate(look);
    const dy = Math.round(want(g));
    if (Math.abs(dy) < 2) return;
    await page.mouse.wheel(0, dy);
    await page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok))));
  }
}

// settled: the fold's animations done and the row's top the same over a
// few frames after (the fold's own scroll moves it)
async function settledRow(page, sel) {
  const end = Date.now() + 5000;
  for (;;) {
    const ok = await page.evaluate(async (sel) => {
      const tops = [];
      for (let i = 0; i < 4; i++) {
        await new Promise((ok) => requestAnimationFrame(ok));
        const r = document.querySelector(sel);
        if (!r || document.querySelector(".rt-gedit") || r.parentElement.getAnimations({ subtree: true }).some((a) => a.pending || a.playState === "running")) return false;
        tops.push(Math.round(r.getBoundingClientRect().top));
      }
      return tops.every((t) => t === tops[0]);
    }, sel);
    if (ok) return;
    assert.ok(Date.now() < end, "the folded row settles");
  }
}

const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: an open group's heading stays in the window and folds it from there`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const web of [false, true]) {
      for (const width of widths) {
        for (const lang of langs) {
          // with motion once a layout: the fold's own scroll takes the row there
          for (const motion of lang === langs[0] ? ["reduce", "no-preference"] : ["reduce"]) {
            const at = `${web ? "web" : "desktop"} ${width} ${lang} ${motion}`;
            const context = await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: motion });
            const page = await context.newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", serve(lang, web));
            await page.goto("http://magpie.test/?view=groups");
            const row = page.locator(".rt-group", { hasText: "Coding" });
            // the page's first reads draw the list, and a busy box's WebKit
            // takes longer than a click's bar over them (#4470)
            await row.waitFor({ timeout: 60000 });
            await row.locator(".main").click({ timeout: 60000 });
            const ed = page.locator(".rt-gedit"), head = ed.locator(".ehead");
            await head.waitFor({ timeout: 60000 });
            await page.waitForFunction(() => !document.querySelector(".rt-gedit").getAnimations({ subtree: true }).some((a) => a.playState === "running"));

            // in its place: laid out as before, and the ring rounded in the
            // middle of the list
            let g = await page.evaluate(look);
            assert.ok(Math.abs(g.lift) < 0.5 && Math.abs(g.dx) < 0.5, `${at}: in place the heading is where it was (${g.lift}, ${g.dx})`);
            assert.equal(g.stuck, false, `${at}: in place it is not held`);
            assert.deepEqual({ pt: g.head.pt, pl: g.head.pl }, { pt: "0px", pl: "0px" }, `${at}: the heading's own box as every editor's`);
            assert.match(g.head.bg, /^(transparent|rgba\(0, 0, 0, 0\))$/, `${at}: no box on the heading itself`);
            assert.ok(g.radius.every((r) => Math.abs(r - 11) < 0.5), `${at}: the ring's corners are the list's, the middle of the list too (${g.radius})`);

            // scrolled down: held at the top, seen, its ground above it
            await page.mouse.move(width / 2, 400);
            await wheelTo(page, (g) => g.edTop - (g.base - 220));
            g = await page.evaluate(look);
            assert.ok(g.edTop < g.base - 150 && g.edBottom > 700, `${at}: the editor's top is well above the window, its foot below (the case under test)`);
            assert.ok(g.top >= g.base - 0.5 && g.top - g.base <= 24, `${at}: the heading is held at the window's top (${Math.round(g.top)} by ${Math.round(g.base)})`);
            assert.ok(g.nameSeen, `${at}: nothing covers the heading`);
            assert.ok(g.stuck, `${at}: held, its ground is square at the top`);
            assert.ok(g.groundSeen, `${at}: no row shows above the heading`);
            assert.ok(g.save.top >= 0 && g.save.bottom <= 700 && g.save.seen, `${at}: Save stays in the window, nothing over it`);

            // at the group's end the heading goes up with it
            await wheelTo(page, (g) => g.edBottom - (g.base + 24));
            g = await page.evaluate(look);
            assert.ok(g.edBottom < g.base + 60, `${at}: the editor's end is near the window's top (${Math.round(g.edBottom)})`);
            assert.ok(g.top < g.base - 1 && g.bottom <= g.edBottom, `${at}: the heading went up with the group's end (${Math.round(g.top)} by ${Math.round(g.base)})`);

            // a change: clicked where it is held, it stays open and says so
            await wheelTo(page, (g) => g.edTop - (g.base - 220));
            const name = ed.locator("input").first();
            await name.evaluate((i) => { i.value = i.value + " 2"; i.dispatchEvent(new Event("input", { bubbles: true })); });
            const before = await page.evaluate(look);
            await head.locator("b").click({ position: { x: 4, y: 4 } });
            await page.locator("#status").filter({ hasText: unsaved[lang] }).waitFor();
            g = await page.evaluate(look);
            assert.ok(g && g.stuck && Math.abs(g.top - before.top) < 1, `${at}: with a change it stays open and held`);
            assert.match(await name.inputValue(), / 2$/, `${at}: the change is kept`);
            await name.evaluate((i) => { i.value = i.value.replace(/ 2$/, ""); i.dispatchEvent(new Event("input", { bubbles: true })); });

            // unchanged, it folds, and the row is where the heading was
            const held = await page.evaluate(look);
            await head.locator("b").click({ position: { x: 4, y: 4 } });
            await settledRow(page, '.rt-group[data-id="coding"]');
            const want = held.top - held.bt - held.pt;
            const r = await page.evaluate(() => document.querySelector('.rt-group[data-id="coding"]').getBoundingClientRect().top);
            assert.ok(Math.abs(r - want) <= 3, `${at}: the folded row is where the heading was (${Math.round(r)}, ${Math.round(want)})`);
            assert.ok(r >= held.base - 3, `${at}: and under what holds the window's top`);
            assert.deepEqual(errors, [], at);
            await context.close();
          }
        }
      }
    }
  });
}
