// Run with Node's test runner and Playwright on the module path; see README.md.
// Kimi Code's own models go straight to Kimi, never through magpie, so
// they never show on the Routing page (yingxianyu on X: a lead on Kimi
// Code's own K3 Pro was missing there, while its subagents on magpie's
// showed). In the picker such a model is tagged "direct, not via magpie";
// picking it moves the lead alone (Kimi stays joined, magpie's models
// beside it), so magpie doesn't ask to take Kimi off; and the lead's
// button then says its requests don't show on Routing. Every language,
// Chromium and WebKit, wide and narrow. No backend: the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const OWN = "kimi-code/k3.1-pro";
const models = [
  { value: "magpie/v/glm", label: "GLM", ref: "v/glm", group: "Vendor" },
  { value: OWN, icon: "kimi", group: "Kimi Code", direct: "Kimi" },
];
const kimi = () => ({
  id: "kimi", name: "Kimi Code", icon: "kimi", path: "/home/u/.kimi-code/config.toml", wired: true, joined: true,
  fields: [
    { key: "model", label: "model", value: "magpie/v/glm", options: models },
    { key: "subagent_model", label: "subagent model", value: "magpie/v/glm", options: [{ value: "" }, ...models] },
    { key: "subagent_pool", label: "subagent pool", value: "magpie/v/glm", options: models },
  ],
});

function server(lang, sets) {
  let cur = { agents: [kimi()], profiles: [] };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ ...cur, settings: { lang, theme: "light", guideHidden: true } });
    if (url.pathname === "/api/set") {
      const body = req.postDataJSON();
      sets.push(body);
      cur = JSON.parse(JSON.stringify(cur));
      cur.agents[0].fields.find((f) => f.key === body.field).value = body.value;
      return json({ ...cur, settings: { lang, theme: "light", guideHidden: true } });
    }
    if (url.pathname === "/api/gateway/trace") return json({ mine: true, routes: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the words as i18n.js has them
const W = {
  en: { tag: "direct, not via magpie", routing: "don't show on the Routing page" },
  zh: { tag: "直连，不经 magpie", routing: "路由页不显示这些请求" },
  "zh-TW": { tag: "直連，不經 magpie", routing: "路由頁不顯示這些請求" },
  ja: { tag: "直接接続、magpie を経由しない", routing: "ルーティングページに表示されません" },
  de: { tag: "direkt, nicht über magpie", routing: "nicht auf der Seite Weiterleitung" },
};

const row = '.row.agent[data-id="kimi"]';
const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(W);

for (const engine of engines) {
  for (const lang of langs) {
    for (const width of [1100, 560]) {
      test(`${engine} ${lang} ${width}px: Kimi Code's own lead says it skips Routing`, async (t) => {
        const w = W[lang];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await browser.newPage({ viewport: { width, height: 760 } });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], sets = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, sets));
        t.after(() => browser.close());
        await page.goto("http://magpie.test/");
        const lead = page.locator(`${row} [data-key="model"]`).first();
        await lead.waitFor();
        await page.waitForFunction(() => !document.getAnimations().length);
        await reach(page, lead);
        await lead.click();
        await page.locator("#pop:not([hidden]) #list li").first().waitFor();
        const own = page.locator("#pop #list li", { hasText: OWN }).first();
        assert.equal(await own.locator(".badge.path.direct").textContent(), w.tag);
        await own.click();
        await page.waitForFunction((v) => document.querySelector('.row.agent[data-id="kimi"] [data-key="model"]')?.getAttribute("title")?.includes(v), OWN);
        // joined: no ask to take Kimi off magpie, the pick is made
        assert.equal(await page.locator(".leave-ask").count(), 0, "asked to take a joined Kimi off magpie");
        assert.deepEqual(sets, [{ agent: "kimi", field: "model", value: OWN }]);
        const title = await page.locator(`${row} [data-key="model"]`).first().getAttribute("title");
        assert.ok(title.includes(w.routing), title);
        assert.ok(title.includes("Kimi"), title);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "the page scrolls sideways");
        assert.deepEqual(errors, []);
      });
    }
  }
}
