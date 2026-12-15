// Run with Node's test runner and Playwright on the module path; see README.md.
// DD on Discord: a Claude five hours not started (nothing used, no reset
// yet) and a window whose reset wasn't read said the same nothing, and
// one reset since its reading said a third thing only in places. Every
// place that shows a window with a cycle (period) and no reset now says
// which: "Not started" with nothing used, "Reset time not known" with
// some, and a window reset since its reading keeps "Reset {when}, not read
// since". A window with no cycle (a credit grant) says neither. The
// panel's rings, the Usage page's card, the compact panel's line and the
// Usage table's cell, in every language, in Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

function server(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    test(`${engine}: a window not started, one whose reset isn't known and one not read since say which (${lang})`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 420, height: 760 } })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang));
      await page.goto("http://magpie.test/?view=providers");
      await page.waitForFunction(() => typeof panelQuotaCard === "function");
      await page.evaluate(() => Promise.all([import("./panelcompact.js"), import("./quotatable.js")]));
      await page.waitForFunction(() => typeof panelCard === "function" && typeof quotaTable === "function");
      const now = Date.now();
      const win = {
        notStarted: { name: "5 hours", used: 0, period: 18000 },
        unknown: { name: "7 days", used: 40, period: 604800 },
        unread: { name: "5 hours", used: 0, period: 18000, notReadSince: new Date(now - 30 * 60e3).toISOString() },
        noCycle: { name: "Credits", used: 20 },
      };
      const got = await page.evaluate(({ win }) => {
        const card = (w) => ({ provider: "claude", name: "Claude", user: "dd@example.com", windows: [w] });
        const out = { words: { notStarted: t("Not started"), unknown: t("Reset time not known") } };
        for (const [k, w] of Object.entries(win)) {
          const c = card(w);
          const ring = panelQuotaCard(c).querySelector(".pq-ring");
          out[k] = {
            ring: ring ? ring.title : "",
            usage: quotaWindows(c).textContent,
            table: [...quotaTable([c]).querySelectorAll(".qt-win")].map((e) => e.textContent + " " + e.title).join(" "),
            compact: (() => { window.panelCompact = true; try { const n = panelCard(c); return n.textContent + " " + [...n.querySelectorAll("[title]")].map((e) => e.title).join(" "); } finally { window.panelCompact = false; } })(),
          };
        }
        out.unreadWant = t("Reset {when}, not read since", { when: resetClock(new Date(win.unread.notReadSince)) });
        return out;
      }, { win });
      const { notStarted: ns, unknown: uk } = got.words;
      if (lang !== "en") {
        assert.notEqual(ns, "Not started", `${lang} has its own words`);
        assert.notEqual(uk, "Reset time not known", `${lang} has its own words`);
      }
      assert.notEqual(ns, uk);
      for (const where of ["ring", "usage", "compact", "table"]) {
        assert.ok(got.notStarted[where].includes(ns) && !got.notStarted[where].includes(uk), `not started, ${where}: ${got.notStarted[where]}`);
        assert.ok(got.unknown[where].includes(uk) && !got.unknown[where].includes(ns), `reset not known, ${where}: ${got.unknown[where]}`);
        assert.ok(got.unread[where].includes(got.unreadWant) && !got.unread[where].includes(ns) && !got.unread[where].includes(uk), `not read since, ${where}: ${got.unread[where]}`);
        assert.ok(!got.noCycle[where].includes(ns) && !got.noCycle[where].includes(uk), `no cycle, ${where}: ${got.noCycle[where]}`);
      }
      assert.deepEqual(errors, []);
    });
  }
}
