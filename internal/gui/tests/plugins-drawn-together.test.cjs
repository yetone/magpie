// Run with Node's test runner and Playwright on the module path; see README.md.
// Opening Plugins asks five things and brings a few modules in, and each one
// that came built the page's cards over again: nine times in the first
// 170 ms. What comes by itself is drawn a moment later with all that came
// meanwhile, a draw the user makes before that has it already, and the first
// cards still come as soon as the listings do. The page's clock is held, so
// a slow machine draws no more and no fewer. No backend: the API is faked.
// MAGPIE_ASSETS picks another assets folder (the old code, to see it red).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const N = 4; // with the tagged one, a shelf shows them all
const listings = Array.from({ length: N }, (_, i) => ({
  package: `opencode-p${i}`, name: `Plugin ${i}`, icon: "generic", providers: [`p${i}`], summary: { en: `Models of plugin ${i}` },
}));
const answers = {
  "/api/plugins": { bun: true, bunVersion: "1.5.0", plugins: [{ spec: "opencode-p1", version: "1.0.0", providers: ["p1"], moved: [] }] },
  "/api/plugins/listings": { listings },
  "/api/plugins/github": { repos: [{ repo: "someone/opencode-tagged", name: "opencode-tagged", description: "A tagged one", stars: 7, owner: "someone" }] },
  "/api/plugins/npm": { npm: Object.fromEntries(listings.map((l, i) => [l.package, { weekly: 4321 - i, version: "1.0.0" }])) },
  "/api/plugins/search": { hits: [] },
  "/api/groups": { groups: [], models: [] },
  "/api/providers": { providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] },
  "/api/usage/quotas": [],
};

async function open(t, engine, lang, more = {}) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width: 1100, height: 800 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(10000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], held = {}, asked = new Set();
  page.on("pageerror", (e) => errors.push(e.message));
  await page.clock.install();
  await page.route("**/*", async (route) => {
    const url = new URL(route.request().url()), p = url.pathname;
    if (p === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",welcome:false};` });
    if (p === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (p === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (p.startsWith("/api/")) {
      const w = url.search.includes("wait=1") ? p + "?wait=1" : p;
      asked.add(w);
      if (held[w]) await held[w].let;
      return route.fulfill({ json: more[p] && w === p ? more[p] : answers[p] || {} }).catch(() => {});
    }
    const file = path.join(assets, p === "/" ? "index.html" : p);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)] || "application/octet-stream";
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  });
  const hold = (...ps) => { for (const p of ps) { const h = held[p] = {}; h.let = new Promise((ok) => { h.go = ok; }); } };
  const release = (...ps) => { for (const p of ps) { held[p].go(); delete held[p]; } };
  await page.goto("http://magpie.test/?view=agents");
  await page.waitForFunction(() => window.loadPlugins);
  // the draws: each puts Plugin 0's card in the page anew
  await page.evaluate(() => {
    window.draws = 0;
    const card = (n) => n.nodeType === 1 && [n, ...n.querySelectorAll(".pm-card")].some((c) => c.matches(".pm-card") && c.textContent.includes("Plugin 0"));
    new MutationObserver((ms) => { if (ms.some((m) => [...m.addedNodes].some(card))) window.draws++; })
      .observe(document.querySelector("#view-plugins"), { childList: true, subtree: true });
  });
  return { page, errors, asked, hold, release, draws: () => page.evaluate(() => window.draws) };
}
const until = async (f, what) => {
  for (let i = 0; i < 400; i++) { if (await f()) return; await new Promise((ok) => setTimeout(ok, 25)); }
  assert.fail("waited for " + what);
};
// the page's own clock stands still from here on; what is asked for and what
// is awaited still comes
const still = async (page) => page.clock.pauseAt(await page.evaluate(() => Date.now()) + 1000);
// an answer let go is in the page once a round trip after it has been
const settled = async (page) => { for (let i = 0; i < 5; i++) { await page.evaluate(() => fetch("/api/none").then((r) => r.text())); await new Promise((ok) => setTimeout(ok, 40)); } };
const rest = ["/api/plugins", "/api/plugins/github", "/api/providers", "/api/plugins/npm", "/api/plugins/counts"];
const shows = (page, s) => page.evaluate((s) => document.querySelector("#view-plugins").textContent.includes(s), s);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: what comes together is drawn once`, async (t) => {
      const { page, errors, asked, hold, release, draws } = await open(t, engine, lang);
      hold(...rest);
      await still(page);
      await page.evaluate(() => { document.querySelector('button[data-view="plugins"]').click(); });
      // the first cards wait for nothing but the listings, no clock either
      await until(draws, "the first cards");
      await until(() => rest.slice(0, 3).every((p) => asked.has(p)), "the rest to be asked for");
      await settled(page);
      assert.equal(await draws(), 1, "the listings are drawn more than once");
      await page.clock.runFor(100); // the modules, which came with them
      const first = await draws();
      assert.ok(first <= 2, `drawn ${first} times before anything else came`);
      release("/api/plugins/github", "/api/providers");
      await settled(page);
      assert.equal(await draws(), first, "each answer is drawn as it comes");
      await page.clock.runFor(100);
      assert.equal(await draws(), first + 1, "two answers that came together aren't drawn once");
      assert.ok(await shows(page, "opencode-tagged"), "GitHub's plugin isn't there");
      // the last on its own is drawn too
      release("/api/plugins");
      await until(() => asked.has("/api/plugins/npm"), "npm to be asked");
      await page.clock.runFor(100);
      const asking = await draws();
      release("/api/plugins/counts");
      await settled(page);
      assert.equal(await draws(), asking, "the counts don't wait for npm's answer");
      release("/api/plugins/npm");
      await settled(page);
      assert.equal(await draws(), asking + 1, "the last of all isn't drawn at once");
      assert.ok(await page.evaluate(() => document.querySelector("#view-plugins").innerHTML.includes("4,321")), "npm's downloads aren't there");
      const all = await draws();
      await page.clock.runFor(5000);
      assert.equal(await draws(), all, "drawn again with nothing new");
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: a draw before then has what came, and it isn't drawn twice`, async (t) => {
      const { page, errors, asked, hold, release, draws } = await open(t, engine, lang);
      // the last one awaited is drawn at once: the providers stay out
      hold("/api/plugins/github", "/api/providers", "/api/plugins/npm");
      await page.evaluate(() => { document.querySelector('button[data-view="plugins"]').click(); });
      await until(() => shows(page, "Plugin 0"), "the cards");
      await until(() => asked.has("/api/plugins/github") && asked.has("/api/plugins/npm"), "GitHub's list and npm to be asked");
      await settled(page);
      await still(page);
      const before = await draws();
      release("/api/plugins/github", "/api/plugins/npm");
      await settled(page);
      assert.equal(await draws(), before, "drawn as it came");
      await page.evaluate(() => {
        for (const i of [1, 0]) document.querySelectorAll("#view-plugins .pm-kinds .opt")[i].click();
      });
      assert.ok(await shows(page, "opencode-tagged"), "the user's own draw misses what came");
      assert.ok(await page.evaluate(() => document.querySelector("#view-plugins").innerHTML.includes("4,321")), "nor npm's downloads");
      const mine = await draws();
      await page.clock.runFor(100);
      assert.equal(await draws(), mine, "what the user's draw had is drawn again");
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: the page is drawn by the time loading it is done`, async (t) => {
      // npm's kept answer is old: the new one comes after
      const { page, errors, asked, hold, release, draws } = await open(t, engine, lang, { "/api/plugins/npm": { npm: {}, stale: true } });
      hold("/api/plugins/github", "/api/plugins/npm?wait=1", "/api/plugins/counts");
      await still(page);
      // what puts the scroll back waits for this (show, app.js)
      await page.evaluate(() => {
        const load = window.loadPlugins;
        window.loadPlugins = () => window.loaded = load();
        document.querySelector('button[data-view="plugins"]').click();
      });
      await until(draws, "the first cards");
      await settled(page);
      release("/api/plugins/github"); // the last one; the clock stands still
      await page.evaluate(() => window.loaded);
      assert.ok(await shows(page, "opencode-tagged"), "loaded, and GitHub's plugin isn't drawn");
      release("/api/plugins/counts");
      await until(() => asked.has("/api/plugins/npm?wait=1"), "npm to be asked again");
      await settled(page);
      const loaded = await draws();
      release("/api/plugins/npm?wait=1");
      await settled(page);
      assert.equal(await draws(), loaded + 1, "once the page is loaded, an answer isn't drawn at once");
      assert.ok(await page.evaluate(() => document.querySelector("#view-plugins").innerHTML.includes("4,321")), "npm's downloads aren't there");
      assert.deepEqual(errors, []);
    });
  }
}
