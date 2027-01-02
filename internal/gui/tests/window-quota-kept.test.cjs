// 煮酒 on Discord: the window closed to the tray and opened again a while
// later stood on skeletons on Usage until every vendor had answered. Under
// Lightweight mode its page is made anew, and only the tray panel kept the
// allowances last read (#3160). The window draws them at once too, each
// card's refresh turning until the read lands, once a state says which cards
// are hidden. A browser's tab (`magpie web`) keeps none: the cards name
// accounts. Real page, isolated responses: no vendor, account or installed
// app is used. MAGPIE_QUOTA_ASSETS points at older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const assets = process.env.MAGPIE_QUOTA_ASSETS || path.resolve(__dirname, "../assets");
const iso = n => new Date(n).toISOString();
function fixtures(used) {
  const now = Date.now(), readAt = iso(now - 60000), resetsAt = iso(now + 2 * 3600000);
  return [
    { provider: "codex", name: "Codex", icon: "openai", user: "b@example.com", plan: "Pro", readAt, windows: [{ name: "5 hours", used, resetsAt }] },
    { provider: "relay", name: "Relay", balance: "$2.00", readAt, windows: [] },
    { provider: "hid", name: "Hidden", balance: "$3.00", readAt, windows: [] },
  ];
}
function serve(lang, data, web = false) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", usageCardsHidden: ["hid|balance"] };
  return async route => {
    const url = new URL(route.request().url()), json = body => route.fulfill({ json: body });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state" && url.searchParams.get("last")) { await data.last; return json({ agents: [], profiles: [], settings, last: true }); }
    if (url.pathname === "/api/state") { data.states++; await data.state; return json({ agents: [], profiles: [], settings }); }
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") { data.gets++; await data.quotasHeld; return json(data.quotas); }
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 0, cost: 0, days: [], agents: [], models: [], keys: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); }
    catch { await route.fulfill({ status: 404, body: "" }); }
  };
}
const sub = "#subscriptionUsage .subscription-card";
const card = `${sub}[data-provider="codex"]`;
const gate = () => { let open; const held = new Promise(r => { open = r; }); return [held, open]; };
async function opened(t, engine, lang, width, web) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
  page.setDefaultTimeout(10000);
  page.setDefaultNavigationTimeout(60000);
  const [last, giveLast] = gate(), [state, giveState] = gate(), [quotasHeld, giveQuotas] = gate();
  const data = { quotas: fixtures(75), gets: 0, states: 0, last, state, quotasHeld }, errors = [];
  page.on("pageerror", e => errors.push(e.message));
  await page.addInitScript(kept => {
    try {
      if (sessionStorage.getItem("seeded")) return;
      sessionStorage.setItem("seeded", "1");
      if (kept) localStorage.setItem("magpie.panelQuotas", JSON.stringify(kept));
    } catch {}
  }, web ? null : fixtures(50));
  await page.route("**/*", serve(lang, data, web));
  await page.goto("http://magpie.test/?view=usage");
  return { page, data, errors, giveLast, giveState, giveQuotas };
}
const stored = page => page.evaluate(() => JSON.parse(localStorage.getItem("magpie.panelQuotas")));
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 480]) {
      test(`${engine} ${lang} ${width}px: the window draws the allowances last read at once, and puts the read in their place`, async (t) => {
        const { page, data, errors, giveLast, giveState, giveQuotas } = await opened(t, engine, lang, width, false);

        // no state yet: which cards are hidden isn't known, so none is drawn
        await page.locator(`${sub}.skeleton-card`).first().waitFor();
        assert.equal(await page.locator(`${sub}[data-provider]`).count(), 0, "no card before a state says which are hidden");

        // the last state, the fresh one and the read held: the kept cards, turning
        giveLast();
        await page.locator(card, { hasText: "50%" }).waitFor();
        assert.equal(await page.locator(`${sub}.skeleton-card`).count(), 0, "no skeleton over the kept cards");
        assert.ok(await page.locator(`${card} .quota-refresh.reading`).count() > 0, "the kept card's refresh turns");
        assert.equal(await page.locator(`${sub}[data-provider="hid"]`).count(), 0, "a hidden card stays hidden");
        assert.ok(data.gets > 0, "the allowances are asked for");

        // the state comes, the vendors still answering: the kept cards stay
        giveState();
        await page.waitForFunction(() => load.done);
        await page.locator(card, { hasText: "50%" }).waitFor();
        assert.ok(await page.locator(`${card} .quota-refresh.reading`).count() > 0, "the card's refresh turns on until the read");

        // the read: drawn, and it stops turning
        giveQuotas();
        await page.locator(card, { hasText: "75%" }).waitFor();
        await page.locator("#subscriptionUsage .quota-refresh.reading").first().waitFor({ state: "detached" });
        assert.equal((await stored(page))[0].windows[0].used, 75, "the read is kept for the next open");
        assert.deepEqual(errors, []);
      });
    }
  }
  test(`${engine}: a browser's tab keeps no allowances`, async (t) => {
    const { page, errors, giveLast, giveState, giveQuotas } = await opened(t, engine, "en", 1100, true);
    giveLast(); giveState(); giveQuotas();
    await page.locator(card, { hasText: "75%" }).waitFor();
    assert.equal(await stored(page), null, "no account's name in a browser's storage");
    assert.deepEqual(errors, []);
  });
}
