// Run with Node's test runner and Playwright on the module path; see README.md.
// Yi_timeL on X: 「能否加一个不显示重置卡的选项」 — the row a Codex card
// shows, "↺ 2 resets · until …" with Use a reset. Settings › Usage ›
// Advanced › Allowance card details has Resets beside the reset line's
// parts (settings.CardHide "resets"); taken off, every allowance leaves its
// resets out: a Codex account's with its Use a reset, a GLM plan's counted
// by window, and a used-up Claude account's line pointing to claude.ai's,
// on the Usage page and in the tray panel, and Providers' account meters
// too. The windows and the account's Auto-use resets switch stay, and a
// save of the pick redraws the cards. Unset, every card is as it was. In
// every language, at 1100 and 390px, in Chromium and WebKit. No backend,
// the API is faked here; ASSET_DIR selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.ASSET_DIR || path.resolve(__dirname, "../assets"));
const at = (h) => new Date(Date.now() + h * 3600e3).toISOString();
const quotas = () => [
  { provider: "codex", name: "Codex", icon: "codex-color", plan: "pro", user: "yi@example.com", windows: [
    { name: "5 hours", used: 30, startsAt: at(-2.5), resetsAt: at(2.5) },
    { name: "7 days", used: 20, startsAt: at(-84), resetsAt: at(84) },
  ], resets: { count: 2, until: at(160) } },
  { provider: "zhipu", name: "GLM Coding", icon: "zhipu-color", plan: "Team", user: "team@example.com",
    windows: [{ name: "5 hours", used: 30, resetsAt: at(3) }],
    resets: { count: 3, byWindow: true, team: true, fiveHour: 2, weekly: 1, until: at(48) } },
  { provider: "claude", name: "Claude", icon: "claude-color", plan: "Max", user: "c@example.com",
    windows: [{ name: "5 hours", used: 100, resetsAt: at(1) }] },
];

function serve(lang, over) {
  let cur = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", trayUsages: ["codex", "zhipu", "claude"], trayUsageEvery: 3,
    version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3999", fx: { rate: 7.2, at: new Date().toISOString(), stale: false }, ...over };
  return async (r) => {
    const req = r.request(), url = new URL(req.url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: cur, fx: cur.fx });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") cur = { ...cur, ...req.postDataJSON() };
      return json(cur);
    }
    if (url.pathname === "/api/gateway/trace") return url.searchParams.get("wait") ? new Promise(() => {}) : json({ mine: true, now: new Date().toISOString(), seq: 0, totals: {}, routes: [] });
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/usage/quotas") return json(quotas());
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

// what the page shows of resets, and of what must stay
const seen = (page, scope) => page.evaluate((scope) => {
  const all = (s) => [...document.querySelectorAll(scope + " " + s)].filter((e) => e.getClientRects().length);
  return {
    words: all(".resets-words").map((e) => e.textContent),
    uses: all(".quota-resets:not(.claude-resets) button, .pq-resets:not(.claude-resets) button").length,
    claude: all(".claude-resets").length,
    meters: all(scope === ".ppage" ? ".pq-card" : ".quota").length,
    auto: all(".quota-autoreset, .pq-autoreset").length,
    sideways: document.documentElement.scrollWidth > document.documentElement.clientWidth + 1,
  };
}, scope);

const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Resets taken off the allowance cards leave every card's resets out, and only those", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) {
      for (const width of [1100, 390]) {
        for (const hide of [undefined, ["resets"], ["pace", "whole", "cost"], ["pace", "whole", "cost", "resets"]]) {
          const where = `${lang} ${width}px hiding ${JSON.stringify(hide)}`;
          const off = !!hide?.includes("resets");
          const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          await context.addInitScript(() => Object.defineProperty(Navigator.prototype, "platform", { get: () => "MacIntel" }));
          const errors = [];
          const open = async (url, viewport) => {
            const page = await context.newPage();
            if (viewport) await page.setViewportSize(viewport);
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", serve(lang, hide ? { cardHide: hide } : {}));
            await page.goto(url);
            return page;
          };

          // the Usage page
          const page = await open("http://magpie.test/?view=usage");
          await page.locator("#subscriptionUsage .quota").nth(3).waitFor();
          await page.waitForTimeout(300); // the drawing settles once the settings are in
          const u = await seen(page, "#subscriptionUsage");
          assert.equal(u.words.length, off ? 0 : 2, `${where}: Usage's resets rows: ${u.words}`);
          assert.equal(u.uses, off ? 0 : 1, `${where}: Codex's Use a reset`);
          assert.equal(u.claude, off ? 0 : 1, `${where}: Claude's line pointing to claude.ai's resets`);
          if (!off) for (const s of u.words) assert.match(s, /↺ \S/u, `${where}: ${s}`);
          assert.equal(u.meters, 4, `${where}: every window stays`);
          assert.equal(u.auto, 1, `${where}: Codex's Auto-use resets switch stays`);
          assert.equal(u.sideways, false, `${where}: the page scrolls sideways`);

          // Providers' account meters (accountQuota), as an editor draws them
          const aq = await page.evaluate(() => {
            const q = { provider: "codex", windows: [{ name: "5 hours", used: 30 }], resets: { count: 2, until: new Date(Date.now() + 864e5).toISOString() } };
            const line = accountQuota({ "yi@example.com": q }, "yi@example.com", () => 0, null, "codex");
            return { resets: line.querySelectorAll(".aq-resets").length, meters: line.querySelectorAll(".aq-w:not(.aq-resets)").length };
          });
          assert.equal(aq.resets, off ? 0 : 1, `${where}: Providers' account meters' resets`);
          assert.ok(aq.meters >= 1, `${where}: Providers' account meters keep the window`);

          // the tray panel
          const panel = await open("http://magpie.test/?mode=panel", { width: Math.min(width, 440), height: 700 });
          await panel.locator('#ptabs [data-ptab="usage"]').click();
          // the used-up Claude card is folded under "1 at 0" until opened
          await panel.locator(".pq-zero").click();
          await panel.locator(".pq-card").nth(2).waitFor();
          await panel.waitForTimeout(300);
          const p = await seen(panel, "");
          assert.equal(p.words.length, off ? 0 : 2, `${where}: the panel's resets rows: ${p.words}`);
          assert.equal(p.claude, off ? 0 : 1, `${where}: the panel's Claude line`);
          assert.equal(await panel.locator(".pq-card").count(), 3, `${where}: the panel keeps every card`);
          assert.deepEqual(errors, [], where);
          await context.close();
        }
      }
    }
  });

  test(engine + ": a save of the pick takes the resets off the cards and puts them back", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const context = await browser.newContext({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" });
    const page = await context.newPage();
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", serve("en", {}));
    await page.goto("http://magpie.test/?view=usage");
    await page.locator(".quota-resets .resets-words").nth(1).waitFor();
    // a save as the Settings page makes one, with its settings read
    await page.evaluate(async () => { prefs = prefs || await api("settings"); await savePrefs({ ...prefsKeep(prefs), cardHide: ["resets"] }); });
    await page.waitForFunction(() => !document.querySelector(".resets-words, .claude-resets") && document.querySelectorAll("#subscriptionUsage .quota").length === 4);
    await page.evaluate(async () => { prefs = prefs || await api("settings"); await savePrefs({ ...prefsKeep(prefs), cardHide: [] }); });
    await page.locator(".quota-resets .resets-words").nth(1).waitFor();
    await page.locator(".claude-resets").first().waitFor();
    assert.deepEqual(errors, []);
    await context.close();
  });
}
