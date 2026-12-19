// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (v0.1.6707): OpenCode Go's editor had its Advanced in the
// middle of the dialog, where every other provider's starts with the
// fields. Its OpenCode account row comes from a lazy module, and the
// stand-in it took the place of was shown: one cell of the editor's grid,
// so every row after it went a column over until the module came, and
// Advanced lined up with the column as it was then. A name a lazy module
// adds (Embedding models, the widest in English) can widen the column
// under a fold that keeps its size too. Each editor's Advanced starts
// where its fields do, OpenCode Go's as DeepSeek's, with its account,
// embedding models and System One endpoint; Chromium and WebKit, wide and
// narrow, English and Chinese. MAGPIE_GUI_ASSETS selects older assets to
// see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_GUI_ASSETS || path.resolve(__dirname, "../assets"));
const saved = { agents: [], fallback: [], headers: {}, keyList: [], key: { set: true, masked: "sk-…ab12" } };
// OpenCode Go as /api/providers gives it (internal/provider/presets.go,
// opencode_account.go), and a provider with nothing lazy beside it
const goURL = "https://opencode.ai/zen/go/v1";
const providers = [
  { ...saved, id: "opencode-go", name: "OpenCode Go", icon: "opencode", preset: "opencode-go", chat: goURL, responses: goURL, anthropic: "https://opencode.ai/zen/go",
    decide: "https://opencode.ai/inference/go/systemone/v1", models: [{ id: "kimi-k3", name: "Kimi K3", on: true }],
    embedIds: ["qwen3-embedding-8b"], apiModels: true, opencodeAccount: { signedIn: false } },
  { ...saved, id: "deepseek", name: "DeepSeek", icon: "deepseek", preset: "deepseek", chat: "https://api.deepseek.com/v1", anthropic: "https://api.deepseek.com/anthropic",
    models: [{ id: "deepseek-chat", name: "DeepSeek Chat", on: true }] },
  { ...saved, id: "siliconflow", name: "SiliconFlow", icon: "siliconflow", preset: "siliconflow", chat: "https://api.siliconflow.cn/v1",
    models: [{ id: "deepseek-ai/DeepSeek-V4", name: "DeepSeek V4", on: true }], embedIds: ["BAAI/bge-m3"], apiModels: true },
];
const presets = [
  { id: "opencode-go", name: "OpenCode Go", icon: "opencode", kind: "relay", chat: goURL, responses: goURL, anthropic: "https://opencode.ai/zen/go", decide: "https://opencode.ai/inference/go/systemone/v1", note: "open coding models, $10/month", added: true },
  { id: "deepseek", name: "DeepSeek", icon: "deepseek", kind: "vendor", chat: "https://api.deepseek.com/v1", anthropic: "https://api.deepseek.com/anthropic", added: true },
  { id: "siliconflow", name: "SiliconFlow", icon: "siliconflow", kind: "relay", chat: "https://api.siliconflow.cn/v1", added: true },
];
const serve = (lang) => async (route) => {
  const url = new URL(route.request().url());
  const json = (data) => route.fulfill({ json: data });
  if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:false};` });
  if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
  if (url.pathname === "/api/providers") return json({ providers, presets, excluded: [], gateway: { running: true, window: true } });
  if (url.pathname === "/api/groups") return json({ groups: [] });
  if (url.pathname === "/api/plugins") return json({ plugins: [] });
  if (url.pathname.startsWith("/api/")) return json({});
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
};

// how far right of where the editor's fields start its Advanced's chevron is
const offset = (page) => page.evaluate(() => {
  const adv = document.querySelector("#modal .editor details.advanced"), g = adv.parentElement;
  const label = [...g.children].find((c) => c.tagName === "LABEL" && c.offsetWidth);
  return { by: adv.querySelector("summary").getBoundingClientRect().left - label.nextElementSibling.getBoundingClientRect().left, rows: g.querySelectorAll(":scope > label").length };
});
// two frames: the fold's observer has seen the layout the rows settled in
const frames = (page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));

for (const [engine, browserType] of [["chromium", chromium], ["webkit", webkit]]) {
  test(engine + ": an editor's Advanced starts where its fields do, with rows a module adds", async (t) => {
    const browser = await browserType.launch();
    t.after(() => browser.close());
    for (const width of [1000, 560]) for (const lang of ["en", "zh"]) {
      const at = `${lang} ${width}`;
      const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(10000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang));
      const got = {};
      for (const p of providers) {
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: p.name }).first().click();
        await page.locator("#modal .editor details.advanced summary").waitFor();
        // the modules' rows are in: OpenCode's account, the embedding models
        if (p.opencodeAccount) await page.locator("#modal .editor .opencode-account").waitFor();
        if (p.embedIds) await page.locator("#modal .editor .mchip", { hasText: p.embedIds[0] }).waitFor();
        await frames(page);
        got[p.name] = await offset(page);
        await page.screenshot({ path: path.join(process.env.SHOTS || "/tmp", `editor-advanced-lazy-${engine}-${lang}-${width}-${p.id}.png`) }).catch(() => {});
      }
      assert.deepEqual(Object.entries(got).filter(([, m]) => Math.abs(m.by) > 1).map(([name, m]) => `${name}'s Advanced starts ${m.by}px off its fields`), [], at);
      assert.ok(Math.abs(got["OpenCode Go"].by - got.DeepSeek.by) <= 1, `${at}: OpenCode Go's Advanced is ${got["OpenCode Go"].by}px off its fields, DeepSeek's ${got.DeepSeek.by}px`);
      assert.ok(got["OpenCode Go"].rows > got.DeepSeek.rows, `${at}: OpenCode Go's editor has its account, embedding and System One rows`);
      assert.deepEqual(errors, [], at);
      await context.close();
    }
  });
}
