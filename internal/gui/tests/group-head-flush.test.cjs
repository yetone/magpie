// Run with Node's test runner and Playwright on the module path; see README.md.
// An open routing group's heading, held at the top of the window as its
// rows scroll by, meets the edge it is held at with no gap (chen on
// Discord: a strip of rows showed between the stuck title and the top
// bar). Beside the sidebar the ground drawn behind the held heading starts
// at the view's top edge, where the top bar ends, not under the view's
// --ring-room padding; in a narrow window it starts where the held
// toolbar's frost ends. Just under that edge, across the heading's width,
// the heading is what a point hits, never a row. Both engines, desktop and
// web, wide (sidebar) and narrow widths; `MAGPIE_ASSETS` selects older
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
// the group under test is the third, a long one with rows above and below
const groups = () => ({ models, pools: [], groups: [grp("fast", "Fast", ids.slice(0, 3)), grp("cheap", "Cheap", ids.slice(3, 6)), grp("coding", "DeepSeek V4.1 Flash 1214 cc", ids),
  ...Array.from({ length: 22 }, (_, i) => grp("more" + i, "More " + i, ids.slice(i % 8, i % 8 + 2)))] });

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

// the edge the heading is held at, and where its ground starts: beside the
// sidebar the view's top (the top bar's foot); in a narrow window the foot
// of the held toolbar's frost (its ::before, past the row's own box)
function look() {
  const ed = document.querySelector(".rt-gedit"), h = ed?.querySelector(":scope > .ehead");
  if (!h) return null;
  const v = ed.closest(".view"), vr = v.getBoundingClientRect();
  const rh = v.querySelector(".rt-gsec > .row-head:first-child");
  const held = !!rh && getComputedStyle(rh).position === "sticky";
  const frost = held ? rh.getBoundingClientRect().bottom - (parseFloat(getComputedStyle(rh, "::before").bottom) || 0) : null;
  const edge = held ? frost : vr.top;
  const top = document.querySelector("header.top");
  const hr = h.getBoundingClientRect(), er = ed.getBoundingClientRect();
  const hb = getComputedStyle(h, "::before");
  const ground = hb.content === "none" ? null : hr.top + parseFloat(hb.top);
  // what a point just under the edge hits, across the heading's width
  const under = [hr.left + 4, (hr.left + hr.right) / 2, hr.right - 4].map((x) => {
    const e = document.elementFromPoint(x, edge + 0.5);
    return !!e && (e === h || h.contains(e));
  });
  return { narrow: held, edge, vtop: vr.top, bar: top ? top.getBoundingClientRect().bottom : null, ground, under, stuck: h.classList.contains("stuck"), edTop: er.top, edBottom: er.bottom, side: document.body.classList.contains("side-nav") };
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

const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["zh", "en"];
// 1100 has the sidebar, 900 and below the held toolbar
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1280, 1100, 900, 700, 420];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a held group heading meets the window's edge with no gap`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const seen = new Set();
    for (const web of [false, true]) {
      for (const width of widths) {
        for (const lang of langs) {
          const at = `${web ? "web" : "desktop"} ${width} ${lang}`;
          const context = await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" });
          const page = await context.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, web));
          await page.goto("http://magpie.test/?view=groups");
          const row = page.locator('.rt-group[data-id="coding"]');
          // the page's first reads draw the list, and a busy box's WebKit
          // takes longer than a click's bar over them (#4470)
          await row.waitFor({ timeout: 60000 });
          await row.locator(".main").click({ timeout: 60000 });
          await page.locator(".rt-gedit > .ehead").waitFor({ timeout: 60000 });
          await page.waitForFunction(() => !document.querySelector(".rt-gedit").getAnimations({ subtree: true }).some((a) => a.playState === "running"));

          await page.mouse.move(width / 2, 450);
          // a little past where it is first held, then well into the group
          for (const past of [6, 200]) {
            await wheelTo(page, (g) => g.edTop - (g.edge - past));
            const g = await page.evaluate(look);
            const where = `${at} ${past}px in`;
            assert.ok(g.edTop < g.edge - past / 2 && g.edBottom > 700, `${where}: the editor's top is above the edge, its foot below the window (the case under test)`);
            assert.ok(g.stuck && g.ground != null, `${where}: the heading is held, with its ground`);
            if (!g.narrow) assert.ok(Math.abs(g.vtop - g.bar) < 0.5, `${where}: beside the sidebar the view starts at the top bar's foot (${g.vtop}, ${g.bar})`);
            assert.ok(Math.abs(g.ground - g.edge) < 0.5, `${where}: the held heading's ground starts at the edge, no gap (${g.ground} by ${g.edge}, ${(g.ground - g.edge).toFixed(1)}px)`);
            assert.deepEqual(g.under, [true, true, true], `${where}: just under the edge the heading is hit across its width, no row`);
            seen.add(g.narrow ? "narrow" : "wide");
          }
          assert.deepEqual(errors, [], at);
          await context.close();
        }
      }
    }
    // both layouts were measured
    if (!process.env.WIDTHS) assert.deepEqual([...seen].sort(), ["narrow", "wide"]);
  });
}
