// Run with Node's test runner and Playwright on the module path; see README.md.
// A group's Context window hint counts the models the gateway sends to
// (provider.membersIn), not every member listed (GokoShiki on Discord,
// v0.1.5793): with its 128K member switched off and 256K the smallest one
// on, the gateway told agents 256K while the hint said 128K. A member
// switched off is not counted, switching it back on is, a Manual group
// counts its pick alone, and a group inside it counts every model it
// reaches (its windows, from the gateway), not the one length it is told.
// A nested group's chips say which of its models' windows it follows.
// In every language, Chromium and WebKit, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const openAdvanced = async (page) => {
  const d = page.locator(".rt-gedit .rt-gadv");
  await d.waitFor({ state: "attached" });
  if (!(await d.evaluate((e) => e.open))) await d.locator(":scope > summary").click();
};

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const model = (id, name, context) => ({ id, name, providerName: id.split("/")[0].toUpperCase(), icon: "generic", context });
const models = [
  model("oa/big", "big-1m", 1000000),
  model("an/mid", "mid-256k", 256000),
  model("ds/small", "small-128k", 128000),
  model("x/wide", "wide-512k", 512000),
  model("x/narrow", "narrow-200k", 200000),
  model("x/tiny", "tiny-64k", 64000),
  model("x/tight", "tight-300k", 300000),
];
const three = ["oa/big", "an/mid", "ds/small"];
const info = (ids, more = {}) => ids.map((id) => ({ id, ready: true, context: models.find((m) => m.id === id)?.context, ...more[id] }));
const groups = () => ({
  models, pools: [],
  groups: [
    // the reporter's: following its smallest, its 128K member switched off
    { id: "goko", name: "Goko", members: three, off: ["ds/small"], routing: "order", ready: true, context: -1, memberInfo: info(three), windows: [256000, 1000000] },
    // Manual: requests go to its pick alone
    { id: "pinned", name: "Pinned", members: three, routing: "manual", pick: "oa/big", ready: true, context: -1, memberInfo: info(three), windows: [1000000] },
    // told its largest on (512K), reaching a 200K one too; its 64K one off
    { id: "deep", name: "Deep", members: ["x/wide", "x/narrow", "x/tiny"], off: ["x/tiny"], routing: "order", ready: true, context: 0,
      memberInfo: info(["x/wide", "x/narrow", "x/tiny"]), windows: [200000, 512000] },
    { id: "tight", name: "Tight", members: ["x/tight"], routing: "order", ready: true, context: -1, memberInfo: info(["x/tight"]), windows: [300000] },
    { id: "nest", name: "Nest", members: ["group/deep", "group/tight", "oa/big"], routing: "order", ready: true, context: -1,
      memberInfo: [{ id: "group/deep", ready: true, context: 512000 }, { id: "group/tight", ready: true, context: 300000 }, ...info(["oa/big"])], windows: [200000, 300000, 512000, 1000000] },
  ],
});

function serve(lang) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const LANGS = (process.env.LANGS || "en,zh,zh-TW,ja,de").split(",");
const SMALLEST = "Agents are told {n} tokens, its smallest model's, so they compact before any member would turn the conversation away.";

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    test(`${engine} ${lang}: a group's context hint counts the models the gateway sends to`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [1100, 400]) {
        const page = await (await browser.newContext({ viewport: { width, height: 2000 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=groups");
        const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
        const told = (n) => page.evaluate(([k, n]) => t(k, { n: n.toLocaleString(intlLang()) }), [SMALLEST, n]);
        const ed = page.locator(".rt-gedit");
        const row = ed.locator("label", { hasText: new RegExp(`^${await tr("Context window")}$`) }).locator("xpath=following-sibling::div[1]");
        const hint = () => row.locator(".hint").textContent();
        const open = async (name) => {
          // each group's editor from a fresh page
          if (await ed.count()) await page.reload();
          const card = page.locator(".rt-group").filter({ has: page.locator(`text="${name}"`) }).first();
          await card.waitFor();
          await card.locator("button", { hasText: await tr("Edit") }).click();
          await openAdvanced(page);
          await row.waitFor().catch((e) => { throw new Error(errors.join(" / ") || e.message); });
          assert.equal(await row.locator(".opt.on").textContent(), await tr(name === "Deep" ? "Largest model's" : "Smallest model's"));
        };
        const fits = async (what) => {
          const b = await row.locator(".hint").boundingBox();
          assert(b && b.x >= 0 && b.x + b.width <= width + 1, `${what}: the hint fits at ${width}px`);
        };

        // the reporter's case: 256K, the smallest switched on, not the 128K one off
        await open("Goko");
        assert.equal(await hint(), await told(256000));
        await fits("Goko");
        // switched back on, it counts again; off, it doesn't
        const sw = ed.locator(".rt-mrow", { hasText: "small-128k" }).locator("button.rt-mon");
        assert.equal(await sw.getAttribute("aria-checked"), "false");
        await sw.click();
        assert.equal(await hint(), await told(128000));
        await ed.locator(".rt-mrow", { hasText: "small-128k" }).locator("button.rt-mon").click();
        assert.equal(await hint(), await told(256000));
        // Largest names the 256K one as the member a longer conversation skips
        await row.locator(".opt", { hasText: await tr("Largest model's") }).click();
        assert.equal(await hint(), await tr("Agents are told {n} tokens, its largest model's; a conversation longer than {m} skips {who} for a member with room for it.", { n: (1000000).toLocaleString(await page.evaluate(() => intlLang())), m: (256000).toLocaleString(await page.evaluate(() => intlLang())), who: "AN · mid-256k" }));

        // Manual: its pick alone
        await open("Pinned");
        assert.equal(await hint(), await told(1000000));

        // a group in it by every model it reaches: Deep is told 512K but
        // sends to a 200K one too
        await open("Nest");
        assert.equal(await hint(), await told(200000));
        await fits("Nest");
        const tip = async (name) => ed.locator(".rt-mrow", { hasText: name }).locator(".minfo").getAttribute("title");
        const n = async (x) => x.toLocaleString(await page.evaluate(() => intlLang()));
        assert((await tip("Deep")).includes(await tr("Context: {n} tokens (the largest of its models')", { n: await n(512000) })), await tip("Deep"));
        assert((await tip("Tight")).includes(await tr("Context: {n} tokens (the smallest of its models')", { n: await n(300000) })), await tip("Tight"));

        // the new words have their translation
        if (lang !== "en") assert.notEqual(await tr("Context: {n} tokens (the smallest of its models')", { n: "1" }), "Context: 1 tokens (the smallest of its models')");
        assert.deepEqual(errors, []);
        await page.context().close();
      }
    });
  }
}
