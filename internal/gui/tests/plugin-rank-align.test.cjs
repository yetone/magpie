// Run with Node's test runner and Playwright on the module path; see README.md.
// The week's ranks (Most used, Most liked): a row whose plugin shares its
// name with another shows its package under the name, so rows run to
// different heights. The owner, 12-20: 「Icon与文字靠上对齐会不会比较舒服？
// 尤其是右边的文字折叠了这么多行，而且每一个行高都不一样」. A row's number,
// logo and button sit at the top with the name, and the package is one
// line, cut short, with the whole of it in its title. Every language, wide
// and narrow, both engines; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const WB = "@magpie-community/opencode-workbuddy-auth", WB2 = "@someone-else/opencode-workbuddy-auth-with-a-long-name";
const Z = "@magpie-community/opencode-zcode-auth";
const listings = () => [
  { package: WB, name: "WorkBuddy", providers: ["workbuddy"], community: true, summary: { en: "WorkBuddy." } },
  { package: WB2, name: "WorkBuddy", providers: ["workbuddy2"], summary: { en: "Another WorkBuddy." } },
  { package: Z, name: "ZCode", providers: ["zcode"], community: true, summary: { en: "ZCode." } },
];
const npm = { [WB]: { version: "0.2.78", weekly: 10 }, [WB2]: { version: "0.1.0", weekly: 5 }, [Z]: { version: "0.1.87", weekly: 20 } };
const counts = { [WB]: { users: 100000, likes: 192 }, [WB2]: { users: 40, likes: 3 }, [Z]: { users: 55000, likes: 29 } };
const state = { bun: true, bunVersion: "1.3.0", plugins: [] };

function server(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json(state);
    if (url.pathname === "/api/plugins/listings") return json({ listings: listings() });
    if (url.pathname === "/api/plugins/market") return json({ listings: listings(), state });
    if (url.pathname === "/api/plugins/counts") return json({ plugins: counts, liked: [] });
    if (url.pathname === "/api/plugins/npm") {
      const out = {};
      for (const n of (url.searchParams.get("names") || "").split(",")) if (npm[n]) out[n] = npm[n];
      return json({ npm: out });
    }
    if (url.pathname === "/api/plugins/github") return json({ repos: [], topic: "magpie-plugin" });
    if (url.pathname === "/api/plugins/search") return json({ hits: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.hostname !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a rank's number, logo and button sit at the top with its name", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1180, 420]) {
      await t.test(`${lang} ${width}`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang));
        await page.goto("http://magpie.test/?view=plugins");
        const view = page.locator("#view-plugins");
        await view.locator(".pm-recs .pm-rank .pm-rrow .pm-source").first().waitFor();
        const rows = await view.locator(".pm-recs .pm-rank .pm-rrow").evaluateAll((rs) => rs.map((r) => {
          const top = (s) => r.querySelector(s).getBoundingClientRect().top;
          const num = r.querySelector(".pm-rnum").getBoundingClientRect(), logo = r.querySelector(".pm-logo").getBoundingClientRect();
          const act = r.querySelector(".pm-act").getBoundingClientRect();
          const src = r.querySelector(".pm-source");
          const line = src && parseFloat(getComputedStyle(src).lineHeight);
          return {
            pkg: r.dataset.pkg,
            logoVsName: top(".pm-logo") - top(".pm-rwho b"),
            numMid: (num.top + num.bottom) / 2 - (logo.top + logo.bottom) / 2,
            actMid: (act.top + act.bottom) / 2 - (logo.top + logo.bottom) / 2,
            src: src && { h: src.getBoundingClientRect().height, line, title: src.title, text: src.textContent },
          };
        }));
        assert.ok(rows.length >= 4, JSON.stringify(rows));
        assert.ok(rows.some((r) => r.src), "a row shows its package");
        for (const r of rows) {
          assert.ok(Math.abs(r.logoVsName) <= 0.5, `${r.pkg}: logo ${r.logoVsName}px off its name's top`);
          assert.ok(Math.abs(r.numMid) <= 1, `${r.pkg}: number ${r.numMid}px off the logo's middle`);
          assert.ok(Math.abs(r.actMid) <= 1, `${r.pkg}: button ${r.actMid}px off the logo's middle`);
          if (r.src) {
            assert.ok(r.src.h <= r.src.line + 1, `${r.pkg}: package runs to ${r.src.h}px, more than one line`);
            assert.equal(r.src.title, r.src.text);
          }
        }
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
