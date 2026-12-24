// Run with Node's test runner and Playwright on the module path; see README.md.
// What the routing groups saved is said in Settings' currency (Norcleeh on
// Discord, 12-05: "路由组这里显示的金额货币应该和设置中设置的货币一致",
// ¥ picked and the card said $643.69). Every figure is a sum across
// providers, so it follows the rule every other sum does (costInYuan with
// no provider): yuan for cny, and for By provider when Totals in is yuan.
// The sidebar's card, the tray panel's line, the page's big figure and
// its line, the group rows, the chart's readout, the tooltips, the
// aria-label, Share's sentence and picture, a group's proof table and its
// card's week; and all of it said again when the currency changes, with
// no reload. zh and en, Chromium and WebKit. MAGPIE_ROUTING_ASSETS selects
// older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ROUTING_ASSETS || path.join(__dirname, "../assets"));
const models = [
  { id: "a/cheap", name: "cheap", providerName: "A", icon: "generic" },
  { id: "b/dear", name: "dear", providerName: "B", icon: "generic" },
];
const info = (ids) => ids.map((id) => ({ id, ready: true, provider: id.split("/")[0], name: id.split("/")[0].toUpperCase() }));
const groups = ["mix", "even"].map((id) => ({ id, name: id[0].toUpperCase() + id.slice(1), members: ["a/cheap", "b/dear"], ready: true, memberInfo: info(["a/cheap", "b/dear"]) }));

const dayOf = (back) => {
  const d = new Date();
  d.setDate(d.getDate() - back);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
};
const N = 30;
const all = Array.from({ length: N }, (_, i) => ({ day: dayOf(N - 1 - i), cost: 12.5 / N, alone: 63.8 / N }));
// 30 days: $12.50 spent instead of $63.80, $51.30 saved; Mix saved
// $39.66 ($5 of $44.66), Even $11.64 ($7.50 of $19.14)
const saved = {
  period: "30d", cost: 12.5, alone: 63.8, calls: 40, unpriced: 0,
  groups: [
    { id: "mix", name: "Mix", cost: 5, alone: 44.66, member: "b/dear", calls: 30, daily: all.map((d) => [d.cost * 0.4, d.alone * 0.7]) },
    { id: "even", name: "Even", cost: 7.5, alone: 19.14, member: "b/dear", calls: 10, daily: all.map((d) => [d.cost * 0.6, d.alone * 0.3]) },
  ],
  days: all,
};
const dearP = { input: 5, output: 25, cache_read: 0.5, cache_write: 6.25 };
const proof = {
  id: "mix", name: "Mix", period: "30d", cost: 5, alone: 44.66, member: "b/dear", calls: 30,
  memberName: "dear", memberProvider: "B", price: dearP,
  members: [{ member: "a/cheap", name: "cheap", provider: "A", calls: 30, in: 1000000, out: 0, cache_read: 0, cache_write: 0, cost: 5, alone: 44.66, price: { input: 1, output: 2, cache_read: 0.1, cache_write: 1.25 } }],
  recent: [],
};
// a group's card: its own 7 days (/api/groups/savings)
const week = { mix: { cost: 1.95, alone: 8.25, member: "b/dear", calls: 2 } };

const RATE = 7;
// what each figure says, in dollars and at RATE in yuan
const FIG = {
  $: { sum: "$51.30", cost: "$12.50", alone: "$63.80", mix: "$39.66", even: "$11.64", pcost: "$5.00", palone: "$44.66", perM: "$5", wcost: "$1.95", wsaved: "$6.30" },
  "¥": { sum: "¥359.10", cost: "¥87.50", alone: "¥446.60", mix: "¥277.62", even: "¥81.48", pcost: "¥35.00", palone: "¥312.62", perM: "¥35", wcost: "¥13.65", wsaved: "¥44.10" },
};
const WORDS = {
  en: { share: (s) => `magpie's routing groups saved me ${s} in the last 30 days, 80% less than always using the priciest model. https://usemagpie.ai`, week: (c, s) => `${c} in 7 days, ${s} less than on B · dear alone` },
  zh: { share: null, week: (c, s) => `近 7 天 ${c}，比全用 B · dear 省 ${s}` },
};

function serve(lang, web, settings) {
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") {
      const yuan = settings.currency === "provider" ? ["deepseek"] : [];
      return json({ agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", ...settings }, fx: { rate: RATE, at: new Date().toISOString(), stale: false, yuan } });
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [] });
    if (url.pathname === "/api/groups/saved") return json(saved);
    if (url.pathname === "/api/groups/saved/proof") return json(proof);
    if (url.pathname === "/api/groups/savings") return json(week);
    if (url.pathname === "/api/image") return json({ ok: true });
    if (url.pathname === "/api/window/fit") return r.fulfill({ status: 204 });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;

async function open(t, engine, { lang = "en", width = 1280, web = false, at = "/?view=groups", settings = {}, name = "" } = {}) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-routing-saved-currency${name}.png`) });
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  // what the share picture draws in words
  await page.addInitScript(() => {
    window.drawnText = [];
    const fill = CanvasRenderingContext2D.prototype.fillText;
    CanvasRenderingContext2D.prototype.fillText = function (s, ...rest) { window.drawnText.push(String(s)); return fill.call(this, s, ...rest); };
  });
  await page.route("http://magpie.test/**", serve(lang, web, settings));
  await page.goto("http://magpie.test" + at);
  return { page, errors };
}

const textOf = (loc) => loc.textContent().then((s) => s.trim());

// every place on the window that says a figure, in sign's currency
async function says(page, lang, sign) {
  const f = FIG[sign], other = sign === "$" ? "¥" : "$";
  const side = page.locator("#side .side-foot .sv-side");
  await page.waitForFunction((v) => document.querySelector("#side .sv-side .sv-v .sv-n")?.textContent === v, f.sum, { timeout: boot });
  const tip = await side.getAttribute("title");
  assert(tip.includes(f.cost) && tip.includes(f.alone) && !tip.includes(other), `the sidebar's tooltip: ${tip}`);
  const label = await side.locator(".sv-go").getAttribute("aria-label");
  assert(label.includes(f.sum) && !label.includes(other), `the sidebar's aria-label: ${label}`);

  const hero = page.locator("#view-groups .sv-hero");
  await page.waitForFunction((v) => document.querySelector("#view-groups .sv-big .sv-n")?.textContent === v, f.sum, { timeout: boot });
  const bigTip = await hero.locator(".sv-big").getAttribute("title");
  assert(bigTip.includes(f.cost) && bigTip.includes(f.alone) && !bigTip.includes(other), bigTip);
  const sub = await textOf(hero.locator(".sv-sub"));
  assert(sub.includes(f.cost) && sub.includes(f.alone) && !sub.includes(other), `spent instead of: ${sub}`);
  assert.deepEqual(await hero.locator(".sv-gsaved").allTextContents(), [f.mix, f.even]);
  const rowTip = await hero.locator('.sv-group[data-id="mix"]').getAttribute("title");
  assert(rowTip.includes(f.pcost) && rowTip.includes(f.palone) && !rowTip.includes(other), rowTip);
  // the chart's readout, under the pointer
  const chart = await hero.locator(".sv-chart").boundingBox();
  await page.mouse.move(chart.x + chart.width - 2, chart.y + chart.height / 2);
  const read = await textOf(hero.locator(".sv-read"));
  assert(read.includes(sign) && !read.includes(other), `the chart's readout: ${read}`);
  await page.mouse.move(chart.x + chart.width / 2, chart.y - 200);

  // a group's card, its week
  const line = page.locator('#view-groups .rt-group[data-id="mix"] .rt-gsave');
  await line.waitFor({ timeout: boot });
  await page.waitForFunction(([s]) => document.querySelector('#view-groups .rt-group[data-id="mix"] .rt-gsave')?.textContent.includes(s), [sign]);
  assert.equal(await textOf(line), WORDS[lang].week(f.wcost, f.wsaved));
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    for (const [cur, settings, sign] of [
      ["usd", { currency: "usd" }, "$"],
      ["cny", { currency: "cny" }, "¥"],
      ["provider, totals in yuan", { currency: "provider", totalCurrency: "cny" }, "¥"],
      ["provider, totals in dollars", { currency: "provider", totalCurrency: "usd" }, "$"],
    ]) {
      test(`${engine} ${lang} ${cur}: what routing saved is said in ${sign}`, async (t) => {
        const { page, errors } = await open(t, engine, { lang, settings, name: "-" + cur.replace(/\W+/g, "-") });
        await says(page, lang, sign);
        const f = FIG[sign], other = sign === "$" ? "¥" : "$";

        // a group's proof, its table in the same currency
        const hero = page.locator("#view-groups .sv-hero");
        await hero.locator('.sv-group[data-id="mix"]').click();
        const box = hero.locator(".sv-proof");
        await box.locator("tfoot").waitFor();
        const total = await textOf(box.locator("tfoot"));
        assert(total.includes(f.pcost) && total.includes(f.palone) && !total.includes(other), `the proof's total: ${total}`);
        const lead = await textOf(box.locator(".sv-plead"));
        assert(lead.includes(f.perM) && !lead.includes(other), `the proof's prices: ${lead}`);

        // Share: its sentence and the picture's words
        await hero.locator(".sv-share").click();
        const pic = page.locator("#modal img.sv-pic");
        await page.waitForFunction(() => document.querySelector("#modal img.sv-pic")?.naturalWidth > 0, null, { timeout: boot });
        const alt = await pic.getAttribute("alt");
        assert(alt.includes(f.sum) && !alt.includes(other), `the shared sentence: ${alt}`);
        if (WORDS[lang].share) assert.equal(alt, WORDS[lang].share(f.sum));
        const drawn = await page.evaluate(() => window.drawnText);
        assert(drawn.some((s) => s.includes(f.sum)), `the picture says ${f.sum}: ${JSON.stringify(drawn)}`);
        assert(!drawn.some((s) => s.includes(other)), `nothing in ${other} drawn: ${JSON.stringify(drawn)}`);
        assert.deepEqual(errors, []);
      });
    }

    // Settings' currency changed while the page is open: every place
    // said again in it, no reload, and back
    test(`${engine} ${lang}: a currency picked in Settings redraws what routing saved`, async (t) => {
      const { page, errors } = await open(t, engine, { lang, settings: { currency: "usd" }, name: "-switch" });
      await says(page, lang, "$");
      const hero = page.locator("#view-groups .sv-hero");
      await hero.locator('.sv-group[data-id="mix"]').click();
      await hero.locator(".sv-proof tfoot").waitFor();
      const to = (currency) => page.evaluate(([currency, rate]) => applyPrefs({ ...state.settings, currency, fx: { rate, at: new Date().toISOString(), stale: false } }), [currency, RATE]);
      await to("cny");
      await says(page, lang, "¥");
      await page.waitForFunction(() => document.querySelector("#view-groups .sv-proof tfoot")?.textContent.includes("¥312.62"));
      await to("usd");
      await says(page, lang, "$");
      await page.waitForFunction(() => document.querySelector("#view-groups .sv-proof tfoot")?.textContent.includes("$44.66"));
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: the tray panel's line says it in yuan`, async (t) => {
    const { page, errors } = await open(t, engine, { width: 380, web: true, at: "/?mode=panel", settings: { currency: "cny" }, name: "-panel" });
    const strip = page.locator("#view-agents > .sv-stripbox > .sv-strip");
    await strip.waitFor({ timeout: boot });
    assert.equal(await textOf(strip.locator(".sv-v .sv-n")), FIG["¥"].sum);
    const tip = await strip.getAttribute("title");
    assert(tip.includes(FIG["¥"].cost) && tip.includes(FIG["¥"].alone) && !tip.includes("$"), tip);
    assert.deepEqual(errors, []);
  });
}
