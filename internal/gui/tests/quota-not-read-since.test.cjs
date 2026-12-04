// Run with Node's test runner and Playwright on the module path; see README.md.
// shrekcg (plugins#1923): agy-cli's background reads were held for an hour
// and a half, the card stood in for them with the last good reading, and
// once its 5 hours had reset since that reading it said "Gemini 5 hours
// 100% left" while the account was at 97% left (56% at the last read). A
// kept window that has reset since it was read comes with notReadSince
// (provider.QuotaWindow.NotReadSince): every place that shows a window
// says it hasn't been read since its reset, at what time, and never a
// share, whether used or what is left is shown. The account's row, the
// Usage page's card, the panel's card (its ring dialled "—", and no "Not
// used yet"), the compact panel's line and the All accounts strip, which
// counts it out as stale. Another window on the same card keeps its
// figure. In every language, in Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const KEY = "Reset {when}, not read since";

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
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine}: a kept window reset since its reading says it isn't read since (${lang})`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 440, height: 760 } })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang));
      await page.goto("http://magpie.test/?view=providers");
      await page.waitForFunction(() => typeof panelQuotaCard === "function");
      // the All accounts strip's and the compact panel's, loaded when asked for
      await page.evaluate(() => Promise.all([import("./quotaall.js"), import("./panelcompact.js")]));
      await page.waitForFunction(() => typeof mergeQuotas === "function" && typeof panelCard === "function");
      const now = Date.now();
      const reset = new Date(now - 30 * 60e3).toISOString();
      // shrekcg's card: the 5 hours read at 56% before its reset, the week at 30%
      const q = { provider: "plugin-agy-cli", name: "Antigravity CLI", user: "a@gmail.com", asOf: new Date(now - 90 * 60e3).toISOString(), readError: "agy's sign-in is due to be renewed.",
        windows: [
          { name: "5 hours", used: 0, notReadSince: reset, pool: "Gemini", span: 18000e9 },
          { name: "7 days", used: 30, pool: "Gemini", span: 604800e9, resetsAt: new Date(now + 72 * 3600e3).toISOString() },
        ] };
      for (const left of [false, true]) {
        const got = await page.evaluate(({ q, left, KEY }) => {
          quotaLeft = left;
          const want = t(KEY, { when: resetClock(new Date(q.windows[0].notReadSince)) });
          const card = panelQuotaCard(q);
          const one = { ...q, windows: [q.windows[0]] };
          const lone = panelQuotaCard(one);
          return {
            want,
            row: accountQuota({ [one.user]: one }, one.user).textContent,
            usage: quotaWindows(one).textContent,
            usageBoth: quotaWindows(q).textContent,
            ring: [...card.querySelectorAll(".pq-ring")].map((r) => ({ dial: r.querySelector(".pq-dial b").textContent, title: r.title })),
            lone: lone.textContent,
            loneRings: lone.querySelectorAll(".pq-ring").length,
            compact: (() => { window.panelCompact = true; try { return panelCard(one).textContent; } finally { window.panelCompact = false; } })(),
            asOf: asOfText(q),
            expired: t("A cached window has expired; current allowance is unknown"),
            merged: mergeQuotas(["b", "c"].map((u) => ({ ...q, user: u + "@gmail.com", asOf: undefined, windows: [{ name: "5 hours", used: 40, pool: "Gemini", span: 18000e9, resetsAt: new Date(Date.now() + 3600e3).toISOString() }, q.windows[1]] })).concat([q])),
          };
        }, { q, left, KEY });
        if (lang !== "en") assert.notEqual(got.want.replace(/[\d:]+/g, ""), KEY.replace("{when}", "").replace(/[\d:]+/g, ""), `${lang} has its own words`);
        assert.ok(!got.want.includes("{when}"), got.want);
        for (const where of ["row", "usage", "compact"]) {
          assert.ok(got[where].includes(got.want), `${where} (${left ? "left" : "used"}): ${got[where]}`);
          assert.ok(!/\d%/.test(got[where]), `${where} shows a share for the unread window: ${got[where]}`);
        }
        // the week, read, keeps its figure
        assert.ok(got.usageBoth.includes(got.want) && got.usageBoth.includes(left ? "70%" : "30%"), `usage page's week: ${got.usageBoth}`);
        // the panel's ring for it is dialled "—", the week's keeps its share
        assert.equal(got.ring.length, 2, JSON.stringify(got.ring));
        assert.equal(got.ring[0].dial, "—");
        assert.ok(got.ring[0].title.includes(got.want), got.ring[0].title);
        assert.equal(got.ring[1].dial, left ? "70%" : "30%");
        // a card with that window alone keeps its ring, and isn't "Not used yet"
        assert.equal(got.loneRings, 1, got.lone);
        assert.ok(!got.lone.includes(await page.evaluate(() => t("Not used yet"))), got.lone);
        assert.ok(got.asOf.includes(got.expired), got.asOf);
        // the All accounts strip counts it out, not as nothing used
        // (the other account's 40, never a mean with a 0 that wasn't read)
        const five = got.merged.windows.filter((w) => w.name === "5 hours");
        assert.ok(five.length === 1 && five[0].used === 40 && five[0].unknown === 1, JSON.stringify(got.merged));
      }
      assert.deepEqual(errors, []);
    });
  }
}
