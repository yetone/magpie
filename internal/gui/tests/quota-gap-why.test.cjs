// Run with Node's test runner and Playwright on the module path; see README.md.
// A quota curve's stretch with no readings is shaded, and pointing at it
// says why, from what magpie noted (shangyuan0818 on Discord: Codex 2 hours
// and Claude 8 hours of nothing, no word why). A read that failed gives
// its own words, a reading that stood in for new ones gives its time, and
// what nothing was noted for says magpie made no reading. A reset the
// vendor tells a few minutes later from one reading to the next is the
// same cycle: the run goes on as one line, not a dot and then nothing.
// Every language, both engines; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_QUOTA_ASSETS || path.resolve(__dirname, "../assets");
const H = 3600e3, M = 60e3;
const iso = (ms) => new Date(ms).toISOString();
async function hoverTip(page, tip, x, y) {
  await page.mouse.move(x, y);
  for (let i = 0; i < 40 && !(await tip.isVisible()); i++) await page.mouse.move(x + ((i + 1) % 2), y);
  await tip.waitFor();
}

function fixtures(now) {
  const quotas = [{ provider: "codex", name: "Codex", icon: "openai", plan: "Plus", user: "a@x.com", windows: [{ name: "5 hours", used: 0, resetsAt: iso(now + H) }] }];
  const pt = (at, left, reset) => ({ at: iso(at), left, resetsAt: iso(reset) });
  const points = [
    pt(now - 20 * H, 90, now - 16 * H),
    pt(now - 19 * H, 70, now - 16 * H),
    // nothing read from 19h to 9h ago
    pt(now - 9 * H, 100, now - 4 * H),
    // read two minutes past the reset told before, told three minutes later now
    pt(now - 4 * H + 2 * M, 100, now - 4 * H + 3 * M),
  ];
  const misses = [
    { from: iso(now - 18 * H), to: iso(now - 17 * H), why: "HTTP 429 Too Many Requests" },
    { from: iso(now - 4 * H + 10 * M), to: iso(now), held: iso(now - 4 * H + 2 * M) },
  ];
  return { quotas, history: [{ provider: "codex", user: "a@x.com", lines: [{ name: "5 hours", points }], misses }] };
}

function serve(lang, data) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd" };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (body) => route.fulfill({ json: body });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json(data.quotas);
    if (url.pathname === "/api/usage/quotas/history/holds") return json([]);
    if (url.pathname === "/api/usage/quotas/history") return json(data.history);
    if (url.pathname === "/api/usage") return json({ calls: 0, input: 0, output: 0, cost: 0, agents: [], accounts: [], models: [], series: [], days: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const words = {
  en: { head: "No readings, ", failed: "Couldn't be read: HTTP 429 Too Many Requests", none: "magpie made no reading: ", stood: "The reading from " },
  zh: { head: "没有读数，", failed: "读取失败：HTTP 429 Too Many Requests", none: "magpie 没有读取：", stood: "沿用 " },
  "zh-TW": { head: "沒有讀數，", failed: "讀取失敗：HTTP 429 Too Many Requests", none: "magpie 沒有讀取：", stood: "沿用 " },
  ja: { head: "読み取りなし（", failed: "読み取れませんでした：HTTP 429 Too Many Requests", none: "magpie は読み取っていません：", stood: "の読み取りをそのまま使い" },
  de: { head: "Keine Werte, ", failed: "Nicht lesbar: HTTP 429 Too Many Requests", none: "magpie hat nichts gelesen: ", stood: "Der Wert von " },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) {
    test(`${engine} ${lang}: a stretch with no readings is shaded and says why`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const context = await browser.newContext({ viewport: { width: 440, height: 760 }, reducedMotion: "reduce" });
      await context.addInitScript(() => localStorage.setItem("magpie.quotaRange", "1d"));
      const page = await context.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const now = Date.now();
      await page.route("**/*", serve(lang, fixtures(now)));
      await page.goto("http://magpie.test/?view=usage");
      const curve = page.locator('.subscription-card[data-key="codex"] .quota-curve').first();
      await curve.waitFor();
      await curve.locator("path.qc-line").first().waitFor();

      // the run past the jittered reset is one line with the reading before
      const d = await curve.locator("path.qc-line").first().getAttribute("d");
      assert.equal((d.match(/M/g) || []).length, 2, "two cycles, the second one line: " + d);
      assert.ok(!d.includes("h0.01"), "no reading drawn as a lone dot: " + d);

      // two stretches with no readings: 19h to 9h ago, and since the last
      const gaps = curve.locator("rect.qc-gap");
      assert.equal(await gaps.count(), 2);

      const plot = curve.locator(".qc-plot");
      const box = await plot.boundingBox();
      const x = (at) => box.x + ((at - (now - 24 * H)) / (24 * H)) * box.width;
      const tip = curve.locator(".qc-tip");
      await hoverTip(page, tip, x(now - 14 * H), box.y + box.height / 2);
      assert.ok((await tip.locator("b").textContent()).startsWith(w.head), "the tip names the stretch");
      let why = await tip.locator("p.qc-why").allTextContents();
      assert.equal(why.length, 2, "the failed read and the rest: " + why);
      assert.equal(why[0], w.failed);
      assert.ok(why[1].startsWith(w.none), why[1]);
      assert.equal(await tip.locator("div").count(), 0, "no reading is listed inside a stretch of none");

      await hoverTip(page, tip, x(now - 1 * H), box.y + box.height / 2);
      await page.waitForFunction(() => document.querySelector(".quota-curve .qc-tip p.qc-why")?.textContent && !document.querySelector(".quota-curve .qc-tip p.qc-why").textContent.includes("429"));
      why = await tip.locator("p.qc-why").allTextContents();
      assert.equal(why.length, 1, "the reading that stood covers it: " + why);
      assert.ok(why[0].includes(w.stood), why[0]);

      // a reading outside every stretch lists the readings as before
      await hoverTip(page, tip, x(now - 19.5 * H), box.y + box.height / 2);
      await tip.locator("div").first().waitFor();
      assert.equal(await tip.locator("p.qc-why").count(), 0);
      assert.deepEqual(errors, []);
    });
  }
}
