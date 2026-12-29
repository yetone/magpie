// Refresh every at Off on the Usage page's Overview (VIDDsys39 on X, who
// has several accounts): the vendors are asked only from a refresh button.
// It stopped the timed refresh alone, and opening the page, coming back to
// the window or opening the tray panel's Allowances still read every
// account. Now each of those shows what was read last (?kept=1), Refresh
// and a card's own refresh read, and a period picked again brings the
// reads back. With the picker never touched, opening reads as it did.
//
// Usage: node --test usage-refresh-off.test.cjs (needs playwright)
// MAGPIE_ASSETS tests another copy of the assets.

const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

const cards = (acct) => [{ provider: "codex", name: "Codex", user: "a@example.com", plan: "plus",
  windows: [{ name: "5 hours", used: acct.kept, resetsAt: "2030-01-01T00:00:00Z" }],
  readAt: new Date(Date.now() - 60e3).toISOString() }]; // a card read has its own refresh

function serve(lang, acct) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", } });
    if (url.pathname === "/api/usage/quotas") {
      // ?kept=1 shows what was read last; any other read may go to the vendors
      const kept = url.searchParams.get("kept") === "1";
      acct.reads.push(kept ? "kept" : url.searchParams.get("asked") === "1" ? "asked" : "read");
      if (!kept) acct.kept = acct.vendor;
      return json(cards(acct));
    }
    if (url.pathname === "/api/usage/quotas/refresh") { acct.reads.push("card"); acct.kept = acct.vendor; return json(cards(acct)); }
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 1, input: 100, output: 10, cost: 0.01, series: [], agents: [], models: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// every: what the Refresh every picker was left at, null when never touched
async function open(browser, t, surface, lang, every) {
  const acct = { reads: [], kept: 10, vendor: 40 };
  const errors = [];
  const context = await browser.newContext({ viewport: surface === "panel" ? { width: 360, height: 640 } : { width: 1000, height: 760 }, reducedMotion: "reduce" });
  t.after(() => context.close());
  const page = await context.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => errors.push(e.message));
  await page.clock.install();
  if (every !== null) await page.addInitScript((v) => { if (localStorage.getItem("magpie.usageEvery") === null) localStorage.setItem("magpie.usageEvery", v); }, every);
  await page.route("**/*", serve(lang, acct));
  await page.goto(surface === "panel" ? "http://magpie.test/?mode=panel" : "http://magpie.test/");
  const card = surface === "panel" ? ".pq-card" : ".subscription-card";
  // what the page shows once the reads on their way are in
  const shows = (n) => page.waitForFunction(([s, n]) => !quotasLoading && document.querySelector(s)?.textContent.includes(n + "%"), [card, n]);
  const settle = () => page.waitForFunction(() => !quotasLoading);
  // the reads since the last look that may go to the vendors, and every read
  let at = 0;
  const reads = () => { const r = acct.reads.slice(at); at = acct.reads.length; return { out: r.filter((k) => k !== "kept"), all: r }; };
  // the window put behind another and brought back
  const back = () => page.evaluate(() => { window.dispatchEvent(new Event("focus")); document.dispatchEvent(new Event("visibilitychange")); });
  return { page, acct, errors, shows, settle, reads, back };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const start = async (t, ...a) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    return open(browser, t, ...a);
  };
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: with Refresh every at Off the Usage page reads only when its refresh is pressed`, async (t) => {
      const { page, acct, errors, shows, settle, reads, back } = await start(t, "window", lang, "0");
      const nav = (v) => page.locator(`#nav button[data-view="${v}"]`).click();
      const tab = (i) => page.locator(":is(#usageTab .opt, .nav-s):visible").nth(i).click();
      const later = async (ms) => { await page.clock.fastForward(ms); await settle(); };
      // what was read last is shown, and nothing went out for it
      const still = async (when, n) => {
        await settle();
        await shows(n);
        const r = reads();
        assert.deepEqual(r.out, [], `${when}: read with no refresh pressed (${r.all})`);
        return r.all;
      };
      await page.locator('#nav button[data-view="usage"]').waitFor();
      await settle();
      assert.deepEqual(reads().out, [], "the Agents page read");

      await nav("usage");
      assert((await still("the page opened", 10)).length > 0, "the page asks for what is kept");
      await later(31e3);
      await back();
      await still("the window back", 10);
      await tab(1);
      await tab(0);
      await still("the Overview picked", 10);
      await nav("agents");
      await later(31e3);
      await nav("usage");
      await still("the page opened again", 10);
      for (let i = 0; i < 4; i++) await later(61e3);
      await still("left open for minutes", 10);

      // the page's refresh reads every account, a card's its own
      await page.locator("#usageReload").click();
      await shows(40);
      assert.deepEqual(reads().out, ["asked"], "Refresh reads once");
      await later(5e3); // and what the page asks once more after it doesn't
      await still("after Refresh", 40);
      acct.vendor = 55;
      const card = page.locator(".subscription-card", { hasText: "a@example.com" }).first();
      await card.hover();
      await card.locator(".quota-refresh").click();
      await shows(55);
      assert.deepEqual(reads().out, ["card"], "the card's refresh reads it");

      // a period picked again: the page opened reads as before
      acct.vendor = 70;
      await page.locator("#usageEvery").click();
      await page.locator(".proto-menu .pm-item").nth(4).click();
      assert.equal(await page.evaluate(() => localStorage.getItem("magpie.usageEvery")), "60");
      await nav("agents");
      await later(31e3);
      reads();
      await nav("usage");
      await shows(70);
      assert(reads().out.includes("asked"), "with a period set, the page opened reads");
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: with Refresh every at Off the tray panel's Allowances read only when refreshed`, async (t) => {
      const { page, acct, errors, shows, settle, reads, back } = await start(t, "panel", lang, "0");
      const tab = (v) => page.locator(`#ptabs [data-ptab="${v}"]`).click();
      await shows(10);
      await tab("usage");
      await settle();
      await page.clock.fastForward(31e3);
      await settle();
      await back();
      await settle();
      await page.evaluate(() => panelQuotaFocus("codex|a@example.com"));
      await shows(10);
      let r = reads();
      assert.deepEqual(r.out, [], `read with no refresh pressed (${r.all})`);
      assert(r.all.length > 0, "the panel asks for what is kept");
      await page.locator("#sync").click();
      await shows(40);
      assert.deepEqual(reads().out, ["asked"], "the panel's refresh reads once");
      assert.deepEqual(errors, []);
    });
  }

  for (const every of [null, "5"]) {
    test(`${engine}: Refresh every ${every === null ? "never touched" : "at 5 s"}: opening the page reads`, async (t) => {
      const { page, errors, shows, settle, reads } = await start(t, "window", "en", every);
      await page.locator('#nav button[data-view="usage"]').waitFor();
      await settle();
      reads();
      await page.locator('#nav button[data-view="usage"]').click();
      await shows(40);
      const r = reads();
      assert(r.out.includes("asked"), `opening the page reads (${r.all})`);
      assert(!r.all.includes("kept"), `and nothing asks for what is kept alone (${r.all})`);
      assert.deepEqual(errors, []);
    });
  }
}
