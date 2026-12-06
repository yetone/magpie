// Run with Node's test runner and Playwright on the module path; see README.md.
// huige545 on X: a Remote magpie ticked for one of its routing groups,
// on a magpie there too old to say which providers the group uses. The
// cards no ticked model accounts for aren't shown, and one card, in that
// computer's group, says why: named "Routing groups", its reason in the
// page's language, with no English left over. In every language, both
// engines, at a wide and a narrow width; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const H = 3600e3;
const iso = (ms) => new Date(ms).toISOString();

function fixtures(now) {
  const at = iso(now - 5 * 60e3);
  return [
    { provider: "codex", name: "Codex", icon: "openai", plan: "Plus", user: "b@x.com", readAt: at, windows: [{ name: "5 hours", used: 50, resetsAt: iso(now + 2 * H) }] },
    { provider: "office/zhipu", name: "GLM Coding · Office", icon: "zai", plan: "Pro", from: "Office", kind: "plan", readAt: at, windows: [{ name: "5 hours", used: 5, resetsAt: iso(now + H) }] },
    { provider: "office/~groups", name: "Routing groups · Office", icon: "magpie", from: "Office", kind: "subscription", windows: [],
      error: "remote magpie doesn't tell which providers its routing groups use, so their quotas aren't shown; update magpie on that computer (group/astra)" },
  ];
}

// the name and the reason, as each language says them
const said = {
  en: ["Routing groups", "doesn't say which providers its routing groups use"],
  zh: ["路由组", "路由组用哪些供应商"],
  "zh-TW": ["路由組", "路由組用哪些供應商"],
  ja: ["ルーティンググループ", "ルーティンググループが使うプロバイダ"],
  de: ["Weiterleitungsgruppen", "welche Anbieter seine Weiterleitungsgruppen nutzen"],
};

function serve(lang) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", usageOrder: [] };
  const quotas = fixtures(Date.now());
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (body) => route.fulfill({ json: body });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 0, cost: 0, days: [], agents: [], models: [], keys: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: a Remote's routing groups it doesn't tell the providers of, said on its card`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const [name, why] = said[lang];
      for (const width of [1000, 420]) {
        const errors = [];
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=usage");
        const office = page.locator('.subscription-card[data-provider="office"]');
        await office.waitFor();
        await page.waitForFunction(() => !document.querySelector("#subscriptionUsage .skeleton"));
        const got = await office.evaluate((c) => ({
          head: c.querySelector(":scope > .subscription-head b").textContent,
          boxes: [...c.querySelectorAll(":scope > .subscription-bound > .subscription-account b")].map((b) => b.textContent),
          text: c.textContent,
        }));
        assert.equal(got.head, "Office");
        assert.deepEqual(got.boxes, ["GLM Coding", name], `${width}px`);
        assert.ok(got.text.includes(why), `${width}px: ${got.text}`);
        if (lang !== "en") assert.ok(!/remote magpie|providers|Routing groups/.test(got.text), `${width}px, English left: ${got.text}`);
        assert.deepEqual(errors, []);
        await page.context().close();
      }
    });
  }
}
