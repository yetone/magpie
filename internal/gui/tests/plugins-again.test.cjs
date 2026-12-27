// Run with Node's test runner and Playwright on the module path; see README.md.
// Going back to a page reads what it shows again, and most of it is the
// same: the plugin market's listings and GitHub's plugins (~0.7 MB) and the
// allowances' history (~1 MB). Each ask says the tag it has and an answer
// that is the same comes with no body; one that changed is read and drawn.
// The market is sorted with one collator, not one made for every pair of
// names, and the cards a redraw left behind go, also while the translation
// of their words is waiting for the user's yes (abouts.js kept them, and
// each card its whole section). No backend: the API is faked.
// MAGPIE_ASSETS picks another assets folder (the old code, to see it red).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const plugin = (i, name) => ({ package: `opencode-p${i}`, name: name || `Plugin ${i}`, icon: "generic", providers: [`p${i}`], summary: { en: `Models of plugin ${i}.` }, npm: { version: "1.0.0", weekly: 10 } });
const day = new Date().toISOString().slice(0, 10);

function serve(lang, back) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    // as writeJSONSame answers
    const same = (data) => {
      const body = JSON.stringify(data);
      const tag = String(body.length) + ":" + [...body].reduce((h, c) => (h * 31 + c.charCodeAt(0)) >>> 0, 7);
      const whole = req.headers()["x-magpie-had"] !== tag;
      back.asks.push([url.pathname, whole]);
      return route.fulfill(whole
        ? { status: 200, headers: { "X-Magpie-Tag": tag, "Content-Type": "application/json" }, body }
        : { status: 200, headers: { "X-Magpie-Tag": tag, "X-Magpie-Same": "1" }, body: "" });
    };
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.5.0", plugins: [] });
    if (url.pathname === "/api/plugins/listings") return same({ listings: back.listings });
    if (url.pathname === "/api/plugins/github") {
      if (url.search) back.stale = false; // asked to wait for newer
      return same(back.stale ? { repos: [], stale: true } : { repos: [] });
    }
    if (url.pathname === "/api/plugins/search") return json({ hits: [] });
    if (url.pathname === "/api/usage/quotas/history") return same({ accounts: [{ provider: "codex", user: "a", days: [{ day, used: back.used }] }] });
    if (url.pathname === "/api/library/market/translate") {
      const { items } = req.postDataJSON();
      return json({ texts: items.map(() => ""), unanswered: true, ask: { model: "openai/gpt-5-mini", name: "GPT-5 mini", provider: "OpenAI" } });
    }
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

async function open(t, engine, lang, back, args) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium", args }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width: 1100, height: 800 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(10000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, back));
  // the collators made, and the comparisons that make one of their own
  await page.addInitScript(() => {
    window.pairs = 0;
    const cmp = String.prototype.localeCompare;
    String.prototype.localeCompare = function (...a) { if (a.length > 1) window.pairs++; return cmp.apply(this, a); };
    Intl.Collator = new Proxy(Intl.Collator, { construct(c, a) { window.pairs++; return Reflect.construct(c, a); } });
  });
  await page.goto("http://magpie.test/?view=plugins");
  await page.waitForSelector("#view-plugins .pm-card");
  return { page, errors };
}
const market = "/api/plugins/listings", github = "/api/plugins/github";
const until = async (page, f, what) => {
  for (let i = 0; i < 200; i++) { if (await f()) return; await page.waitForTimeout(50); }
  assert.fail("waited for " + what);
};
const asked = (page, back) => until(page, () => [market, github].every((p) => back.asks.some(([q]) => q === p)), "the market to be asked for");
// to another page and back, once the market has been asked for again
async function again(page, back) {
  back.asks.length = 0;
  await page.click('button[data-view="agents"]');
  await page.click('button[data-view="plugins"]');
  await asked(page, back);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: a page gone back to is sent only what changed`, async (t) => {
      const back = { listings: Array.from({ length: 30 }, (_, i) => plugin(i)), used: 1, asks: [], stale: true };
      const { page, errors } = await open(t, engine, lang, back);
      await asked(page, back);
      // as they stand, then waiting for newer, whose tag is the one asked
      // with from then on
      await until(page, () => back.asks.filter(([p]) => p === github).length > 1, "GitHub's plugins to be waited for");
      await page.evaluate(() => { window.pairs = 0; });
      for (let i = 0; i < 2; i++) {
        await again(page, back);
        assert.deepEqual(back.asks.filter(([, whole]) => whole), [], "an unchanged answer is sent again");
      }
      assert.equal(await page.evaluate(() => window.pairs), 0, "a collator is made for a pair of names");
      // one is kept for each way of comparing
      assert.deepEqual(await page.evaluate(() => [{}, { numeric: true }, {}].map((o) => Math.sign(byWords("a10", "a9", o)))), [-1, 1, -1]);
      // one that changed is sent, and drawn
      back.listings = [plugin(0, "A renamed plugin"), ...back.listings.slice(1)];
      await again(page, back);
      assert.equal(back.asks.some(([p, whole]) => p === market && whole), true);
      await page.waitForFunction(() => document.querySelector("#view-plugins").textContent.includes("A renamed plugin"));

      // the allowances' history: the very object while it is the same
      const hist = () => page.evaluate(async () => {
        const h = await api("usage/quotas/history?days=45");
        const was = window.hist;
        window.hist = h;
        return [h === was, h.accounts[0].days[0].used];
      });
      assert.deepEqual(await hist(), [false, 1]);
      assert.deepEqual(await hist(), [true, 1]);
      const turns = () => page.evaluate(() => loadQuotaHist().then(() => quotaHistV));
      assert.equal(await turns(), await turns(), "the curves are drawn again for the history they show");
      back.used = 2;
      assert.deepEqual(await hist(), [false, 2]);
      assert.equal(await page.evaluate(() => loadQuotaHist().then(() => quotaHist[0].days[0].used)), 2, "the curves keep the history read before");
      assert.deepEqual(errors, []);
    });
  }
}

// Chromium only: it alone can be told to collect
if (!process.env.BROWSER || process.env.BROWSER === "chromium") test("chromium: the cards a redraw left behind go while their translation waits", async (t) => {
  const back = { listings: Array.from({ length: 30 }, (_, i) => plugin(i)), used: 1, asks: [] };
  const { page, errors } = await open(t, "chromium", "zh", back, ["--js-flags=--expose-gc"]);
  await page.waitForSelector("#view-plugins .tr-ask:not([hidden])");
  await page.evaluate(() => {
    window.old = [];
    window.note = () => { for (const s of document.querySelectorAll("#view-plugins .pm-sec")) if (!old.some((r) => r.deref() === s)) old.push(new WeakRef(s)); };
  });
  for (let i = 0; i < 6; i++) { await page.evaluate(() => note()); await again(page, back); }
  await page.evaluate(() => note());
  const gone = () => page.evaluate(async () => {
    for (let i = 0; i < 3; i++) { await new Promise((r) => setTimeout(r)); gc(); }
    return [old.length, old.filter((r) => { const s = r.deref(); return s && !s.isConnected; }).length];
  });
  let left;
  await until(page, async () => { left = await gone(); return left[1] <= 1; }, "the old cards to go").catch(() => assert.fail(`${left[1]} of ${left[0]} sections are kept`));
  assert.ok(left[0] > 3, "the page wasn't drawn again");
  assert.deepEqual(errors, []);
});
