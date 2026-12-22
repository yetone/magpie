// Run with Node's test runner and Playwright on the module path; see README.md.
// Discover's Trending (the owner, 12-22: the week's cards show the same few
// plugins on every visit; a plugin few people use yet but that is catching
// on should be found too). Beside Most used and Most liked, Trending ranks
// by new users this week for the users a plugin had before, so a plugin of
// ten users, eight of them new, leads one of a thousand with ten new. What
// the day's pick and the other ranks show is left out, a plugin needs three
// new users, and a list of fewer than three isn't shown. The four cards
// lay out without an orphan at every width, the pick a band over the
// three ranks, and a name with room is never cut. Every language, both engines; the API
// is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const big = ["one", "two", "three", "four", "five"].map((n) => "@magpie-community/opencode-" + n + "-auth");
const small = ["rocket", "comet", "spark", "drizzle", "plateau"].map((n) => "opencode-" + n);
const [T1, T2, T3, T4, T5] = small;
const listings = () => [
  ...big.map((p, i) => ({ package: p, name: "Big " + (i + 1), providers: ["b" + i], community: true, summary: { en: "Big." } })),
  // not the community's, so the day's pick (drawn from the community's
  // most used) is never one of them
  ...small.map((p) => ({ package: p, name: p.slice(9)[0].toUpperCase() + p.slice(10) + " plugin", providers: [p], summary: { en: "Small." } })),
];
const npm = Object.fromEntries([...big, ...small].map((p) => [p, { version: "0.1.0", weekly: 10 }]));
const counts = (all = true) => ({
  // the five most used, ten new each: a fiftieth or less of their users
  [big[0]]: { users: 1000, new: 10, likes: 9 }, [big[1]]: { users: 800, new: 10, likes: 4 },
  [big[2]]: { users: 600, new: 10 }, [big[3]]: { users: 400, new: 10 }, [big[4]]: { users: 200, new: 10 },
  [T1]: { users: 10, new: 8 }, // 8 / (2 + 5)
  [T2]: { users: 30, new: 12 }, // 12 / (18 + 5)
  [T3]: all ? { users: 4, new: 3 } : { users: 4, new: 2 }, // 3 / (1 + 5)
  [T4]: { users: 6, new: 2 }, // too few new
  [T5]: { users: 100, new: 15 }, // fewer than a fifth new
});
const state = { bun: true, bunVersion: "1.3.0", plugins: [] };

function server(lang, all) {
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
    if (url.pathname === "/api/plugins/counts") return json({ plugins: counts(all), liked: [] });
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

const words = {
  en: { used: "Most used", liked: "Most liked", trend: "Trending", line: "+8 this week" },
  zh: { used: "用的人最多", liked: "最受好评", trend: "新趋势", line: "本周 +8 人" },
  "zh-TW": { used: "用的人最多", liked: "最受好評", trend: "新趨勢", line: "本週 +8 人" },
  ja: { used: "利用者数上位", liked: "高評価順", trend: "急上昇", line: "今週 +8 人" },
  de: { used: "Am meisten genutzt", liked: "Beliebt bei Nutzern", trend: "Im Kommen", line: "+8 diese Woche" },
  ko: { used: "많이 쓰는 순", liked: "좋아요순", trend: "뜨는 중", line: "이번 주 +8명" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Trending ranks what is catching on, apart from the week's other ranks", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const cases = [];
    for (const lang of Object.keys(words)) for (const width of [1800, 1440, 1000, 420]) cases.push([lang, width, true]);
    cases.push(["en", 1440, false], ["zh", 1800, false]);
    for (const [lang, width, all] of cases) {
      await t.test(`${lang} ${width}${all ? "" : " too few"}`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, all));
        await page.goto("http://magpie.test/?view=plugins");
        const view = page.locator("#view-plugins");
        await view.locator(".pm-recs .pm-hero[data-pkg]").waitFor();
        await view.locator(".pm-recs .pm-rrow").first().waitFor();
        const w = words[lang];
        const ranks = await view.locator(".pm-recs .pm-rank").evaluateAll((bs) => bs.map((b) => ({
          head: b.querySelector(".pm-rhead b").textContent.trim(),
          rows: [...b.querySelectorAll(".pm-rrow")].map((r) => r.dataset.pkg),
          lines: [...b.querySelectorAll(".pm-rwho > span")].map((s) => s.textContent),
        })));
        const day = await view.locator(".pm-recs .pm-hero").getAttribute("data-pkg");
        assert.ok(big.includes(day), day);
        assert.deepEqual(ranks[0].rows, big);
        assert.deepEqual(ranks[1].rows, [big[0], big[1]]);
        assert.deepEqual([ranks[0].head, ranks[1].head], [w.used, w.liked]);
        if (!all) {
          // two plugins catching on are not a list
          assert.equal(ranks.length, 2);
          assert.equal(await view.locator(".pm-recs .pm-rec.four").count(), 0);
        } else {
          assert.equal(ranks.length, 3);
          assert.equal(ranks[2].head, w.trend);
          assert.deepEqual(ranks[2].rows, [T1, T2, T3]);
          assert.ok(ranks[2].lines[0].endsWith(w.line), ranks[2].lines[0]);
          // no orphan: the pick over three, or over two with Trending
          // across under them, or one under another
          const boxes = await view.locator(".pm-recs .pm-rec > *").evaluateAll((cs) => cs.map((c) => {
            const r = c.getBoundingClientRect();
            return { top: Math.round(r.top), left: Math.round(r.left), width: Math.round(r.width) };
          }));
          const grid = await view.locator(".pm-recs .pm-rec").evaluate((g) => Math.round(g.getBoundingClientRect().width));
          const rows = new Set(boxes.map((b) => b.top)).size;
          const full = (b) => Math.abs(b.width - grid) <= 1;
          if (width > 1180) assert.ok(rows === 2 && full(boxes[0]) && boxes.slice(1).every((b) => b.top === boxes[1].top));
          else if (width > 760) assert.ok(rows === 3 && full(boxes[0]) && full(boxes[3]) && boxes[1].top === boxes[2].top);
          else assert.ok(boxes.every(full));
          // a name with room shows whole wherever the ranks sit in a row
          if (width > 760) {
            const cut = await view.locator(".pm-recs .pm-rank .pm-rwho > b").evaluateAll((bs) => bs.filter((b) => b.scrollWidth > b.clientWidth + 1).map((b) => b.textContent));
            assert.deepEqual(cut, []);
          }
        }
        const spill = await view.locator(".pm-recs .pm-rrow").evaluateAll((rs) => rs.filter((r) => {
          const box = r.closest(".pm-rank").getBoundingClientRect(), b = r.getBoundingClientRect();
          return b.left < box.left - 0.5 || b.right > box.right + 0.5;
        }).length);
        assert.equal(spill, 0);
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
