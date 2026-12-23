// Run with Node's test runner and Playwright on the module path; see README.md.
// By maker, an agent's model list puts the models of a maker magpie
// doesn't know under Other by the name shown, as the provider editor does
// (quentin_hsu on X: 其他里的模型按名称统一排序，上游返回的顺序很乱不好找):
// case aside, numbers as numbers (Mystery-9 before mystery-10), from every
// provider together, and a day one of them came out decides nothing, since
// Other's models are different makers'. A known maker's still go the
// newest first. Every language, Chromium and WebKit, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
// the order the providers list them, mixed on purpose
const models = () => [
  { id: "openrouter/zeta/zeta-9", name: "Zeta 9", group: "OpenRouter", icon: "openrouter", logo: "openrouter", released: "2026-11-20" },
  { id: "anthropic/claude-opus-4-5", name: "Claude Opus 4.5", group: "Anthropic", icon: "claude-color", logo: "claude-color", maker: "claude-color", released: "2025-11-24" },
  { id: "relay/mystery-10", name: "mystery-10", group: "Relay", icon: "generic", logo: "generic" },
  { id: "openrouter/meta-llama/llama-4-maverick", name: "Llama 4 Maverick", group: "OpenRouter", icon: "openrouter", logo: "openrouter", released: "2025-04-05" },
  { id: "anthropic/claude-opus-4-6", name: "Claude Opus 4.6", group: "Anthropic", icon: "claude-color", logo: "claude-color", maker: "claude-color", released: "2026-02-05" },
  { id: "openrouter/mystery/Mystery-9", name: "Mystery-9", group: "OpenRouter", icon: "openrouter", logo: "openrouter" },
  { id: "relay/abab-7", name: "abab 7", group: "Relay", icon: "generic", logo: "generic" },
];

function serve(lang) {
  const list = models();
  const count = () => ({ shown: list.length, listed: list.length, by: [] });
  const state = () => ({
    agents: [{
      id: "codex", name: "Codex", path: "/test/config.toml", icon: "codex-color", wired: true,
      fields: [{ key: "model", label: "model", value: "magpie/anthropic/claude-opus-4-6", options: [{ value: "magpie/anthropic/claude-opus-4-6", label: "Claude Opus 4.6", ref: "anthropic/claude-opus-4-6" }] }],
      models: count(),
    }],
    profiles: [], settings: { lang, theme: "light" },
  });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state());
    if (url.pathname === "/api/agent-models/codex") return json({ models: list, count: count() });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    if (!body) return route.fulfill({ status: 404, body: "" });
    await route.fulfill({ body, contentType });
  };
}

const other = { en: "Other", zh: "其他", "zh-TW": "其他", ja: "その他", de: "Sonstige" };
const byMaker = { en: "By maker", zh: "按厂商", "zh-TW": "按廠商", ja: "メーカー別", de: "Je Hersteller" };

// wait on what the click changes, never on a duration
const until = async (ok, what) => {
  for (const end = Date.now() + 5000; Date.now() < end; await new Promise((r) => setTimeout(r, 25))) if (await ok()) return;
  assert.fail("timed out waiting for " + what);
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1000, 420]) {
      test(`${engine} ${lang} ${width}px: an agent's Other models by name`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await browser.newPage({ viewport: { width, height: 760 } });
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-other-by-name.png`) });
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/");
        const row = page.locator('.row.agent[data-id="codex"]');
        // drawn from the page's first read: the load's minute, not a click's 5s
        await row.waitFor({ timeout: 60000 });
        await row.locator(".ag-link").click();
        const entry = row.locator(".ag-exp .ag-chips .ag-quiet");
        await entry.waitFor();
        await entry.click();
        const pop = page.locator(".am-pop:not(.leaving)");
        await pop.waitFor();

        const seg = pop.locator(".am-head .am-by button");
        await seg.nth(1).click();
        await until(async () => (await seg.nth(1).getAttribute("class")) === "on", byMaker[lang]);
        const groups = pop.locator(".am-g");
        await until(async () => (await groups.locator(".am-gh .gn").allInnerTexts()).join() === ["Anthropic", other[lang]].join(), "the makers");
        // Anthropic's the newest first, as before
        assert.deepEqual(await groups.nth(0).locator(".am-mr .n").allInnerTexts(), ["Claude Opus 4.6", "Claude Opus 4.5"]);
        // Other's by name, every provider's together
        assert.deepEqual(await groups.nth(1).locator(".am-mr .n").allInnerTexts(), ["abab 7", "Llama 4 Maverick", "Mystery-9", "mystery-10", "Zeta 9"]);
        assert.deepEqual(errors, []);
      });
    }
  }
}
