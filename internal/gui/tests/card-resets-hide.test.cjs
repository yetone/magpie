// Run with Node's test runner and Playwright on the module path; see README.md.
// Yi_timeL on X: 「能否加一个不显示重置卡的选项」 — the row a Codex card
// shows, "↺ 2 resets · until …" with Use a reset. Settings › Usage ›
// Advanced › Allowance card details has Resets beside the reset line's
// parts (settings.CardHide "resets"); taken off, every allowance leaves its
// resets out: a Codex account's with its Use a reset, a GLM plan's counted
// by window, and a used-up Claude account's line pointing to claude.ai's,
// on the Usage page and in the tray panel, and Providers' account meters
// too. With it off the account's Auto-use resets lines stayed on the card,
// its Last reset used with them (Yi_timeL on X again): they go too, from the
// Usage page's card, the switch beside an account in brief, the tray
// panel's card and its options folded to one line, and no words or tooltip
// of a card say Auto-use or a reset used. The windows and the Use credits
// line, which isn't about resets, stay; so does what the account is set to
// (its switches are in its provider's editor,
// codex-auto-reset-settings.test.cjs). A save of the pick redraws the
// cards. Unset, every card is as it was. In every language, at 1100 and
// 390px, in Chromium and WebKit. No backend, the API is faked here;
// ASSET_DIR selects older assets to see it fail.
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
  ], resets: { count: 2, until: at(160) }, resetsUsed: [{ at: at(-30), why: "week" }, { at: at(-300), why: "expiring" }] },
  // in brief on the Usage page, under the one above
  { provider: "codex", name: "Codex", icon: "codex-color", plan: "plus", user: "er@example.com", windows: [
    { name: "5 hours", used: 10, resetsAt: at(2.5) },
    { name: "7 days", used: 5, resetsAt: at(84) },
  ], resets: { count: 1, until: at(200) }, resetsUsed: [{ at: at(-50), why: "expiring" }] },
  { provider: "zhipu", name: "GLM Coding", icon: "zhipu-color", plan: "Team", user: "team@example.com",
    windows: [{ name: "5 hours", used: 30, resetsAt: at(3) }],
    resets: { count: 3, byWindow: true, team: true, fiveHour: 2, weekly: 1, until: at(48) } },
  { provider: "claude", name: "Claude", icon: "claude-color", plan: "Max", user: "c@example.com",
    windows: [{ name: "5 hours", used: 100, resetsAt: at(1) }] },
];

const autoOn = { codexAutoReset: ["yi@example.com"], codexAutoResetOnly: { "yi@example.com": "week" } };

// posts: every write but the settings' own; kept: the settings as saved
function serve(lang, over, posts = [], kept = {}) {
  let cur = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", trayUsages: ["codex", "zhipu", "claude"], trayUsageEvery: 3,
    version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3999", fx: { rate: 7.2, at: new Date().toISOString(), stale: false }, ...autoOn, ...over };
  return async (r) => {
    const req = r.request(), url = new URL(req.url());
    kept.settings = cur;
    if (req.method() === "POST" && /settings\/|reset/.test(url.pathname)) posts.push(url.pathname);
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: cur, fx: cur.fx });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") kept.settings = cur = { ...cur, ...req.postDataJSON() };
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
    auto: all(".quota-autoreset, .pq-autoreset:not(.pq-opts-brief)").length,
    brief: all(".acct-auto").length,
    used: all(".ar-used").length,
    credits: all(".quota-credits, .pq-credits").length,
    // of the words and tooltips on show, those about a reset used by itself;
    // the Use credits line's own may name what goes before the credits
    said: (() => {
      const about = ["Auto-use resets:", "Auto-use", "Last reset used: {when} · {why}", "auto-used before it expires", "not auto-used", "auto-used when the week runs out"]
        .map((k) => window.t(k).split("{when}")[0].trim());
      return all("*").filter((e) => !e.closest(".quota-credits, .pq-credits, button.use-credits"))
        .flatMap((e) => [e.title, ...[...e.childNodes].filter((n) => n.nodeType === 3).map((n) => n.data)])
        .filter((s) => s && about.some((a) => s.includes(a)));
    })(),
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
          const errors = [], posts = [];
          const open = async (url, viewport) => {
            const page = await context.newPage();
            if (viewport) await page.setViewportSize(viewport);
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", serve(lang, hide ? { cardHide: hide } : {}, posts));
            await page.goto(url);
            return page;
          };

          // the Usage page
          const page = await open("http://magpie.test/?view=usage");
          await page.locator("#subscriptionUsage .quota").nth(5).waitFor();
          await page.waitForTimeout(300); // the drawing settles once the settings are in
          const u = await seen(page, "#subscriptionUsage");
          assert.equal(u.words.length, off ? 0 : 2, `${where}: Usage's resets rows: ${u.words}`);
          assert.equal(u.uses, off ? 0 : 1, `${where}: Codex's Use a reset`);
          assert.equal(u.claude, off ? 0 : 1, `${where}: Claude's line pointing to claude.ai's resets`);
          if (!off) for (const s of u.words) assert.match(s, /↺ \S/u, `${where}: ${s}`);
          assert.equal(u.meters, 6, `${where}: every window stays`);
          assert.equal(u.auto, off ? 0 : 1, `${where}: Codex's Auto-use resets lines`);
          assert.equal(u.used, off ? 0 : 1, `${where}: Last reset used`);
          assert.equal(u.brief, off ? 0 : 1, `${where}: the switch beside the account in brief`);
          assert.equal(u.credits, 1, `${where}: Use credits stays`);
          if (off) assert.deepEqual(u.said, [], `${where}: Usage says it nowhere`); else assert.ok(u.said.length > 3, `${where}: Usage says it: ${u.said}`);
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
          // and Codex's second account behind "Show 1 more account"
          await panel.locator('.pq-group[data-provider="codex"] > .pq-more').click();
          await panel.locator(".pq-card").nth(3).waitFor();
          await panel.waitForTimeout(300);
          const p = await seen(panel, "#panelQuota");
          assert.equal(p.words.length, off ? 0 : 3, `${where}: the panel's resets rows: ${p.words}`);
          assert.equal(p.claude, off ? 0 : 1, `${where}: the panel's Claude line`);
          assert.equal(await panel.locator(".pq-card").count(), 4, `${where}: the panel keeps every card`);
          assert.equal(p.auto, off ? 0 : 2, `${where}: the panel's Auto-use resets lines`);
          assert.equal(p.used, off ? 0 : 2, `${where}: the panel's Last reset used`);
          assert.equal(p.credits, 2, `${where}: the panel's Use credits stays`);
          if (off) assert.deepEqual(p.said, [], `${where}: the panel says it nowhere`); else assert.ok(p.said.length > 3, `${where}: the panel says it: ${p.said}`);
          // its options folded to one line: how the credits are set, and the
          // resets with it only when they're shown
          const first = panel.locator(".pq-card").first();
          await first.locator(".pq-opts-fold").click();
          const line = await first.locator(".pq-opts-brief").innerText();
          const [auto, credits] = await panel.evaluate(() => [window.t("Auto-use resets:"), window.t("Use credits:")]);
          assert.equal(line.includes(auto), !off, `${where}: the folded options: ${line}`);
          assert.ok(line.includes(credits), `${where}: the folded options: ${line}`);
          await first.locator(".pq-opts-fold").click();
          await first.locator(".pq-credits").waitFor();
          assert.equal(await first.locator(".pq-autoreset").count(), off ? 0 : 1, `${where}: the options unfolded`);
          assert.deepEqual(posts, [], `${where}: nothing set by drawing the cards`);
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
    const errors = [], posts = [], kept = {};
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", serve("en", {}, posts, kept));
    await page.goto("http://magpie.test/?view=usage");
    await page.locator(".quota-resets .resets-words").nth(1).waitFor();
    // a save as the Settings page makes one, with its settings read
    await page.evaluate(async () => { prefs = prefs || await api("settings"); await savePrefs({ ...prefsKeep(prefs), cardHide: ["resets"] }); });
    await page.waitForFunction(() => !document.querySelector(".resets-words, .claude-resets, .quota-autoreset, .acct-auto") && document.querySelectorAll("#subscriptionUsage .quota").length === 6);
    const set = () => ({ codexAutoReset: kept.settings.codexAutoReset, codexAutoResetOnly: kept.settings.codexAutoResetOnly });
    assert.deepEqual(set(), autoOn, "hidden, the account still uses its resets by itself as set");
    await page.evaluate(async () => { prefs = prefs || await api("settings"); await savePrefs({ ...prefsKeep(prefs), cardHide: [] }); });
    await page.locator(".quota-resets .resets-words").nth(1).waitFor();
    await page.locator(".claude-resets").first().waitFor();
    await page.locator(".quota-autoreset .auto-reset[data-case=week][aria-checked=true]").waitFor();
    await page.locator(".quota-autoreset .auto-reset[data-case=expiring][aria-checked=false]").waitFor();
    assert.deepEqual(set(), autoOn, "shown again, as it was set");
    assert.deepEqual(posts, [], "no switch was written");
    assert.deepEqual(errors, []);
    await context.close();
  });
}
