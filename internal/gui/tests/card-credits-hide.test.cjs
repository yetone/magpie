// Run with Node's test runner and Playwright on the module path; see README.md.
// Yi_timeL on X wanted the 使用积分 line off the allowance cards. Settings ›
// Usage › Advanced › Allowance card details has Use credits after Resets
// (settings.CardHide "credits"). Taken off, a ChatGPT account's card has no
// Use credits line on the Usage page or in the tray panel, nor in the
// panel's options folded to one line; its windows, resets and Auto-use
// lines stay. The switch stays under the account's ⋯ in its provider's
// editor, turned as before, and drawing or hiding writes nothing. An Open
// Design account's Use wallet balance, whose switch is nowhere else, stays
// on its cards. A save of the pick redraws them. Unset, every card is as it
// was. In every language, at 1100 and 390px, in Chromium and WebKit. No
// backend, the API is faked here; ASSET_DIR selects older assets to see it
// fail.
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
  ], balance: "1.2K credits", resets: { count: 2, until: at(160) } },
  { provider: "opendesign", name: "Open Design", user: "od@example.com", plan: "Pro", wallet: "opendesign",
    windows: [{ name: "5 hours", used: 40, resetsAt: at(2) }] },
];
const codex = {
  id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "", routing: "smart",
  models: [{ id: "gpt-6", name: "GPT-6", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: { agent: "codex", agentName: "Codex", agentIcon: "codex-color", user: "yi@example.com", plan: "PRO",
    logins: [{ user: "yi@example.com", plan: "PRO", active: true, on: true }, { user: "er@example.com", plan: "PLUS", on: true }] },
};

// posts: every write but the settings' own; kept: the settings as saved
function serve(lang, over, posts = [], kept = {}) {
  let cur = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", trayUsages: ["codex", "opendesign"], trayUsageEvery: 3,
    version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3999", fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
    codexAutoReset: ["yi@example.com"], codexNoCredits: [], codexCreditsFirst: ["yi@example.com"], pluginSpendsWallet: [], ...over };
  return async (r) => {
    const req = r.request(), url = new URL(req.url());
    kept.settings = cur;
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: cur, fx: cur.fx });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") kept.settings = cur = { ...cur, ...req.postDataJSON() };
      return json(cur);
    }
    if (req.method() === "POST" && url.pathname.startsWith("/api/settings/")) posts.push([url.pathname, req.postDataJSON()]);
    if (url.pathname === "/api/settings/codex-credits") {
      const { user, on } = req.postDataJSON();
      kept.settings = cur = { ...cur, codexNoCredits: on ? [] : [user], codexCreditsFirst: [] };
      return json(cur);
    }
    if (url.pathname === "/api/gateway/trace") return url.searchParams.get("wait") ? new Promise(() => {}) : json({ mine: true, now: new Date().toISOString(), seq: 0, totals: {}, routes: [] });
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [codex], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/usage/quotas") return json(quotas());
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

// what the cards show: the credits line by account, and what must stay
const seen = (page, scope) => page.evaluate((scope) => {
  const all = (s) => [...document.querySelectorAll(scope + " " + s)].filter((e) => e.getClientRects().length);
  const text = [...document.querySelectorAll(scope)].map((e) => e.innerText).join("\n");
  return {
    lines: all(".quota-credits, .pq-credits").map((e) => e.dataset.user),
    cases: all(".ar-credits-first").length,
    resets: all(".resets-words").length,
    auto: all(".quota-autoreset, .pq-autoreset:not(.pq-opts-brief)").length,
    meters: all(scope === "#panelQuota" ? ".pq-card" : ".quota").length,
    says: text.includes(window.t("Use credits:")),
    wallet: text.includes(window.t("Use wallet balance:")),
    sideways: document.documentElement.scrollWidth > document.documentElement.clientWidth + 1,
  };
}, scope);

const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Use credits taken off the allowance cards leaves the account's ⋯ and the wallet's line", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) {
      for (const width of [1100, 390]) {
        for (const hide of [undefined, ["credits"], ["pace", "whole", "cost", "resets"], ["pace", "whole", "cost", "resets", "credits"]]) {
          const where = `${lang} ${width}px hiding ${JSON.stringify(hide)}`;
          const off = !!hide?.includes("credits"), bare = !!hide?.includes("resets");
          const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          await context.addInitScript(() => Object.defineProperty(Navigator.prototype, "platform", { get: () => "MacIntel" }));
          const errors = [], posts = [], kept = {};
          const open = async (url, viewport) => {
            const page = await context.newPage();
            if (viewport) await page.setViewportSize(viewport);
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", serve(lang, hide ? { cardHide: hide } : {}, posts, kept));
            await page.goto(url);
            return page;
          };

          // the Usage page
          const page = await open("http://magpie.test/?view=usage");
          await page.locator('.quota-credits[data-user="od@example.com"]').waitFor();
          if (!off) await page.locator(".quota-credits .ar-credits-first").waitFor();
          await page.waitForTimeout(300); // the drawing settles once the settings are in
          if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${(hide || ["all"]).join("+")}.png`) });
          const u = await seen(page, "#subscriptionUsage");
          assert.deepEqual(u.lines, off ? ["od@example.com"] : ["yi@example.com", "od@example.com"], `${where}: Usage's credits lines`);
          assert.equal(u.cases, off ? 0 : 1, `${where}: its case`);
          assert.equal(u.says, !off, `${where}: Usage says Use credits`);
          assert.equal(u.wallet, true, `${where}: the wallet's line stays`);
          assert.deepEqual([u.resets, u.auto], bare ? [0, 0] : [1, 1], `${where}: the resets as picked`);
          assert.equal(u.meters, 3, `${where}: every window stays`);
          assert.equal(u.sideways, false, `${where}: the page scrolls sideways`);

          // the tray panel, its options unfolded and folded to one line
          const panel = await open("http://magpie.test/?mode=panel", { width: Math.min(width, 440), height: 700 });
          await panel.locator('#ptabs [data-ptab="usage"]').click();
          await panel.locator('.pq-credits[data-user="od@example.com"]').waitFor();
          await panel.waitForTimeout(300);
          const p = await seen(panel, "#panelQuota");
          assert.deepEqual(p.lines, off ? ["od@example.com"] : ["yi@example.com", "od@example.com"], `${where}: the panel's credits lines`);
          assert.equal(p.says, !off, `${where}: the panel says Use credits`);
          assert.deepEqual([p.resets, p.auto, p.meters], bare ? [0, 0, 2] : [1, 1, 2], `${where}: the panel's cards and resets`);
          const first = panel.locator(".pq-card").first();
          assert.equal(await first.locator(".pq-opts-fold").count(), off && bare ? 0 : 1, `${where}: nothing to fold with no line left`);
          if (!(off && bare)) {
            await first.locator(".pq-opts-fold").click();
            const line = await first.locator(".pq-opts-brief").innerText();
            const [auto, credits] = await panel.evaluate(() => [window.t("Auto-use resets:"), window.t("Use credits:")]);
            assert.deepEqual([line.includes(auto), line.includes(credits)], [!bare, !off], `${where}: the folded options: ${line}`);
            assert.doesNotMatch(line, /·\s*$/u, `${where}: the folded options end on a separator`);
          }

          // the account's ⋯ in its provider's editor keeps the switch
          const ed = await open("http://magpie.test/?view=providers");
          await ed.locator(".row.provider", { hasText: "Codex" }).first().click();
          const acc = ed.locator(".editor .acc", { hasText: "yi@example.com" });
          await acc.hover();
          await acc.locator(".acc-more").click();
          const row = acc.locator('.acc-credits[data-user="yi@example.com"]');
          await row.locator(".ar-credits-first").waitFor();
          assert.deepEqual(posts, [], `${where}: nothing set by drawing`);
          assert.deepEqual(kept.settings.codexCreditsFirst, ["yi@example.com"], `${where}: spent as set`);
          if (off && !bare) {
            await row.locator(".use-credits").click();
            await acc.locator('.acc-credits .use-credits[aria-checked="false"]').waitFor();
            assert.deepEqual(posts, [["/api/settings/codex-credits", { user: "yi@example.com", on: false }]], `${where}: the ⋯'s switch still turns it`);
          }
          assert.deepEqual(errors, [], where);
          await context.close();
        }
      }
    }
  });

  test(engine + ": a save of the pick takes Use credits off the cards and puts it back", async (t) => {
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
    const line = page.locator('.quota-credits[data-user="yi@example.com"]');
    await line.waitFor();
    // a save as the Settings page makes one, with its settings read
    const save = (hide) => page.evaluate(async (hide) => { prefs = prefs || await api("settings"); await savePrefs({ ...prefsKeep(prefs), cardHide: hide }); }, hide);
    await save(["credits"]);
    await line.waitFor({ state: "detached" });
    await page.locator('.quota-credits[data-user="od@example.com"]').waitFor();
    assert.deepEqual([kept.settings.codexNoCredits, kept.settings.codexCreditsFirst], [[], ["yi@example.com"]], "hidden, its credits are spent as set");
    await save([]);
    await line.locator('.use-credits[aria-checked="true"]').waitFor();
    assert.deepEqual(posts, [], "no switch was written");
    assert.deepEqual(errors, []);
    await context.close();
  });
}
