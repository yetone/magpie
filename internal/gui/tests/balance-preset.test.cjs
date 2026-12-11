// Run with Node's test runner and Playwright on the module path; see README.md.
// A partner's or a relay's preset whose balance magpie looks for (CoreCode,
// HuAustin #9603) has the Balance URL and field a custom provider's has,
// under Advanced, folded until one is set: the query magpie found can be
// put right in the editor, not only from `magpie provider set`. Save sends
// them, cleared ones too. A vendor's preset has neither.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const base = {
  icon: "generic", responses: "", anthropic: "", catalog: "",
  models: [{ id: "model-a", name: "Model A", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, keyList: [],
};
const cc = {
  ...base, id: "corecode", name: "CoreCode", preset: "corecode", chat: "https://api.corecode.example/v1",
  balanceURL: "", balancePath: "", balanceProbe: true, balanceQuery: true,
  balanceFound: "https://api.corecode.example/api/usage/token",
  balanceFoundField: "($data.user_quota.total_available + $data.user_quota.subscription_available) / 500000",
};
const set = { ...cc, id: "corecode-2", name: "CoreCode Two", balanceURL: "https://api.corecode.example/api/usage/token", balancePath: "$data.user_quota.total_available / 500000", balanceFound: "", balanceFoundField: "" };
const vendor = { ...base, id: "openai", name: "OpenAI", preset: "openai", icon: "openai", chat: "https://api.openai.example/v1" };
const presets = [
  { id: "corecode", name: "CoreCode", kind: "partner", icon: "generic", chat: cc.chat, added: true },
  { id: "openai", name: "OpenAI", kind: "vendor", icon: "openai", chat: vendor.chat, added: true },
];

function server(lang, saves) {
  const providers = { providers: [cc, set, vendor], presets, excluded: [], gateway: { running: true, window: true } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/provider/save") { saves.push(JSON.parse(route.request().postData() || "{}")); return json({ ok: true }); }
    if (url.pathname === "/api/provider/balance") return json({ ok: true, amount: "$141.89" });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a relay's preset has the Balance URL and field under Advanced, and Save sends them", async (t) => {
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
          const saves = [];
          await page.route("**/*", server(lang, saves));
          const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
          const adv = page.locator(".editor details.advanced");
          const open = async (name) => {
            await page.goto("http://magpie.test/?view=providers");
            await page.locator(".row.provider[data-id]").first().waitFor();
            errors.length = 0;
            await page.locator(".row.provider", { hasText: name }).first().click();
            await adv.waitFor({ state: "attached" });
          };
          const url = page.locator(".editor .bal-url"), field = page.locator(".editor .bal-path");

          // found by magpie, nothing set: folded, the rows inside
          await open("CoreCode");
          assert.equal(await adv.evaluate((d) => d.open), false, "Advanced folded");
          assert.equal(await url.count(), 1, "Balance URL drawn");
          assert.equal(await field.count(), 1, "Balance field drawn");
          await adv.locator("> summary").click();
          assert(await url.isVisible());
          const line = page.locator(".editor .bal-found");
          await line.waitFor();
          assert.equal(await line.locator("span").textContent(), await tr("Found by magpie: {url}", { url: cc.balanceFound + " " + cc.balanceFoundField }));
          const fit = await field.evaluate((e) => { const a = e.closest("details.advanced").getBoundingClientRect(), r = e.getBoundingClientRect(); return r.right <= a.right + 1; });
          assert(fit, "the field fits at " + width + "px");
          // Check balance is there, quota groups are a custom provider's
          await page.locator(".editor").getByRole("button", { name: await tr("Check balance"), exact: true }).waitFor();
          // Use, then Save: both go to the server, as a preset's
          await line.getByRole("button", { name: await tr("Use"), exact: true }).click();
          await page.locator(".editor .bar button.primary").click();
          await new Promise((r) => { const end = Date.now() + 5000; const f = () => (saves.length || Date.now() > end ? r() : setTimeout(f, 20)); f(); });
          assert.equal(saves.length, 1, "saved");
          assert.equal(saves[0].balanceURL, cc.balanceFound);
          assert.equal(saves[0].balancePath, cc.balanceFoundField);
          assert.equal(saves[0].presetBalance, true);

          // set from the CLI: Advanced open on it, cleared fields sent empty
          await open("CoreCode Two");
          assert.equal(await adv.evaluate((d) => d.open), true, "open on a set Balance URL");
          assert.equal(await url.inputValue(), set.balanceURL);
          assert.equal(await field.inputValue(), set.balancePath);
          await url.fill("");
          await field.fill("");
          saves.length = 0;
          await page.locator(".editor .bar button.primary").click();
          await new Promise((r) => { const end = Date.now() + 5000; const f = () => (saves.length || Date.now() > end ? r() : setTimeout(f, 20)); f(); });
          assert.equal(saves.length, 1, "saved");
          assert.deepEqual([saves[0].balanceURL, saves[0].balancePath, saves[0].presetBalance], ["", "", true]);

          // a vendor's preset: none of it
          await open("OpenAI");
          assert.equal(await url.count(), 0, "no Balance URL on a vendor's preset");
          assert.equal(await field.count(), 0);
          assert.deepEqual(errors, []);
          await context.close();
        });
      }
    }
  });
}
