// Run with Node's test runner and Playwright on the module path; see README.md.
// Plugins › Discover's "Have one in mind?" box, held at the view's foot, on
// a phone (gandli on X, v0.1.5100, magpie web in a phone's browser: 吸底的
// 按钮布局有点问题). There a field is 44px tall in 16px type, so the label,
// the field and Install no longer fit one row: Install wrapped alone onto a
// second row under the field's left end, and the box stood over 110px tall.
// Install now stays beside the field it installs, at the row's right end;
// when the label doesn't fit beside them it goes above them. The field keeps
// room to type in. At 390 and 320, both engines, every language, with and
// without the folder button; a desktop window at 390 too, and at 980 it
// keeps its one row.
// The API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit, devices } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

const listings = Array.from({ length: 12 }, (_, i) => ({
  package: "@magpie-community/opencode-p" + i + "-auth", name: "Plan " + i, community: true, providers: ["p" + i],
  summary: { en: "Signs in to plan " + i + " and serves its models" }, npm: { version: "0.1." + i },
}));

function server(lang, web, picker) {
  const state = { bun: true, bunVersion: "1.3.0", plugins: [], picker, registry: { url: "https://registry.npmjs.org", from: "npmrc", path: "~/.npmrc" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/plugins") return json(state);
    if (url.pathname === "/api/plugins/listings") return json({ listings });
    if (url.pathname === "/api/plugins/market") return json({ listings, state });
    if (url.pathname === "/api/plugins/github") return json({ repos: [], topic: "magpie-plugin" });
    if (url.pathname === "/api/plugins/search") return json({ hits: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    if (!/^\/[\w./-]*$/.test(url.pathname) || url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const LANGS = (process.env.LANGS || "en,zh,zh-TW,ja,de").split(",");

const shot = async (page, name) => {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, name + ".png") });
};

// the box and its parts, against each other
function parts() {
  const box = document.querySelector("#view-plugins .pm-manual");
  const r = (e) => { if (!e) return null; const b = e.getBoundingClientRect(); return { l: b.left, r: b.right, t: b.top, b: b.bottom, h: b.height, w: b.width, cy: b.top + b.height / 2 }; };
  const go = r(box.querySelector("button[type=submit]"));
  return {
    box: r(box), label: r(box.querySelector(".pm-mlabel")), input: r(box.querySelector(".pm-minput")),
    go, browse: r(box.querySelector(".pm-browse")),
    side: document.documentElement.scrollWidth - innerWidth,
    // read in one look with where Install is: the list above the box may come
    // in between two looks, and move it (#11430)
    tap: !!document.elementFromPoint(go.l + go.w / 2, go.cy)?.closest(".pm-manual button[type=submit]"),
  };
}

const phone = (engine, width) => {
  const d = { ...devices["iPhone 13"] };
  if (engine === "chromium") delete d.defaultBrowserType;
  return { ...d, viewport: { width, height: 780 } };
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Discover's install box on a phone keeps Install beside its field", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    const cases = [];
    for (const width of [390, 320]) for (const picker of [false, true]) cases.push({ name: `phone ${width}${picker ? " with folder" : ""}`, ctx: phone(engine, width), web: true, picker });
    cases.push({ name: "window 390", ctx: { viewport: { width: 390, height: 780 } }, web: false, picker: true });
    cases.push({ name: "window 980", ctx: { viewport: { width: 980, height: 780 } }, web: false, picker: true, oneRow: true });
    for (const lang of LANGS) {
      for (const c of cases) {
        await t.test(`${lang} ${c.name}`, async () => {
          const ctx = await browser.newContext({ ...c.ctx, reducedMotion: "reduce" });
          try {
            const page = await ctx.newPage();
            page.setDefaultTimeout(8000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", server(lang, c.web, c.picker));
            await page.goto("http://magpie.test/?view=plugins");
            await page.locator("#view-plugins .pm-manual .pm-minput").waitFor();
            await page.waitForTimeout(150);
            const p = await page.evaluate(parts);
            const at = JSON.stringify(p);
            assert.ok(p.side <= 0, `nothing runs off the side: ${at}`);
            assert.equal(!!p.browse, c.picker, "the folder button is there when the system's picker is");
            // Install sits on the field's row, at the box's right end
            assert.ok(Math.abs(p.go.cy - p.input.cy) <= 2, `Install is on the field's row: ${at}`);
            assert.ok(p.go.l >= p.input.r, `Install is after the field: ${at}`);
            assert.ok(p.box.r - p.go.r <= 16, `Install is at the box's right end: ${at}`);
            if (p.browse) assert.ok(Math.abs(p.browse.cy - p.input.cy) <= 2 && p.browse.l >= p.input.r && p.browse.r <= p.go.l, `the folder button is between them: ${at}`);
            // the label is beside the field or above it, never under it
            const beside = Math.abs(p.label.cy - p.input.cy) <= 2 && p.label.r <= p.input.l;
            const above = p.label.b <= p.input.t;
            assert.ok(beside || above, `the label is beside or above the field: ${at}`);
            if (c.oneRow) assert.ok(beside, `the window keeps one row: ${at}`);
            // the field keeps room to type in, and nothing leaves the box
            assert.ok(p.input.w >= 110, `the field keeps room: ${at}`);
            for (const k of ["label", "input", "go", "browse"]) if (p[k]) assert.ok(p[k].l >= p.box.l - 0.5 && p[k].r <= p.box.r + 0.5, `${k} inside the box: ${at}`);
            // the box is no taller than its rows
            const rows = beside ? p.input.h : p.label.h + p.input.h;
            assert.ok(p.box.h <= rows + 40, `the box is no taller than its rows (${rows}): ${at}`);
            // a tap on Install's middle reaches Install
            assert.ok(p.tap, `Install takes a tap: ${at}`);
            await shot(page, `plugin-manual-phone-${engine}-${lang}-${c.name.replace(/ /g, "-")}`);
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }
  });
}
