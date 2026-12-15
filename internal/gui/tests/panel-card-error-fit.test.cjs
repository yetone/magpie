// Run with Node's test runner and Playwright on the module path; see README.md.
// Guanran928 on X (tray window, Windows): WorkBuddy's accounts whose
// allowance can't be read each showed their reason in a card of its own,
// pushed in from the card's left edge and with the account's name gone.
// A card is two columns, the account's lines and its rings; a card with
// no rings put its reason beside the name, in the rings' column, which
// took the card's width and left the name none. The reason now goes under
// the name, the card's width, as every other card's lines do. Checked
// for a plugin's reason (WorkBuddy's own words, long) and magpie's own
// short one, beside cards with rings, in every language, Chromium and
// WebKit, at the tray's widths. The API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
// the reporter's words, as WorkBuddy's plugin says them
const WHY = "WorkBuddy refused this account's sign-in (401); it refused the refresh token too (12153:refresh token failed:ids token: invalid_grant: refresh token revoked by the server because the account signed in elsewhere)";
const QUOTAS = [
  { provider: "workbuddy", name: "WorkBuddy", icon: "generic", user: "ok@wb.test", windows: [{ name: "Credits", used: 0 }, { name: "Extra credits", used: 32 }, { name: "Total credits", used: 28 }] },
  { provider: "workbuddy", name: "WorkBuddy", icon: "generic", user: "first@wb.test", pluginError: true, error: WHY, windows: [] },
  { provider: "workbuddy", name: "WorkBuddy", icon: "generic", user: "second@wb.test", pluginError: true, error: WHY, windows: [] },
  // no window to ring, its share said in words: the same one column
  { provider: "kimi", name: "Kimi Code", icon: "generic", user: "k@kimi.test", windows: [{ name: "Requests", used: 12, unlimited: true }] },
  { provider: "deepseek", name: "DeepSeek", icon: "deepseek", user: "main", error: "Get \"https://api.deepseek.com/user/balance\": dial tcp: lookup api.deepseek.com: no such host", windows: [] },
];

function serve(lang) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd" };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (body) => route.fulfill({ json: body });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: false })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json(QUOTAS);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 0, input: 0, output: 0, cost: 0, agents: [], accounts: [], models: [], series: [], days: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a card whose allowance can't be read keeps its name, its reason under it", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      for (const width of [486, 360]) {
        await t.test(`${lang} ${width}px`, async () => {
          const page = await browser.newPage({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang));
          await page.goto("http://magpie.test/?mode=panel");
          await page.locator('#ptabs [data-ptab="usage"]').click();
          await page.locator(".pq-card").first().waitFor();
          // WorkBuddy's other accounts, behind "Show 2 more accounts"
          const more = page.locator(".pq-more:visible");
          if (await more.count()) await more.first().click();
          await page.locator('.pq-card.err[data-card="workbuddy|second@wb.test"] .pq-say').waitFor();
          const cards = await page.evaluate(() => [...document.querySelectorAll(".pq-card")].filter((c) => c.offsetParent).map((c) => {
            const r = c.getBoundingClientRect(), cs = getComputedStyle(c);
            const left = r.left + parseFloat(cs.paddingLeft), right = r.right - parseFloat(cs.paddingRight);
            const box = (e) => { const b = e?.getBoundingClientRect(); return b && { left: +b.left.toFixed(1), right: +b.right.toFixed(1), top: +b.top.toFixed(1), bottom: +b.bottom.toFixed(1), width: +b.width.toFixed(1) }; };
            return { id: c.dataset.card, err: c.classList.contains("err"), left: +left.toFixed(1), right: +right.toFixed(1), who: box(c.querySelector(":scope > .pq-who")), user: box(c.querySelector(":scope > .pq-who .pq-user")), lines: [...c.querySelectorAll(":scope > .pq-sub")].map(box) };
          }));
          const errs = cards.filter((c) => c.err);
          assert.equal(errs.length, 3, "three cards can't be read: " + JSON.stringify(cards.map((c) => c.id)));
          for (const c of cards) {
            // the name is there, from the card's left edge
            assert.ok(c.user && c.user.width > 20, `${c.id}: the account's name shows (${JSON.stringify(c.user)})`);
            assert.ok(Math.abs(c.who.left - c.left) <= 1, `${c.id}: the name starts at the card's edge (${c.who.left} against ${c.left})`);
            // each line under it, from the same edge and inside the card
            for (const l of c.lines) {
              assert.ok(Math.abs(l.left - c.left) <= 1, `${c.id}: a line starts at the card's edge (${l.left} against ${c.left})`);
              assert.ok(l.right <= c.right + 1, `${c.id}: a line ends inside the card (${l.right} against ${c.right})`);
              assert.ok(l.top >= c.who.bottom - 1, `${c.id}: a line is under the name (${l.top} against ${c.who.bottom})`);
            }
          }
          const wide = await page.evaluate(() => [document.documentElement.scrollWidth, document.documentElement.clientWidth]);
          assert.ok(wide[0] <= wide[1], "no sideways scroll: " + wide);
          assert.deepEqual(errors, []);
          await page.close();
        });
      }
    }
  });
}
