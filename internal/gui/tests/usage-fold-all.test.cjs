// Run with Node's test runner and Playwright on the module path; see README.md.
// lyj1115 on X (Usage > Overview): one button over the allowances folds every
// card, or opens every one when all are folded, as Routing's sessions have.
// It turns the folds the cards have themselves: All N accounts', an account's
// own in a card of several, or a lone card's in its head. So a card opened by
// hand afterwards opens alone, and all of it is kept across a reload. It is
// there with two cards that fold, and not over the table. Folded, the cards'
// tops line up in 2 columns or 3. Chromium and WebKit, at 1280 and 420px, in
// every language; no backend, the API is faked here. MAGPIE_ASSETS selects
// older assets to see it fail; BROWSER, LANGS and WIDTHS narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const H = 3600e3;
const iso = (ms) => new Date(ms).toISOString();
const w = (name, used, h) => ({ name, used, resetsAt: iso(Date.now() + h * H) });

// two lone cards, one with nothing to fold between the others, Z.ai's two
// accounts of one plan (All 2 accounts) and MiniMax's two of different plans
// (no such line)
const quotas = () => [
  { provider: "claude", name: "Claude Code", icon: "claude-color", user: "me@example.com", plan: "Max 5x", lastServedAt: iso(Date.now()), readAt: iso(Date.now()),
    windows: [w("5 hours", 23, 3), w("7 days", 41, 90)] },
  { provider: "codex", name: "Codex", icon: "codex-color", user: "me@example.com", plan: "Pro", lastServedAt: iso(Date.now()), readAt: iso(Date.now()),
    windows: [w("7 days", 81, 96)], resets: { count: 3, until: iso(Date.now() + 312 * H) } },
  { provider: "opencode-zen-free", name: "OpenCode Zen", icon: "opencode", plan: "OpenCode Zen Free", windows: [] },
  { provider: "zai", name: "Z.ai", icon: "zai", user: "a@example.com", plan: "Pro", lastServedAt: iso(Date.now()), windows: [w("5 hours", 20, 2), w("7 days", 40, 90)] },
  { provider: "zai", name: "Z.ai", icon: "zai", user: "b@example.com", plan: "Pro", windows: [w("5 hours", 50, 2), w("7 days", 60, 90)] },
  { provider: "minimax", name: "MiniMax", icon: "minimax", user: "c@example.com", plan: "Plus", lastServedAt: iso(Date.now()), windows: [w("5 hours", 30, 2)] },
  { provider: "minimax", name: "MiniMax", icon: "minimax", user: "d@example.com", plan: "Max", windows: [w("5 hours", 70, 2)] },
];

function serve(lang, cards) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: true };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (body) => route.fulfill({ json: body });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json(cards());
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const list = (v) => v ? v.split(",") : null;
for (const engine of list(process.env.BROWSER) || ["chromium", "webkit"]) {
  for (const lang of list(process.env.LANGS) || ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of (list(process.env.WIDTHS) || ["1280", "420"]).map(Number)) {
      test(`${engine} ${lang} ${width}px: one button folds or opens every Usage card`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        const shot = async (what) => {
          if (!process.env.ARTIFACT_DIR) return;
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-usage-fold-all-${what}.png`) }).catch(() => {});
        };
        t.after(async () => { await shot("end"); await browser.close(); });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        let cards = quotas;
        await page.route("**/*", serve(lang, () => cards()));
        const settle = () => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => requestAnimationFrame(r)))));
        // strip: Z.ai's All 2 accounts, drawn by a file of its own (quotaall.js)
        const open = async (strip = true) => {
          await page.goto("http://magpie.test/?view=usage");
          await page.locator("#subscriptionUsage.packed > .subscription-card[data-key]").first().waitFor();
          if (strip) await page.locator("#subscriptionUsage .quota-all-fold").waitFor();
          await settle();
        };
        await open();
        const all = page.locator("#usageFoldAll");
        const tr = (k) => page.evaluate((k) => window.t ? window.t(k) : t(k), k);
        // what each card shows open: a lone card's fold, the All N line's,
        // and each account's own
        const folds = () => page.$$eval("#subscriptionUsage > .subscription-card", (cs) => Object.fromEntries(cs.map((c) => [c.dataset.key,
          [...c.querySelectorAll(":scope > .subscription-head > .quota-acct-fold, .quota-all-fold")].map((b) => b.getAttribute("aria-expanded")).join()
            || [...c.querySelectorAll(".subscription-account")].map((a) => String(!a.classList.contains("brief"))).join()])));
        const says = async (key) => {
          assert.equal(await all.getAttribute("aria-label"), await tr(key));
          assert.equal(await all.getAttribute("title"), await tr(key));
        };
        const press = async () => {
          const top = await page.locator("#quotaHead").evaluate((e) => e.getBoundingClientRect().top);
          await all.click();
          await settle();
          assert.equal(await page.locator("#quotaHead").evaluate((e) => e.getBoundingClientRect().top), top, "the page stays where it was");
        };
        // each starts on a row, the one with nothing to fold a row itself; in
        // a phone's one column each is as tall as what it holds
        const lined = async (what) => {
          const box = await page.$$eval("#subscriptionUsage > .subscription-card", (cs) => cs.map((c) => { const r = c.getBoundingClientRect(), end = Math.max(...[...c.children].filter((e) => e.offsetParent).map((e) => e.getBoundingClientRect().bottom)); return { key: c.dataset.key, y: r.top, x: r.left, h: r.height, under: r.bottom - end }; }));
          const row = box.find((c) => c.key === "claude").h + 7, first = Math.min(...box.map((c) => c.y));
          if (width <= 560) for (const c of box) assert.ok(c.under <= 16, `${what}: ${c.key} ends where what it holds does: ${JSON.stringify(box)}`);
          else for (const c of box) {
            const n = (c.y - first) / row;
            assert.ok(Math.abs(n - Math.round(n)) * row <= 2, `${what}: ${c.key} starts on a row of ${row}px: ${JSON.stringify(box)}`);
          }
          return new Set(box.map((c) => Math.round(c.x))).size;
        };

        const asDrawn = await folds();
        assert.deepEqual(asDrawn, { claude: "true", codex: "true", zai: "true", minimax: "true,false", "opencode-zen-free": "" });
        await says("Collapse all");
        // in the head, reachable, nothing pushed out of the window
        const hit = await all.evaluate((b) => { const r = b.getBoundingClientRect(); return { on: document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2)?.closest("#usageFoldAll") === b, over: document.scrollingElement.scrollWidth - innerWidth, w: r.width, h: r.height, sign: b.firstElementChild.getBoundingClientRect().width }; });
        assert.ok(hit.on && hit.over <= 0 && hit.w === 24 && hit.h === (width > 560 ? 24 : 44) && hit.sign === 13, JSON.stringify(hit));
        await shot("open");

        // one press folds every card, the button now opens them
        const shut = { claude: "false", codex: "false", zai: "false", minimax: "false,false", "opencode-zen-free": "" };
        await press();
        assert.deepEqual(await folds(), shut);
        await says("Expand all");
        const cols = await lined("folded");
        assert.equal(cols > 1, width > 560, "side by side where there is room");
        await shot("folded");

        // kept across a reload
        await open();
        assert.deepEqual(await folds(), shut, "folded after a reload");
        await says("Expand all");

        // one opened by hand opens alone, and is kept so
        await page.locator('#subscriptionUsage > [data-key="codex"] > .subscription-head > .quota-acct-fold').click();
        await settle();
        assert.deepEqual(await folds(), { ...shut, codex: "true" });
        await says("Collapse all");
        await open();
        assert.deepEqual(await folds(), { ...shut, codex: "true" }, "after a reload");

        // with one open the press folds it; the next opens every card as
        // the page first drew them, from the keyboard too
        await press();
        assert.deepEqual(await folds(), shut);
        await all.press("Enter");
        await settle();
        assert.ok(await all.evaluate((b) => b === document.activeElement), "the focus stays on the button");
        assert.deepEqual(await folds(), asDrawn);
        await says("Collapse all");

        // the table has no cards to fold; one card that folds needs no button
        await page.locator("#quotaView button").last().click();
        await page.locator("#subscriptionUsage .subscription-card").first().waitFor({ state: "detached" });
        await settle();
        assert.equal(await all.isVisible(), false, "not over the table");
        await page.locator("#quotaView button").first().click();
        await page.locator("#subscriptionUsage.packed > .subscription-card[data-key]").first().waitFor();
        await all.waitFor();
        cards = () => quotas().filter((q) => q.provider === "claude" || q.provider === "opencode-zen-free");
        await open(false);
        assert.equal(await all.isVisible(), false, "one card that folds: its own fold alone");
        assert.deepEqual(errors, []);
      });
    }
  }
}
