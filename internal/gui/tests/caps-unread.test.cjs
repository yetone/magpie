// Run with Node's test runner and Playwright on the module path; see README.md.
// magpie's usage log is there and can't be read, and no sum of it was read
// since magpie started (Yanzhongixuy on X and qq101251, #11204: on Windows
// another program can hold the file). What a cap has spent isn't known
// then, and requests to it are held until it is. Each page that shows a cap
// says that, and never a figure or that the cap is used up: a provider's
// key on the Providers page, the panel's Allowances tab, a gateway key on
// the Gateway page, and the key's own page. The owner's pages say in the
// line's title which file it is and what is wrong with it, and of one in
// usage-archive/ that moving it out lifts the hold; the key's own page, that
// someone else may read, doesn't. In every language, both engines, wide and
// narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const { readFileSync } = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

const assets = path.resolve(__dirname, "../assets");
const src = readFileSync(path.join(assets, "i18n.js"), "utf8");
const I18N = new Function(src.slice(0, src.indexOf("\n};") + 3) + "; return I18N;")();
const keypage = readFileSync(path.resolve(__dirname, "../../gateway/keypage.html"), "utf8");
const LOG = "~/.config/magpie/usage.jsonl";
const WHY = "the usage log " + LOG + " can't be read (permission denied)";
const LIVE = { file: LOG, why: "permission denied" };
const PART = { file: "~/.config/magpie/usage-archive/usage-000001.jsonl.gz", why: "it breaks off partway", archived: true };
const LANGS = ["en", "zh", "zh-TW", "ja", "de", "ko"];
const LOCALE = { en: "en-US", zh: "zh-CN", "zh-TW": "zh-TW", ja: "ja-JP", de: "de-DE", ko: "ko-KR" };
const inHours = (h) => new Date(Date.now() + h * 36e5).toISOString();

const relay = () => ({
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "model-a", name: "Model A", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" },
  keyList: [
    { id: "k1", name: "Main", masked: "sk-…one", on: true, spend: { usd: 20, period: "day", spent: 0, unknown: true, unreadFile: LIVE, held: true, reset: inHours(5) } },
    { id: "k2", name: "Team", masked: "sk-…two", on: true, spend: { usd: 5, period: "month", spent: 0, unknown: true, unreadFile: PART, held: true, reset: inHours(70) } },
    { id: "k3", name: "Prepaid", masked: "sk-…three", on: true, spend: { usd: 50, period: "total", spent: 0, unknown: true, unreadFile: PART, held: true } },
    { id: "k4", name: "Spare", masked: "sk-…four", on: true, spend: { usd: 9, period: "day", spent: 1 } },
  ],
  balanceToken: { takes: false, set: false }, proxy: "",
});
const caps = () => [
  { id: "spend:ds|budget|day", provider: "ds", name: "DeepSeek", icon: "deepseek-color", usd: 5, period: "day", spent: 0, unknown: true, unreadFile: LIVE, held: true, reset: inHours(5) },
  { id: "spend:ds|key|k1", provider: "ds", name: "DeepSeek", icon: "deepseek-color", key: "main", usd: 10, period: "month", spent: 0, unknown: true, unreadFile: PART, held: true, reset: inHours(300) },
  { id: "spend:ds|key|k3", provider: "ds", name: "DeepSeek", icon: "deepseek-color", key: "prepaid", usd: 50, period: "total", spent: 0, unknown: true, unreadFile: PART, held: true },
];

function serve(lang) {
  const providers = { providers: [relay()], presets: [], excluded: [], gateway: { running: true, window: true } };
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", trayUsage: "", trayUsages: [], trayUsageEvery: 3,
    version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425", proxyNow: "none", proxySource: "none", visionModels: [], imageGenModels: [],
    workbuddyCheckins: [], lanURLs: [], fx: { rate: 7.2, at: new Date().toISOString(), stale: false } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/usage/spendcaps") return json(caps());
    if (url.pathname === "/api/usage") return json({ days: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    const tr = (k, vars = {}) => {
      const s = lang === "en" ? k : I18N[lang][k];
      assert.equal(typeof s, "string", `${lang} has ${k}`);
      return s.replace(/\{(\w+)\}/g, (_, v) => String(vars[v]));
    };
    // what a title says of the file, and of one that can be moved out
    const fault = ({ file, why, archived }) => tr("Couldn't read {file}: {why}", { file, why: archived ? tr("it breaks off partway") : why })
      + (archived ? "\n" + tr("Move it out of usage-archive to lift this; the calls in it are then no longer counted") : "");
    const says = (title, f) => assert.ok(title.split(fault(f)).length === 2 && (f.archived || !title.includes(tr("Move it out of usage-archive to lift this; the calls in it are then no longer counted"))), title);
    const open = async (t, opts, init) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const context = await browser.newContext({ reducedMotion: "reduce", locale: LOCALE[lang], ...opts });
      if (init) await context.addInitScript(init);
      const page = await context.newPage();
      page.setDefaultTimeout(6000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      t.after(() => assert.deepEqual(errors, []));
      return page;
    };
    const shot = async (page, name) => {
      if (!process.env.ARTIFACT_DIR) return;
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${name}.png`) });
    };
    const fits = (page) => page.evaluate(() => document.scrollingElement.scrollWidth <= innerWidth + 1);

    for (const width of [980, 420]) {
      test(`${engine} ${lang} ${width}px: a provider key whose spend can't be read says so, not that it is at its cap`, async (t) => {
        const page = await open(t, { viewport: { width, height: 760 } });
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Relay" }).first().click();
        const row = (id) => page.locator(`.editor .accts .acc[data-account-id="${id}"]`);
        await row("k1").locator(".aspend").waitFor({ state: "attached" });
        assert.equal(await row("k1").locator(".aspend").textContent(), tr("{cap} a day · spend unknown", { cap: "$20.00" }));
        assert.equal(await row("k2").locator(".aspend").textContent(), tr("{cap} a month · spend unknown", { cap: "$5.00" }));
        assert.equal(await row("k3").locator(".aspend").textContent(), tr("{cap} in all · spend unknown", { cap: "$50.00" }));
        assert.equal(await row("k4").locator(".aspend").textContent(), tr("{spent} of {cap} today", { spent: "$1.00", cap: "$9.00" }), "a key whose spend is known is as before");
        for (const [id, file] of [["k1", LIVE], ["k2", PART], ["k3", PART]]) {
          const line = row(id).locator(".key-spend-line");
          assert.equal((await line.textContent()).trim(), tr("Held until magpie's usage can be read"));
          const title = await line.locator(".key-rest").getAttribute("title");
          assert.ok(title.startsWith(tr("magpie's usage can't be read right now, so the key is held rather than spend past its cap")), title);
          says(title, file);
          assert.ok(await line.evaluate((e) => e.getBoundingClientRect().right <= innerWidth + 1), `${id}'s line is past the window's edge`);
        }
        assert.equal(await row("k4").locator(".key-spend-line").count(), 0);
        assert.ok(await fits(page), "the page scrolls sideways");
        await row("k1").scrollIntoViewIfNeeded();
        await shot(page, `${width}-provider-keys`);
      });

      test(`${engine} ${lang} ${width}px: a gateway key whose use can't be read says so, and which file`, async (t) => {
        const page = await open(t, { viewport: { width, height: 760 } });
        const period = { start: inHours(-9), reset: inHours(5), calls: 0, tokens: 0, cost: 0, spent: false };
        const limits = {
          laptop: { limit: { period: "day", tokens: 200000 }, used: { period: "day", tokenLimit: 200000, tokensLeft: 0, costLeft: 0, ...period, unread: WHY, unreadFile: LIVE } },
          server: { limit: { period: "week", cost: 30 }, used: { period: "week", costLimit: 30, tokensLeft: 0, costLeft: 0, ...period, unread: WHY, unreadFile: PART } },
          work: { limit: { period: "day", tokens: 1000 }, used: { period: "day", tokenLimit: 1000, costLeft: 0, ...period, tokens: 400, tokensLeft: 600 } },
        };
        await page.route("**/*", fixture(lang, "light", [], { lan: true, limits }));
        await page.goto("http://magpie.test/?view=gateway");
        const row = (id) => page.locator(`#gatewayKeys .acc[data-key="${id}"]`);
        await row("work").waitFor();
        const badge = (id) => row(id).locator(".amodels.limit");
        assert.match(await badge("laptop").textContent(), /^\? \/ 200(\.0)?K/i);
        assert.match(await badge("server").textContent(), /^\? \/ \$30/);
        for (const [id, use, file] of [["laptop", tr("{limit} tokens · use unknown", { limit: "200K" }), LIVE], ["server", tr("{limit} estimated · use unknown", { limit: "$30.00" }), PART]]) {
          assert.ok(!(await badge(id).textContent()).includes(tr("Spent")), "its badge doesn't say it is used up");
          const line = row(id).locator(".key-limit").first(), said = await line.textContent();
          assert.ok(said.includes(use), said);
          assert.ok(said.includes(tr("refused until magpie's usage can be read")), said);
          const at = await line.elementHandle();
          await page.waitForFunction(([e, file]) => e.title.includes(file), [at, file.file]); // its words are fetched
          says(await line.getAttribute("title"), file);
          assert.ok(await line.evaluate((e) => e.classList.contains("spent") && e.getBoundingClientRect().right <= innerWidth + 1));
        }
        const work = await row("work").locator(".key-limit").first().textContent();
        assert.ok(!work.includes(tr("refused until magpie's usage can be read")), work);
        assert.ok(await fits(page), "the page scrolls sideways");
        await row("laptop").scrollIntoViewIfNeeded();
        await shot(page, `${width}-gateway-keys`);
      });
    }

    for (const width of [300, 380]) {
      test(`${engine} ${lang} ${width}px: the panel's cards of caps whose spend can't be read`, async (t) => {
        const page = await open(t, { viewport: { width, height: 760 } }, () => { try { localStorage.setItem("magpie.panelTab", "usage"); } catch {} });
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?mode=panel");
        const card = (id) => page.locator(`#panelQuota .pq-card.bal[data-card="${id}"]`);
        await card("spend:ds|key|k1").waitFor();
        for (const [id, of, line, file] of [
          ["spend:ds|budget|day", "/ $5.00", tr("{cap} a day · spend unknown", { cap: "$5.00" }), LIVE],
          ["spend:ds|key|k1", "/ $10.00", tr("{cap} a month · spend unknown", { cap: "$10.00" }), PART],
          ["spend:ds|key|k3", "/ $50.00", tr("{cap} in all · spend unknown", { cap: "$50.00" }), PART],
        ]) {
          assert.equal(await card(id).locator(".pq-lead b").textContent(), "—", `${id}: no figure`);
          assert.equal(await card(id).locator(".pq-lead span").textContent(), of);
          assert.equal(await card(id).locator(".quota-track i").evaluate((e) => e.style.width), "0%");
          assert.ok((await card(id).getAttribute("title")).includes(line), await card(id).getAttribute("title"));
          says(await card(id).getAttribute("title"), file);
          assert.ok(await card(id).evaluate((e) => e.scrollWidth <= e.clientWidth + 1), `${id} overflows`);
        }
        await shot(page, `${width}-panel`);
      });
    }

    test(`${engine} ${lang}: the key's own page says its use can't be read now`, async (t) => {
      const page = await open(t, { viewport: { width: 390, height: 844 } });
      const none = { calls: 0, errors: 0, input: 0, output: 0, cache_read: 0, cache_write: 0, cost: 0, unpriced: 0 };
      const me = { name: "Alice", readOnly: false, version: "dev", usage: { today: none, "7d": none, "30d": none }, topModels: [], models: [{ id: "plan/m1", label: "m1 · Plan" }],
        limits: [{ period: "day", start: inHours(-9), reset: inHours(5), calls: 0, tokens: 0, cost: 0, tokenLimit: 1000, costLimit: 3, tokensLeft: 0, costLeft: 0, spent: false, unread: "the usage log can't be read" }] };
      await page.route("**/*", (route) => {
        const at = new URL(route.request().url()).pathname;
        if (at === "/me") return route.fulfill({ contentType: "text/html; charset=utf-8", body: keypage });
        if (at === "/v1/magpie/me") return route.fulfill({ json: me });
        return route.fulfill({ status: 404, body: "" });
      });
      await page.goto("http://gw.test:3999/me");
      await page.fill("#key", "sk-magpie-alice-0123456789");
      await page.click("#go");
      await page.locator("#info").waitFor();
      const line = keypage.split("\n").filter((l) => l.includes("useUnread: ")).map((l) => /useUnread: "([^"]+)"/.exec(l)[1])[LANGS.indexOf(lang)];
      assert.deepEqual(await page.locator("#limits .limit .sub.num").allTextContents(), [line]);
      assert.equal(await page.locator("#limits .bar").count(), 0, "a bar with no figure to draw");
      assert.ok(await fits(page));
      await shot(page, "390-key-page");
    });
  }
}
