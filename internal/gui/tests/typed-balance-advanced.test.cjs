// Run with Node's test runner and Playwright on the module path; see README.md.
// A balance typed for a key stays in reach once magpie reads the key's
// balance itself (HuAustin, #9603): the key row's pill is drawn only while
// no balance is read, so a CoreCode key typed 46.17 on 7 Dec had it out of
// sight once the query was found, and shown again stale when the read
// stopped. The editor's Advanced, folded, lists each key's typed balance
// with Remove, which posts what `magpie provider key-balance <key> off`
// does. A provider with none typed has no such row. In every language, at a
// phone's width too.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const typed = { set: 46.17, at: "2026-12-07T09:30:00Z", spent: 0, left: 46.17 };
const base = {
  icon: "generic", responses: "", anthropic: "", catalog: "",
  models: [{ id: "model-a", name: "Model A", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, balanceToken: { takes: false, set: false }, proxy: "",
};
const fresh = () => [
  // the query found by magpie: no pill on the key's row
  {
    ...base, id: "corecode", name: "CoreCode", preset: "corecode", chat: "https://api.corecode.example/v1",
    balanceURL: "", balancePath: "", balanceProbe: true, balanceQuery: true,
    balanceFound: "https://api.corecode.example/api/usage/token",
    balanceFoundField: "($data.user_quota.total_available + $data.user_quota.subscription_available) / 500000",
    keyList: [{ id: "k1", masked: "sk-…one", on: true, active: true, balance: { ...typed } }],
  },
  // a Balance URL of the user's, two keys, the second typed
  {
    ...base, id: "corecode-2", name: "CoreCode Two", preset: "corecode", chat: "https://api.corecode.example/v1",
    balanceURL: "https://api.corecode.example/api/usage/token", balancePath: "", balanceQuery: true,
    keyList: [{ id: "k1", name: "Main", masked: "sk-…one", on: true, active: true }, { id: "k2", name: "Team", masked: "sk-…two", on: true, balance: { ...typed, set: 20, left: 12.5, spent: 7.5 } }],
  },
  // none typed
  {
    ...base, id: "plain", name: "Plain Relay", chat: "https://plain.example/v1", balanceURL: "", balancePath: "",
    keyList: [{ id: "k1", masked: "sk-…one", on: true, active: true }],
  },
];

function serve(lang, posts) {
  const list = fresh();
  const providers = { providers: list, presets: [{ id: "corecode", name: "CoreCode", kind: "partner", icon: "generic", chat: "https://api.corecode.example/v1", added: true }], excluded: [], gateway: { running: true, window: true } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/provider/") && route.request().method() === "POST") {
      const action = url.pathname.slice("/api/provider/".length), body = route.request().postDataJSON();
      posts.push({ action, body });
      if (action === "keyownbalance" && body.balance == null) delete list.find((p) => p.id === body.id).keyList.find((k) => k.id === body.account).balance;
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a key's typed balance is listed under Advanced with Remove, a read found or not", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const width of [900, 420]) {
      for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
        await t.test(`${width}px ${lang}`, async () => {
          const context = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
          const page = await context.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          const posts = [];
          await page.route("**/*", serve(lang, posts));
          const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
          const adv = page.locator(".editor details.advanced");
          const typedRow = adv.locator(".typed-bals");
          const open = async (name) => {
            await page.goto("http://magpie.test/?view=providers");
            await page.locator(".row.provider[data-id]").first().waitFor();
            await page.locator(".row.provider", { hasText: name }).first().click();
            await adv.waitFor({ state: "attached" });
          };
          // a query found: no pill on the key's row, the typed one under
          // Advanced, which stays folded
          await open("CoreCode");
          const label = await tr("Typed balance");
          if (lang !== "en") assert.notEqual(label, "Typed balance", "Typed balance has its " + lang);
          await typedRow.waitFor({ state: "attached" });
          assert.equal(await page.locator(".editor .abal").count(), 0, "no pill while a read is found");
          assert.equal(await adv.evaluate((d) => d.open), false, "Advanced folded");
          await adv.locator("> summary").click();
          await typedRow.waitFor();
          assert.equal(await adv.locator("label", { hasText: label }).count(), 1, "its label");
          assert.equal(await typedRow.locator("span").first().textContent(), await tr("≈{usd} left", { usd: "$46.17" }));
          const remove = typedRow.getByRole("button", { name: await tr("Remove"), exact: true });
          assert.equal(await remove.count(), 1);
          const fit = await typedRow.evaluate((e) => { const a = e.closest("details.advanced").getBoundingClientRect(); return [...e.querySelectorAll("span, button")].every((x) => x.getBoundingClientRect().right <= a.right + 1); });
          assert(fit, "the row fits at " + width + "px");
          await remove.click();
          await typedRow.waitFor({ state: "detached" });
          assert.deepEqual(posts, [{ action: "keyownbalance", body: { id: "corecode", account: "k1", balance: null } }]);

          // a Balance URL of the user's, two keys: the typed one by name
          posts.length = 0;
          await open("CoreCode Two");
          await typedRow.waitFor({ state: "attached" });
          assert.equal(await typedRow.locator(".pair").count(), 1, "only the key with one typed");
          assert.deepEqual(await typedRow.locator(".pair > span").allTextContents(), ["Team", await tr("≈{usd} left", { usd: "$12.50" })]);
          if (!await adv.evaluate((d) => d.open)) await adv.locator("> summary").click();
          await typedRow.getByRole("button", { name: await tr("Remove"), exact: true }).click();
          await typedRow.waitFor({ state: "detached" });
          assert.deepEqual(posts, [{ action: "keyownbalance", body: { id: "corecode-2", account: "k2", balance: null } }]);

          // none typed: no row
          await open("Plain Relay");
          assert.equal(await typedRow.count(), 0, "no row with none typed");
          assert.deepEqual(errors, []);
          await context.close();
        });
      }
    }
  });
}
