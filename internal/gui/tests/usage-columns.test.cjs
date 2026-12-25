// Run with Node's test runner and Playwright on the module path; see README.md.
// How many of the Usage page's cards stand side by side (VIDDsys39 on X:
// in a small window two providers' cards often stood in one column). Two
// cards that fit side by side at 260px stand side by side, a tall one
// beside a short one too, where packing once put them in one column for
// the room it saved. Settings › Usage › Advanced › Allowance card columns
// (settings.CardColumns) sets the number, 1 to 4, kept in every width of
// the window: at the app's smallest, 560px, four columns still show each
// card's logo and name, its windows one under another, and nothing runs
// past a card. A window narrower than that has as many as can be read.
// Automatic is as it was with three cards or more. In Chromium and WebKit;
// no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openPart, reach } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const H = 3600e3;
const iso = (ms) => new Date(ms).toISOString();
const w = (name, used, h) => ({ name, used, resetsAt: iso(Date.now() + h * H) });
const ag = (name, family, used, h) => ({ ...w(name, used, h), family });

const claude = () => ({ provider: "claude", name: "Claude Code", icon: "claude-color", user: "me@example.com", plan: "Max 5x", lastServedAt: iso(Date.now()), windows: [w("5 hours", 23, 3), w("7 days", 41, 90), w("7 days · Opus", 12, 90)] });
const antigravity = () => ({ provider: "antigravity", name: "Antigravity", icon: "antigravity-color", user: "ag@example.com", plan: "Google AI Pro", windows: [
  ag("Gemini 3.1 Pro (High)", "Gemini", 100, 13), ag("Gemini 3 Flash", "Gemini", 20, 13), ag("Claude Sonnet 4.6", "Claude", 0, 5),
  ag("GPT-OSS 120B (Medium)", "GPT-OSS", 0, 5), ag("Gemini 2.5 Flash Image", "Image", 40, 5), ag("Tab completion", "Tab", 0, 5)] });
const deepseek = () => ({ provider: "deepseek", name: "DeepSeek", icon: "deepseek", windows: [], balance: "¥17.41", readAt: iso(Date.now()) });
const zen = () => ({ provider: "opencode-zen-free", name: "OpenCode Zen", icon: "opencode", plan: "OpenCode Zen Free", windows: [] });
// a tall card and a short one, as VIDDsys39's two
const pairs = { "Antigravity and a balance": () => [antigravity(), deepseek()], "Claude Code and a card with no windows": () => [claude(), zen()] };
// every shape a card's head and lines take: a plan, a named account, resets
// and credits, a balance, several accounts, an error with its button, a
// Remote magpie's group
const all = () => [
  claude(),
  { provider: "codex", name: "Codex", icon: "codex-color", user: "longer.name@example.com", alias: "Work account", plan: "Prolite", until: iso(Date.now() + 312 * H), lastServedAt: iso(Date.now()), windows: [w("5 hours", 8, 2), w("7 days", 81, 96)], resets: { count: 3, until: iso(Date.now() + 312 * H) } },
  antigravity(), deepseek(),
  { provider: "copilot", name: "GitHub Copilot", icon: "copilot-color", user: "octo", plan: "Pro+", windows: [{ ...w("Premium requests", 44, 300), count: "660 / 1500" }] },
  { provider: "kimi", name: "Kimi", icon: "kimi", plan: "Allegretto", windows: [w("Weekly", 10, 90), w("5 hours", 55, 2)] },
  { provider: "zai", name: "Z.ai Coding Plan", icon: "zai", user: "a@example.com", plan: "GLM Coding Max", windows: [w("5 hours", 5, 2), w("Weekly", 35, 70)] },
  { provider: "zai", name: "Z.ai Coding Plan", icon: "zai", user: "b@example.com", plan: "GLM Coding Lite", windows: [w("5 hours", 50, 2)] },
  { provider: "minimax", name: "MiniMax", icon: "minimax", plan: "Token Plan", windows: [], error: "HTTP 401: the key at api.minimax.io/v1/coding_plan/remains was turned away" },
  { provider: "kimi", name: "Kimi · Office", icon: "kimi", from: "Office", windows: [w("Weekly", 30, 90)] },
  { provider: "deepseek", name: "DeepSeek · Office", icon: "deepseek", from: "Office", windows: [], balance: "¥3.00" },
];

const row = {
  en: ["Allowance card columns", "Automatic"], zh: ["额度卡片列数", "自动"], "zh-TW": ["額度卡片欄數", "自動"],
  ja: ["利用枠カードの列数", "自動"], de: ["Spalten der Kontingentkarten", "Automatisch"], ko: ["사용 한도 카드 열 수", "자동"],
};

function serve(lang, quotas, over, posts, web) {
  let cur = {
    theme: "light", lang, tray: "panel", quotaLeft: true, currency: "cny", dock: false, dockWindow: false, proxy: "", redactWords: [],
    trayUsage: "", trayUsages: [], trayUsageEvery: 3, version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3999",
    proxyNow: "none", proxySource: "none", visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [],
    fx: { rate: 7.2, at: iso(Date.now()), stale: false }, ...over,
  };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (body) => route.fulfill({ json: body });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {}, Events = { On() {} }, Browser = {}, System = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: cur });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") { posts.push(req.postDataJSON()); cur = { ...cur, ...posts.at(-1) }; }
      return json(cur);
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const settle = (page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => requestAnimationFrame(r)))));

// the cards as they stand: how many columns, each card's box, what runs
// past its card unseen by no clip, how much of each name shows, and how
// many windows stand beside another
const look = (page) => page.evaluate(() => {
  const list = document.querySelector("#subscriptionUsage"), cards = [...list.children];
  const clipped = (e, card) => { for (let p = e.parentElement; p && p !== card.parentElement; p = p.parentElement) if (getComputedStyle(p).overflowX !== "visible") return true; return false; };
  const over = [];
  for (const card of cards) {
    const right = card.getBoundingClientRect().right, left = card.getBoundingClientRect().left;
    for (const e of card.querySelectorAll("*")) {
      const r = e.getBoundingClientRect();
      if (r.width && !e.closest("svg svg, svg *") && (r.right > right + 1 || r.left < left - 1) && !clipped(e, card)) over.push(`${card.dataset.key}: ${e.className || e.tagName} ${Math.round(r.right - right)}px`);
    }
  }
  return {
    cards: cards.map((c) => { const r = c.getBoundingClientRect(); return { key: c.dataset.key, x: Math.round(r.left), y: Math.round(r.top), w: Math.round(r.width) }; }),
    columns: new Set(cards.map((c) => Math.round(c.getBoundingClientRect().left))).size,
    over,
    names: [...list.querySelectorAll(":scope > .subscription-card > .subscription-head > b")].map((b) => [b.textContent, Math.round(b.getBoundingClientRect().width), b.scrollWidth]),
    beside: [...list.querySelectorAll(".quota-windows")].filter((q) => new Set([...q.children].map((c) => Math.round(c.getBoundingClientRect().left))).size > 1).length,
    sideways: document.documentElement.scrollWidth > innerWidth,
  };
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const start = async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const errors = [];
    const open = async (lang, width, quotas, over = {}, { view = "usage", posts = [], web = false } = {}) => {
      const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
      // the one column an earlier magpie packed two cards in, kept
      await context.addInitScript(() => { try { if (!localStorage.getItem("magpie.usageCardTall")) localStorage.setItem("magpie.usageCardTall", '{"#2":1}'); } catch {} });
      const page = await context.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, quotas, over, posts, web));
      await page.goto("http://magpie.test/?view=" + view);
      if (view === "usage") {
        await page.locator("#subscriptionUsage.packed > .subscription-card[data-key]").first().waitFor();
        await settle(page);
      }
      return { context, page };
    };
    return { open, errors };
  };

  test(`${engine}: two cards that fit side by side stand side by side`, async (t) => {
    const { open, errors } = await start(t);
    for (const [name, quotas] of Object.entries(pairs)) for (const lang of ["zh", "de"]) {
      const { context, page } = await open(lang, 560, quotas());
      for (const width of [560, 640, 700, 800, 900, 1100, 560]) {
        await page.setViewportSize({ width, height: 900 });
        await settle(page);
        const { cards, over, sideways } = await look(page);
        assert.equal(cards.length, 2);
        assert.ok(cards[0].y === cards[1].y && cards[1].x > cards[0].x, `${name} ${lang} ${width}px: ${JSON.stringify(cards)}`);
        assert.ok(cards[0].w >= 260, `${name} ${lang} ${width}px: ${cards[0].w}px wide`);
        assert.deepEqual(over, [], `${name} ${lang} ${width}px`);
        assert.equal(sideways, false, `${name} ${lang} ${width}px scrolls sideways`);
      }
      // two that don't fit: one column
      await page.setViewportSize({ width: 480, height: 900 });
      await settle(page);
      assert.equal((await look(page)).columns, 1, `${name} ${lang} 480px`);
      await context.close();
    }
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a number of columns set stays at every width, each card readable`, async (t) => {
    const { open, errors } = await start(t);
    for (const lang of ["zh", "de"]) for (const n of [1, 2, 3, 4]) {
      const { context, page } = await open(lang, 1400, all(), { cardColumns: n });
      for (const width of [1400, 980, 700, 560, 1400]) {
        const where = `${lang} ${width}px, ${n} columns`;
        await page.setViewportSize({ width, height: 900 });
        await settle(page);
        const { cards, columns, over, names, beside, sideways } = await look(page);
        assert.equal(columns, n, `${where}: ${JSON.stringify(cards)}`);
        assert.deepEqual(over, [], where);
        assert.equal(sideways, false, `${where}: scrolls sideways`);
        for (const [name, shown, whole] of names) assert.ok(shown >= Math.min(whole, 56), `${where}: ${shown}px of "${name}" shows`);
        // a narrow card's windows one under another, a wide one's in pairs
        // as before
        if (n > 1 && cards[0].w < 260) assert.equal(beside, 0, `${where}: windows side by side in ${cards[0].w}px`);
        else assert.ok(beside > 0, `${where}: windows stacked in ${cards[0].w}px`);
      }
      await context.close();
    }
    // a phone in magpie web: as many as can be read
    for (const [width, n, want] of [[390, 1, 1], [390, 2, 2], [390, 4, 2], [420, 3, 2]]) {
      const { context, page } = await open("zh", width, all(), { cardColumns: n }, { web: true });
      const { columns, over, sideways } = await look(page);
      assert.equal(columns, want, `${width}px, ${n} set`);
      assert.deepEqual(over, [], `${width}px, ${n} set`);
      assert.equal(sideways, false, `${width}px, ${n} set`);
      await context.close();
    }
    assert.deepEqual(errors, []);
  });

  test(`${engine}: Settings › Usage › Advanced › Allowance card columns`, async (t) => {
    const { open, errors } = await start(t);
    for (const [lang, [name, automatic]] of Object.entries(row)) for (const width of [1100, 390]) {
      const where = `${lang} ${width}px`, posts = [];
      const { context, page } = await open(lang, width, all(), {}, { view: "settings", posts });
      await openPart(page, "usage");
      const at = page.locator("#cardColumnsRow"), pick = page.locator("#cardColumnsPick button");
      await pick.waitFor({ state: "attached" });
      assert.equal(await page.locator("#usageMore").evaluate((d) => d.open), false, `${where}: Advanced is closed on Automatic`);
      assert.equal(await at.evaluate((r) => !!r.closest("#usageMore")), true, `${where}: the row is under Advanced`);
      await page.locator("#usageMore > summary").click();
      await at.waitFor();
      assert.equal((await at.locator(".name").textContent()).trim(), name, where);
      assert.equal(await at.locator(".sub, select").count(), 0, `${where}: no line under its name, no native select`);
      assert.equal((await pick.textContent()).trim(), automatic, where);
      await reach(page, pick);
      await pick.click();
      const items = page.locator(".proto-menu .pm-item");
      await items.first().waitFor();
      assert.deepEqual((await items.locator(".pm-name").allTextContents()).map((s) => s.trim()), [automatic, "1", "2", "3", "4"], where);
      await items.nth(3).click();
      await page.waitForFunction(() => document.querySelector("#cardColumnsPick button")?.textContent.trim() === "3");
      assert.equal(posts.at(-1).cardColumns, 3, where);
      assert.equal(await at.evaluate((r) => r.scrollWidth <= r.clientWidth + 1 && r.getBoundingClientRect().right <= innerWidth), true, `${where}: the row is cut`);
      // another setting saved keeps it
      const sent = posts.length;
      await page.locator("#currencySegs .opt").nth(0).evaluate((b) => b.click());
      for (let i = 0; i < 100 && posts.length === sent; i++) await page.waitForTimeout(50);
      assert.equal(posts.at(-1).currency, "usd", where);
      assert.equal(posts.at(-1).cardColumns, 3, `${where}: a save of another setting keeps it`);
      await context.close();
    }
    // opened again with a number set: Advanced is open
    const { page } = await open("en", 1100, all(), { cardColumns: 2 }, { view: "settings" });
    await openPart(page, "usage");
    await page.waitForFunction(() => document.querySelector("#usageMore")?.open);
    assert.equal((await page.locator("#cardColumnsPick button").textContent()).trim(), "2");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a save of the number redraws the cards, and Automatic is as before`, async (t) => {
    const { open, errors } = await start(t);
    const { page } = await open("en", 980, all());
    const before = await look(page);
    assert.equal(before.columns, 3);
    // the columns Automatic last chose, kept for the next start
    const chosen = () => page.evaluate(() => Object.fromEntries(Object.entries(usageTall).filter(([k]) => k[0] === "#")));
    const kept = await chosen();
    const save = async (n) => {
      await page.evaluate(async (n) => { prefs = prefs || await api("settings"); await savePrefs({ ...prefsKeep(prefs), cardColumns: n }); }, n);
      await page.waitForFunction((n) => new Set([...document.querySelector("#subscriptionUsage").children].map((c) => Math.round(c.getBoundingClientRect().left))).size === n, n || 3);
      await settle(page);
    };
    for (const n of [4, 1, 2, 0]) await save(n);
    assert.deepEqual((await look(page)).cards, before.cards);
    assert.deepEqual(await chosen(), kept, "a fixed number is kept as Automatic's choice");
    assert.deepEqual(errors, []);
  });
}
