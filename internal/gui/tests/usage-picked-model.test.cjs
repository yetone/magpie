// Run with Node's test runner and Playwright on the module path; see README.md.
// shisheng00 on X: Fireworks Nexus's auto picks the model, the reply names
// it, and the Usage page's Models list had one auto row whichever model
// answered. The summary lists a router's calls by the model it picked
// (usage.Picked), each row named "auto → <model>" with the router in
// `asked`. The row's "…" prices and clears the router's calls, which is
// what they were made and priced under: Set price… asks auto's price, and
// Clear usage… names auto and sends it. A model asked by its own name is
// unchanged. Every language, a wide and a narrow window; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const reader = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

const G = (id, name, tokens, extra) => ({ id, name, icon: "generic", calls: 10, input: tokens - 100, output: 100, cache_read: 0, cache_write: 0, cost: 0, ...extra });
const KIMI = G("fireworks-nexus/auto → accounts/fireworks/models/kimi-k2p6", "auto → accounts/fireworks/models/kimi-k2p6", 900000, { provider: "fireworks-nexus", model: "accounts/fireworks/models/kimi-k2p6", asked: "auto", sub: "Fireworks Nexus" });
const GLM = G("fireworks-nexus/auto → accounts/fireworks/models/glm-5", "auto → accounts/fireworks/models/glm-5", 300000, { provider: "fireworks-nexus", model: "accounts/fireworks/models/glm-5", asked: "auto", sub: "Fireworks Nexus" });
const OWN = G("fireworks-nexus/glm-5", "glm-5", 100000, { provider: "fireworks-nexus", model: "glm-5", sub: "Fireworks Nexus" });
const usageOf = (models) => {
  const total = models.reduce((n, g) => n + g.input + g.output, 0);
  return {
    calls: 10 * models.length, errors: 0, input: total - 100 * models.length, output: 100 * models.length, reasoning: 0, cache_read: 0, cache_write: 0, unpriced: 0, cost: 0, bucket: "day",
    series: [], path: "~/.config/magpie/usage.jsonl",
    agents: models.length ? [G("pi", "Pi", total)] : [],
    models,
  };
};

function server(lang, saved, posts, prices) {
  return async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    const settings = () => ({ lang, theme: "light" });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], clients: [{ id: "pi", name: "Pi", icon: "pi" }], profiles: [], settings: settings(), fx: { rate: 7.2, at: new Date().toISOString() } });
    if (url.pathname === "/api/usage/clear") {
      const body = JSON.parse(req.postData() || "{}");
      posts.push(body);
      saved.models = saved.models.filter((g) => body.provider !== g.provider || body.model !== (g.asked || g.model));
      return json({ ok: true });
    }
    if (url.pathname === "/api/model-price") {
      prices.push(url.searchParams.get("model"));
      return json({});
    }
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json(usageOf(saved.models));
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], models: [], gateway: { running: false } });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const L = {
  en: { price: "Set price…", clear: "Clear usage…", title: "Clear the usage of auto?", priceTitle: "Price of auto" },
  zh: { price: "设置价格…", clear: "清除用量…", title: "清除 auto 的用量？", priceTitle: "auto 的价格" },
  "zh-TW": { price: "設定價格…", clear: "清除用量…", title: "清除 auto 的用量？" },
  ja: { price: "価格を設定…", clear: "使用量を消去…", title: "auto の使用量を消去しますか？" },
  de: { price: "Preis festlegen…", clear: "Nutzung löschen…", title: "Nutzung von auto löschen?" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a model a router picked is named after both, and its row acts on the router's calls", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(L)) {
      for (const width of [1200, 560]) {
        const w = L[lang];
        await t.test(`${lang} ${width}`, async () => {
          const errors = [];
          const saved = { models: [KIMI, GLM, OWN] }, posts = [], prices = [];
          const ctx = await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" });
          const p = await ctx.newPage();
          p.setDefaultTimeout(5000);
          p.setDefaultNavigationTimeout(60000);
          p.on("pageerror", (e) => errors.push(e.message));
          await p.route("**/*", server(lang, saved, posts, prices));
          await p.goto("http://magpie.test/?view=usage");
          await p.locator("#usageModels .row.stat").first().waitFor();
          const rows = () => p.locator("#usageModels .row.stat").evaluateAll((rs) => rs.map((r) => [r.dataset.id, r.querySelector(".name").textContent.trim()]));
          assert.deepEqual(await rows(), [[KIMI.id, KIMI.name], [GLM.id, GLM.name], [OWN.id, "glm-5"]]);

          const row = p.locator(`#usageModels .row.stat[data-id="${KIMI.id}"]`);
          await reader.inView(p, row);
          const name = await row.locator(".name").evaluate((n) => { const r = n.getBoundingClientRect(), o = n.closest(".row").getBoundingClientRect(); return [r.right <= o.right + 1, getComputedStyle(n).whiteSpace]; });
          assert.equal(name[0], true, "the long name stays inside its row");
          await row.hover();
          const more = row.locator(".us-more");
          assert.equal(await more.getAttribute("aria-label").then((s) => s.includes(KIMI.name)), true);

          // Set price… asks auto's price: auto's calls are priced under it
          await more.click();
          const item = p.locator(".row-menu .rm-item");
          assert.deepEqual((await item.allTextContents()).map((s) => s.trim()), [w.price, w.clear]);
          await item.first().click();
          const sheet = p.locator("#modal .price-ask");
          await sheet.waitFor();
          assert.deepEqual(prices, ["auto"]);
          if (w.priceTitle) assert.equal((await sheet.locator(".ehead b").textContent()).trim(), w.priceTitle);
          await sheet.locator("input").first().press("Escape");
          await sheet.waitFor({ state: "detached" });

          // Clear usage… names auto and sends it, with the provider
          await row.click({ button: "right" });
          await p.locator(".row-menu .rm-item", { hasText: w.clear }).click();
          const dialog = p.locator("dialog.action-confirm");
          await dialog.waitFor();
          assert.equal((await dialog.locator("h2").textContent()).trim(), w.title);
          await dialog.locator("button.danger-fill").click();
          await p.waitForFunction((id) => !document.querySelector(`#usageModels .row.stat[data-id="${CSS.escape(id)}"]`), KIMI.id);
          assert.deepEqual(posts, [{ provider: "fireworks-nexus", model: "auto" }]);
          assert.deepEqual(await rows(), [[OWN.id, "glm-5"]]);

          // a model asked by its own name prices and clears itself
          const own = p.locator(`#usageModels .row.stat[data-id="${OWN.id}"]`);
          await own.click({ button: "right" });
          await p.locator(".row-menu .rm-item").first().click();
          await sheet.waitFor();
          assert.deepEqual(prices, ["auto", "glm-5"]);
          await sheet.locator("input").first().press("Escape");
          await sheet.waitFor({ state: "detached" });

          const wide = await p.evaluate(() => { const v = document.querySelector("#view-usage"); return [v.scrollWidth, v.clientWidth, document.documentElement.scrollWidth, window.innerWidth]; });
          assert(wide[0] <= wide[1] + 1 && wide[2] <= wide[3] + 1, "no sideways scroll: " + wide);
          assert.deepEqual(errors, []);
          await ctx.close();
        });
      }
    }
  });
}
